package silence

import (
	"encoding/binary"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/execx"
)

func TestParse(t *testing.T) {
	out := "frame:1 pts:0 pts_time:0\nlavfi.silence_start=4.5\nframe:2 pts:1 pts_time:1\nlavfi.silence_end=10.5\r\nlavfi.silence_duration=6\n" +
		"lavfi.silence_start=-0.01\nlavfi.silence_end=1\nlavfi.silence_start=20\n"
	if got, want := Parse(out, 25_000), []Span{{4500, 10500}, {20000, 25000}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := Parse("lavfi.silence_start=20\n", 0); len(got) != 0 || got == nil {
		t.Fatalf("unknown length: %v", got)
	}
}

func TestThreshold(t *testing.T) {
	for lufs, want := range map[float64]float64{-10: -60, -23: -63, -35: -75, -60: -80} {
		if got := Threshold(&lufs); got != want {
			t.Errorf("Threshold(%v) = %v, want %v", lufs, got, want)
		}
	}
	if got := Threshold(nil); got != -65 {
		t.Errorf("unmeasured: %v", got)
	}
}

func wait(t *testing.T, f *Finder, j Job) (string, []Span) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if state, spans := f.Get(j); state != "working" {
			return state, spans
		}
		if time.Now().After(end) {
			t.Fatal("never ready")
		}
	}
}

func TestFinder(t *testing.T) {
	fake := &execx.Fake{Respond: func(_ string, args []string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "broken") {
			return nil, &execx.ExitError{Code: 1}
		}
		return []byte("lavfi.silence_start=1\nlavfi.silence_end=7\n"), nil
	}}
	f := &Finder{R: fake}
	defer f.Close()
	j := Job{Cache: filepath.Join(t.TempDir(), "silence", "1.json"), Source: "a.mp3", Noise: -65, DurationMs: 9000}
	rests := j
	rests.Reading = func() (func(), bool) { return nil, false }
	if state, _ := f.Get(rests); state != "working" {
		t.Fatal(state)
	}
	if state, spans := wait(t, f, j); state != "ready" || !reflect.DeepEqual(spans, []Span{{1000, 7000}}) {
		t.Fatal(state, spans)
	}
	calls := len(fake.CallsSnapshot())
	if state, _ := (&Finder{}).Get(Job{Cache: j.Cache}); state != "ready" || len(fake.CallsSnapshot()) != calls {
		t.Fatal("not kept", state)
	}
	bad := Job{Cache: filepath.Join(t.TempDir(), "2.json"), Source: "broken.mp3"}
	if state, _ := wait(t, f, bad); state != "none" {
		t.Fatal(state)
	}
}

// Real ffmpeg: whisper-level noise at -50 dB is not silence, digital silence is.
func TestRealFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	const rate = 16000
	var pcm []byte
	add := func(seconds int, sample func(i int) float64) {
		for i := range seconds * rate {
			pcm = binary.LittleEndian.AppendUint16(pcm, uint16(int16(math.Round(sample(i)*32767))))
		}
	}
	tone := func(i int) float64 { return 0.3 * math.Sin(2*math.Pi*440*float64(i)/rate) }
	r := rand.New(rand.NewPCG(1, 2))
	amp := math.Pow(10, -50.0/20)
	add(2, tone)
	add(4, func(int) float64 { return r.NormFloat64() * amp })
	add(2, tone)
	add(6, func(int) float64 { return 0 })
	add(2, tone)
	head := []byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00")
	head = binary.LittleEndian.AppendUint32(head, rate)
	head = binary.LittleEndian.AppendUint32(head, rate*2)
	head = append(head, 2, 0, 16, 0, 'd', 'a', 't', 'a')
	head = binary.LittleEndian.AppendUint32(head, uint32(len(pcm)))
	binary.LittleEndian.PutUint32(head[4:], uint32(36+len(pcm)))
	dir := t.TempDir()
	src := filepath.Join(dir, "a.wav")
	if err := os.WriteFile(src, append(head, pcm...), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &Finder{R: execx.OS{}}
	defer f.Close()
	for i, lufs := range []float64{-10, -30} {
		state, spans := wait(t, f, Job{Cache: filepath.Join(dir, []string{"a", "b"}[i]+".json"), Source: src, Noise: Threshold(&lufs), DurationMs: 16_000})
		if state != "ready" || len(spans) != 1 || spans[0][0] < 7900 || spans[0][0] > 8100 || spans[0][1] < 13900 || spans[0][1] > 14100 {
			t.Fatal(lufs, state, spans)
		}
	}
}
