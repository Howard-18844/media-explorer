package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/covers"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/metadata"
)

func jpegOf(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// coversEnv is an env with a fake DLsite, a store for its pictures and a
// scanner for what is saved.
func coversEnv(t *testing.T) (*env, *covers.Service, *[]string) {
	e := newEnv(t)
	var calls []string
	pic := jpegOf(t, 1000, 700, color.RGBA{200, 30, 30, 255})
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		switch {
		case strings.Contains(r.URL.Path, "product.json") && r.URL.Query().Get("workno") == "RJ01000001":
			io.WriteString(w, `[{"workno":"RJ01000001","work_name":"x","image_main":{"url":"\/\/img.dlsite.jp\/modpub\/images2\/a_main.jpg"},
				"image_samples":[{"url":"//img.dlsite.jp/modpub/images2/a_smp1.jpg"},{"url":"//evil.example/modpub/b.jpg"}],
				"movies":[{"url":"https://img.dlsite.jp/movie/a.mp4"}]}]`)
		case strings.Contains(r.URL.Path, "product.json"):
			io.WriteString(w, `[]`)
		case strings.HasSuffix(r.URL.Path, ".jpg"):
			w.Write(pic)
		case strings.HasSuffix(r.URL.Path, ".mp4"):
			w.Header().Set("Content-Type", "video/mp4")
			http.ServeContent(w, r, "", time.Unix(1000, 0), strings.NewReader("0123456789"))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(site.Close)
	mc := metadata.NewClient(nil)
	mc.Gap, mc.DLsite, mc.Images = 0, site.URL, site.URL
	svc := &covers.Service{DB: e.db, Dir: filepath.Join(t.TempDir(), "covers"), C: mc, Bus: e.bus}
	e.deps.Covers = svc
	sc := &index.Scanner{Store: e.deps.Store, Roots: e.roots, Q: e.q, Bus: e.bus}
	e.deps.Rescan = func(ctx context.Context, root config.Root, rel string) error { return sc.ScanDir(ctx, root, rel, rel == "") }
	srv := httptest.NewServer(New(e.deps))
	t.Cleanup(srv.Close)
	e.srv = srv
	return e, svc, &calls
}

func (e *env) count(q string) (n int) {
	e.t.Helper()
	if err := e.db.QueryRow(q).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

type folderOut struct {
	Entry                                       Entry
	Poster, Backdrop, BackdropVideo, CoverVideo string
	Tracks                                      []Entry
	PV                                          *struct {
		Entry       *Entry
		URL, Sample string
	}
}

func (c *client) folder(p string) folderOut {
	c.t.Helper()
	var out folderOut
	if code := c.json("GET", "/api/folder?path="+p, "", &out); code != 200 {
		c.t.Fatalf("folder %s: %d", p, code)
	}
	return out
}

func thumbOf(id int64) string { return fmt.Sprintf("/api/thumb/%d?", id) }

func TestCovers_ChooseFile(t *testing.T) {
	e, _, _ := coversEnv(t)
	e.add("w", "dir", 0, 1, false, "")
	song := e.add("w/01.mp3", "audio", 5, 7, true, "") // with a picture of its own
	clip := e.add("w/cover.mp4", "video", 5, 7, false, "")
	e.item(e.add("item", "dir", 0, 1, false, ""), 0, clip, 0, song)
	e.add("w/mp3", "dir", 0, 1, false, "")
	e.add("w/mp3/02.mp3", "audio", 5, 7, false, "")
	e.add("else", "dir", 0, 1, false, "")
	pic := e.add("else/p.jpg", "image", 5, 7, false, "")
	loop := e.add("else/l.mp4", "video", 5, 7, false, "")
	e.add("else/film.mkv", "video", 5, 7, false, "")
	e.add("else/a.mp3", "audio", 5, 7, false, "")
	c := e.login()
	if f := c.folder("media/w"); f.CoverVideo != fmt.Sprintf("/api/file/%d", clip) {
		t.Fatalf("before: %+v", f)
	}
	var st coversResponse
	if code := c.json("PUT", "/api/covers", `{"path":"media/w","source":"file","file":"media/else/p.jpg"}`, &st); code != 200 || st.Source != "chosen" || st.File != "media/else/p.jpg" {
		t.Fatalf("%d %+v", code, st)
	}
	f := c.folder("media/w")
	if !strings.HasPrefix(f.Poster, thumbOf(pic)) || f.CoverVideo != "" || f.BackdropVideo != "" {
		t.Fatalf("a still stands still, cover.mp4 or not: %+v", f)
	}
	if !strings.HasPrefix(f.Tracks[0].Thumb, thumbOf(pic)) {
		t.Fatalf("chosen goes before the song's own picture: %q", f.Tracks[0].Thumb)
	}
	if f := c.folder("media/w/mp3"); strings.HasPrefix(f.Poster, thumbOf(pic)) {
		t.Fatal("subfolder got it without being asked")
	}
	if code := c.json("PUT", "/api/covers", `{"path":"media/w","below":true}`, nil); code != 200 {
		t.Fatal(code)
	}
	if f := c.folder("media/w/mp3"); !strings.HasPrefix(f.Poster, thumbOf(pic)) || !strings.HasPrefix(f.Tracks[0].Thumb, thumbOf(pic)) {
		t.Fatalf("subfolder: %+v", f)
	}
	// A clip loops; cards keep a still.
	if code := c.json("PUT", "/api/covers", `{"path":"media/w","source":"file","file":"media/else/l.mp4"}`, nil); code != 200 {
		t.Fatal(code)
	}
	f = c.folder("media/w")
	if want := fmt.Sprintf("/api/file/%d", loop); f.CoverVideo != want || f.Tracks[0].CoverVideo != want || !strings.HasPrefix(f.Poster, thumbOf(loop)) {
		t.Fatalf("clip: %+v", f)
	}
	for body, want := range map[string]int{
		`{"path":"media/w","source":"file","file":"media/else/film.mkv"}`:     400,
		`{"path":"media/w","source":"file","file":"media/else/a.mp3"}`:        400,
		`{"path":"media/w","source":"file","file":"media/else/gone.jpg"}`:     404,
		`{"path":"media/w","source":"file","file":"media/../x.jpg"}`:          400,
		`{"path":"media/w/01.mp3","source":"file","file":"media/else/p.jpg"}`: 400,
		`{"path":"media/w","source":"web"}`:                                   400,
		`{"path":"media/else","below":true}`:                                  404,
	} {
		if code := c.json("PUT", "/api/covers", body, nil); code != want {
			t.Errorf("%s: %d, want %d", body, code, want)
		}
	}
	// The file goes: the normal cover is back, and the choice says why.
	e.db.Exec(`DELETE FROM files WHERE rel='else/l.mp4'`)
	if f := c.folder("media/w"); f.CoverVideo != fmt.Sprintf("/api/file/%d", clip) {
		t.Fatalf("after it went: %+v", f)
	}
	c.json("GET", "/api/covers?path=media/w", "", &st)
	if !st.Missing || st.Source == "chosen" {
		t.Fatalf("%+v", st)
	}
	if code := c.json("PUT", "/api/covers", `{"path":"media/w","source":""}`, &st); code != 200 || e.count(`SELECT COUNT(*) FROM folder_covers`) != 0 {
		t.Fatalf("%d %+v", code, st)
	}
}

func TestCovers_OfflineLinkFallsBack(t *testing.T) {
	vols := fakeVols{off: map[string]bool{"drives/B": true}}
	e := newDrivesEnv(t, vols)
	e.addIn("drives", "A", "dir", 0, 1, false, "")
	e.addIn("drives", "A/w", "dir", 0, 1, false, "")
	e.addIn("drives", "A/w/1.mp3", "audio", 1, 1, false, "")
	own := e.addIn("drives", "A/w/cover.jpg", "image", 1, 1, false, "")
	e.addIn("drives", "B", "dir", 0, 1, false, "")
	e.addIn("drives", "B/p.jpg", "image", 1, 1, false, "")
	c := e.login()
	if code := c.json("PUT", "/api/covers", `{"path":"drives/A/w","source":"file","file":"drives/B/p.jpg"}`, nil); code != 409 {
		t.Fatalf("choosing from an offline drive: %d", code)
	}
	if err := covers.Choose(e.db, covers.Choice{Folder: covers.Key{Root: "drives", Rel: "A/w"}, File: covers.Key{Root: "drives", Rel: "B/p.jpg"}}); err != nil {
		t.Fatal(err)
	}
	if f := c.folder("drives/A/w"); !strings.HasPrefix(f.Poster, thumbOf(own)) {
		t.Fatalf("%q", f.Poster)
	}
}

func TestCovers_Position(t *testing.T) {
	e, _, _ := coversEnv(t)
	e.add("w", "dir", 0, 1, false, "")
	e.add("w/01.mp3", "audio", 5, 7, false, "")
	e.add("w/folder.jpg", "image", 5, 7, false, "")
	e.add("w/backdrop.jpg", "image", 5, 7, false, "")
	c := e.login()
	if code := c.json("PUT", "/api/covers/position", `{"path":"media/w","what":"cover","position":{"x":20,"y":70}}`, nil); code != 200 {
		t.Fatal(code)
	}
	if code := c.json("PUT", "/api/covers/position", `{"path":"media/w","what":"backdrop","position":{"x":50,"y":0}}`, nil); code != 200 {
		t.Fatal(code)
	}
	f := c.folder("media/w")
	if !strings.HasSuffix(f.Poster, "&pos=20-70") || !strings.HasSuffix(f.Backdrop, "?pos=50-0") || !strings.HasSuffix(f.Tracks[0].Thumb, "&pos=20-70") {
		t.Fatalf("%+v", f)
	}
	for _, body := range []string{`{"path":"media/w","what":"cover","position":{"x":120,"y":0}}`, `{"path":"media/w","what":"hat"}`} {
		if code := c.json("PUT", "/api/covers/position", body, nil); code != 400 {
			t.Errorf("%s: %d", body, code)
		}
	}
	c.json("PUT", "/api/covers/position", `{"path":"media/w","what":"cover"}`, nil)
	if f := c.folder("media/w"); strings.Contains(f.Poster, "pos=") {
		t.Fatalf("reset: %q", f.Poster)
	}
}

func TestCovers_DLsite(t *testing.T) {
	e, svc, calls := coversEnv(t)
	for _, d := range []string{"a", "b", "own", "none"} {
		e.add(d, "dir", 0, 1, false, "")
		e.add(d+"/1.mp3", "audio", 5, 7, false, "")
	}
	e.add("a/cg.png", "image", 5, 7, false, "") // a picture, but no cover
	e.add("own/folder.jpg", "image", 5, 7, false, "")
	e.work("a", "RJ01000001", "T")
	e.work("b", "RJ01000001", "T")
	e.work("own", "RJ01000002", "T")
	e.work("none", "RJ01000003", "T")
	if err := svc.Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(*calls, " "); strings.Count(got, "a_main.jpg") != 1 || strings.Count(got, "product.json") != 2 {
		t.Fatalf("one request per work: %s", got)
	}
	n := len(*calls)
	if err := svc.Pass(context.Background()); err != nil || len(*calls) != n {
		t.Fatalf("nothing is left to ask: %v %v", err, (*calls)[n:])
	}
	c := e.login()
	out, _ := c.ls("path=media")
	for _, en := range out.Entries {
		if got := strings.HasPrefix(en.Cover, "/api/cover/"); got != (en.Name == "a" || en.Name == "b") {
			t.Errorf("%s: %q", en.Name, en.Cover)
		}
	}
	f := c.folder("media/a")
	if !strings.HasPrefix(f.Tracks[0].Thumb, "/api/cover/") {
		t.Fatalf("its songs show it too: %q", f.Tracks[0].Thumb)
	}
	full, small := c.do("GET", f.Poster, ""), c.do("GET", f.Poster+"&v=256", "")
	a, _ := io.ReadAll(full.Body)
	b, _ := io.ReadAll(small.Body)
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(b)); full.StatusCode != 200 || len(b) >= len(a) || err != nil || cfg.Width != 512 {
		t.Fatalf("%d %d %d %v", full.StatusCode, len(a), len(b), err)
	}
	for _, p := range []string{"/api/cover/..%2f..%2fme.db", "/api/cover/x.jpg", "/api/cover/" + strings.Repeat("0", 32) + ".jpg"} {
		if r := c.do("GET", p, ""); r.StatusCode != 404 || strings.Contains(r.Header.Get("Cache-Control"), "immutable") {
			t.Errorf("%s: %d %s", p, r.StatusCode, r.Header.Get("Cache-Control"))
		}
	}
	// By hand, from the list; pictures elsewhere are not on it.
	var st coversResponse
	c.json("GET", "/api/covers?path=media/a", "", &st)
	if !st.DLsite || st.Source != "dlsite" || len(st.Pictures) != 2 || !st.Sample {
		t.Fatalf("%+v", st)
	}
	if code := c.json("PUT", "/api/covers", `{"path":"media/a","source":"dlsite","picture":"/modpub/other.jpg"}`, nil); code != 400 {
		t.Fatal(code)
	}
	// Into the folder, next to a folder.jpg that is there.
	dir := filepath.Join(e.media, "own")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "folder.jpg"), []byte("mine"), 0o644)
	os.WriteFile(filepath.Join(dir, "1.mp3"), []byte("x"), 0o644)
	e.db.Exec(`UPDATE works SET code='RJ01000001' WHERE rel='own'`)
	if code := c.json("PUT", "/api/covers", `{"path":"media/own","source":"dlsite","picture":"/modpub/images2/a_smp1.jpg","save":true}`, &st); code != 200 || st.File != "media/own/folder (2).jpg" || st.Source != "chosen" {
		t.Fatalf("%d %+v", code, st)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "folder.jpg")); string(b) != "mine" {
		t.Fatal("overwritten")
	}
	// Its sample video, passed on in parts.
	f = c.folder("media/a")
	if f.PV == nil || f.PV.Sample == "" {
		t.Fatalf("%+v", f.PV)
	}
	req, _ := http.NewRequest("GET", c.base+f.PV.Sample, nil)
	req.Header.Set("Range", "bytes=2-4")
	r, err := c.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(r.Body); r.StatusCode != 206 || string(b) != "234" {
		t.Fatalf("%d %q", r.StatusCode, b)
	}
	if r := c.do("GET", "/api/covers/sample?code=RJ01000003", ""); r.StatusCode != 404 {
		t.Fatal(r.StatusCode)
	}
	if code := c.json("GET", "/api/covers/dlsite?path=media/none", "", &st); code != 200 || len(st.Pictures) != 0 {
		t.Fatal(code)
	}
}

