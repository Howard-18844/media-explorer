package metadata

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/db"
)

func TestRanking_ParseAndKeep(t *testing.T) {
	page, err := os.ReadFile("testdata/ranking.html")
	if err != nil {
		t.Fatal(err)
	}
	want := []Ranked{{"RJ01000001", "First & best", "Circle One"}, {"RJ123456", "Second work", ""}}
	if got := parseRanking(string(page)); !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}

	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	asked, broken := 0, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if broken {
			w.Write([]byte("<html>please confirm your age</html>"))
			return
		}
		w.Write(page)
	}))
	defer srv.Close()
	c := NewClient(nil)
	c.DLsite, c.Gap = srv.URL, 0
	s := &Service{DB: d, C: c}
	now := time.Now()
	count := func() (n int) {
		d.QueryRow(`SELECT COUNT(*) FROM ranking`).Scan(&n)
		return n
	}
	for range 2 { // the second time it is too soon to ask
		if err := s.rankingPass(context.Background(), now); err != nil {
			t.Fatal(err)
		}
	}
	if asked != 4 || count() != 8 {
		t.Fatalf("asked %d, kept %d", asked, count())
	}
	broken = true
	if err := s.rankingPass(context.Background(), now.Add(25*time.Hour)); err == nil || count() != 8 {
		t.Fatalf("a failure: %v, kept %d", err, count())
	}
}
