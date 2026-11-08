package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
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
	if len(health) != 4 {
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
func TestRegisterJobs_VisibleProbeThenThumbSeeksTenPercent(t *testing.T) {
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
		case "ffmpeg", "vips":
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
	registerJobs(q, store, roots, fake, gen, bus)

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
	if ssAt < 0 || first[ssAt] != "6.000" {
		t.Fatalf("first frame grab %v, want -ss 6.000", first)
	}
	if !gen.Exists(row, thumbs.V256) {
		// row is pre-probe; size/mtime (the key) are unchanged by the probe
		t.Fatal("256 thumbnail missing")
	}
}
