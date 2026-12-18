package metadata

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// picture draws one of two different pictures at a size.
func picture(t *testing.T, which, w, h int, asJPEG bool) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var v uint8
			if which == 0 {
				v = uint8(255 * x / w) // light to the right
				if y > h/2 {
					v = 255 - v
				}
			} else {
				v = uint8(255 * ((x*7/w + y*5/h) % 2)) // squares
			}
			img.Set(x, y, color.RGBA{v, v / 2, 255 - v, 255})
		}
	}
	var b bytes.Buffer
	var err error
	if asJPEG {
		err = jpeg.Encode(&b, img, &jpeg.Options{Quality: 70})
	} else {
		err = png.Encode(&b, img)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestCoverHash(t *testing.T) {
	a, err := CoverHash(picture(t, 0, 560, 420, false))
	if err != nil {
		t.Fatal(err)
	}
	small, _ := CoverHash(picture(t, 0, 240, 180, true))
	other, _ := CoverHash(picture(t, 1, 560, 420, false))
	if d := Apart(a, small); d > sameCover {
		t.Errorf("same picture smaller: %d bits apart", d)
	}
	if d := Apart(a, other); d <= closeCover {
		t.Errorf("different pictures only %d bits apart", d)
	}
	if _, err := CoverHash([]byte("not a picture")); err == nil {
		t.Error("text hashed")
	}
	if fullCover("/resize/images2/work/doujin/RJ1/RJ000002_img_main_240x240.jpg") != "/modpub/images2/work/doujin/RJ1/RJ000002_img_main.jpg" {
		t.Error("full cover path")
	}
}

type fakeReader struct {
	name  string
	text  CoverText
	err   error
	calls int
}

func (f *fakeReader) Service() string { return f.name }
func (f *fakeReader) ReadCover(context.Context, []byte) (CoverText, error) {
	f.calls++
	return f.text, f.err
}

type fakePages struct {
	hits  WebHits
	calls int
}

func (f *fakePages) Service() string { return "vision" }
func (f *fakePages) FindPages(context.Context, []byte) (WebHits, error) {
	f.calls++
	return f.hits, nil
}

// coverSite is DLsite with two works: RJ000001 with another picture, and
// RJ000002 whose cover is the folder's picture.
func coverSite(t *testing.T, s *Service) {
	t.Helper()
	other, same := picture(t, 1, 560, 420, true), picture(t, 0, 560, 420, true)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case strings.HasPrefix(p, "/modpub/") && strings.Contains(p, "RJ000001"):
			w.Write(other)
		case strings.HasPrefix(p, "/modpub/") && strings.Contains(p, "RJ000002"):
			w.Write(same)
		case strings.Contains(p, "/product.json"):
			code := r.URL.Query().Get("workno")
			if code != "RJ000001" && code != "RJ000002" {
				w.Write([]byte("[]"))
				return
			}
			w.Write([]byte(`[{"workno":"` + code + `","work_name":"作品` + code + `","maker_name":"M",
				"image_thumb":"//img.dlsite.jp/resize/images2/work/doujin/RJ1/` + code + `_img_main_240x240.jpg"}]`))
		case strings.Contains(p, "/fsr/ajax/"):
			res := ""
			switch {
			case strings.Contains(p, "/maniax/") && strings.Contains(p, "やさしいおはなし"):
				res = item("RJ000001", "やさしいおはなし その一", "A", "SOU", "ボイス・ASMR")
			case strings.Contains(p, "/maniax/") && strings.Contains(p, "本当のタイトル"):
				res = item("RJ000002", "本当のタイトル", "B", "SOU", "ボイス・ASMR")
			}
			b, _ := json.Marshal(map[string]string{"search_result": res})
			w.Write(b)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(web.Close)
	s.C.DLsite, s.C.Images = web.URL, web.URL
}

func TestByCover_NameThenReaders(t *testing.T) {
	s, _ := newService(t)
	coverSite(t, s)
	first := &fakeReader{name: "nvidia", text: CoverText{Title: "本当のタイトル"}}
	second := &fakeReader{name: "gemini"}
	pages := &fakePages{}
	s.Readers, s.Pages = []CoverReader{first, second}, pages
	pic := picture(t, 0, 800, 600, false)
	res, err := s.ByCover(context.Background(), "やさしいおはなし", pic)
	if err != nil {
		t.Fatal(err)
	}
	if res.Match == nil || res.Match.Code != "RJ000002" {
		t.Fatalf("match %+v", res.Match)
	}
	if first.calls != 1 || second.calls != 0 || pages.calls != 0 {
		t.Fatalf("asked %d, %d, %d: the chain should stop at the first match", first.calls, second.calls, pages.calls)
	}
	if len(res.Guesses) != 2 || res.Guesses[0].Code != "RJ000002" {
		t.Fatalf("guesses %+v", res.Guesses)
	}
	// The same picture again: what the model read is kept, nothing is sent.
	if res, err = s.ByCover(context.Background(), "やさしいおはなし", pic); err != nil || res.Match == nil || first.calls != 1 {
		t.Fatalf("again: %v %+v, asked %d times", err, res.Match, first.calls)
	}
}

func TestByCover_BlockedAndUsedUpGoOn(t *testing.T) {
	s, _ := newService(t)
	coverSite(t, s)
	blocked := &fakeReader{name: "nvidia", err: ErrBlocked}
	usedUp := &fakeReader{name: "gemini", err: errors.New("used up")}
	pages := &fakePages{hits: WebHits{Codes: []string{"RJ999999", "RJ000002"}}}
	s.Readers, s.Pages = []CoverReader{blocked, usedUp}, pages
	pic := picture(t, 0, 800, 600, false)
	res, err := s.ByCover(context.Background(), "知らない名前", pic)
	if err != nil {
		t.Fatal(err)
	}
	if res.Match == nil || res.Match.Code != "RJ000002" || pages.calls != 1 {
		t.Fatalf("match %+v, pages asked %d", res.Match, pages.calls)
	}
	if strings.Join(res.Asked, ",") != "nvidia,vision" {
		t.Errorf("asked %v", res.Asked)
	}
	// The block is kept; the used-up one is asked again next time.
	s.ByCover(context.Background(), "知らない名前", pic)
	if blocked.calls != 1 || usedUp.calls != 2 || pages.calls != 1 {
		t.Errorf("asked again: %d, %d, %d", blocked.calls, usedUp.calls, pages.calls)
	}
}

func TestSearchByCover_KeepsWhatItFound(t *testing.T) {
	s, _ := newService(t)
	coverSite(t, s)
	s.add(t, "dir", "asmr", "asmr/やさしいおはなし")
	s.add(t, "image", "asmr/やさしいおはなし/folder.jpg")
	s.ReadFile = func(root, rel string) ([]byte, error) {
		if rel != "asmr/やさしいおはなし/folder.jpg" {
			t.Errorf("read %s", rel)
		}
		return picture(t, 1, 300, 300, false), nil // the other work's picture, at another size
	}
	res, err := s.SearchByCover(context.Background(), "m", "asmr/やさしいおはなし", "やさしいおはなし")
	if err != nil {
		t.Fatal(err)
	}
	if res.Match == nil || res.Match.Code != "RJ000001" {
		t.Fatalf("match %+v", res.Match)
	}
	g, err := s.Guesses("m", "asmr/やさしいおはなし")
	if err != nil || len(g) != len(res.Guesses) || len(g) == 0 || g[0].Code != res.Guesses[0].Code {
		t.Fatalf("kept %+v, found %+v (%v)", g, res.Guesses, err)
	}
}

func TestCoverPass_SavesTheMatch(t *testing.T) {
	s, _ := newService(t)
	coverSite(t, s)
	s.Readers = []CoverReader{&fakeReader{name: "nvidia", text: CoverText{Title: "本当のタイトル"}}}
	s.add(t, "dir", "asmr", "asmr/やさしいおはなし", "asmr/no picture")
	s.add(t, "image", "asmr/やさしいおはなし/folder.jpg")
	s.ReadFile = func(root, rel string) ([]byte, error) { return picture(t, 0, 640, 480, true), nil }
	for _, rel := range []string{"asmr/やさしいおはなし", "asmr/no picture"} {
		if err := s.save("m", rel, Work{Source: "dlsite"}, "none", false); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.coverPass(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := s.state(t)
	if st["asmr/やさしいおはなし"] != "ok RJ000002" || st["asmr/no picture"] != "none" {
		t.Fatalf("state %v", st)
	}
	var tried int64
	s.DB.QueryRow(`SELECT cover_tried FROM works WHERE rel='asmr/no picture'`).Scan(&tried)
	if time.Since(time.UnixMilli(tried)) > time.Minute {
		t.Error("a folder without a picture is tried again at once")
	}
	if err := s.AgainByCover(); err != nil {
		t.Fatal(err)
	}
	s.DB.QueryRow(`SELECT cover_tried FROM works WHERE rel='asmr/no picture'`).Scan(&tried)
	if tried != 0 {
		t.Error("not let go again")
	}
}

func TestCoverPass_UnreadableAndUsedUp(t *testing.T) {
	s, _ := newService(t)
	coverSite(t, s)
	usedUp := &fakeReader{name: "nvidia", err: errors.New("used up")}
	s.Readers = []CoverReader{usedUp}
	s.add(t, "dir", "asmr", "asmr/a broken one", "asmr/b 知らない", "asmr/c 知らない")
	s.add(t, "image", "asmr/a broken one/folder.jpg", "asmr/b 知らない/folder.jpg", "asmr/c 知らない/folder.jpg")
	s.ReadFile = func(root, rel string) ([]byte, error) {
		if strings.HasPrefix(rel, "asmr/a") {
			return []byte("RIFF....WEBP"), nil
		}
		return picture(t, 1, 300, 300, false), nil
	}
	for _, rel := range []string{"asmr/a broken one", "asmr/b 知らない", "asmr/c 知らない"} {
		s.save("m", rel, Work{Source: "dlsite"}, "none", false)
	}
	if err := s.coverPass(context.Background()); err != nil {
		t.Fatalf("an unreadable picture stopped the pass: %v", err)
	}
	tried := map[string]int64{}
	rows, _ := s.DB.Query(`SELECT rel, cover_tried FROM works`)
	for rows.Next() {
		var rel string
		var at int64
		rows.Scan(&rel, &at)
		tried[rel] = at
	}
	rows.Close()
	// The unreadable one is done with; the first one the used-up service
	// could not read waits, and the pass stops there.
	if tried["asmr/a broken one"] == 0 || tried["asmr/b 知らない"] != 0 || tried["asmr/c 知らない"] != 0 || usedUp.calls != 1 {
		t.Fatalf("tried %v, asked %d", tried, usedUp.calls)
	}
}

func TestByCover_LookAlikesAreNotAMatch(t *testing.T) {
	s, _ := newService(t)
	same := picture(t, 0, 560, 420, true)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/modpub/") {
			w.Write(same)
			return
		}
		res := ""
		if strings.Contains(r.URL.Path, "/maniax/") {
			res = item("RJ000001", "シリーズ 1", "A", "SOU", "x") + item("RJ000002", "シリーズ 2", "A", "SOU", "x")
		}
		b, _ := json.Marshal(map[string]string{"search_result": res})
		w.Write(b)
	}))
	defer web.Close()
	s.C.DLsite, s.C.Images = web.URL, web.URL
	res, err := s.ByCover(context.Background(), "シリーズ", picture(t, 0, 800, 600, false))
	if err != nil || res.Match != nil || len(res.Guesses) != 2 {
		t.Fatalf("%v %+v", err, res)
	}
}
