package lyrics

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClient(t *testing.T) {
	answer := func(w http.ResponseWriter) {}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { answer(w) }))
	defer srv.Close()
	c := &Client{Base: srv.URL}
	ctx := context.Background()

	answer = func(w http.ResponseWriter) { w.WriteHeader(404) }
	if got, err := c.Search(ctx, nil, "a"); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	if _, err := c.Get(ctx, nil, 1); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"junk": "<html>", "too big": "[" + strings.Repeat(" ", maxAnswer) + "]"} {
		answer = func(w http.ResponseWriter) { io.WriteString(w, body) }
		if _, err := c.Search(ctx, nil, "a"); !errors.Is(err, ErrUnreachable) {
			t.Error(name, err)
		}
	}
}

func TestBackoff(t *testing.T) {
	for in, want := range map[string]time.Duration{"5": 5 * time.Second, "": defaultBackoff, "x": defaultBackoff, "999999999999": maxBackoff} {
		if got := backoff(in); got != want {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}
