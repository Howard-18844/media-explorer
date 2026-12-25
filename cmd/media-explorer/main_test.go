package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/loudness"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/thumbs"
)

func TestRun_Smoke(t *testing.T) {
	media := t.TempDir()
	if err := os.WriteFile(filepath.Join(media, "a.jpg"), []byte("not really a jpg"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		DataDir:        t.TempDir(),
		Roots:          []config.Root{{Name: "media", Path: media}},
		ThumbWorkers:   1,
		RescanInterval: time.Hour,
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(ctx, cfg, ln) }()
	base := "http://" + ln.Addr().String()

	var health map[string]any
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := http.Get(base + "/api/health")
		if err == nil {
			ok := resp.StatusCode == 200
			if ok {
				json.NewDecoder(resp.Body).Decode(&health)
			}
			resp.Body.Close()
			if ok {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("health never became ready")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if health["ok"] != true {
		t.Fatalf("%v", health)
	}
	if _, ok := health["vaapi"].(bool); !ok {
		t.Fatalf("vaapi missing: %v", health)
	}
	if w, _ := health["watch"].(string); w != "" && w != "limited" {
		t.Fatalf("watch leaks detail: %v", health)
	}
	vc, _ := health["volumes"].(map[string]any)
	if len(vc) != 2 || vc["online"] == nil || vc["offline"] == nil {
		t.Fatalf("volumes should be counts only: %v", health)
	}
	if len(health) != 5 {
		t.Fatalf("health leaks fields: %v", health)
	}

	resp, err := http.Get(base + "/api/setup")
	if err != nil {
		t.Fatal(err)
	}
	var setup map[string]bool
	json.NewDecoder(resp.Body).Decode(&setup)
	resp.Body.Close()
	if !setup["needsSetup"] {
		t.Fatalf("%v", setup)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("run did not return")
	}
}

// A video requested while still unprobed gets a visible-priority probe; the
// probe then queues the thumbnails at that priority and the first frame grab
// seeks to 10% of the probed duration (not frame 0).
func TestRegisterJobs_VisibleProbeThenThumbSeeksByDuration(t *testing.T) {
	media := t.TempDir()
	if err := os.WriteFile(filepath.Join(media, "v.mp4"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	roots := pathsafe.New([]config.Root{{Name: "media", Path: media}})
	store := index.Store{DB: database}
	fake := &execx.Fake{Respond: func(name string, args []string) ([]byte, error) {
		switch name {
		case "ffprobe":
			return []byte(`{"streams":[{"codec_type":"video","codec_name":"h264","width":1920,"height":1080}],"format":{"duration":"60.000"}}`), nil
		case "ffmpeg", "vips", "vipsthumbnail":
			out := args[len(args)-1]
			if name == "vips" {
				out = args[2] // arrayjoin <frames> <out[opts]> ...

			}
			if i := strings.Index(out, "["); i >= 0 {
				out = out[:i]
			}
			return nil, os.WriteFile(out, []byte("webp"), 0o644)
		}
		return nil, nil
	}}
	bus := events.NewBus()
	gen := &thumbs.Gen{CacheDir: t.TempDir(), R: fake, Store: store, Roots: roots, Bus: bus}
	q := jobs.New(database, 1)
	registerJobs(q, store, roots, fake, gen, bus, &loudness.Meter{Store: store, Roots: roots, R: fake, Q: q})

	sc := &index.Scanner{Store: store, Roots: roots, Q: q}
	if err := sc.ScanAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	row, err := store.Lookup("media", "v.mp4")
	if err != nil {
		t.Fatal(err)
	}
	// What the api does for a visible, unprobed video.
	if err := q.Enqueue("probe", row.ID, "", jobs.PrioVisible); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q.Start(ctx)
	waitDone := make(chan struct{})
	go func() { q.Wait(); close(waitDone) }()
	select {
	case <-waitDone:
	case <-time.After(10 * time.Second):
		t.Fatal("queue did not drain")
	}
	var first []string
	for _, c := range fake.CallsSnapshot() {
		if c[0] == "ffmpeg" {
			first = c
			break
		}
	}
	if first == nil {
		t.Fatal("no ffmpeg call")
	}
	ssAt := -1
	for i := range first {
		if first[i] == "-ss" && i+1 < len(first) {
			ssAt = i + 1
			break
		}
	}
	if ssAt < 0 || first[ssAt] != "9.000" {
		t.Fatalf("first frame grab %v, want -ss 9.000", first)
	}
	if !gen.Exists(row, thumbs.V256) {
		// row is pre-probe; size/mtime (the key) are unchanged by the probe
		t.Fatal("256 thumbnail missing")
	}
}

// startServer runs the app on a loopback listener and returns its base URL.
func startServer(t *testing.T, cfg config.Config) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, cfg, ln) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("run did not return")
		}
	})
	return "http://" + ln.Addr().String()
}

type apiClient struct {
	t    *testing.T
	base string
	hc   *http.Client
	csrf string
}

