package jumps

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/index"
)

func el(id uint64, c ...[]byte) []byte {
	var b []byte
	for i := 3; i >= 0; i-- {
		if v := byte(id >> (8 * i)); v != 0 || len(b) > 0 {
			b = append(b, v)
		}
	}
	body := bytes.Join(c, nil)
	n := len(body)
	b = append(b, 0x10|byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	return append(b, body...)
}

func cue(t byte, track byte) []byte {
	return el(idCuePoint, el(idCueTime, []byte{t, 0}), el(idCueTracks, el(idCueTrack, []byte{track})))
}

func TestMatroska(t *testing.T) {
	tracks := el(idTracks,
		el(idTrack, el(idTrackNo, []byte{1}), el(idTrackType, []byte{2})),
		el(idTrack, el(idTrackNo, []byte{2}), el(idTrackType, []byte{1})))
	cluster := el(idCluster, make([]byte, 300))
	cues := el(idCues, cue(0, 2), cue(4, 1), cue(8, 2), cue(16, 2))
	seek := func(at int) []byte {
		return el(idSeekHead, el(idSeek, el(idSeekID, []byte{0x1C, 0x53, 0xBB, 0x6B}), el(idSeekPos, []byte{byte(at >> 8), byte(at)})))
	}
	at := len(seek(0)) + len(tracks) + len(cluster)
	file := append(el(idEBML, []byte{1}), el(idSegment, seek(at), tracks, cluster, cues)...)
	got, err := matroska(bytes.NewReader(file), int64(len(file)))
	if err != nil || !slices.Equal(got, []float64{0, 2.048, 4.096}) {
		t.Fatalf("%v %v", got, err)
	}
	none := append(el(idEBML, []byte{1}), el(idSegment, tracks, cluster)...)
	if _, err := matroska(bytes.NewReader(none), int64(len(none))); !errors.Is(err, ErrNoIndex) {
		t.Fatalf("no index: %v", err)
	}
	// Cut off or damaged anywhere, it fails or answers, but never breaks.
	for i := range file {
		matroska(bytes.NewReader(file[:i]), int64(i))
		bad := slices.Clone(file)
		bad[i] ^= 0xFF
		matroska(bytes.NewReader(bad), int64(len(bad)))
	}
}

func TestStore(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s := Store{DB: d}
	f := index.FileRow{Root: "r", Rel: "a.mkv", Size: 5, MTime: 7}
	if _, ok, err := s.Get(f); ok || err != nil {
		t.Fatal(ok, err)
	}
	want := Points{0, 2002, 4004, 400_000_000}
	if err := s.Put(f, Known{want, true}); err != nil {
		t.Fatal(err)
	}
	if k, ok, err := s.Get(f); !ok || err != nil || !k.Indexed || !slices.Equal(k.Points, want) {
		t.Fatal(k, ok, err)
	}
	f.MTime = 8
	if _, ok, _ := s.Get(f); ok {
		t.Fatal("a changed file has to be read again")
	}
	if err := s.Put(f, Known{}); err != nil {
		t.Fatal(err)
	}
	if k, ok, _ := s.Get(f); !ok || k.Points != nil || k.Indexed {
		t.Fatal(k, ok)
	}
	for ms, w := range map[int64]int64{0: 0, 1999: 0, 2000: 2002, 2002: 2002, 5000: 4004} {
		if got, ok := want.Before(ms); !ok || got != w {
			t.Errorf("before %d: %d, want %d", ms, got, w)
		}
	}
	if _, ok := (Points{100}).Before(50); ok {
		t.Error("nothing comes before the first")
	}
}

// Real files: the index says the same as reading every packet.
func TestAgainstFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	probe := func(ctx context.Context, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, "ffprobe", args...).Output()
	}
	dir := t.TempDir()
	for _, name := range []string{"a.mkv", "a.mp4", "a.ts"} {
		p := filepath.Join(dir, name)
		cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=160x90:r=24000/1001:d=12",
			"-f", "lavfi", "-i", "sine=d=12", "-c:v", "libx264", "-bf", "3", "-g", "48", "-sc_threshold", "0", "-c:a", "aac", p)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("%v %s", err, out)
		}
		scan, err := Scan(t.Context(), probe, p)
		if err != nil || len(scan) != 6 {
			t.Fatalf("%s: %v %v", name, scan, err)
		}
		idx, err := ReadIndex(t.Context(), probe, p)
		if name == "a.ts" {
			if !errors.Is(err, ErrNoIndex) {
				t.Fatalf("ts: %v", err)
			}
			continue
		}
		if err != nil || len(idx) != len(scan) {
			t.Fatalf("%s: %v %v", name, idx, err)
		}
		for i := range idx {
			if d := idx[i] - scan[i]; d < -slack || d > slack {
				t.Errorf("%s: %v, scan %v", name, idx, scan)
				break
			}
		}
	}
	if _, err := ReadIndex(t.Context(), probe, filepath.Join(dir, "gone.mkv")); !errors.Is(err, os.ErrNotExist) {
		t.Error(err)
	}
}
