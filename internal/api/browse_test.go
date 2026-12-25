package api

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/libraries"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/thumbs"
)

type env struct {
	t      testing.TB
	db     *sql.DB
	srv    *httptest.Server
	gen    *thumbs.Gen
	q      *jobs.Queue
	auth   *auth.Service
	media  string
	drives string // removable root "drives" (newDrivesEnv only)
	bus    *events.Bus
	roots  pathsafe.Roots
	deps   Deps // what New was built from
}

func newEnv(t *testing.T) *env { return newEnvWith(t, false, nil) }

// newDrivesEnv adds the removable root "drives" and the volume source vols.
func newDrivesEnv(t testing.TB, vols VolumeSource) *env { return newEnvWith(t, true, vols) }

func newEnvWith(t testing.TB, drives bool, vols VolumeSource) *env {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	media := t.TempDir()
	cfg := []config.Root{{Name: "media", Path: media}}
	var drivesDir string
	if drives {
		drivesDir = t.TempDir()
		cfg = append(cfg, config.Root{Name: "drives", Path: drivesDir, Removable: true})
	}
	roots := pathsafe.New(cfg)
	cache := filepath.Join(t.TempDir(), "cache")
	store := index.Store{DB: d}
	gen := &thumbs.Gen{CacheDir: cache, Roots: roots, Store: store}
	q := jobs.New(d, 1)
	a := &auth.Service{DB: d, Cost: bcrypt.MinCost}
	bus := events.NewBus()
	deps := Deps{Auth: a, Store: store, Roots: roots, Gen: gen, Q: q, Bus: bus, Version: "test",
		Libs: libraries.Store{DB: d, Roots: roots, Index: store}, Vols: vols,
		Health: func() map[string]any {
			return map[string]any{"ok": true, "version": "test", "vaapi": false, "watch": ""}
		}}
	h := New(deps)
	t.Cleanup(h.Close)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &env{t: t, db: d, srv: srv, gen: gen, q: q, auth: a, media: media, drives: drivesDir, bus: bus, roots: roots, deps: deps}
}

// add inserts a file row under root "media" and returns its id.
func (e *env) add(rel, kind string, size, mtime int64, art bool, broken string) int64 {
	e.t.Helper()
	return e.addIn("media", rel, kind, size, mtime, art, broken)
}

