package subsearch

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/idle"
	"github.com/davidho/media-explorer/internal/subs"
)

func TestNorm(t *testing.T) {
	for a, b := range map[string]string{"學習": "学习", "コーヒー": "こーひー", "ＡＢＣ　１２": "abc 12", "Line\none": "line one"} {
		if Norm(a) != Norm(b) || len([]rune(Norm(a))) != len([]rune(a)) {
			t.Error(a, b, Norm(a), Norm(b))
		}
	}
}

func open(t testing.TB) *sql.DB {
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func TestTooLongIsLeftOut(t *testing.T) {
	d := open(t)
	x := &Indexer{DB: d}
	w := work{"r", "a.mp4", Source{Key: "a1", Version: "1"}}
	if err := x.store(context.Background(), w, []Track{{Key: "a1", Cues: make([]subs.Cue, maxLines+1)}}); err != nil {
		t.Fatal(err)
	}
	var texts, cues int
	d.QueryRow(`SELECT (SELECT COUNT(*) FROM sub_texts), (SELECT COUNT(*) FROM sub_cues)`).Scan(&texts, &cues)
	if texts != 1 || cues != 0 {
		t.Fatal(texts, cues)
	}
}

// ME_SPEED=1 go test -run Speed -v ./internal/subsearch: a million lines.
func TestSpeed(t *testing.T) {
	if os.Getenv("ME_SPEED") == "" {
		t.Skip("set ME_SPEED=1")
	}
	d := open(t)
	x := &Indexer{DB: d}
	size := func() int64 {
		var n int64
		d.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
		d.QueryRow(`SELECT page_count*page_size FROM pragma_page_count, pragma_page_size`).Scan(&n)
		return n
	}
	kana := []rune("あいうえおかきくけこさしすせそたちつてとなにぬねのはひふへほまみむめもやゆよらりるれろわをん")
	han := []rune("一二三四五六七八九十人大小上下中山川水火木金土日月年時間今何私君心愛夢空雨風花鳥雪星光影声音言葉話聞見行来食飲読書")
	english := []string{"the", "river", "under", "quiet", "stars", "morning", "coffee", "window", "letter", "harbour", "thank", "you", "very", "much"}
	line := func(i int) string {
		var s []rune
		switch i % 3 {
		case 0:
			for range 3 + rand.IntN(5) {
				s = append(s, []rune(english[rand.IntN(len(english))]+" ")...)
			}
		default:
			for range 8 + rand.IntN(18) {
				if rand.IntN(3) == 0 {
					s = append(s, han[rand.IntN(len(han))])
				} else {
					s = append(s, kana[rand.IntN(len(kana))])
				}
			}
		}
		return string(s)
	}
	const files, per = 2000, 500
	before := size()
	start := time.Now()
	for f := range files {
		rel := fmt.Sprintf("w/%d.mp3", f)
		if _, err := d.Exec(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime,has_embedded_art) VALUES('r',?,'w',?,0,'audio',1,1,0)`, rel, rel); err != nil {
			t.Fatal(err)
		}
		cues := make([]subs.Cue, per)
		for i := range cues {
			cues[i] = subs.Cue{Start: int64(i) * 3000, End: int64(i)*3000 + 2000, Text: line(i + f)}
		}
		if f == 1500 {
			cues[100].Text = "zyzzyva 龘龘 once"
		}
		if err := x.store(context.Background(), work{"r", rel, Source{Key: "a1", Version: "1"}}, []Track{{Key: "a1", Cues: cues}}); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("indexed %d lines in %v, %d bytes per 1000 lines", files*per, time.Since(start), (size()-before)*1000/(files*per))
	long := make([]subs.Cue, maxLines)
	for i := range long {
		long[i] = subs.Cue{Start: int64(i), End: int64(i) + 1, Text: line(i)}
	}
	at := time.Now()
	if err := x.store(context.Background(), work{"r", "w/0.mp3", Source{Key: "a2", Version: "1"}}, []Track{{Key: "a2", Cues: long}}); err != nil {
		t.Fatal(err)
	}
	t.Logf("the longest file kept (%d lines) took %v", maxLines, time.Since(at))
	for _, q := range []string{"zyzzyva", "龘龘", "龘", "coffee", "the", "th", "の", "あい", "雨", "君の", "thank you", "the zyzzyva", "qq", "coffee zzz", "あい うえ", "coffee zyzzyva"} {
		at := time.Now()
		_, total, more, err := Find(context.Background(), d, Query{Words: Words(q), Limit: 100})
		if err != nil {
			t.Fatal(q, err)
		}
		t.Logf("%q: %v, %d found, more %v", q, time.Since(at), total, more)
	}
}

// Long texts are written in batches; one cut off is not shown and is cleared.
func TestBatches(t *testing.T) {
	d := open(t)
	defer func(n int) { batchLines = n }(batchLines)
	batchLines = 3
	x := &Indexer{DB: d}
	ctx := context.Background()
	if _, err := d.Exec(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime,has_embedded_art) VALUES('r','a.mp3','','a.mp3',0,'audio',1,1,0)`); err != nil {
		t.Fatal(err)
	}
	cues := make([]subs.Cue, 8)
	for i := range cues {
		cues[i] = subs.Cue{Start: int64(i) * 1000, End: int64(i)*1000 + 500, Text: fmt.Sprintf("line%d", i)}
	}
	w := work{"r", "a.mp3", Source{Key: "a1", Version: "1"}}
	find := func(q string) []Hit {
		hits, _, _, err := Find(ctx, d, Query{Words: Words(q), Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		return hits
	}
	for range 2 { // and again in place of the first
		if err := x.store(ctx, w, []Track{{Key: "a1", Cues: cues}}); err != nil {
			t.Fatal(err)
		}
	}
	if h := find("line3"); len(h) != 1 || h[0].Before != "line2" || h[0].After != "line4" {
		t.Fatalf("across batches: %+v", h)
	}
	if _, err := d.Exec(`UPDATE sub_texts SET version=''`); err != nil {
		t.Fatal(err)
	}
	if h := find("line3"); len(h) != 0 {
		t.Fatal("half written shows", h)
	}
	if err := x.clear(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	d.QueryRow(`SELECT (SELECT COUNT(*) FROM sub_texts) + (SELECT COUNT(*) FROM sub_cues)`).Scan(&n)
	if n != 0 {
		t.Fatal("left", n)
	}
}

// Nothing is planned while the app is used; what takes too long waits longer each time.
func TestWaits(t *testing.T) {
	d := open(t)
	plans := 0
	gate := idle.New(time.Hour)
	x := &Indexer{DB: d, Idle: gate,
		Plan: func(context.Context) ([]Media, error) {
			plans++
			return []Media{{Root: "r", Rel: "v.mkv", Sources: []Source{{Key: "s", Version: "1"}}}}, nil
		},
		Read: func(context.Context, string, string, string) ([]Track, error) { return nil, ErrSlow }}
	gate.Touch()
	if _, err := x.Step(context.Background()); err != nil || plans != 0 {
		t.Fatal("planned during use", plans, err)
	}
	x.Idle = nil
	w := work{"r", "v.mkv", Source{Key: "s", Version: "1"}}
	for i, want := range []time.Duration{time.Hour, 2 * time.Hour} {
		x.planned = time.Time{}
		x.slow = map[work]retry{w: {wait: x.slow[w].wait}} // the wait is over
		if _, err := x.Step(context.Background()); err != nil || x.slow[w].wait != want {
			t.Fatal(i, x.slow[w].wait, err)
		}
	}
	x.planned = time.Time{}
	if _, err := x.Step(context.Background()); err != nil || len(x.queue) != 0 || len(x.Left()) != 0 {
		t.Fatal("tried too soon", x.queue, err)
	}
}
