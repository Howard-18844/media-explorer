package dupes

import (
	"testing"

	"github.com/davidho/media-explorer/internal/config"
)

// One root inside another: a folder, or a file in it, seen through the other
// root is no second copy.
func TestWorks_NotItsOwnCopyAcrossRoots(t *testing.T) {
	for _, inner := range []string{"a/x", "a/x/RJ1"} {
		e := newEnv(t, config.Root{Name: "A", Path: "a"}, config.Root{Name: "B", Path: inner})
		e.write("a/x/RJ1/RJ1.mp3", "xxxx")
		e.scan.ScanAll(ctx)
		// The folder through A; through B the folder again, or its file.
		second := "RJ1"
		if inner == "a/x/RJ1" {
			second = "RJ1.mp3"
		}
		for _, w := range [][2]string{{"A", "x/RJ1"}, {"B", second}} {
			if _, err := e.db.Exec(`INSERT INTO works(root, rel, state, code, title, checked_at) VALUES(?,?,'ok','RJ1','T',1)`, w[0], w[1]); err != nil {
				t.Fatal(err)
			}
		}
		list, err := e.s.Works(ctx)
		if err != nil || len(list) != 0 {
			t.Fatalf("%s: %+v %v", inner, list, err)
		}
		r, err := e.s.Delete(ctx, []string{"A/x/RJ1"}, true, nil)
		if err != nil || len(r.Done) != 0 || !e.there("a/x/RJ1/RJ1.mp3") {
			t.Fatalf("%s deleted: %+v %v", inner, r, err)
		}
	}
}