// addIn inserts a file row under root and returns its id.
func (e *env) addIn(root, rel, kind string, size, mtime int64, art bool, broken string) int64 {
	e.t.Helper()
	parent := path.Dir(rel)
	if parent == "." {
		parent = ""
	}
	var b any
	if broken != "" {
		b = broken
	}
	var id int64
	// Rows start out probed (probed_mtime = mtime); see unprobe.
	err := e.db.QueryRow(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime,has_embedded_art,broken,probed_mtime)
		VALUES(?,?,?,?,?,?,?,?,?,?,?) RETURNING id`,
		root, rel, parent, path.Base(rel), kind == "dir", kind, size, mtime, art, b, mtime).Scan(&id)
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

// unprobe marks a row as not probed yet (as straight after a scan).
func (e *env) unprobe(id int64) {
	e.t.Helper()
	if _, err := e.db.Exec(`UPDATE files SET probed_mtime=NULL WHERE id=?`, id); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) item(dir, folder, cv, ci int64, mains ...int64) {
	e.t.Helper()
	mj, _ := json.Marshal(mains)
	nz := func(v int64) any {
		if v == 0 {
			return nil
		}
		return v
	}
	if _, err := e.db.Exec(`INSERT INTO item_folders(dir_id,folder_img_id,cover_video_id,cover_image_id,main_ids) VALUES(?,?,?,?,?)`,
		dir, nz(folder), nz(cv), nz(ci), string(mj)); err != nil {
		e.t.Fatal(err)
	}
}

type client struct {
	t    testing.TB
	base string
	hc   *http.Client
	csrf string
}

func (e *env) anon() *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: e.t, base: e.srv.URL, hc: &http.Client{Jar: jar}}
}

func (e *env) login() *client {
	c := e.anon()
	var out struct{ CSRF string }
	if code := c.json("POST", "/api/setup", `{"username":"admin","password":"password123"}`, &out); code != 200 {
		e.t.Fatalf("setup: %d", code)
	}
	c.csrf = out.CSRF
	return c
}

func (c *client) do(method, p, body string) *http.Response {
	c.t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, c.base+p, r)
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	return resp
}

func (c *client) json(method, p, body string, v any) int {
	c.t.Helper()
	resp := c.do(method, p, body)
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if v != nil && resp.StatusCode == 200 {
		if err := json.Unmarshal(data, v); err != nil {
			c.t.Fatalf("decode %q: %v", data, err)
		}
	}
	return resp.StatusCode
}

type lsResp struct {
	Path    string  `json:"path"`
	Entries []Entry `json:"entries"`
}

func (c *client) ls(q string) (lsResp, int) {
	var out lsResp
	code := c.json("GET", "/api/ls?"+q, "", &out)
	return out, code
}

func names(es []Entry) []string {
	var o []string
	for _, e := range es {
		o = append(o, e.Name)
	}
	return o
}

func TestLs_DirsFirstNaturalSort(t *testing.T) {
	e := newEnv(t)
	e.add("sub", "dir", 0, 1, false, "")
	e.add("ep10.mp4", "video", 1, 1, false, "")
	e.add("ep2.mp4", "video", 1, 1, false, "")
	out, code := e.login().ls("path=media")
	if code != 200 {
		t.Fatal(code)
	}
	got := strings.Join(names(out.Entries), ",")
	if got != "sub,ep2.mp4,ep10.mp4" {
		t.Fatalf("got %s", got)
	}
}

func TestLs_ItemFolderEntry(t *testing.T) {
	e := newEnv(t)
	d := e.add("show", "dir", 0, 1, false, "")
	fi := e.add("show/folder.jpg", "image", 5, 7, false, "")
	cv := e.add("show/cover.mp4", "video", 5, 7, false, "")
	m := e.add("show/ep1.mp4", "video", 5, 7, false, "")
	e.item(d, fi, cv, 0, m)
	out, code := e.login().ls("path=media")
	if code != 200 || len(out.Entries) != 1 {
		t.Fatalf("%d %+v", code, out)
	}
	en := out.Entries[0]
	if en.Item == nil || len(en.Item.Main) != 1 || en.Mosaic != nil {
		t.Fatalf("%+v", en)
	}
	if !strings.HasPrefix(en.Item.Tile, fmt.Sprintf("/api/thumb/%d?k=", fi)) {
		t.Fatalf("tile %q", en.Item.Tile)
	}
	if en.Item.Hover == nil || en.Item.Hover.Kind != "video" || en.Item.Hover.URL != fmt.Sprintf("/api/file/%d", cv) {
		t.Fatalf("hover %+v", en.Item.Hover)
	}
	if en.Item.MainKind != "video" {
		t.Fatalf("mainKind %q", en.Item.MainKind)
	}
}

func TestLs_AudioItemHoverEmbeddedArt(t *testing.T) {
	e := newEnv(t)
	d := e.add("album", "dir", 0, 1, false, "")
	a := e.add("album/song.mp3", "audio", 5, 7, true, "")
	e.item(d, 0, 0, 0, a)
	out, _ := e.login().ls("path=media")
	en := out.Entries[0]
	if en.Item.Hover == nil || !strings.HasPrefix(en.Item.Hover.URL, "/api/art/") || !strings.HasSuffix(en.Item.Hover.URL, "&v=512") || en.Item.Hover.Kind != "image" {
		t.Fatalf("%+v", en.Item.Hover)
	}
	if !strings.HasPrefix(en.Item.Tile, "/api/art/") || strings.Contains(en.Item.Tile, "v=") {
		t.Fatalf("tile %q", en.Item.Tile)
	}
	if en.Item.MainKind != "audio" {
		t.Fatalf("mainKind %q", en.Item.MainKind)
	}
}

func TestLs_PlainDirMosaic(t *testing.T) {
	e := newEnv(t)
	e.add("pics", "dir", 0, 1, false, "")
	for i := 0; i < 6; i++ {
		e.add(fmt.Sprintf("pics/%d.jpg", i), "image", 1, 1, false, "")
	}
	e.add("pics/z.txt", "other", 1, 1, false, "")
	out, _ := e.login().ls("path=media")
	if n := len(out.Entries[0].Mosaic); n != 4 || out.Entries[0].Item != nil {
		t.Fatalf("%+v", out.Entries[0])
	}
}

func TestLs_BrokenShown(t *testing.T) {
	e := newEnv(t)
	e.add("bad.mp4", "video", 1, 1, false, "no video stream")
	out, _ := e.login().ls("path=media")
	if len(out.Entries) != 1 || out.Entries[0].Broken == "" || out.Entries[0].Thumb != "" {
		t.Fatalf("%+v", out.Entries)
	}
}

func TestLs_RejectsTraversal(t *testing.T) {
	e := newEnv(t)
	if _, code := e.login().ls("path=" + url.QueryEscape("media/../..")); code != 400 {
		t.Fatal(code)
	}
}

func TestLs_UnicodeAndReservedChars(t *testing.T) {
	e := newEnv(t)
	e.add("日本 #1", "dir", 0, 1, false, "")
	e.add("日本 #1/写真 100%.jpg", "image", 1, 1, false, "")
	c := e.login()
	out, code := c.ls("path=" + url.QueryEscape("media/日本 #1"))
	if code != 200 || len(out.Entries) != 1 || out.Entries[0].Path != "media/日本 #1/写真 100%.jpg" {
		t.Fatalf("%d %+v", code, out)
	}
	if out.Path != "media/日本 #1" {
		t.Fatalf("path %q", out.Path)
	}
}

func TestLs_10kEntriesUnder200ms(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	e := newEnv(t)
	e.add("big", "dir", 0, 1, false, "")
	tx, _ := e.db.Begin()
	st, _ := tx.Prepare(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime) VALUES('media',?,?,?,?,?,?,?)`)
	for i := 0; i < 10000; i++ {
		name := fmt.Sprintf("f%05d", i)
		switch {
		case i%10 == 0:
			st.Exec("big/"+name, "big", name, true, "dir", 0, i)
			for j := 0; j < 5; j++ {
				st.Exec(fmt.Sprintf("big/%s/%d.jpg", name, j), "big/"+name, fmt.Sprintf("%d.jpg", j), false, "image", 1, 1)
			}
		case i%2 == 0:
			st.Exec("big/"+name+".jpg", "big", name+".jpg", false, "image", i, i)
		default:
			st.Exec("big/"+name+".mp4", "big", name+".mp4", false, "video", i, i)
		}
	}
	st.Close()
	tx.Commit()
	c := e.login()
	best := time.Hour
	for i := 0; i < 3; i++ {
		start := time.Now()
		out, code := c.ls("path=media/big")
		d := time.Since(start)
		if code != 200 || len(out.Entries) != 10000 {
			t.Fatalf("%d %d", code, len(out.Entries))
		}
		if d < best {
			best = d
		}
	}
	t.Logf("10k ls best of 3: %v", best)
	if best > 200*time.Millisecond {
		t.Fatalf("too slow: %v", best)
	}
}

