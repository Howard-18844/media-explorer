package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func uiGet(t *testing.T, h http.Handler, path string) (*http.Response, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	res := rec.Result()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func TestUI_ServesIndexWithFallback(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html":  {Data: []byte("<html>INDEX</html>")},
		"assets/a.js": {Data: []byte("console.log(1)")},
	}
	h := New(Deps{UI: fsys})
	res, body := uiGet(t, h, "/")
	if res.StatusCode != 200 || !strings.Contains(body, "INDEX") {
		t.Fatalf("/: %d %q", res.StatusCode, body)
	}
	if !strings.Contains(res.Header.Get("Content-Security-Policy"), "default-src 'self'") ||
		res.Header.Get("X-Content-Type-Options") != "nosniff" || res.Header.Get("Referrer-Policy") != "same-origin" {
		t.Fatalf("missing security headers: %v", res.Header)
	}
	res, body = uiGet(t, h, "/some/route")
	if res.StatusCode != 200 || !strings.Contains(body, "INDEX") || res.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("fallback: %d %q %q", res.StatusCode, body, res.Header.Get("Cache-Control"))
	}
	res, body = uiGet(t, h, "/assets/a.js")
	if res.StatusCode != 200 || body != "console.log(1)" ||
		res.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("asset: %d %q %q", res.StatusCode, body, res.Header.Get("Cache-Control"))
	}
}

func TestUI_NotBuiltPage(t *testing.T) {
	for _, f := range []fstest.MapFS{nil, {}, {".keep": {}}} {
		h := New(Deps{UI: f})
		res, body := uiGet(t, h, "/")
		if res.StatusCode != 200 || !strings.Contains(body, "UI not built") {
			t.Fatalf("not built: %d %q", res.StatusCode, body)
		}
	}
	res, body := uiGet(t, New(Deps{}), "/x")
	if res.StatusCode != 200 || !strings.Contains(body, "UI not built") {
		t.Fatalf("nil UI: %d %q", res.StatusCode, body)
	}
}

func TestUI_DoesNotShadowAPI(t *testing.T) {
	h := New(Deps{UI: fstest.MapFS{"index.html": {Data: []byte("INDEX")}}, Auth: newEnv(t).auth})
	res, body := uiGet(t, h, "/api/unknown")
	if res.StatusCode != 401 && res.StatusCode != 404 {
		t.Fatalf("status %d", res.StatusCode)
	}
	if strings.Contains(body, "INDEX") || !strings.Contains(res.Header.Get("Content-Type"), "json") {
		t.Fatalf("shadowed: %q", body)
	}
}

func TestUI_MissingAssetIs404(t *testing.T) {
	h := New(Deps{UI: fstest.MapFS{"index.html": {Data: []byte("INDEX")}}})
	for _, p := range []string{"/assets/old-123.js", "/favicon.ico", "/x/y.css"} {
		res, body := uiGet(t, h, p)
		if res.StatusCode != 404 || strings.Contains(body, "INDEX") {
			t.Fatalf("%s: %d %q", p, res.StatusCode, body)
		}
	}
	if res, _ := uiGet(t, h, "/folder/route"); res.StatusCode != 200 {
		t.Fatalf("route fallback: %d", res.StatusCode)
	}
}