func TestCovers_DLsiteRefuses(t *testing.T) {
	e, svc, _ := coversEnv(t)
	deny := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer deny.Close()
	svc.C.DLsite, svc.C.Images = deny.URL, deny.URL
	e.add("a", "dir", 0, 1, false, "")
	e.work("a", "RJ01000001", "T")
	if err := svc.Pass(context.Background()); !metadata.Refused(err) {
		t.Fatalf("%v", err)
	}
	if e.count(`SELECT COUNT(*) FROM work_media WHERE tried_at>0`) != 0 {
		t.Fatal("must be tried again")
	}
	if code := e.login().json("GET", "/api/covers/dlsite?path=media/a", "", nil); code != 502 {
		t.Fatal(code)
	}
}

func (c *client) upload(q string, body []byte) (int, coversResponse, string) {
	c.t.Helper()
	r := c.do("POST", "/api/covers/upload?"+q, string(body))
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	var st coversResponse
	_ = json.Unmarshal(b, &st)
	return r.StatusCode, st, string(b)
}

func TestCovers_Upload(t *testing.T) {
	e, _, _ := coversEnv(t)
	dir := filepath.Join(e.media, "w")
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "1.mp3"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "絵.jpg"), []byte("mine"), 0o644)
	if err := e.deps.Rescan(context.Background(), e.roots.List()[0], ""); err != nil {
		t.Fatal(err)
	}
	c := e.login()
	pic := jpegOf(t, 20, 20, color.White)
	code, st, msg := c.upload("path=media/w&name=%E7%B5%B5.jpg&below=1", pic)
	if code != 200 || st.File != "media/w/絵 (2).jpg" || st.Source != "chosen" || !st.Below {
		t.Fatalf("%d %+v %s", code, st, msg)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "絵.jpg")); string(b) != "mine" {
		t.Fatal("overwritten")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "絵 (2).jpg")); !bytes.Equal(b, pic) {
		t.Fatal("not what was sent")
	}
	// A clip loops, and is not a track.
	mp4 := append([]byte("\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isommp42"), make([]byte, 100)...)
	if code, st, msg := c.upload("path=media/w&name=..%2F..%2Floop.exe", mp4); code != 200 || st.File != "media/w/loop.mp4" || !st.Clip {
		t.Fatalf("%d %+v %s", code, st, msg)
	}
	f := c.folder("media/w")
	if len(f.Tracks) != 1 || f.CoverVideo == "" || f.Tracks[0].CoverVideo == "" {
		t.Fatalf("%+v", f)
	}
	for q, want := range map[string]int{"path=media/w&name=a.jpg": 415, "path=media/nope&name=a.jpg": 404, "path=media&name=a.jpg": 400, "path=media/w/1.mp3&name=a.jpg": 400} {
		if code, _, _ := c.upload(q, []byte("<html>not a picture</html>")); code != want {
			t.Errorf("%s: %d, want %d", q, code, want)
		}
	}
	left, _ := os.ReadDir(dir)
	for _, d := range left {
		if strings.HasPrefix(d.Name(), ".me-") {
			t.Errorf("left behind: %s", d.Name())
		}
	}
	// Only admins, and only with the page's token.
	e.db.Exec(`UPDATE users SET is_admin=0`)
	if code, _, _ := c.upload("path=media/w&name=a.jpg", pic); code != 403 {
		t.Fatal(code)
	}
	if code := c.json("PUT", "/api/covers", `{"path":"media/w","source":"dlsite","picture":"x","save":true}`, nil); code != 403 {
		t.Fatal(code)
	}
	e.db.Exec(`UPDATE users SET is_admin=1`)
	c.csrf = ""
	if code, _, _ := c.upload("path=media/w&name=a.jpg", pic); code != 403 {
		t.Fatal(code)
	}
}

