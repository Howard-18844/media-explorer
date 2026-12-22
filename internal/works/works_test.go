package works

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/db"
)

func open(t *testing.T) *sql.DB {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func exec(t *testing.T, d *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := d.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

func file(t *testing.T, d *sql.DB, rel, kind string, ms int64) {
	t.Helper()
	i := strings.LastIndexByte(rel, '/')
	exec(t, d, `INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,duration_ms) VALUES('m',?,?,?,?,?,?)`, rel, rel[:max(i, 0)], rel[i+1:], kind == "dir", kind, ms)
}

// work adds a folder that is a work; terms are "kind:name".
func work(t *testing.T, d *sql.DB, rel, code string, terms ...string) {
	t.Helper()
	file(t, d, rel, "dir", 0)
	exec(t, d, `INSERT INTO works(root, rel, state, source, code, title, checked_at) VALUES('m',?,'ok','dlsite',?,?,1)`, rel, code, rel)
	for i, s := range terms {
		kind, name, _ := strings.Cut(s, ":")
		exec(t, d, `INSERT INTO work_terms(root, rel, kind, name, pos) VALUES('m',?,?,?,?)`, rel, kind, name, i)
	}
}

func TestPlayTimes_CopiesCountOnce(t *testing.T) {
	d := open(t)
	work(t, d, "W", "RJ1")
	file(t, d, "W/mp3/01 a.mp3", "audio", 60_050)
	file(t, d, "W/wav/01 A.wav", "audio", 60_000)
	file(t, d, "W/mp3/02 b.mp3", "audio", 30_000)
	file(t, d, "W/bonus/02 b.mp3", "audio", 90_000) // the same name, another track
	file(t, d, "W/cover.mp4", "video", 5_000)
	file(t, d, "W/.x/03.mp3", "audio", 5_000)
	file(t, d, "W/new.mp3", "audio", 0) // not read yet
	file(t, d, "W2/01.mp3", "audio", 7_000)
	got, err := PlayTimes(d, Pairs(Key{"m", "W"}, Key{"m", "W2"}))
	if err != nil || len(got) != 1 || got[Key{"m", "W"}] != 180_050 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestEditions(t *testing.T) {
	d := open(t)
	work(t, d, "ja", "RJ1")
	work(t, d, "zh", "RJ4")
	work(t, d, "zh copy", "RJ4")
	exec(t, d, `INSERT INTO works(root, rel, state, code, checked_at) VALUES('m','gone','ok','RJ3',1)`) // no longer there
	exec(t, d, `INSERT INTO work_editions(root, code, lang, label, pos) VALUES
		('RJ1','RJ1','JPN','日本語',0), ('RJ1','RJ2','CHI_HANT','繁体中文',1), ('RJ1','RJ3','KO_KR','韓国語',2), ('RJ1','RJ4','CHI_HANT','',3), ('RJ9','RJ9','JPN','',0)`)
	l, err := Editions(d, "RJ1")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range l {
		got = append(got, e.Code+strings.Repeat("+", len(e.Copies)))
	}
	if s := strings.Join(got, " "); s != "RJ1+ RJ3 RJ4++" {
		t.Errorf("got %s", s)
	}
	for _, c := range []string{"RJ9", "RJ404"} {
		if l, err := Editions(d, c); l != nil || err != nil {
			t.Errorf("%s: %v %v", c, l, err)
		}
	}
}

func TestSimilar(t *testing.T) {
	d := open(t)
	work(t, d, "me", "RJ1", "actor:Aoi", "maker:North", "series:Tales", "tag:Rain", "tag:Common")
	work(t, d, "copy of me", "RJ1", "actor:Aoi")
	work(t, d, "my translation", "RJ2", "actor:Aoi", "series:Tales")
	work(t, d, "same voice", "RJ3", "actor:aoi", "tag:Common")
	work(t, d, "same series", "RJ4", "series:Tales", "maker:North")
	work(t, d, "tag only", "RJ5", "tag:Rain")
	work(t, d, "common only", "RJ6", "tag:Common")
	work(t, d, "common too", "RJ7", "tag:Common")
	work(t, d, "other", "RJ8", "tag:Else")
	work(t, d, "same voice, second copy", "RJ3", "actor:Aoi", "tag:Common")
	exec(t, d, `INSERT INTO works(root, rel, state, code, checked_at) VALUES('m','gone','ok','RJ99',1)`)
	exec(t, d, `INSERT INTO work_terms(root, rel, kind, name) VALUES('m','gone','series','Tales')`)
	exec(t, d, `INSERT INTO work_editions(root, code) VALUES('RJ1','RJ1'), ('RJ1','RJ2')`)
	l, err := Similar(d, Key{"m", "me"}, 10, nil, func(k Key) bool { return k.Rel == "same voice, second copy" })
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range l {
		got = append(got, m.Rel)
	}
	if s := strings.Join(got, " | "); s != "same series | same voice, second copy | tag only | common only | common too" {
		t.Errorf("got %s", s)
	}
	if w := l[0].Why; len(w) != 2 || w[0].Kind != "series" || w[1].Kind != "maker" {
		t.Errorf("why %+v", w)
	}
	if l, _ := Similar(d, Key{"m", "me"}, 2, nil, nil); len(l) != 2 || l[1].Rel != "same voice" {
		t.Errorf("limit: %+v", l)
	}
	if l, err := Similar(d, Key{"m", "none"}, 5, nil, nil); len(l) != 0 || err != nil {
		t.Errorf("nothing known: %v %v", l, err)
	}
}
