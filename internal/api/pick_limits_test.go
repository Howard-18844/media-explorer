package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/recommend"
)

func TestPickAnswersAreBounded(t *testing.T) {
	long := strings.Repeat("あ", 201)
	ok := recommend.Answer{Q: "tags", A: long[:600], Tags: make([]string, 30)}
	if msg := badAnswers([]recommend.Answer{ok}); msg != "" {
		t.Error(msg)
	}
	for _, a := range [][]recommend.Answer{
		make([]recommend.Answer, 11), {{Q: long}}, {{A: long}}, {{Tags: []string{long}}}, {{Tags: make([]string, 31)}},
	} {
		if badAnswers(a) == "" {
			t.Errorf("allowed %v", len(a))
		}
	}
}

func TestPicksLogRotatesAndExportsBoth(t *testing.T) {
	defer func(n int64) { picksRotateAt = n }(picksRotateAt)
	picksRotateAt = 10
	e := newEnv(t)
	deps := e.deps
	deps.DataDir = t.TempDir()
	e.srv.Config.Handler = New(deps)
	c := e.login()
	s := &server{shared: &shared{}, Deps: deps}
	for _, v := range []string{"first-line", "second-line", "third-line"} {
		if err := s.logPick(v); err != nil {
			t.Fatal(err)
		}
	}
	code, got := c.text("/api/pick/export")
	if code != 200 || got != "\"second-line\"\n\"third-line\"\n" {
		t.Fatalf("%d %q", code, got)
	}
	if n, _ := os.ReadDir(filepath.Join(deps.DataDir, "feedback")); len(n) != 2 {
		t.Fatal("files:", len(n))
	}
}