func TestLs_BumpsVisibleThumbs(t *testing.T) {
	e := newEnv(t)
	id := e.add("a.jpg", "image", 1, 1, false, "")
	e.login().ls("path=media")
	var prio int
	var arg string
	if err := e.db.QueryRow(`SELECT priority,arg FROM jobs WHERE kind='thumb' AND target_id=?`, id).Scan(&prio, &arg); err != nil {
		t.Fatal(err)
	}
	if prio != 100 || arg != "256" {
		t.Fatalf("%d %s", prio, arg)
	}
}

func TestLs_FailedThumbOmitted(t *testing.T) {
	e := newEnv(t)
	id := e.add("a.jpg", "image", 1, 1, false, "")
	e.add("b.jpg", "image", 1, 1, false, "")
	row, _ := index.Store{DB: e.db}.Get(id)
	fp := strings.TrimSuffix(e.gen.Path(row, thumbs.V256), ".webp") + ".fail"
	os.MkdirAll(filepath.Dir(fp), 0o755)
	os.WriteFile(fp, []byte("x"), 0o644)
	out, _ := e.login().ls("path=media")
	if out.Entries[0].Thumb != "" || out.Entries[1].Thumb == "" {
		t.Fatalf("%+v", out.Entries)
	}
	var n int
	e.db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE target_id=?`, id).Scan(&n)
	if n != 0 {
		t.Fatal("enqueued failed thumb")
	}
}

func TestLs_RootAndNotFound(t *testing.T) {
	e := newEnv(t)
	e.add("f.jpg", "image", 1, 1, false, "")
	e.add("d", "dir", 0, 1, false, "")
	c := e.login()
	if out, code := c.ls("path=media"); code != 200 || len(out.Entries) != 2 || out.Entries[1].Path != "media/f.jpg" {
		t.Fatalf("%d %+v", code, out)
	}
	if _, code := c.ls("path=media/nope"); code != 404 {
		t.Fatal(code)
	}
	if _, code := c.ls("path=media/f.jpg"); code != 400 {
		t.Fatal(code)
	}
	if _, code := c.ls("path=other"); code != 404 {
		t.Fatal(code)
	}
}

func TestLs_SortValidation(t *testing.T) {
	e := newEnv(t)
	e.add("d", "dir", 0, 5, false, "")
	e.add("a.jpg", "image", 30, 1, false, "")
	e.add("b.mp4", "video", 10, 3, false, "")
	e.add("c.jpg", "image", 20, 2, false, "")
	c := e.login()
	for _, q := range []string{"sort=bogus", "order=up"} {
		if _, code := c.ls("path=media&" + q); code != 400 {
			t.Fatalf("%s: %d", q, code)
		}
	}
	cases := map[string]string{
		"sort=size&order=asc":   "d,b.mp4,c.jpg,a.jpg",
		"sort=size&order=desc":  "d,a.jpg,c.jpg,b.mp4",
		"sort=mtime&order=desc": "d,b.mp4,c.jpg,a.jpg",
		"sort=kind&order=asc":   "d,a.jpg,c.jpg,b.mp4",
		"sort=name&order=desc":  "d,c.jpg,b.mp4,a.jpg",
	}
	for q, want := range cases {
		out, code := c.ls("path=media&" + q)
		if code != 200 || strings.Join(names(out.Entries), ",") != want {
			t.Fatalf("%s: %d %v", q, code, names(out.Entries))
		}
	}
}

func TestSettings_DefaultsAndValidation(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	var s UserSettings
	if code := c.json("GET", "/api/settings", "", &s); code != 200 {
		t.Fatal(code)
	}
	want := UserSettings{HoverSound: false, HoverDelayMs: 300, HoverVolume: 0.6, TileSize: 160, View: "grid", TagLang: "zh"}
	if s != want {
		t.Fatalf("%+v", s)
	}
	for _, b := range []string{`{"hoverDelayMs":5000}`, `{"hoverVolume":1.5}`, `{"tileSize":50}`, `{"view":"list"}`, `{bad`} {
		if code := c.json("PUT", "/api/settings", b, nil); code != 400 {
			t.Fatalf("%s: %d", b, code)
		}
	}
	var s2 UserSettings
	if code := c.json("PUT", "/api/settings", `{"hoverSound":true}`, &s2); code != 200 {
		t.Fatal(code)
	}
	want.HoverSound = true
	if s2 != want {
		t.Fatalf("%+v", s2)
	}
	var s3 UserSettings
	c.json("GET", "/api/settings", "", &s3)
	if s3 != want {
		t.Fatalf("not persisted %+v", s3)
	}
}

func TestSettings_RejectsUnknownField(t *testing.T) {
	e := newEnv(t)
	if code := e.login().json("PUT", "/api/settings", `{"nope":1}`, nil); code != 400 {
		t.Fatal(code)
	}
}

func TestAuth_RoutesProtected(t *testing.T) {
	e := newEnv(t)
	c := e.anon()
	if code := c.json("GET", "/api/ls?path=media", "", nil); code != 401 {
		t.Fatal(code)
	}
	var s struct{ NeedsSetup bool }
	if code := c.json("GET", "/api/setup", "", &s); code != 200 || !s.NeedsSetup {
		t.Fatal(code, s)
	}
}

func TestTree_DirsOnly(t *testing.T) {
	e := newEnv(t)
	e.add("b", "dir", 0, 1, false, "")
	e.add("a10", "dir", 0, 1, false, "")
	e.add("a2", "dir", 0, 1, false, "")
	e.add("f.jpg", "image", 1, 1, false, "")
	e.add("a2/x", "dir", 0, 1, false, "")
	e.add("b/p.jpg", "image", 1, 1, false, "")
	var out []struct {
		Name, Path  string
		HasChildren bool
	}
	if code := e.login().json("GET", "/api/tree?path=media", "", &out); code != 200 {
		t.Fatal(code)
	}
	if len(out) != 3 || out[0].Name != "a2" || out[1].Name != "a10" || out[2].Name != "b" {
		t.Fatalf("%+v", out)
	}
	if !out[0].HasChildren || out[1].HasChildren || out[2].HasChildren || out[0].Path != "media/a2" {
		t.Fatalf("%+v", out)
	}
}

func TestRoots(t *testing.T) {
	e := newEnv(t)
	var out []map[string]string
	if code := e.login().json("GET", "/api/roots", "", &out); code != 200 || len(out) != 1 || out[0]["name"] != "media" {
		t.Fatal(code, out)
	}
}

func TestLogin_ThrottledReturns429(t *testing.T) {
	e := newEnv(t)
	e.login()
	c := e.anon()
	var code int
	for i := 0; i < 30; i++ {
		code = c.json("POST", "/api/login", `{"username":"admin","password":"wrongwrong"}`, nil)
		if code == 429 {
			break
		}
		if code != 401 {
			t.Fatal(code)
		}
	}
	if code != 429 {
		t.Fatal("never throttled")
	}
}

func TestLogin_BadCredentialsAndSuccess(t *testing.T) {
	e := newEnv(t)
	e.login()
	c := e.anon()
	resp := c.do("POST", "/api/login", `{"username":"admin","password":"nopenope1"}`)
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 401 || !bytes.Contains(b, []byte("invalid username or password")) {
		t.Fatal(resp.StatusCode, string(b))
	}
	var out struct{ CSRF string }
	if code := c.json("POST", "/api/login", `{"username":"admin","password":"password123"}`, &out); code != 200 || out.CSRF == "" {
		t.Fatal(code)
	}
	if code := c.json("POST", "/api/setup", `{"username":"x","password":"password123"}`, nil); code != 409 {
		t.Fatal(code)
	}
}

func TestLogin_IPFromRemoteAddr(t *testing.T) {
	e := newEnv(t)
	e.login()
	// X-Forwarded-For must not let a client dodge the per-IP throttle.
	c := e.anon()
	var code int
	for i := 0; i < 60 && code != 429; i++ {
		req, _ := http.NewRequest("POST", c.base+"/api/login", strings.NewReader(fmt.Sprintf(`{"username":"user%d","password":"wrongwrong"}`, i)))
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("10.0.0.%d", i))
		resp, err := c.hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		code = resp.StatusCode
	}
	if code != 429 {
		t.Fatal("X-Forwarded-For bypassed the throttle")
	}
}

func TestLogout_ClearsSession(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	if code := c.json("POST", "/api/logout", "", nil); code != 200 {
		t.Fatal(code)
	}
	if code := c.json("GET", "/api/me", "", nil); code != 401 {
		t.Fatal(code)
	}
}

func TestMe_ReturnsCSRF(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	var me struct {
		Username string
		IsAdmin  bool
		CSRF     string
	}
	if code := c.json("GET", "/api/me", "", &me); code != 200 || me.Username != "admin" || !me.IsAdmin || me.CSRF != c.csrf {
		t.Fatal(code, me)
	}
}

func TestLs_UnprobedVideoQueuesVisibleProbe(t *testing.T) {
	e := newEnv(t)
	id := e.add("a.mp4", "video", 1, 1, false, "")
	e.unprobe(id)
	out, code := e.login().ls("path=media")
	if code != 200 || len(out.Entries) != 1 || out.Entries[0].Thumb == "" {
		t.Fatalf("%d %+v", code, out)
	}
	var prio, n int
	if err := e.db.QueryRow(`SELECT priority FROM jobs WHERE kind='probe' AND target_id=?`, id).Scan(&prio); err != nil {
		t.Fatal(err)
	}
	e.db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE kind='thumb' AND target_id=?`, id).Scan(&n)
	if prio != 100 || n != 0 {
		t.Fatalf("probe prio %d, thumb jobs %d", prio, n)
	}
}

