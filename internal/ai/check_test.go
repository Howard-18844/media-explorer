package ai

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/services"
)

// keep puts the addresses tests change back afterwards.
func keep(t *testing.T) {
	n, g, v, d := NVIDIABase, GeminiBase, VisionBase, DLsiteCheck
	t.Cleanup(func() { NVIDIABase, GeminiBase, VisionBase, DLsiteCheck = n, g, v, d })
}

// viaProxy points the saved proxy at a test server that answers for every site.
func viaProxy(t *testing.T, c *Clients, h http.HandlerFunc) {
	t.Helper()
	keep(t)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	p, _ := strconv.Atoi(port)
	if err := c.S.Save(services.Change{ProxyHost: ptr(host), ProxyPort: ptr(p)}); err != nil {
		t.Fatal(err)
	}
}

func TestCheck_Proxy(t *testing.T) {
	c := setup(t)
	if _, err := c.Check(context.Background(), Proxy); err == nil {
		t.Fatal("no proxy passed")
	}
	DLsiteCheck = "http://dlsite.invalid/maniax/api/=/product.json?workno=RJ01394299"
	auth := ""
	viaProxy(t, c, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") == "" && auth == "need" {
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		io.WriteString(w, `[{"workno":"RJ01394299"}]`)
	})
	if d, err := c.Check(context.Background(), Proxy); err != nil || !strings.Contains(d, "through the proxy") {
		t.Fatalf("%q %v", d, err)
	}
	auth = "need"
	if _, err := c.Check(context.Background(), Proxy); err == nil || !strings.Contains(err.Error(), "user name or password") {
		t.Fatalf("auth: %v", err)
	}
	// Nothing listens there.
	c.S.Save(services.Change{ProxyHost: ptr("127.0.0.1"), ProxyPort: ptr(1)})
	if _, err := c.Check(context.Background(), Proxy); err == nil {
		t.Fatal("dead proxy passed")
	}
}

func TestCheck_NVIDIA(t *testing.T) {
	c := setup(t)
	c.S.Save(services.Change{NVIDIAKey: ptr("k"), NVIDIAVisionModel: ptr("v/m"), NVIDIATextModel: ptr("t/m")})
	models, chat := `{"data":[{"id":"v/m"},{"id":"t/m"}]}`, 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			io.WriteString(w, models)
			return
		}
		w.WriteHeader(chat)
		io.WriteString(w, `{"choices":[{"message":{"content":"OK"}}]}`)
	}))
	defer srv.Close()
	keep(t)
	NVIDIABase = srv.URL
	if d, err := c.Check(context.Background(), services.NVIDIA); err != nil || used(t, c, services.NVIDIA) != 1 {
		t.Fatalf("%q %v", d, err)
	}
	models = `{"data":[{"id":"t/m"}]}`
	if _, err := c.Check(context.Background(), services.NVIDIA); err == nil || !strings.Contains(err.Error(), `"v/m"`) {
		t.Fatalf("missing model: %v", err)
	}
	models, chat = `{"data":[{"id":"v/m"},{"id":"t/m"}]}`, 401
	if _, err := c.Check(context.Background(), services.NVIDIA); err == nil || !strings.Contains(err.Error(), "not accepted") {
		t.Fatalf("bad key: %v", err)
	}
}

func TestCheck_Google(t *testing.T) {
	c := setup(t)
	c.S.Save(services.Change{GeminiKey: ptr("g"), VisionKey: ptr("v")})
	if _, err := c.Check(context.Background(), services.Gemini); err == nil {
		t.Fatal("passed without the proxy")
	}
	geminiAnswer, visionAnswer, visionCode := `{"name":"models/x"}`, `{"error":{"code":400,"message":"no requests","status":"INVALID_ARGUMENT"}}`, 400
	geminiCode := 200
	viaProxy(t, c, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Host, "gemini") {
			w.WriteHeader(geminiCode)
			io.WriteString(w, geminiAnswer)
			return
		}
		if !strings.Contains(r.URL.Path, "images:annotate") || r.Header.Get("x-goog-api-key") != "v" {
			t.Errorf("vision %s", r.URL)
		}
		w.WriteHeader(visionCode)
		io.WriteString(w, visionAnswer)
	})
	GeminiBase, VisionBase = "http://gemini.invalid/v1beta", "http://vision.invalid/v1"
	if _, err := c.Check(context.Background(), services.Gemini); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Check(context.Background(), services.Vision); err != nil {
		t.Fatalf("an empty request refused means the key is fine: %v", err)
	}
	geminiCode, geminiAnswer = 400, `{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT","details":[{"reason":"API_KEY_INVALID"}]}}`
	if _, err := c.Check(context.Background(), services.Gemini); err == nil || !strings.Contains(err.Error(), "not accepted") {
		t.Fatalf("bad key: %v", err)
	}
	visionCode, visionAnswer = 403, `{"error":{"code":403,"message":"This API method requires billing to be enabled.","status":"PERMISSION_DENIED","details":[{"reason":"BILLING_DISABLED"}]}}`
	if _, err := c.Check(context.Background(), services.Vision); err == nil || !strings.Contains(err.Error(), "billing") {
		t.Fatalf("billing: %v", err)
	}
	visionCode, visionAnswer = 400, `{"error":{"code":400,"message":"API key expired. Please renew the API key.","status":"INVALID_ARGUMENT","details":[{"reason":"API_KEY_EXPIRED"}]}}`
	if _, err := c.Check(context.Background(), services.Vision); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expired: %v", err)
	}
	if used(t, c, services.Gemini) != 0 || used(t, c, services.Vision) != 0 {
		t.Fatal("a free check was counted")
	}
}
