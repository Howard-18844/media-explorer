package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/thumbs"
	"github.com/davidho/media-explorer/internal/volumes"
)

// fakeVols is a VolumeSource whose offline set is keyed "root/name".
type fakeVols struct {
	off  map[string]bool
	list []volumes.Volume
}

func (f fakeVols) List() []volumes.Volume        { return f.list }
func (f fakeVols) Online(root, name string) bool { return !f.off[root+"/"+name] }

type libFolderResp struct {
	Root, Rel, Path, State string
}

type libResp struct {
	ID      int64
	Name    string
	Type    string
	Icon    string
	Folders []libFolderResp
}

type itemsResp struct {
	Library libResp
	Folders []libFolderResp
	Entries []Entry
}

// user creates a non-admin account and returns a logged-in client for it.
func (e *env) user(name string) *client {
	e.t.Helper()
	h, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	if _, err := e.db.Exec(`INSERT INTO users(username, pass_hash, is_admin, created_at) VALUES(?,?,0,0)`, name, string(h)); err != nil {
		e.t.Fatal(err)
	}
	c := e.anon()
	var out struct{ CSRF string }
	if code := c.json("POST", "/api/login", fmt.Sprintf(`{"username":%q,"password":"password123"}`, name), &out); code != 200 {
		e.t.Fatalf("login %s: %d", name, code)
	}
	c.csrf = out.CSRF
	return c
}

// body sends a request and returns the status and raw body.
func (c *client) body(method, p, body string) (int, string) {
	c.t.Helper()
	resp := c.do(method, p, body)
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// decode sends a request and decodes any 2xx JSON body into v.
func (c *client) decode(method, p, body string, v any) int {
	c.t.Helper()
	code, b := c.body(method, p, body)
	if v != nil && code >= 200 && code < 300 {
		if err := json.Unmarshal([]byte(b), v); err != nil {
			c.t.Fatalf("decode %q: %v", b, err)
		}
	}
	return code
}

func (e *env) setMeta(id int64, w, h int, durMs int64) {
	e.t.Helper()
	if _, err := e.db.Exec(`UPDATE files SET width=?, height=?, duration_ms=? WHERE id=?`, w, h, durMs, id); err != nil {
		e.t.Fatal(err)
	}
}

// movie adds an item folder rel with one main video of the given duration.
func (e *env) movie(root, rel string, durMs int64) int64 {
	e.t.Helper()
	d := e.addIn(root, rel, "dir", 0, 1, false, "")
	m := e.addIn(root, rel+"/video.mp4", "video", 10, 1, false, "")
	e.setMeta(m, 1920, 1080, durMs)
	e.item(d, 0, 0, 0, m)
	return d
}

func TestLibrariesAPI_CRUD(t *testing.T) {
	e := newDrivesEnv(t, nil)
	e.add("Movies", "dir", 0, 1, false, "")
	e.movie("media", "Movies/Alien", 100)
	e.addIn("drives", "USB1", "dir", 0, 1, false, "")
	e.movie("drives", "USB1/Brazil", 200)
	c := e.login()

	var created libResp
	if code := c.decode("POST", "/api/libraries", `{"name":"Films","type":"movies","icon":"🎬","folders":["media/Movies"]}`, &created); code != 201 {
		t.Fatal(code)
	}
	want := libFolderResp{Root: "media", Rel: "Movies", Path: "media/Movies", State: "ok"}
	if created.ID == 0 || created.Name != "Films" || created.Type != "movies" || created.Icon != "🎬" ||
		len(created.Folders) != 1 || created.Folders[0] != want {
		t.Fatalf("%+v", created)
	}

	var list []libResp
	if code := c.decode("GET", "/api/libraries", "", &list); code != 200 || len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("%d %+v", code, list)
	}

	id := fmt.Sprint(created.ID)
	var upd libResp
	if code := c.decode("PUT", "/api/libraries/"+id, `{"name":"Cinema","type":"movies","icon":"","folders":["media/Movies","drives/USB1"]}`, &upd); code != 200 {
		t.Fatal(code)
	}
	if upd.Name != "Cinema" || len(upd.Folders) != 2 {
		t.Fatalf("%+v", upd)
	}

	var items itemsResp
	if code := c.decode("GET", "/api/libraries/"+id+"/items", "", &items); code != 200 {
		t.Fatal(code)
	}
	if got := strings.Join(names(items.Entries), ","); got != "Alien,Brazil" {
		t.Fatalf("entries %s", got)
	}
	if items.Library.Name != "Cinema" || len(items.Folders) != 2 || items.Folders[1].State != "ok" {
		t.Fatalf("%+v", items)
	}
	if en := items.Entries[0]; en.Item == nil || en.Path != "media/Movies/Alien" {
		t.Fatalf("%+v", en)
	}

	if code := c.decode("PUT", "/api/libraries/999", `{"name":"X","type":"movies","icon":"","folders":["media/Movies"]}`, nil); code != 404 {
		t.Fatal(code)
	}
	if code := c.decode("DELETE", "/api/libraries/"+id, "", nil); code != 204 {
		t.Fatal(code)
	}
	if code := c.decode("DELETE", "/api/libraries/"+id, "", nil); code != 404 {
		t.Fatal(code)
	}
	if code := c.decode("GET", "/api/libraries/"+id+"/items", "", nil); code != 404 {
		t.Fatal(code)
	}
	code, b := c.body("GET", "/api/libraries", "")
	if code != 200 || strings.TrimSpace(b) != "[]" {
		t.Fatalf("%d %s", code, b)
	}
	// Deleting a library never touches files.
	var n int
	e.db.QueryRow(`SELECT COUNT(*) FROM files`).Scan(&n)
	if n != 6 {
		t.Fatalf("files %d", n)
	}
}

