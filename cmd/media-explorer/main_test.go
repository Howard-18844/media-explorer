package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/config"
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