func TestPV(t *testing.T) {
	e, _, _ := coversEnv(t)
	e.add("w", "dir", 0, 1, false, "")
	e.add("w/1.mp3", "audio", 1, 1, false, "")
	e.add("w/mpv.mp4", "video", 1, 1, false, "")
	e.add("w/extra", "dir", 0, 1, false, "")
	pv := e.add("w/extra/RJ1_PV.mp4", "video", 1, 1, false, "")
	mkv := e.add("w/予告編.mkv", "video", 1, 1, false, "")
	c := e.login()
	if f := c.folder("media/w"); f.PV == nil || f.PV.Entry.ID != mkv || f.PV.URL != "" {
		t.Fatalf("a folder that is no work: its own videos only: %+v", f.PV)
	}
	e.db.Exec(`DELETE FROM files WHERE id=?`, mkv)
	if f := c.folder("media/w"); f.PV != nil {
		t.Fatalf("%+v", f.PV)
	}
	e.work("w", "RJ01000009", "T")
	if f := c.folder("media/w"); f.PV == nil || f.PV.Entry.ID != pv || f.PV.URL == "" {
		t.Fatalf("%+v", f.PV)
	}
	var st coversResponse
	if code := c.json("PUT", "/api/covers/pv", `{"path":"media/w","choice":"none"}`, &st); code != 200 || st.PVChoice != "none" || c.folder("media/w").PV != nil {
		t.Fatalf("%d %+v", code, st)
	}
	if code := c.json("PUT", "/api/covers/pv", `{"path":"media/w","choice":"file","file":"media/w/mpv.mp4"}`, &st); code != 200 || st.PV.Entry.Name != "mpv.mp4" {
		t.Fatalf("%d %+v", code, st)
	}
	for body, want := range map[string]int{`{"path":"media/w","choice":"file","file":"media/w/1.mp3"}`: 400, `{"path":"media/w","choice":"x"}`: 400, `{"path":"media/zz","choice":"none"}`: 404} {
		if code := c.json("PUT", "/api/covers/pv", body, nil); code != want {
			t.Errorf("%s: %d", body, code)
		}
	}
	if code := c.json("PUT", "/api/covers/pv", `{"path":"media/w","choice":"auto"}`, &st); code != 200 || st.PV.Entry.ID != pv {
		t.Fatalf("%d %+v", code, st)
	}
}