func TestLibrariesAPI_Reorder(t *testing.T) {
	e := newEnv(t)
	e.add("A", "dir", 0, 1, false, "")
	c := e.login()
	var a, b libResp
	c.decode("POST", "/api/libraries", `{"name":"One","type":"mixed","icon":"","folders":["media/A"]}`, &a)
	c.decode("POST", "/api/libraries", `{"name":"Two","type":"mixed","icon":"","folders":["media"]}`, &b)
	if code := c.decode("PUT", "/api/libraries/order", fmt.Sprintf(`{"ids":[%d,%d]}`, b.ID, a.ID), nil); code != 204 {
		t.Fatal(code)
	}
	var list []libResp
	c.decode("GET", "/api/libraries", "", &list)
	if len(list) != 2 || list[0].Name != "Two" {
		t.Fatalf("%+v", list)
	}
	code, body := c.body("PUT", "/api/libraries/order", fmt.Sprintf(`{"ids":[%d]}`, a.ID))
	if code != 400 || !strings.Contains(body, `"field":"ids"`) {
		t.Fatalf("%d %s", code, body)
	}
}

func TestLibrariesAPI_NonAdminForbidden(t *testing.T) {
	e := newEnv(t)
	e.add("Movies", "dir", 0, 1, false, "")
	admin := e.login()
	var lib libResp
	if code := admin.decode("POST", "/api/libraries", `{"name":"Films","type":"movies","icon":"","folders":["media/Movies"]}`, &lib); code != 201 {
		t.Fatal(code)
	}
	bob := e.user("bob")
	id := fmt.Sprint(lib.ID)
	body := `{"name":"X","type":"movies","icon":"","folders":["media/Movies"]}`
	for _, rq := range [][3]string{
		{"POST", "/api/libraries", body},
		{"PUT", "/api/libraries/" + id, body},
		{"DELETE", "/api/libraries/" + id, ""},
		{"PUT", "/api/libraries/order", fmt.Sprintf(`{"ids":[%d]}`, lib.ID)},
	} {
		code, b := bob.body(rq[0], rq[1], rq[2])
		if code != 403 || !strings.Contains(b, `"error":"admin"`) {
			t.Fatalf("%s %s: %d %s", rq[0], rq[1], code, b)
		}
	}
	// CSRF is checked before the admin gate.
	csrf := admin.csrf
	admin.csrf = ""
	code, b := admin.body("POST", "/api/libraries", body)
	if code != 403 || !strings.Contains(b, `"error":"csrf"`) {
		t.Fatalf("%d %s", code, b)
	}
	admin.csrf = csrf

	var list []libResp
	if code := bob.decode("GET", "/api/libraries", "", &list); code != 200 || len(list) != 1 {
		t.Fatalf("%d %+v", code, list)
	}
	if code := bob.decode("GET", "/api/libraries/"+id+"/items", "", nil); code != 200 {
		t.Fatal(code)
	}
	if code := bob.decode("GET", "/api/volumes", "", nil); code != 200 {
		t.Fatal(code)
	}
}