func TestLs_OfflineVolume409(t *testing.T) {
	e := newDrivesEnv(t, fakeVols{off: map[string]bool{"drives/USB1": true}})
	e.addIn("drives", "USB1", "dir", 0, 1, false, "")
	e.addIn("drives", "USB2", "dir", 0, 1, false, "")
	img := e.addIn("drives", "USB1/a.jpg", "image", 1, 1, false, "")
	raw := e.addIn("drives", "USB1/b.heic", "image", 1, 1, false, "")
	e.putThumb(img, thumbs.V256)
	c := e.login()
	code, b := c.body("GET", "/api/ls?path=drives/USB1", "")
	if code != 409 || !strings.Contains(b, `"error":"offline"`) || !strings.Contains(b, `"volume":"USB1"`) {
		t.Fatalf("%d %s", code, b)
	}
	if code := c.decode("GET", "/api/ls?path=drives/USB2", "", nil); code != 200 {
		t.Fatal(code)
	}
	out, code := c.ls("path=drives")
	if code != 200 || len(out.Entries) != 2 || !out.Entries[0].Offline || out.Entries[1].Offline {
		t.Fatalf("%d %+v", code, out.Entries)
	}
	if resp := e.get(c, fmt.Sprintf("/api/thumb/%d?v=256", img)); resp.StatusCode != 200 {
		t.Fatal("thumb", resp.StatusCode)
	}
	for _, p := range []string{fmt.Sprintf("/api/file/%d", img), fmt.Sprintf("/api/preview/%d", raw)} {
		code, b := c.body("GET", p, "")
		if code != 409 || !strings.Contains(b, `"error":"offline"`) {
			t.Fatalf("%s: %d %s", p, code, b)
		}
	}
}

