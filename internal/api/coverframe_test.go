package api

import (
	"bytes"
	"context"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/davidho/media-explorer/internal/execx"
)

func TestCovers_Frame(t *testing.T) {
	for _, p := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(p); err != nil {
			t.Skip(p + " is not here")
		}
	}
	e, _, _ := coversEnv(t)
	e.gen.R = execx.OS{}
	dir := filepath.Join(e.media, "w")
	os.MkdirAll(dir, 0o755)
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=1280x720:r=25:d=6", "-c:v", "mpeg4", "-g", "25", "-y", filepath.Join(dir, "v.mp4")).CombinedOutput(); err != nil {
		t.Skipf("no test video: %s", out)
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o644)
	if err := e.deps.Rescan(context.Background(), e.roots.List()[0], ""); err != nil {
		t.Fatal(err)
	}
	c := e.login()
	var best struct{ At, DurationMs int64 }
	if code := c.getJSON("/api/covers/frame/best?file=media/w/v.mp4", &best); code != 200 || best.DurationMs < 5900 || best.At <= 0 || best.At >= 6000 {
		t.Fatal(code, best)
	}
	code, pic := c.body("GET", "/api/covers/frame?at=2500&file=media/w/v.mp4", "")
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader([]byte(pic))); code != 200 || err != nil || cfg.Width != 960 || cfg.Height != 540 {
		t.Fatal(code, err, cfg)
	}
	// Past the last picture: the last one, not an error.
	if code, _ := c.body("GET", "/api/covers/frame?at=6200&file=media/w/v.mp4", ""); code != 200 {
		t.Fatal(code)
	}
	for _, q := range []string{"at=x&file=media/w/v.mp4", "at=1&file=media/w/a.txt", "at=-1&file=media/w/v.mp4"} {
		if code, _ := c.body("GET", "/api/covers/frame?"+q, ""); code != 400 {
			t.Fatal(q, code)
		}
	}
	var st coversResponse
	if code := c.sendJSON("PUT", "/api/covers", m{"path": "media/w", "source": "frame", "file": "media/w/v.mp4", "at": 2500}, &st); code != 200 || st.File != "media/w/folder.jpg" || st.Source != "chosen" {
		t.Fatal(code, st)
	}
	b, err := os.ReadFile(filepath.Join(dir, "folder.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(b)); err != nil || cfg.Width != 1280 || cfg.Height != 720 {
		t.Fatal(err, cfg) // as large as the video
	}
	// A second one never replaces a file.
	if code := c.sendJSON("PUT", "/api/covers", m{"path": "media/w", "source": "frame", "file": "media/w/v.mp4", "at": 500}, &st); code != 200 || st.File != "media/w/folder (2).jpg" {
		t.Fatal(code, st.File)
	}
	u := e.user("guest")
	if code := u.getJSON("/api/covers/frame/best?file=media/w/v.mp4", nil); code != 403 {
		t.Fatal(code)
	}
}
