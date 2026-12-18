package api

import (
	"context"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/davidho/media-explorer/internal/services"
)

// fakeTranslator answers "zh:" + each name and remembers what it was sent.
type fakeTranslator struct {
	mu   sync.Mutex
	sent [][]string
}

func (f *fakeTranslator) Translate(_ context.Context, names []string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, append([]string(nil), names...))
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = "zh:" + n
	}
	return out, nil
}

// withServices rebuilds the server with a services store (key set when
// nvidiaKey is not empty) and tr, and points c at it.
func (e *env) withServices(c *client, nvidiaKey string, tr Translator) *services.Store {
	e.t.Helper()
	st := &services.Store{DB: e.db}
	if err := st.Load(); err != nil {
		e.t.Fatal(err)
	}
	if nvidiaKey != "" {
		if err := st.Save(services.Change{NVIDIAKey: &nvidiaKey}); err != nil {
			e.t.Fatal(err)
		}
	}
	e.deps.Services = st
	if tr != nil {
		e.deps.Translator = tr
	}
	srv := httptest.NewServer(New(e.deps))
	e.t.Cleanup(srv.Close)
	c.base = srv.URL
	return st
}

type translateResp struct {
	Names   map[string]string
	Problem string
}

func TestTranslate_CachedFirstSendsOnlyNewKana(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	tr := &fakeTranslator{}
	e.withServices(c, "nvapi-secret", tr)
	if _, err := e.db.Exec(`INSERT INTO translations(source, lang, text, at) VALUES('ささやき','zh-Hant','耳語',1)`); err != nil {
		t.Fatal(err)
	}

	// Only what was kept: the translator is not called.
	var r translateResp
	if code := c.decode("POST", "/api/translate", `{"names":["ささやき"]}`, &r); code != 200 {
		t.Fatal(code)
	}
	if !reflect.DeepEqual(r.Names, map[string]string{"ささやき": "耳語"}) || r.Problem != "" || len(tr.sent) != 0 {
		t.Fatalf("cached: %+v, sent %v", r, tr.sent)
	}

	// Chinese names, codes and Latin text have no kana and are never sent.
	body := `{"names":["ささやき","圖書館","RJ01394299","hello","耳かきボイス","耳かきボイス","おやすみ"]}`
	if code := c.decode("POST", "/api/translate", body, &r); code != 200 {
		t.Fatal(code)
	}
	if len(tr.sent) != 1 {
		t.Fatalf("calls: %v", tr.sent)
	}
	got := append([]string(nil), tr.sent[0]...)
	sort.Strings(got)
	if want := []string{"おやすみ", "耳かきボイス"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
	want := map[string]string{"ささやき": "耳語", "耳かきボイス": "zh:耳かきボイス", "おやすみ": "zh:おやすみ"}
	if !reflect.DeepEqual(r.Names, want) || r.Problem != "" {
		t.Fatalf("got %+v", r)
	}
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM translations WHERE lang='zh-Hant'`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("kept %d, %v", n, err)
	}

	// Asked again: all from what was kept, nothing sent.
	if code := c.decode("POST", "/api/translate", body, &r); code != 200 || !reflect.DeepEqual(r.Names, want) || len(tr.sent) != 1 {
		t.Fatalf("again: %d %+v, sent %v", code, r, tr.sent)
	}
}

func TestTranslate_NoKeySendsNothing(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	tr := &fakeTranslator{}
	e.withServices(c, "", tr)
	var r translateResp
	if code := c.decode("POST", "/api/translate", `{"names":["おやすみ"]}`, &r); code != 200 {
		t.Fatal(code)
	}
	if len(r.Names) != 0 || !strings.Contains(r.Problem, "NVIDIA") || len(tr.sent) != 0 {
		t.Fatalf("got %+v, sent %v", r, tr.sent)
	}
	// saved=true never asks for a key.
	if code := c.decode("POST", "/api/translate", `{"names":["おやすみ"],"saved":true}`, &r); code != 200 || r.Problem != "" || len(tr.sent) != 0 {
		t.Fatalf("saved only: %d %+v", code, r)
	}
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM translations`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("kept %d, %v", n, err)
	}
}

func TestServices_SecretsNeverShownAndAdminOnly(t *testing.T) {
	e := newEnv(t)
	admin := e.login()
	st := e.withServices(admin, "", nil)
	secrets := []string{"nvapi-SECRET1", "gemini-SECRET2", "vision-SECRET3", "proxy-SECRET4"}
	host, port, user := "10.0.0.1", 8080, "proxyuser"
	if err := st.Save(services.Change{NVIDIAKey: &secrets[0], GeminiKey: &secrets[1], VisionKey: &secrets[2],
		ProxyHost: &host, ProxyPort: &port, ProxyUser: &user, ProxyPassword: &secrets[3]}); err != nil {
		t.Fatal(err)
	}
	code, b := admin.body("GET", "/api/services", "")
	if code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	for _, s := range secrets {
		if strings.Contains(b, s) || strings.Contains(b, "SECRET") {
			t.Fatalf("a secret is shown: %s", b)
		}
	}
	for _, s := range []string{`"hasKey":true`, `"hasPassword":true`, `"user":"proxyuser"`, `"host":"10.0.0.1"`} {
		if !strings.Contains(b, s) {
			t.Errorf("missing %s in %s", s, b)
		}
	}
	// A save answers the same view, without secrets.
	code, b = admin.body("PUT", "/api/services", `{"geminiKey":"gemini-SECRET5"}`)
	if code != 200 || strings.Contains(b, "SECRET") {
		t.Fatalf("put: %d %s", code, b)
	}

	bob := e.user("bob")
	bob.base = admin.base
	for _, rq := range [][3]string{
		{"GET", "/api/services", ""},
		{"PUT", "/api/services", `{"nvidiaKey":"x"}`},
	} {
		code, b := bob.body(rq[0], rq[1], rq[2])
		if code != 403 || !strings.Contains(b, `"error":"admin"`) || strings.Contains(b, "SECRET") {
			t.Fatalf("%s %s: %d %s", rq[0], rq[1], code, b)
		}
	}
	if st.Get().NVIDIAKey != secrets[0] {
		t.Fatal("a non-admin changed a key")
	}
}

type shortTranslator struct{ calls int }

func (s *shortTranslator) Translate(context.Context, []string) ([]string, error) {
	s.calls++
	return []string{"only one"}, nil
}

func TestTranslate_UnusableAnswerIsNotSentAgain(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	tr := &shortTranslator{}
	e.withServices(c, "nvapi-secret", tr)
	for i := 0; i < 2; i++ {
		var r translateResp
		if code := c.decode("POST", "/api/translate", `{"names":["おやすみ","こんにちは"]}`, &r); code != 200 || len(r.Names) != 0 {
			t.Fatalf("code %d %+v", code, r)
		}
	}
	if tr.calls != 1 {
		t.Fatalf("sent %d times", tr.calls)
	}
}