func TestLibrariesAPI_ValidationShape(t *testing.T) {
	e := newEnv(t)
	e.add("Movies", "dir", 0, 1, false, "")
	e.add("Movies/Sub", "dir", 0, 1, false, "")
	c := e.login()
	var got struct{ Error, Field, Msg string }
	for _, folders := range []string{`["media/Movies","media/Movies/Sub"]`, `["nope/x"]`, `["media/../.."]`} {
		code, b := c.body("POST", "/api/libraries", `{"name":"Films","type":"movies","icon":"","folders":`+folders+`}`)
		if err := json.Unmarshal([]byte(b), &got); err != nil {
			t.Fatal(err, b)
		}
		if code != 400 || got.Error != "invalid" || got.Field != "folders" || got.Msg == "" {
			t.Fatalf("%s: %d %s", folders, code, b)
		}
	}
	code, b := c.body("POST", "/api/libraries", `{"name":"","type":"movies","icon":"","folders":["media/Movies"]}`)
	if code != 400 || !strings.Contains(b, `"field":"name"`) {
		t.Fatalf("%d %s", code, b)
	}
}

func TestLibrariesAPI_NameConflictMapsToInvalid(t *testing.T) {
	e := newEnv(t)
	if _, err := e.db.Exec(`INSERT INTO libraries(name, type, icon, position, created_at) VALUES('Films','movies','',0,0)`); err != nil {
		t.Fatal(err)
	}
	// The error a concurrent create would hit after both passed validation.
	_, err := e.db.Exec(`INSERT INTO libraries(name, type, icon, position, created_at) VALUES('films','movies','',1,0)`)
	if err == nil {
		t.Fatal("no constraint error")
	}
	rec := httptest.NewRecorder()
	writeLibErr(rec, err)
	b := rec.Body.String()
	if rec.Code != 400 || !strings.Contains(b, `"error":"invalid"`) || !strings.Contains(b, `"field":"name"`) ||
		!strings.Contains(b, `"msg":"already used"`) {
		t.Fatalf("%d %s", rec.Code, b)
	}
}

func TestLibrariesAPI_FolderStates(t *testing.T) {
	e := newEnv(t)
	e.writeFile("Movies/a.mp4", []byte("x"))
	e.writeFile("Other/b.mp4", []byte("x"))
	sc := &index.Scanner{Store: index.Store{DB: e.db}, Roots: e.roots, Q: e.q, Bus: e.bus}
	if err := sc.ScanAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := e.login()
	var lib libResp
	if code := c.decode("POST", "/api/libraries", `{"name":"Mix","type":"mixed","icon":"","folders":["media/Movies","media/Other"]}`, &lib); code != 201 {
		t.Fatal(code)
	}
	if err := os.RemoveAll(filepath.Join(e.media, "Other")); err != nil {
		t.Fatal(err)
	}
	if err := sc.ScanAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	var list []libResp
	c.decode("GET", "/api/libraries", "", &list)
	if len(list) != 1 || len(list[0].Folders) != 2 || list[0].Folders[0].State != "ok" || list[0].Folders[1].State != "missing" {
		t.Fatalf("%+v", list)
	}
	var items itemsResp
	if code := c.decode("GET", fmt.Sprintf("/api/libraries/%d/items", lib.ID), "", &items); code != 200 {
		t.Fatal(code)
	}
	if got := strings.Join(names(items.Entries), ","); got != "a.mp4" || items.Folders[1].State != "missing" {
		t.Fatalf("%s %+v", got, items.Folders)
	}
}