func TestTree_DriveNodes(t *testing.T) {
	e := newDrivesEnv(t, fakeVols{off: map[string]bool{"drives/USB1": true}})
	e.addIn("drives", "USB1", "dir", 0, 1, false, "")
	e.addIn("drives", "USB2", "dir", 0, 1, false, "")
	e.addIn("drives", ".snapshots", "dir", 0, 1, false, "") // indexed with ShowHidden
	e.add("Movies", "dir", 0, 1, false, "")
	c := e.login()
	var out []struct {
		Name   string
		Drive  bool
		Online *bool
	}
	if code := c.json("GET", "/api/tree?path=drives", "", &out); code != 200 || len(out) != 3 {
		t.Fatalf("%d %+v", code, out)
	}
	if hidden := out[0]; hidden.Name != ".snapshots" || hidden.Drive || hidden.Online != nil {
		t.Fatalf("hidden folder: %+v", hidden)
	}
	out = out[1:]
	if !out[0].Drive || out[0].Online == nil || *out[0].Online || !out[1].Drive || out[1].Online == nil || !*out[1].Online {
		t.Fatalf("%+v", out)
	}
	code, b := c.body("GET", "/api/tree?path=media", "")
	if code != 200 || strings.Contains(b, "drive") || strings.Contains(b, "online") {
		t.Fatalf("%d %s", code, b)
	}
}

