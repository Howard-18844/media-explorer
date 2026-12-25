package fileops

import (
	"strings"
	"testing"
)

func TestTextSubs_KeptThroughDeleteAndRestore(t *testing.T) {
	e := newEnv(t)
	e.write("M/a/film.mkv", "M/a/other.mkv")
	e.scan()
	if _, err := e.db.Exec(`UPDATE files SET text_subs=2 WHERE kind='video'`); err != nil {
		t.Fatal(err)
	}
	q := `SELECT rel || ' ' || COALESCE(text_subs,'?') FROM files WHERE is_dir=0 ORDER BY rel`
	before := strings.Join(e.strs(q), ",")
	r := e.ok(e.s.Delete(ctx, []string{"M/a"}))
	e.ok(e.s.Undo(ctx, r.Batch))
	if got := strings.Join(e.strs(q), ","); got != before || got != "a/film.mkv 2,a/other.mkv 2" {
		t.Fatalf("%s, was %s", got, before)
	}
}