func TestLibrariesAPI_ItemsHaveLocation(t *testing.T) {
	e := newDrivesEnv(t, fakeVols{off: map[string]bool{"drives/USB1": true}})
	e.add("Movies", "dir", 0, 1, false, "")
	e.movie("media", "Movies/Alien", 100)
	e.addIn("drives", "USB1", "dir", 0, 1, false, "")
	e.movie("drives", "USB1/Brazil", 200)
	c := e.login()
	var lib libResp
	if code := c.decode("POST", "/api/libraries", `{"name":"Films","type":"movies","icon":"","folders":["media/Movies","drives/USB1"]}`, &lib); code != 201 {
		t.Fatal(code)
	}
	for _, f := range lib.Folders {
		if (f.Root == "drives") != (f.State == "offline") {
			t.Fatalf("%+v", lib.Folders)
		}
	}
	var items itemsResp
	if code := c.decode("GET", fmt.Sprintf("/api/libraries/%d/items", lib.ID), "", &items); code != 200 || len(items.Entries) != 2 {
		t.Fatalf("%d %+v", code, items)
	}
	a, b := items.Entries[0], items.Entries[1]
	if a.Location != "media" || a.Offline || b.Location != "USB1" || !b.Offline {
		t.Fatalf("%+v\n%+v", a, b)
	}
}

func TestLibrariesAPI_DefaultSortByType(t *testing.T) {
	e := newEnv(t)
	e.add("Pics", "dir", 0, 1, false, "")
	e.add("Pics/a.jpg", "image", 1, 10, false, "")
	e.add("Pics/b.jpg", "image", 1, 30, false, "")
	e.add("Pics/c.jpg", "image", 1, 20, false, "")
	c := e.login()
	var photos, mixed libResp
	c.decode("POST", "/api/libraries", `{"name":"Photos","type":"photos","icon":"","folders":["media/Pics"]}`, &photos)
	c.decode("POST", "/api/libraries", `{"name":"All","type":"mixed","icon":"","folders":["media/Pics"]}`, &mixed)
	for _, tc := range []struct {
		id   int64
		q    string
		want string
	}{
		{photos.ID, "", "b.jpg,c.jpg,a.jpg"},
		{photos.ID, "?sort=name", "a.jpg,b.jpg,c.jpg"},
		{mixed.ID, "", "a.jpg,b.jpg,c.jpg"},
		{mixed.ID, "?sort=mtime&order=desc", "b.jpg,c.jpg,a.jpg"},
	} {
		var items itemsResp
		if code := c.decode("GET", fmt.Sprintf("/api/libraries/%d/items%s", tc.id, tc.q), "", &items); code != 200 {
			t.Fatal(code)
		}
		if got := strings.Join(names(items.Entries), ","); got != tc.want {
			t.Fatalf("%d%s: %s", tc.id, tc.q, got)
		}
	}
	for _, q := range []string{"?sort=bogus", "?order=up", "?view=bogus"} {
		if code := c.decode("GET", fmt.Sprintf("/api/libraries/%d/items%s", photos.ID, q), "", nil); code != 400 {
			t.Fatalf("%s: %d", q, code)
		}
	}
}

