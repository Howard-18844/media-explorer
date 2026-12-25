package api

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/davidho/media-explorer/internal/lyrics"
	"github.com/davidho/media-explorer/internal/services"
)

// fakeLRCLIB stands in for lrclib.net and keeps what it was asked.
type fakeLRCLIB struct {
	*httptest.Server
	mu    sync.Mutex
	asked []string
	code  int // answer everything with this; 0: the songs below
}

const fakeSongs = `[
{"id":1,"trackName":"Plain far","artistName":"A","duration":100,"plainLyrics":"one"},
{"id":2,"trackName":"Instrumental","artistName":"A","duration":200,"instrumental":true,"plainLyrics":"x"},
{"id":3,"trackName":"Empty","artistName":"A","duration":200,"plainLyrics":null,"syncedLyrics":null},
{"id":4,"trackName":"Synced far","artistName":"A","duration":203,"syncedLyrics":"[00:01.00]one"},
{"id":5,"trackName":"Plain fits","artistName":"A","duration":198,"plainLyrics":"one"},
{"id":6,"trackName":"Synced fits","artistName":"A","albumName":"B","duration":202,"syncedLyrics":"[00:01.00]one"}]`

func newFakeLRCLIB(t *testing.T) *fakeLRCLIB {
	f := &fakeLRCLIB{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.asked = append(f.asked, r.Header.Get("User-Agent")+" "+r.Host+" "+r.URL.RequestURI())
		code := f.code
		f.mu.Unlock()
		if code != 0 {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(code)
			return
		}
		switch r.URL.Path {
		case "/api/search":
			io.WriteString(w, fakeSongs)
		case "/api/get/6":
			io.WriteString(w, `{"id":6,"trackName":"T","artistName":"AC/DC","duration":200,"syncedLyrics":"[00:01.00]one","plainLyrics":"one"}`)
		case "/api/get/1":
			io.WriteString(w, `{"id":1,"trackName":"`+strings.Repeat("長", 300)+`","artistName":"","plainLyrics":"one\ntwo"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeLRCLIB) hits() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.asked...)
}

func newOnline(t *testing.T, base string, st func(*env) *services.Store) (*env, *client) {
	e := newEnv(t)
	e.put("01. My_Song (live) [RJ01000001].mp3", "audio", "x")
	e.exec(`UPDATE files SET duration_ms=200000`)
	deps := e.deps
	deps.Lyrics = &lyrics.Client{Base: base}
	if st != nil {
		deps.Services = st(e)
	}
	e.srv.Config.Handler = New(deps)
	return e, e.login()
}

var onlineSong = "path=" + url.QueryEscape("media/01. My_Song (live) [RJ01000001].mp3")

func TestOnlineLyrics_SearchAndKeep(t *testing.T) {
	f := newFakeLRCLIB(t)
	e, c := newOnline(t, f.URL, nil)

	var sug struct{ Query string }
	if code := c.json("GET", "/api/subs/online?"+onlineSong, "", &sug); code != 200 || sug.Query != "My Song" {
		t.Fatal(code, sug)
	}
	for _, q := range []string{"&q=", "&q=+++", "&q=" + strings.Repeat("a", 201)} {
		if code, _ := c.body("GET", "/api/subs/online?"+onlineSong+q, ""); code != 400 {
			t.Error(q, code)
		}
	}
	if len(f.hits()) != 0 {
		t.Fatal("sent without a search", f.hits())
	}

	var found struct{ Results []onlineResult }
	if code := c.json("GET", "/api/subs/online?"+onlineSong+"&q=my+song", "", &found); code != 200 {
		t.Fatal(code)
	}
	var order []string
	for _, r := range found.Results {
		order = append(order, fmt.Sprintf("%d:%v:%v", r.ID, r.Fits, r.Synced))
	}
	if got, want := strings.Join(order, " "), "6:true:true 5:true:false 4:false:true 1:false:false"; got != want {
		t.Fatal(got, "want", want)
	}
	if h := f.hits(); len(h) != 1 || !strings.HasPrefix(h[0], "media-explorer/1.0 ") || !strings.HasSuffix(h[0], " /api/search?q=my+song") {
		t.Fatal(h)
	}

	for id, want := range map[int]string{6: "AC-DC - T.lrc", 1: strings.Repeat("長", 196) + ".txt"} {
		var kept struct{ ID string }
		body := `{"path":"media/01. My_Song (live) [RJ01000001].mp3","id":` + strconv.Itoa(id) + `}`
		if code := c.json("POST", "/api/subs/online", body, &kept); code != 200 || !strings.HasPrefix(kept.ID, "a") {
			t.Fatal(id, code, kept)
		}
		var name string
		if err := e.db.QueryRow(`SELECT name FROM subtitle_added WHERE id=?`, kept.ID[1:]).Scan(&name); err != nil || name != want {
			t.Error(id, name, err)
		}
	}
	if code, body := c.body("POST", "/api/subs/online", `{"path":"media/01. My_Song (live) [RJ01000001].mp3","id":99}`); code != 404 || !strings.Contains(body, msgNoLyrics) {
		t.Fatal(code, body)
	}

	old := maxAddedPerFile
	maxAddedPerFile = 2
	defer func() { maxAddedPerFile = old }()
	if code, body := c.body("POST", "/api/subs/online", `{"path":"media/01. My_Song (live) [RJ01000001].mp3","id":6}`); code != 413 || !strings.Contains(body, msgAddedFull) {
		t.Fatal(code, body)
	}
}

func TestOnlineLyrics_Errors(t *testing.T) {
	f := newFakeLRCLIB(t)
	_, c := newOnline(t, f.URL, nil)
	f.code = 500
	if code, body := c.body("GET", "/api/subs/online?"+onlineSong+"&q=a", ""); code != 502 || !strings.Contains(body, msgLyricsNoLink) {
		t.Fatal(code, body)
	}
	f.code = 429
	for range 3 {
		if code, body := c.body("GET", "/api/subs/online?"+onlineSong+"&q=a", ""); code != 429 || !strings.Contains(body, msgLyricsBusy) {
			t.Fatal(code, body)
		}
	}
	if n := len(f.hits()); n != 2 {
		t.Fatal("asked again while told to wait", n)
	}
}

func TestOnlineLyrics_Proxy(t *testing.T) {
	proxy := newFakeLRCLIB(t)
	u, _ := url.Parse(proxy.URL)
	_, c := newOnline(t, "http://lrclib.invalid", func(e *env) *services.Store {
		st := &services.Store{DB: e.db, EnvProxy: u}
		if err := st.Load(); err != nil {
			t.Fatal(err)
		}
		return st
	})
	if code, body := c.body("GET", "/api/subs/online?"+onlineSong+"&q=a", ""); code != 200 {
		t.Fatal(code, body)
	}
	if h := proxy.hits(); len(h) != 1 || !strings.Contains(h[0], " lrclib.invalid ") {
		t.Fatal(h)
	}
}

func TestSuggestLyrics(t *testing.T) {
	for name, want := range map[string]string{
		"01 - Song.mp3": "Song", "1-02 Song.flac": "Song", "03.Song.mp3": "Song", "05 Song.mp3": "Song",
		"99 Luftballons.mp3": "99 Luftballons", "7 rings.m4a": "7 rings", "【MV】Song（feat. x）.mp4": "Song",
		"VJ01000001_Song ((a) b).mp3": "Song", "[Only].mp3": "[Only]",
	} {
		if got := cleanSongName(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
	for in, want := range map[string]string{
		`{"format":{"tags":{"TITLE":"T","ARTIST":"A"}}}`: "A T",
		`{"format":{"tags":{"title":"T"}}}`:              "T",
		`{"format":{"tags":{"artist":"A"}}}`:             "",
		`{"format":{}}`:                                  "",
		`junk`:                                           "",
	} {
		if got := fromTags([]byte(in)); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}
