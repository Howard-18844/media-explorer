package hear

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/execx"
)

const (
	rate    = 16000
	perMs   = rate / 1000
	overlap = 2000 // ms a part runs into the next when there is no pause
)

var errNoSound = errors.New("the sound can't be read")

// command runs a program with the lowest priority. Only where nice is the
// system's: killing it then kills the program.
func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	if runtime.GOOS != "windows" {
		if nice, err := exec.LookPath("nice"); err == nil {
			args = append([]string{"-n", "19", name}, args...)
			name = nice
		}
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

type piece struct {
	wav   string
	next  int64 // where the next part starts (ms of the file); the end of the last
	sound bool  // it is not silent
	last  bool
}

// noIndex are formats in which ffmpeg only guesses where a time is, so they
// are read from the start instead of jumped into.
var noIndex = map[string]bool{".mp3": true, ".aac": true}

// cut writes the sound of one part, from start on, as a WAV in dir.
func (w *Worker) cut(ctx context.Context, path, dir string, start int64) (piece, error) {
	part, slack := w.PartMs, w.SlackMs
	if part <= 0 {
		part = 5 * 60_000
	}
	if slack <= 0 {
		slack = 30_000
	}
	length := part + slack
	raw := filepath.Join(dir, "sound.pcm")
	sec := func(ms int64) string { return fmt.Sprintf("%d.%03d", ms/1000, ms%1000) }
	args := []string{"-nostdin", "-hide_banner", "-v", "error"}
	seek := []string{"-ss", sec(start)}
	after := noIndex[strings.ToLower(filepath.Ext(path))]
	if !after && start > 0 {
		args = append(args, seek...)
	}
	args = append(args, "-i", path)
	if after && start > 0 {
		args = append(args, seek...)
	}
	// first_pts: sound that starts late or has gaps keeps its times.
	args = append(args, "-t", sec(length), "-map", "0:a:0", "-vn", "-sn", "-dn",
		"-af", "aresample=16000:async=1:first_pts=0", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", "-f", "s16le", "-y", raw)
	ffmpeg := w.FFmpeg
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	cmd := command(ctx, ffmpeg, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := execx.RunAside(cmd, w.Busy); err != nil {
		if ctx.Err() != nil {
			return piece{}, ctx.Err()
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return piece{}, fmt.Errorf("ffmpeg: %w", err) // not the file's fault
		}
		if _, serr := os.Stat(path); serr != nil {
			return piece{}, ErrLater
		}
		return piece{}, fmt.Errorf("%w: %.200s", errNoSound, stderr.String())
	}
	f, err := os.Open(raw)
	if err != nil {
		return piece{}, err
	}
	b, err := io.ReadAll(io.LimitReader(f, (length+1000)*perMs*2))
	f.Close()
	os.Remove(raw)
	if err != nil {
		return piece{}, err
	}
	pcm := make([]int16, len(b)/2)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
	}
	got := int64(len(pcm)) / perMs
	out := piece{wav: filepath.Join(dir, "part.wav")}
	switch {
	case got < length-500: // the file ended
		out.last, out.next = true, start+got
	default:
		if at, ok := pause(pcm, part-slack, part+slack); ok {
			out.next = start + at
			pcm = pcm[:at*perMs]
		} else {
			out.next = start + part
			pcm = pcm[:min(int64(len(pcm)), (part+overlap)*perMs)]
		}
	}
	out.sound = loudest(pcm) > 60
	return out, os.WriteFile(out.wav, wav(pcm), 0o644)
}

// window is the loudness (root mean square) of 200 ms from at.
func window(pcm []int16, at int) float64 {
	end := min(at+200*perMs, len(pcm))
	if end <= at {
		return 0
	}
	var sum float64
	for _, v := range pcm[at:end] {
		sum += float64(v) * float64(v)
	}
	return math.Sqrt(sum / float64(end-at))
}

func loudest(pcm []int16) (most float64) {
	for at := 0; at < len(pcm); at += 100 * perMs {
		most = max(most, window(pcm, at))
	}
	return most
}

// pause finds the quietest moment between from and to (ms), if it is quiet
// beside the rest.
func pause(pcm []int16, from, to int64) (int64, bool) {
	var total float64
	n := 0
	for at := 0; at < len(pcm); at += 200 * perMs {
		total += window(pcm, at)
		n++
	}
	best, at := math.MaxFloat64, int64(0)
	for ms := max(from, 100); ms+200 <= to && (ms+200)*perMs <= int64(len(pcm)); ms += 50 {
		if v := window(pcm, int(ms*perMs)); v < best {
			best, at = v, ms+100
		}
	}
	return at, n > 0 && best < max(40, total/float64(n)/5)
}

// wav is pcm (16 kHz mono) as a WAV file.
func wav(pcm []int16) []byte {
	n := len(pcm) * 2
	var b bytes.Buffer
	b.Grow(44 + n)
	le := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	le(uint32(36 + n))
	b.WriteString("WAVEfmt ")
	le(uint32(16))
	le(uint16(1))
	le(uint16(1))
	le(uint32(rate))
	le(uint32(rate * 2))
	le(uint16(2))
	le(uint16(16))
	b.WriteString("data")
	le(uint32(n))
	le(pcm)
	return b.Bytes()
}