func TestLibrariesAPI_SortDurationOnItems(t *testing.T) {
	e := newEnv(t)
	e.add("Movies", "dir", 0, 1, false, "")
	e.movie("media", "Movies/A", 300_000)
	e.movie("media", "Movies/B", 100_000)
	e.movie("media", "Movies/C", 200_000)
	loose := e.add("Movies/clip.mp4", "video", 1, 1, false, "")
	e.setMeta(loose, 640, 360, 150_000)
	c := e.login()
	var lib libResp
	c.decode("POST", "/api/libraries", `{"name":"Films","type":"movies","icon":"","folders":["media/Movies"]}`, &lib)
	var items itemsResp
	if code := c.decode("GET", fmt.Sprintf("/api/libraries/%d/items?sort=duration", lib.ID), "", &items); code != 200 {
		t.Fatal(code)
	}
	// Items and files sort together.
	if got := strings.Join(names(items.Entries), ","); got != "B,clip.mp4,C,A" {
		t.Fatalf("%s", got)
	}
	if en := items.Entries[0]; en.DurationMs != 100_000 || en.Width != 1920 || en.Height != 1080 {
		t.Fatalf("%+v", en)
	}
	c.decode("GET", fmt.Sprintf("/api/libraries/%d/items?sort=resolution&order=desc", lib.ID), "", &items)
	if got := names(items.Entries); got[3] != "clip.mp4" {
		t.Fatalf("%v", got)
	}
}

func TestLibrariesAPI_PublishesEvent(t *testing.T) {
	e := newEnv(t)
	e.add("Movies", "dir", 0, 1, false, "")
	ch, unsub := e.bus.Subscribe()
	defer unsub()
	var lib libResp
	if code := e.login().decode("POST", "/api/libraries", `{"name":"Films","type":"movies","icon":"","folders":["media/Movies"]}`, &lib); code != 201 {
		t.Fatal(code)
	}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ev.Type == "library" {
				if ev.Data != lib.ID {
					t.Fatalf("data %#v", ev.Data)
				}
				return
			}
		case <-deadline:
			t.Fatal("no library event")
		}
	}
}

func TestVolumesAPI(t *testing.T) {
	vols := fakeVols{list: []volumes.Volume{{Root: "drives", Name: "USB1", Rel: "USB1", Online: false, Reason: "missing"}}}
	e := newDrivesEnv(t, vols)
	c := e.login()
	var out []volumes.Volume
	if code := c.decode("GET", "/api/volumes", "", &out); code != 200 || len(out) != 1 || out[0] != vols.list[0] {
		t.Fatalf("%d %+v", code, out)
	}
	code, b := newEnv(t).login().body("GET", "/api/volumes", "")
	if code != 200 || strings.TrimSpace(b) != "[]" {
		t.Fatalf("%d %s", code, b)
	}
}