func TestCovers_FromAboveBesideOtherPictures(t *testing.T) {
	e, svc, _ := coversEnv(t)
	e.add("a", "dir", 0, 1, false, "")
	e.add("a/mp3", "dir", 0, 1, false, "")
	e.add("a/mp3/1.mp3", "audio", 5, 7, false, "")
	e.add("a/mp3/booklet.jpg", "image", 5, 7, false, "")
	e.work("a", "RJ01000001", "T")
	if err := svc.Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := e.login()
	if f := c.folder("media/a/mp3"); !strings.HasPrefix(f.Tracks[0].Thumb, "/api/cover/") {
		t.Fatalf("%q", f.Tracks[0].Thumb)
	}
}

func TestCovers_NameUsedAgain(t *testing.T) {
	e, _, _ := coversEnv(t)
	dir := filepath.Join(e.media, "w")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "1.mp3"), []byte("x"), 0o644)
	root := e.roots.List()[0]
	e.deps.Rescan(context.Background(), root, "")
	c := e.login()
	clip := append([]byte("\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isommp42"), make([]byte, 50)...)
	if code, _, msg := c.upload("path=media/w&name=ep.mp4", clip); code != 200 {
		t.Fatal(code, msg)
	}
	os.Remove(filepath.Join(dir, "ep.mp4"))
	e.deps.Rescan(context.Background(), root, "w")
	os.WriteFile(filepath.Join(dir, "ep.mp4"), []byte("an episode"), 0o644)
	e.deps.Rescan(context.Background(), root, "w")
	c.json("PUT", "/api/covers", `{"path":"media/w","source":""}`, nil)
	if f := c.folder("media/w"); len(f.Tracks) != 2 {
		t.Fatalf("%d tracks", len(f.Tracks))
	}
}
