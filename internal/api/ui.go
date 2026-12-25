package api

import (
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

const csp = "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'; frame-ancestors 'none'"

const notBuiltHTML = `<!doctype html><meta charset="utf-8"><title>media-explorer</title>
<body style="font-family:system-ui,sans-serif;margin:3rem"><p>UI not built — run <code>npm --prefix web ci &amp;&amp; npm --prefix web run build</code></p></body>`

// uiHandler serves the built SPA from fsys: real files as-is, any other path
// falls back to index.html. API paths never reach it.
func uiHandler(fsys fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
			writeErr(w, http.StatusNotFound, "not found")
			return
		}
		if fsys == nil {
			serveNotBuilt(w)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if f, err := fsys.Open(name); err == nil {
				st, serr := f.Stat()
				if serr == nil && !st.IsDir() {
					defer f.Close()
					if strings.HasPrefix(name, "assets/") {
						h.Set("Cache-Control", "public, max-age=31536000, immutable")
					}
					serveFile(w, r, name, f, st.ModTime())
					return
				}
				f.Close()
			}
		}
		// A missing asset (e.g. a stale hashed file after a deploy) or any path
		// that looks like a file must 404; only extension-less routes get the SPA.
		if strings.HasPrefix(name, "assets/") || path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		f, err := fsys.Open("index.html")
		if err != nil {
			serveNotBuilt(w)
			return
		}
		defer f.Close()
		h.Set("Cache-Control", "no-cache")
		serveFile(w, r, "index.html", f, time.Time{})
	})
}

func serveFile(w http.ResponseWriter, r *http.Request, name string, f fs.File, mod time.Time) {
	if rs, ok := f.(io.ReadSeeker); ok {
		http.ServeContent(w, r, name, mod, rs)
		return
	}
	b, err := io.ReadAll(f)
	if err != nil {
		http.Error(w, "read error", http.StatusInternalServerError)
		return
	}
	http.ServeContent(w, r, name, mod, strings.NewReader(string(b)))
}

func serveNotBuilt(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	io.WriteString(w, notBuiltHTML)
}