func (e *env) jobs() int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM jobs`).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// Rows on an offline drive never queue probes or thumbnails: a probe of a
// missing file would otherwise record it as broken.
func TestLibrariesAPI_OfflineQueuesNothing(t *testing.T) {
	e := newDrivesEnv(t, fakeVols{off: map[string]bool{"drives/USB1": true}})
	e.addIn("drives", "USB1", "dir", 0, 1, false, "")
	d := e.addIn("drives", "USB1/Alien", "dir", 0, 1, false, "")
	cover := e.addIn("drives", "USB1/Alien/cover.mp4", "video", 1, 1, false, "")
	main := e.addIn("drives", "USB1/Alien/video.mp4", "video", 1, 1, false, "")
	e.unprobe(main)
	e.item(d, 0, cover, 0, main)
	clip := e.addIn("drives", "USB1/clip.mp4", "video", 1, 1, false, "")
	e.unprobe(clip)
	song := e.addIn("drives", "USB1/song.mp3", "audio", 1, 1, true, "")
	c := e.login()
	var lib libResp
	if code := c.decode("POST", "/api/libraries", `{"name":"All","type":"mixed","icon":"","folders":["drives/USB1"]}`, &lib); code != 201 {
		t.Fatal(code)
	}
	var items itemsResp
	if code := c.decode("GET", fmt.Sprintf("/api/libraries/%d/items", lib.ID), "", &items); code != 200 || len(items.Entries) != 3 {
		t.Fatalf("%d %+v", code, items.Entries)
	}
	for _, en := range items.Entries {
		if !en.Offline {
			t.Fatalf("not offline: %+v", en)
		}
		if en.Item != nil && (en.Item.Hover != nil || en.Item.Tile == "") {
			t.Fatalf("offline item: %+v", en.Item)
		}
	}
	if n := e.jobs(); n != 0 {
		t.Fatalf("/items queued %d jobs", n)
	}
	for _, p := range []string{
		fmt.Sprintf("/api/thumb/%d?v=256", clip),
		fmt.Sprintf("/api/sprite/%d", clip),
		fmt.Sprintf("/api/art/%d?v=256", song),
	} {
		resp := e.get(c, p)
		resp.Body.Close()
		if resp.StatusCode != 202 {
			t.Fatalf("%s: %d", p, resp.StatusCode)
		}
	}
	if n := e.jobs(); n != 0 {
		t.Fatalf("variant routes queued %d jobs", n)
	}
}

func TestLibrariesAPI_Views(t *testing.T) {
	e := newEnv(t)
	e.add("Movies", "dir", 0, 1, false, "")
	e.movie("media", "Movies/Alien", 100)
	e.add("Movies/Extras", "dir", 0, 1, false, "")
	e.add("Movies/Extras/trailer.mp4", "video", 1, 1, false, "")
	e.add("Movies/clip.mp4", "video", 1, 1, false, "")
	e.add("Movies/notes.txt", "other", 1, 1, false, "")
	if _, err := e.db.Exec(`UPDATE files SET added_at=1700000000000 WHERE rel='Movies/clip.mp4'`); err != nil {
		t.Fatal(err)
	}
	c := e.login()
	var lib libResp
	c.decode("POST", "/api/libraries", `{"name":"Films","type":"movies","icon":"","folders":["media/Movies"]}`, &lib)
	for view, want := range map[string]string{
		"items":   "Alien,clip.mp4,trailer.mp4",
		"folders": "Alien,clip.mp4,Extras",
		"files":   "clip.mp4,trailer.mp4,video.mp4",
	} {
		var items itemsResp
		if code := c.decode("GET", fmt.Sprintf("/api/libraries/%d/items?view=%s", lib.ID, view), "", &items); code != 200 {
			t.Fatalf("%s: %d", view, code)
		}
		if got := strings.Join(names(items.Entries), ","); got != want {
			t.Fatalf("%s: %s", view, got)
		}
		for _, en := range items.Entries {
			if en.Name == "clip.mp4" && en.Added != 1700000000000 {
				t.Fatalf("%s: added %d", view, en.Added)
			}
		}
	}
}

// The embedded-art hover of a single-audio item is keyed by the audio file's
// own version, also when the tile comes from folder.jpg; a cover video whose
// row is gone gives no video hover.
func TestLibrariesAPI_ItemHoverSources(t *testing.T) {
	e := newEnv(t)
	e.add("Music", "dir", 0, 1, false, "")
	album := e.add("Music/Album", "dir", 0, 1, false, "")
	img := e.add("Music/Album/folder.jpg", "image", 3, 4, false, "")
	song := e.add("Music/Album/song.flac", "audio", 1234, 5678, true, "")
	e.item(album, img, 0, 0, song)
	clipDir := e.add("Music/Clip", "dir", 0, 1, false, "")
	main := e.add("Music/Clip/clip.mp4", "video", 1, 1, false, "")
	e.item(clipDir, 0, 99999, 0, main) // cover video row missing
	c := e.login()
	var lib libResp
	c.decode("POST", "/api/libraries", `{"name":"All","type":"mixed","icon":"","folders":["media/Music"]}`, &lib)
	var items itemsResp
	if code := c.decode("GET", fmt.Sprintf("/api/libraries/%d/items", lib.ID), "", &items); code != 200 || len(items.Entries) != 2 {
		t.Fatalf("%d %+v", code, items.Entries)
	}
	a, b := items.Entries[0], items.Entries[1]
	want := fmt.Sprintf("/api/art/%d?k=%s&v=512", song, thumbs.Key("media", "Music/Album/song.flac", 1234, 5678)[:8])
	if a.Item == nil || a.Item.Hover == nil || a.Item.Hover.Kind != "image" || a.Item.Hover.URL != want {
		t.Fatalf("hover %+v, want %s", a.Item, want)
	}
	if !strings.HasPrefix(a.Item.Tile, fmt.Sprintf("/api/thumb/%d?k=", img)) {
		t.Fatalf("tile %q", a.Item.Tile)
	}
	if b.Item == nil || b.Item.Hover != nil {
		t.Fatalf("missing cover video: %+v", b.Item)
	}
}

// BenchmarkLibraryItems_20k measures the whole /api/libraries/{id}/items
// handler (session check, Contents, sort, entries, JSON encode) over 10k item
// folders in each of two roots. Each item has folder.jpg, cover.mp4 and a
// probed main video. Dev-machine gate: <= 150 ms/op (the N95 target is 300 ms).
func BenchmarkLibraryItems_20k(b *testing.B) {
	e := newDrivesEnv(b, nil)
	tx, err := e.db.Begin()
	if err != nil {
		b.Fatal(err)
	}
	ins := func(root, rel, parent, name string, dir bool, kind string, dur int64) int64 {
		var id int64
		err := tx.QueryRow(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime,width,height,duration_ms,probed_mtime,added_at)
			VALUES(?,?,?,?,?,?,1,1,?,?,?,1,1) RETURNING id`, root, rel, parent, name, dir, kind, 1920, 1080, dur).Scan(&id)
		if err != nil {
			b.Fatal(err)
		}
		return id
	}
	for _, top := range [][2]string{{"media", "Movies"}, {"drives", "USB1"}} {
		root, base := top[0], top[1]
		ins(root, base, "", base, true, "dir", 0)
		for i := 0; i < 10000; i++ {
			name := fmt.Sprintf("Item %05d", i)
			rel := base + "/" + name
			dir := ins(root, rel, base, name, true, "dir", 0)
			img := ins(root, rel+"/folder.jpg", rel, "folder.jpg", false, "image", 0)
			cover := ins(root, rel+"/cover.mp4", rel, "cover.mp4", false, "video", 5000)
			main := ins(root, rel+"/video.mp4", rel, "video.mp4", false, "video", int64(i)*1000)
			if _, err := tx.Exec(`INSERT INTO item_folders(dir_id,folder_img_id,cover_video_id,main_ids) VALUES(?,?,?,?)`,
				dir, img, cover, fmt.Sprintf("[%d]", main)); err != nil {
				b.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	c := e.login()
	var lib libResp
	if code := c.decode("POST", "/api/libraries", `{"name":"Films","type":"movies","icon":"","folders":["media/Movies","drives/USB1"]}`, &lib); code != 201 {
		b.Fatal(code)
	}
	u, _ := url.Parse(e.srv.URL)
	cookies := c.hc.Jar.Cookies(u)
	h := e.srv.Config.Handler
	for _, q := range []string{"", "?sort=duration"} {
		b.Run("sort="+strings.TrimPrefix(q, "?sort="), func(b *testing.B) {
			for b.Loop() {
				req := httptest.NewRequest("GET", fmt.Sprintf("/api/libraries/%d/items%s", lib.ID, q), nil)
				for _, ck := range cookies {
					req.AddCookie(ck)
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code != 200 {
					b.Fatal(rec.Code, rec.Body.String())
				}
			}
		})
	}
}
