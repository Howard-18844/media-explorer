package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/metadata"
	"github.com/davidho/media-explorer/internal/services"
)

func ptr[T any](v T) *T { return &v }

func setup(t *testing.T) *Clients {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	s := &services.Store{DB: d}
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	return &Clients{S: s}
}

func pic(t *testing.T) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1600, 1200))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func used(t *testing.T, c *Clients, service string) int {
	u, err := c.S.Usages()
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range u {
		if x.Service == service {
			return x.Used
		}
	}
	return -1
}

func TestNVIDIA_ReadCoverAndLimit(t *testing.T) {
	c := setup(t)
	c.S.Save(services.Change{NVIDIAKey: ptr("nvapi-x")})
	status := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer nvapi-x" || r.URL.Path != "/v1/chat/completions" {
			t.Errorf("%s %s", r.Header.Get("Authorization"), r.URL.Path)
		}
		var body struct {
			Messages []struct {
				Content []map[string]any `json:"content"`
			} `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		img := body.Messages[0].Content[1]["image_url"].(map[string]any)["url"].(string)
		if !strings.HasPrefix(img, "data:image/jpeg;base64,") || len(img) > 180000 {
			t.Errorf("picture sent as %.40s… (%d)", img, len(img))
		}
		w.WriteHeader(status)
		io.WriteString(w, `{"choices":[{"message":{"content":"Here: {\"title\":\"やさしいおはなし\",\"circle\":\"A\",\"code\":\"\"}"}}]}`)
	}))
	defer srv.Close()
	NVIDIABase = srv.URL + "/v1"
	n := NVIDIA{c}
	got, err := n.ReadCover(context.Background(), pic(t))
	if err != nil || got.Title != "やさしいおはなし" || got.Circle != "A" {
		t.Fatalf("%+v %v", got, err)
	}
	status = 429
	if _, err := n.ReadCover(context.Background(), pic(t)); !errors.Is(err, services.ErrLimit) {
		t.Fatalf("429: %v", err)
	}
	// Resting now: nothing more is sent, or counted.
	if _, err := n.ReadCover(context.Background(), pic(t)); !errors.Is(err, services.ErrLimit) || used(t, c, services.NVIDIA) != 2 {
		t.Fatalf("after 429: %v, %d sent", err, used(t, c, services.NVIDIA))
	}
}

func TestGoogle_OnlyThroughTheProxy(t *testing.T) {
	c := setup(t)
	c.S.Save(services.Change{GeminiKey: ptr("g"), VisionKey: ptr("v")})
	if _, err := (Gemini{c}).ReadCover(context.Background(), pic(t)); !errors.Is(err, services.ErrNoProxy) {
		t.Fatalf("no proxy: %v", err)
	}
	if used(t, c, services.Gemini) != 0 {
		t.Fatal("counted without sending")
	}
	// A proxy that answers for Google itself.
	var hosts []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hosts = append(hosts, r.URL.Host)
		switch {
		case strings.Contains(r.URL.Path, ":generateContent"):
			if r.Header.Get("x-goog-api-key") != "g" {
				t.Error("gemini key")
			}
			io.WriteString(w, `{"promptFeedback":{"blockReason":"SAFETY"}}`)
		case strings.HasSuffix(r.URL.Path, "/images:annotate"):
			io.WriteString(w, `{"responses":[{"webDetection":{"pagesWithMatchingImages":[{"url":"https://www.dlsite.com/maniax/work/=/product_id/RJ01394299.html"},
				{"url":"https://example.com/x?id=rj123456"}],"fullMatchingImages":[{"url":"https://img.dlsite.jp/modpub/images2/work/doujin/RJ01395000/RJ01394299_img_main.jpg"}],
				"bestGuessLabels":[{"label":"刺青極妻"}]}}]}`)
		}
	}))
	defer proxy.Close()
	host := strings.TrimPrefix(proxy.URL, "http://")
	i := strings.LastIndexByte(host, ':')
	port := 0
	for _, r := range host[i+1:] {
		port = port*10 + int(r-'0')
	}
	if err := c.S.Save(services.Change{ProxyHost: ptr(host[:i]), ProxyPort: ptr(port)}); err != nil {
		t.Fatal(err)
	}
	GeminiBase, VisionBase = "http://gemini.invalid/v1beta", "http://vision.invalid/v1"
	if _, err := (Gemini{c}).ReadCover(context.Background(), pic(t)); !errors.Is(err, metadata.ErrBlocked) {
		t.Fatalf("blocked: %v", err)
	}
	hits, err := (Vision{c}).FindPages(context.Background(), pic(t))
	if err != nil || strings.Join(hits.Codes, ",") != "RJ01394299,RJ123456" || len(hits.Labels) != 1 {
		t.Fatalf("%+v %v", hits, err)
	}
	if strings.Join(hosts, ",") != "gemini.invalid,vision.invalid" {
		t.Fatalf("asked %v", hosts)
	}
}

func TestTranslate(t *testing.T) {
	c := setup(t)
	c.S.Save(services.Change{NVIDIAKey: ptr("k")})
	answer := `["你好","第二"]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": answer}}}})
		w.Write(b)
	}))
	defer srv.Close()
	NVIDIABase = srv.URL
	got, err := (NVIDIA{c}).Translate(context.Background(), []string{"こんにちは", "二つ目"})
	if err != nil || strings.Join(got, ",") != "你好,第二" {
		t.Fatalf("%v %v", got, err)
	}
	answer = `["only one"]`
	if _, err := (NVIDIA{c}).Translate(context.Background(), []string{"a", "b"}); err == nil {
		t.Fatal("a short answer was taken")
	}
}

func TestARefusedTextDoesNotRestTheService(t *testing.T) {
	c := setup(t)
	c.S.Save(services.Change{NVIDIAKey: ptr("k")})
	status, body := 422, "no"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	defer srv.Close()
	NVIDIABase = srv.URL
	for _, st := range []int{400, 413, 422} {
		status = st
		if _, err := (NVIDIA{c}).Text(context.Background(), "x", 10); !errors.Is(err, services.ErrRefused) {
			t.Fatal(st, err)
		}
	}
	status, body = 400, `{"error":{"status":"INVALID_ARGUMENT","details":[{"reason":"API_KEY_INVALID"}]}}`
	if _, err := (NVIDIA{c}).Text(context.Background(), "x", 10); err == nil || errors.Is(err, services.ErrRefused) {
		t.Fatal(err)
	}
}
