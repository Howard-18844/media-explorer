package metadata

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/events"
)

func TestMetaTube(t *testing.T) {
	ctx := context.Background()
	var asked []string
	tubeCode, r18Code := 200, 200
	tube := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("token", r.Header)
		}
		if tubeCode != 200 {
			w.WriteHeader(tubeCode)
			return
		}
		asked = append(asked, r.URL.Path)
		switch r.URL.Path {
		case "/v1/providers":
			fmt.Fprint(w, `{"data":{"actor_providers":{},"movie_providers":{"FANZA":"https://x"}}}`)
		case "/v1/movies/search":
			switch r.URL.Query().Get("q") {
			case "SSIS-001":
				fmt.Fprint(w, `{"data":[{"id":"9","number":"SSIS-0011","provider":"Near"},{"id":"broken","number":"SSIS-001","provider":"Bad"},{"id":"ssis/1","number":"ssis00001","provider":"FANZA"}]}`)
			case "ABC-200":
				fmt.Fprint(w, `{"data":[{"id":"a","number":"ABC-200","provider":"FANZA"}]}`)
			default:
				w.WriteHeader(404)
				fmt.Fprint(w, `{"error":{"code":404,"message":"info not found"}}`)
			}
		case "/v1/movies/FANZA/ssis/1":
			fmt.Fprint(w, `{"data":{"id":"ssis/1","number":"SSIS-001","title":"SSIS-001 日本語の題名","actors":["女優甲","女優乙"],"maker":"エスワン","series":"",
				"genres":["単体作品","新しい札"],"score":4.5,"release_date":"2021-02-19T00:00:00Z","runtime":147}}`)
		case "/v1/movies/FANZA/a":
			fmt.Fprint(w, `{"data":{"id":"a","number":"ABC-200","title":"題名","actors":null,"maker":"社","series":"","genres":null,"score":0,"release_date":"0001-01-01T00:00:00Z"}}`)
		case "/v1/images/primary/FANZA/ssis/1":
			w.Write([]byte("picture"))
		default:
			w.WriteHeader(500)
		}
	}))
	defer tube.Close()
	r18 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r18Code != 200 {
			w.WriteHeader(r18Code)
			return
		}
		switch {
		case strings.Contains(r.URL.Path, "dvd_id=SSIS-001/"):
			fmt.Fprint(w, `{"content_id":"ssis00001"}`)
		case strings.Contains(r.URL.Path, "combined="):
			fmt.Fprint(w, `{"title_ja":"日本語の題名","title_en":"English","release_date":"2021-02-19","maker_name_en":"S1","maker_name_ja":"エスワン ナンバーワンスタイル",
				"actresses":[{"name_kanji":"女優甲","name_romaji":"Joyu Ko"}],"categories":[{"name_en":"Solowork","name_ja":"単体作品"}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer r18.Close()

	c := NewClient(nil)
	c.R18, c.Gap = r18.URL, 0
	c.SetMetaTube(tube.URL+"/", "secret")
	terms := func(w Work) (s string) {
		for _, t := range w.Terms {
			s += t.Kind + ":" + t.Name + "/" + t.Alt + " "
		}
		return s
	}
	w, err := c.JAVByCode(ctx, "SSIS-001")
	if err != nil || !w.Full || w.Title != "日本語の題名" || w.AltTitle != "English" || w.Rating != 4.5 {
		t.Fatalf("%+v %v", w, err)
	}
	if s := terms(w); s != "tag:Solowork/単体作品 actor:Joyu Ko/女優甲 maker:S1/エスワン ナンバーワンスタイル tag:新しい札/ actor:女優乙/ " {
		t.Fatal(s)
	}
	if w, err = c.JAVByCode(ctx, "ABC-200"); err != nil || !w.Full || w.Title != "題名" || w.Released != "" || w.Rating != 0 || terms(w) != "maker:社/ " {
		t.Fatalf("only MetaTube knows it: %+v %v", w, err)
	}
	if w, err = c.JAVByCode(ctx, "NON-404"); !errors.Is(err, ErrNotFound) || !w.Full {
		t.Fatal(w, err)
	}
	if b, err := c.TubeCover(ctx, "SSIS-001"); err != nil || string(b) != "picture" {
		t.Fatal(err)
	}

	// The library: what was found, or not, before MetaTube was there is asked about once more.
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, n := range []string{"SSIS-001.mp4", "ABC-200.mp4", "NON-404.mp4", "SSIS-001 b.mp4", "NON-404 b.mp4"} {
		if _, err := d.Exec(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime) VALUES('m',?,'',?,0,'video',1,1)`, n, n); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{DB: d, C: c, Bus: &events.Bus{}}
	pass := func() {
		t.Helper()
		asked = nil
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second) // it must come to an end
		defer cancel()
		if _, err := s.pass(ctx); err != nil {
			t.Fatal(err)
		}
	}
	got := func() (s string) {
		rows, err := d.Query(`SELECT DISTINCT code||' '||state||' '||details||' '||rating FROM works ORDER BY code`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var x string
			rows.Scan(&x)
			s += x + "; "
		}
		return s
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	c.tubeAt = time.Time{}
	c.TubeUp(gone)
	if !c.TubeUp(ctx) {
		t.Fatal("somebody left, and it counts as gone")
	}
	c.tubeUp, c.tubeAt = false, time.Now()
	pass()
	if g := got(); g != "ABC-200 none 3 0.0; NON-404 none 3 0.0; SSIS-001 ok 3 0.0; " || len(asked) != 0 {
		t.Fatal(g, asked)
	}
	c.tubeAt = time.Time{}
	pass()
	want := "ABC-200 ok 4 0.0; NON-404 none 4 0.0; SSIS-001 ok 4 4.5; "
	if g := got(); g != want {
		t.Fatal(g)
	}
	pass()
	if len(asked) != 0 {
		t.Fatal("asked again:", asked)
	}
	// It fails in the middle: what is there stays, and the rest goes on without it.
	d.Exec(`UPDATE works SET details=3`)
	tubeCode = 502
	s.pass(ctx)
	if g := got(); !strings.Contains(g, "SSIS-001 ok 3 4.5") || c.TubeUp(ctx) {
		t.Fatal(g)
	}
	pass()
}

func TestSameCode(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{{"SSIS-001", "ssis00001", true}, {"SSIS-001", "SSIS-0011", false}, {"SSIS-001", "SIS-001", false}, {"", "", false}, {"FC2-PPV-1", "FC2-PPV-1", false}} {
		if sameCode(c.a, c.b) != c.same {
			t.Error(c)
		}
	}
}
