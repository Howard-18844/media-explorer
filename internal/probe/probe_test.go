package probe

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/execx"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func fakeJSON(t *testing.T, name string) *execx.Fake {
	b := fixture(t, name)
	return &execx.Fake{Respond: func(string, []string) ([]byte, error) { return b, nil }}
}

func TestProbe_Video4KHEVC(t *testing.T) {
	f := fakeJSON(t, "video_4k_hevc.json")
	r := Probe(context.Background(), f, "/m/a.mp4")
	if r.Broken != "" || r.Width != 3840 || r.Height != 2160 || r.VideoCodec != "hevc" || r.AudioCodec != "aac" || r.DurationMs != 2000 {
		t.Fatalf("%+v", r)
	}
	want := []string{"ffprobe", "-v", "error", "-print_format", "json", "-show_format", "-show_streams", "/m/a.mp4"}
	if strings.Join(f.CallsSnapshot()[0], " ") != strings.Join(want, " ") {
		t.Fatalf("call = %v", f.CallsSnapshot()[0])
	}
}

func TestProbe_MP3WithArt(t *testing.T) {
	r := Probe(context.Background(), fakeJSON(t, "mp3_art.json"), "/m/a.mp3")
	if !r.HasEmbeddedArt || r.VideoCodec != "" || r.AudioCodec != "mp3" || r.Broken != "" || r.DurationMs != 215432 {
		t.Fatalf("%+v", r)
	}
}

func TestProbe_WavNoArt(t *testing.T) {
	r := Probe(context.Background(), fakeJSON(t, "wav.json"), "/m/a.wav")
	if r.HasEmbeddedArt || r.Broken != "" || r.AudioCodec != "pcm_s16le" {
		t.Fatalf("%+v", r)
	}
}

func TestProbe_Image(t *testing.T) {
	r := Probe(context.Background(), fakeJSON(t, "jpeg.json"), "/m/a.jpg")
	if r.Width != 4000 || r.Height != 3000 || r.Broken != "" {
		t.Fatalf("%+v", r)
	}
}

func TestProbe_Broken(t *testing.T) {
	f := &execx.Fake{Respond: func(string, []string) ([]byte, error) {
		return nil, &execx.ExitError{Code: 1, Stderr: "[mov,mp4] moov atom not found\nx: Invalid data found when processing input"}
	}}
	r := Probe(context.Background(), f, "/m/a.mp4")
	if r.Broken != "corrupt or incomplete file (moov atom not found)" {
		t.Fatalf("%+v", r)
	}
}

func TestProbe_InvalidData(t *testing.T) {
	f := &execx.Fake{Respond: func(string, []string) ([]byte, error) {
		return nil, &execx.ExitError{Code: 1, Stderr: "x: Invalid data found when processing input"}
	}}
	if r := Probe(context.Background(), f, "/m/a.mp4"); r.Broken != "unreadable or unsupported format" {
		t.Fatalf("%+v", r)
	}
}

func TestProbe_OtherFailureTruncated(t *testing.T) {
	f := &execx.Fake{Respond: func(string, []string) ([]byte, error) {
		return nil, &execx.ExitError{Code: 1, Stderr: strings.Repeat("e", 500) + "\nsecond"}
	}}
	r := Probe(context.Background(), f, "/m/a.mp4")
	if r.Broken != "probe failed: "+strings.Repeat("e", 200) {
		t.Fatalf("%q", r.Broken)
	}
	f2 := &execx.Fake{Respond: func(string, []string) ([]byte, error) { return nil, errors.New("not found") }}
	if r := Probe(context.Background(), f2, "/m/a.mp4"); r.Broken != "probe failed: not found" {
		t.Fatalf("%q", r.Broken)
	}
}

func TestProbe_NoStreams(t *testing.T) {
	r := Probe(context.Background(), fakeJSON(t, "no_streams.json"), "/m/x.bin")
	if r.Broken != "no media streams" {
		t.Fatalf("%+v", r)
	}
}

func TestProbe_RAWUsesExiftool(t *testing.T) {
	f := &execx.Fake{Respond: func(name string, args []string) ([]byte, error) {
		if name == "exiftool" {
			return []byte(`[{"SourceFile":"/m/a.CR2","ImageWidth":6000,"ImageHeight":4000}]`), nil
		}
		t.Fatalf("unexpected %s", name)
		return nil, nil
	}}
	r := Probe(context.Background(), f, "/m/a.CR2")
	if r.Width != 6000 || r.Height != 4000 || r.Broken != "" {
		t.Fatalf("%+v", r)
	}
	if got := strings.Join(f.CallsSnapshot()[0], " "); got != "exiftool -j -ImageWidth -ImageHeight /m/a.CR2" {
		t.Fatalf("call = %s", got)
	}
}

func TestProbe_Canceled(t *testing.T) {
	f := &execx.Fake{Respond: func(string, []string) ([]byte, error) { return nil, context.Canceled }}
	r := Probe(context.Background(), f, "/m/a.mp4")
	if !r.Canceled || r.Broken != "" {
		t.Fatalf("%+v", r)
	}
}
