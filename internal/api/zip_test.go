package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestZip(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	mtime := time.Date(2020, 3, 4, 5, 6, 8, 0, time.UTC)
	file := func(rel, body string) {
		e.writeFile(rel, []byte(body))
		os.Chtimes(filepath.Join(e.media, rel), mtime, mtime)
		e.add(rel, "other", int64(len(body)), mtime.UnixMilli(), false, "")
	}
	for _, d := range []string{"作品", "作品/本編", "作品/delete", "作品/空"} {
		e.add(d, "dir", 0, 1, false, "")
		os.MkdirAll(filepath.Join(e.media, d), 0o755)
	}
	file("作品/説明.txt", "hello")
	file("作品/本編/01 トラック.mp3", "music")
	file("作品/delete/old.mp3", "old")
	e.add("作品/gone.mp3", "audio", 3, 1, false, "")

	var plan struct {
		URL, Name   string
		Files, Size int
		Missing     []string
	}
	resp := c.do("POST", "/api/zip", `{"paths":["media/作品"]}`)
	err := json.NewDecoder(resp.Body).Decode(&plan)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || plan.Name != "作品.zip" || plan.Files != 2 || plan.Size != 10 ||
		len(plan.Missing) != 1 || plan.Missing[0] != "media/作品/gone.mp3" {
		t.Fatalf("plan %d %+v %v", resp.StatusCode, plan, err)
	}

	// The link works without a session.
	got := e.anon().do("GET", plan.URL, "")
	body, err := io.ReadAll(got.Body)
	got.Body.Close()
	if err != nil || got.StatusCode != 200 || !strings.Contains(got.Header.Get("Content-Disposition"), "attachment") {
		t.Fatal(got.StatusCode, got.Header, err)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]string{}
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r) // checks the CRC
		if err != nil || f.Method != zip.Store {
			t.Fatal(f.Name, f.Method, err)
		}
		have[f.Name] = string(b)
		if f.Name == "作品/説明.txt" && (!f.Modified.Equal(mtime) || f.NonUTF8) {
			t.Error("time or encoding", f.Modified, f.NonUTF8)
		}
	}
	want := []string{"作品/", "作品/本編/", "作品/空/", "作品/説明.txt", "作品/本編/01 トラック.mp3", "_missing files.txt"}
	for _, n := range want {
		if _, ok := have[n]; !ok {
			t.Error("missing", n, have)
		}
	}
	if len(have) != len(want) || have["作品/説明.txt"] != "hello" {
		t.Error(have)
	}

	// The same through ?path=, two of one name kept apart.
	file("作品/本編/説明.txt", "other")
	got = c.do("GET", "/api/zip?path=media/作品/説明.txt&path=media/作品/本編/説明.txt", "")
	body, _ = io.ReadAll(got.Body)
	got.Body.Close()
	zr, err = zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(zr.File) != 2 || zr.File[1].Name != "説明 (2).txt" {
		t.Fatal(err, got.StatusCode)
	}

	got = c.do("GET", "/api/zip?path=media/作品/delete&path=media/作品/説明.txt", "")
	body, _ = io.ReadAll(got.Body)
	got.Body.Close()
	if zr, err = zip.NewReader(bytes.NewReader(body), int64(len(body))); err != nil || len(zr.File) != 1 {
		t.Fatal("a Delete folder chosen with others", err)
	}
	for _, p := range []string{`["media/../x"]`, `["other/x"]`, `["media"]`, `[]`, `["C:/Windows"]`} {
		if code, _ := c.body("POST", "/api/zip", `{"paths":`+p+`}`); code != 400 && code != 404 {
			t.Error(p, code)
		}
	}
	if code, _ := e.anon().body("GET", "/api/zip?path=media/作品", ""); code != 401 {
		t.Error("anonymous", code)
	}
	if code, _ := e.anon().body("GET", "/api/zip/nope/x.zip", ""); code != 404 {
		t.Error("bad link", code)
	}
}

func TestZipCancelAndLimit(t *testing.T) {
	e := newEnv(t)
	e.writeFile("big.bin", make([]byte, 1<<20))
	id := e.add("big.bin", "other", 1<<20, 1, false, "")
	s := newServer(e.deps)
	p, code, msg := s.planZip(context.Background(), []string{"media/big.bin"})
	if code != 0 {
		t.Fatal(msg, id)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out bytes.Buffer
	if err := s.writeZip(ctx, &out, p); err == nil || out.Len() > 0 {
		t.Error("cancelled", err, out.Len())
	}
	if s.zips.take(1) != "" || s.zips.take(1) != zipMine || s.zips.take(2) != "" || s.zips.take(3) != zipBusy {
		t.Error("two at once, one each")
	}
	rec := &codeWriter{header: http.Header{}}
	req, _ := http.NewRequest("GET", "/api/zip", nil)
	if s.sendZip(rec, req, []string{"media/big.bin"}, 3); rec.code != 429 {
		t.Error("busy", rec.code)
	}
}

type codeWriter struct {
	header http.Header
	code   int
}

func (c *codeWriter) Header() http.Header         { return c.header }
func (c *codeWriter) WriteHeader(code int)        { c.code = code }
func (c *codeWriter) Write(b []byte) (int, error) { return len(b), nil }

// A client that takes nothing loses the download, and its place is free again.
func TestZipGivesUpOnAStalledClient(t *testing.T) {
	defer func(d time.Duration) { zipStall = d }(zipStall)
	zipStall = 500 * time.Millisecond
	e := newEnv(t)
	const size = 64 << 20 // more than the connection buffers
	e.writeFile("big.bin", make([]byte, size))
	e.add("big.bin", "other", size, 1, false, "")
	c := e.login()
	var plan struct{ URL string }
	if code := c.json("POST", "/api/zip", `{"paths":["media/big.bin"]}`, &plan); code != 200 {
		t.Fatal(code)
	}
	conn, err := net.Dial("tcp", strings.TrimPrefix(e.srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.(*net.TCPConn).SetReadBuffer(4096)
	fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: x\r\n\r\n", plan.URL)
	head := func() int {
		r := e.anon().do("HEAD", plan.URL, "")
		r.Body.Close()
		return r.StatusCode
	}
	time.Sleep(100 * time.Millisecond)
	if code := head(); code != 429 {
		t.Fatal("while it runs:", code)
	}
	for start := time.Now(); head() != 200; time.Sleep(100 * time.Millisecond) {
		if time.Since(start) > 15*time.Second {
			t.Fatal("never given up")
		}
	}
}