func TestLs_NewSortKeysAndAdded(t *testing.T) {
	e := newEnv(t)
	e.add("d", "dir", 0, 5, false, "")
	a := e.add("a.mp4", "video", 1, 1, false, "")
	b := e.add("b.mp4", "video", 1, 1, false, "")
	cc := e.add("c.mp4", "video", 1, 1, false, "")
	e.setMeta(a, 1920, 1080, 30)
	e.setMeta(b, 640, 480, 10)
	e.setMeta(cc, 1280, 720, 20)
	for id, at := range map[int64]int64{a: 2000, b: 3000, cc: 1000} {
		if _, err := e.db.Exec(`UPDATE files SET added_at=? WHERE id=?`, at, id); err != nil {
			t.Fatal(err)
		}
	}
	c := e.login()
	cases := map[string]string{
		"sort=added&order=desc":     "d,b.mp4,a.mp4,c.mp4",
		"sort=duration&order=asc":   "d,b.mp4,c.mp4,a.mp4",
		"sort=resolution&order=asc": "d,b.mp4,c.mp4,a.mp4",
	}
	for q, want := range cases {
		out, code := c.ls("path=media&" + q)
		if code != 200 || strings.Join(names(out.Entries), ",") != want {
			t.Fatalf("%s: %d %v", q, code, names(out.Entries))
		}
	}
	out, _ := c.ls("path=media&sort=added")
	if out.Entries[1].Added != 1000 || out.Entries[1].Location != "" {
		t.Fatalf("%+v", out.Entries[1])
	}
}