func (c *apiClient) do(method, path string, body any) (int, []byte) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// newAdmin waits for the server, creates the first admin and returns a
// signed-in client.
func newAdmin(t *testing.T, base string) *apiClient {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &apiClient{t: t, base: base, hc: &http.Client{Jar: jar, Timeout: 10 * time.Second}}
	deadline := time.Now().Add(5 * time.Second)
	for {
		code, b := c.do("POST", "/api/setup", map[string]string{"username": "admin", "password": "correct-horse-battery-1"})
		if code == 200 {
			var out struct{ CSRF string }
			json.Unmarshal(b, &out)
			c.csrf = out.CSRF
			return c
		}
		if time.Now().After(deadline) {
			t.Fatalf("setup: %d %s", code, b)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

type itemsResp struct {
	Entries []struct {
		ID      int64  `json:"id"`
		Name    string `json:"name"`
		Offline bool   `json:"offline"`
	} `json:"entries"`
}

func (c *apiClient) items(lib int64) itemsResp {
	c.t.Helper()
	code, b := c.do("GET", "/api/libraries/"+strconv.FormatInt(lib, 10)+"/items", nil)
	if code != 200 {
		c.t.Fatalf("items: %d %s", code, b)
	}
	var out itemsResp
	if err := json.Unmarshal(b, &out); err != nil {
		c.t.Fatal(err)
	}
	return out
}

func (c *apiClient) volumeOnline(label string) (online, found bool) {
	c.t.Helper()
	code, b := c.do("GET", "/api/volumes", nil)
	if code != 200 {
		c.t.Fatalf("volumes: %d %s", code, b)
	}
	var vs []struct {
		Name   string `json:"name"`
		Online bool   `json:"online"`
	}
	json.Unmarshal(b, &vs)
	for _, v := range vs {
		if v.Name == label {
			return v.Online, true
		}
	}
	return false, false
}

func eventually(t *testing.T, d time.Duration, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func writeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not really a jpg"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func driveConfig(t *testing.T, main, usb string) config.Config {
	return config.Config{
		DataDir:        t.TempDir(),
		Roots:          []config.Root{{Name: "main", Path: main}, {Name: "usb", Path: usb, Removable: true}},
		ThumbWorkers:   1,
		RescanInterval: time.Hour,
		VolumeCheck:    "exists",
	}
}

func createLibrary(t *testing.T, c *apiClient, folders ...string) int64 {
	t.Helper()
	var id int64
	eventually(t, 10*time.Second, "library creation (folders indexed)", func() bool {
		code, b := c.do("POST", "/api/libraries", map[string]any{"name": "All", "type": "photos", "folders": folders})
		if code != 201 {
			return false
		}
		var out struct {
			ID int64 `json:"id"`
		}
		json.Unmarshal(b, &out)
		id = out.ID
		return id != 0
	})
	return id
}

func TestRun_LibraryAcrossRoots(t *testing.T) {
	main, usb := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(main, "a.jpg"))
	writeFile(t, filepath.Join(usb, "Disk1", "b.jpg"))
	c := newAdmin(t, startServer(t, driveConfig(t, main, usb)))
	lib := createLibrary(t, c, "main", "usb/Disk1")
	eventually(t, 10*time.Second, "entries from both roots", func() bool {
		names := map[string]bool{}
		for _, e := range c.items(lib).Entries {
			names[e.Name] = true
		}
		return names["a.jpg"] && names["b.jpg"]
	})
}

func TestRun_DriveUnplugReplug(t *testing.T) {
	old := volumeCheckEvery
	volumeCheckEvery = 200 * time.Millisecond
	t.Cleanup(func() { volumeCheckEvery = old })

	main, usb := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(main, "a.jpg"))
	writeFile(t, filepath.Join(usb, "Disk1", "b.jpg"))
	c := newAdmin(t, startServer(t, driveConfig(t, main, usb)))
	lib := createLibrary(t, c, "main", "usb/Disk1")
	eventually(t, 10*time.Second, "both entries online", func() bool { return len(c.items(lib).Entries) == 2 })
	eventually(t, 20*time.Second, "volume online", func() bool { on, ok := c.volumeOnline("Disk1"); return ok && on })
	ids := map[string]int64{}
	for _, e := range c.items(lib).Entries {
		ids[e.Name] = e.ID
	}

	// Unplug: the label folder disappears (hidden folders are not volumes).
	if err := os.Rename(filepath.Join(usb, "Disk1"), filepath.Join(usb, ".gone")); err != nil {
		t.Fatal(err)
	}
	eventually(t, 20*time.Second, "volume offline", func() bool { on, ok := c.volumeOnline("Disk1"); return ok && !on })
	eventually(t, 20*time.Second, "offline entries", func() bool {
		its := c.items(lib)
		if len(its.Entries) != 2 {
			return false
		}
		for _, e := range its.Entries {
			if e.Name == "b.jpg" && !e.Offline {
				return false
			}
			if e.Name == "a.jpg" && e.Offline {
				return false
			}
		}
		return true
	})

	// Replug: same IDs, back online, and the watcher sees a new file.
	if err := os.Rename(filepath.Join(usb, ".gone"), filepath.Join(usb, "Disk1")); err != nil {
		t.Fatal(err)
	}
	eventually(t, 20*time.Second, "volume online again", func() bool { on, ok := c.volumeOnline("Disk1"); return ok && on })
	eventually(t, 20*time.Second, "entries online again", func() bool {
		for _, e := range c.items(lib).Entries {
			if e.Offline {
				return false
			}
		}
		return true
	})
	for _, e := range c.items(lib).Entries {
		if ids[e.Name] != e.ID {
			t.Fatalf("id of %s changed: %d -> %d", e.Name, ids[e.Name], e.ID)
		}
	}
	writeFile(t, filepath.Join(usb, "Disk1", "new.jpg"))
	eventually(t, 20*time.Second, "new file via watcher", func() bool {
		for _, e := range c.items(lib).Entries {
			if e.Name == "new.jpg" {
				return true
			}
		}
		return false
	})
}
