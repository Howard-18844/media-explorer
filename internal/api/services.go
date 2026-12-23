package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/metadata"
	"github.com/davidho/media-explorer/internal/services"
)

// Checker tells whether the proxy ("proxy") or a service works.
type Checker interface {
	Check(ctx context.Context, service string) (string, error)
}

// Translator turns names into traditional Chinese.
type Translator interface {
	Translate(ctx context.Context, names []string) ([]string, error)
}

func (s *server) registerServices(mux *http.ServeMux) {
	admin := func(h http.HandlerFunc) http.Handler { return s.Auth.RequireAdmin(h) }
	mux.Handle("GET /api/services", admin(s.getServices))
	mux.Handle("PUT /api/services", admin(s.putServices))
	mux.Handle("POST /api/services/check", admin(s.checkService))
	mux.Handle("POST /api/work/by-cover", s.adminOnly(s.workByCover))
	mux.HandleFunc("GET /api/work/guesses", s.workGuesses)
	mux.HandleFunc("POST /api/translate", s.translate)
}

type serviceView struct {
	Proxy struct {
		Host        string `json:"host"`
		Port        int    `json:"port"`
		User        string `json:"user"`
		HasPassword bool   `json:"hasPassword"`
		FromEnv     bool   `json:"fromEnv"` // the server's own proxy is in use
	} `json:"proxy"`
	NVIDIA struct {
		HasKey      bool   `json:"hasKey"`
		VisionModel string `json:"visionModel"`
		TextModel   string `json:"textModel"`
		Daily       int    `json:"daily"`
	} `json:"nvidia"`
	Gemini struct {
		HasKey bool   `json:"hasKey"`
		Model  string `json:"model"`
		Daily  int    `json:"daily"`
	} `json:"gemini"`
	Vision struct {
		HasKey  bool `json:"hasKey"`
		Monthly int  `json:"monthly"`
		Max     int  `json:"max"`
	} `json:"vision"`
	Usage []services.Usage `json:"usage"`
}

// getServices shows the settings without keys or the password.
func (s *server) getServices(w http.ResponseWriter, r *http.Request) {
	if s.Services == nil {
		writeErr(w, http.StatusConflict, metaOff)
		return
	}
	set := s.Services.Get()
	var v serviceView
	v.Proxy.Host, v.Proxy.Port, v.Proxy.User, v.Proxy.HasPassword = set.ProxyHost, set.ProxyPort, set.ProxyUser, set.ProxyPassword != ""
	v.Proxy.FromEnv = set.ProxyHost == "" && s.Services.EnvProxy != nil
	v.NVIDIA.HasKey, v.NVIDIA.VisionModel, v.NVIDIA.TextModel, v.NVIDIA.Daily = set.NVIDIAKey != "", set.NVIDIAVisionModel, set.NVIDIATextModel, set.NVIDIADaily
	v.Gemini.HasKey, v.Gemini.Model, v.Gemini.Daily = set.GeminiKey != "", set.GeminiModel, set.GeminiDaily
	v.Vision.HasKey, v.Vision.Monthly, v.Vision.Max = set.VisionKey != "", set.VisionMonthly, services.MaxVisionMonth
	u, err := s.Services.Usages()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	v.Usage = u
	writeJSON(w, http.StatusOK, v)
}

func (s *server) putServices(w http.ResponseWriter, r *http.Request) {
	if s.Services == nil {
		writeErr(w, http.StatusConflict, metaOff)
		return
	}
	var c services.Change
	if !decodeBody(w, r, &c, true) {
		return
	}
	for _, v := range []*string{c.ProxyHost, c.ProxyUser, c.ProxyPassword, c.NVIDIAKey, c.GeminiKey, c.VisionKey, c.NVIDIAVisionModel, c.NVIDIATextModel, c.GeminiModel} {
		if v != nil && (len(*v) > 500 || strings.ContainsAny(*v, "\r\n\x00")) {
			writeErr(w, http.StatusBadRequest, "a value is too long or has line breaks")
			return
		}
	}
	before := s.Services.Get()
	if err := s.Services.Save(c); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	after := s.Services.Get()
	// A service set up (or the proxy changed): folders no lookup settled get
	// another search by picture. What services said before is kept.
	added := (before.NVIDIAKey == "" && after.NVIDIAKey != "") || (before.GeminiKey == "" && after.GeminiKey != "") ||
		(before.VisionKey == "" && after.VisionKey != "") || before.ProxyHost != after.ProxyHost
	if added && s.Meta != nil {
		if err := s.Meta.AgainByCover(); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
	}
	if s.Subs != nil {
		s.Subs.Resume() // a new key or model: no need to sit out a rest
	}
	s.getServices(w, r)
}

// checkService tries the proxy or a service with the saved settings.
func (s *server) checkService(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Service string `json:"service"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if s.Checker == nil {
		writeErr(w, http.StatusConflict, metaOff)
		return
	}
	switch in.Service {
	case "proxy", services.NVIDIA, services.Gemini, services.Vision:
	default:
		writeErr(w, http.StatusBadRequest, "unknown service")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	detail, err := s.Checker.Check(ctx, in.Service)
	out := map[string]any{"ok": err == nil, "detail": detail, "at": time.Now().UnixMilli()}
	if err != nil {
		msg := err.Error()
		switch {
		case errors.Is(err, services.ErrNoKey):
			msg = "no key is saved"
		case errors.Is(err, services.ErrNoProxy) && s.Services != nil && s.Services.ProxySet():
			msg = "the saved proxy address is not valid"
		case errors.Is(err, services.ErrNoProxy):
			msg = "Google's services are only used through the proxy: set and save it first"
		case errors.Is(err, context.DeadlineExceeded):
			msg = "no answer in time"
		}
		out["detail"] = msg
	}
	writeJSON(w, http.StatusOK, out)
}

// coverLinks makes the covers of results addresses of this server.
func coverLinks(list []metadata.Scored) []metadata.Scored {
	for i := range list {
		if c := list[i].Cover; c != "" && !strings.HasPrefix(c, "/api/") {
			list[i].Cover = "/api/work/cover?p=" + url.QueryEscape(c)
		}
	}
	return list
}

// workByCover searches for the work a folder is by its name and picture now.
func (s *server) workByCover(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if s.Meta == nil {
		writeErr(w, http.StatusConflict, metaOff)
		return
	}
	root, row, code, msg := s.resolveEntry(in.Path)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	if !row.IsDir {
		writeErr(w, http.StatusBadRequest, "only a folder has a picture to search with")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	res, err := s.Meta.SearchByCover(ctx, root.Name, row.Rel, row.Name)
	switch {
	case errors.Is(err, metadata.ErrNotFound):
		writeErr(w, http.StatusNotFound, "this folder has no folder.jpg or cover.jpg to search with")
		return
	case errors.Is(err, metadata.ErrUnreadable):
		writeErr(w, http.StatusUnprocessableEntity, "the folder's picture can't be read (it may be a WebP or damaged)")
		return
	case errors.Is(err, metadata.ErrRefused), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusBadGateway, siteRefused)
		return
	case err != nil:
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	if res.Match != nil {
		m := coverLinks([]metadata.Scored{*res.Match})[0]
		res.Match = &m
	}
	res.Guesses = coverLinks(res.Guesses)
	writeJSON(w, http.StatusOK, res)
}

// workGuesses lists the works a folder may be, from its last search by
// picture.
func (s *server) workGuesses(w http.ResponseWriter, r *http.Request) {
	if s.Meta == nil {
		writeJSON(w, http.StatusOK, map[string]any{"guesses": []metadata.Scored{}})
		return
	}
	root, row, code, msg := s.resolveEntry(r.URL.Query().Get("path"))
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	g, err := s.Meta.Guesses(root.Name, row.Rel)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"guesses": coverLinks(g), "hasPicture": row.IsDir && s.Meta.HasPicture(root.Name, row.Rel)})
}

const (
	maxTranslate   = 200 // names in one call to this server
	translateBatch = 40  // names in one request to the service
	maxNameLen     = 300
)

// hasKana reports whether a name is (partly) Japanese: Chinese names and
// codes need no translation.
func hasKana(s string) bool {
	for _, r := range s {
		if r >= 0x3041 && r <= 0x3096 || r >= 0x30A1 && r <= 0x30FA {
			return true
		}
	}
	return false
}

// translate answers the traditional Chinese of each name that has one.
// Each name is sent to the service once, ever: what came back is kept.
// ?only=saved answers from what is kept without sending anything.
func (s *server) translate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Names []string `json:"names"`
		Saved bool     `json:"saved"` // only what was translated before
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if len(in.Names) > maxTranslate {
		writeErr(w, http.StatusBadRequest, "too many names at once")
		return
	}
	out := map[string]string{}
	var want []string
	seen := map[string]bool{}
	for _, n := range in.Names {
		if seen[n] || !hasKana(n) || utf8.RuneCountInString(n) > maxNameLen {
			continue
		}
		seen[n] = true
		want = append(want, n)
	}
	want, err := s.savedTranslations(r.Context(), want, out)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	var problem string
	if len(want) > 0 && !in.Saved {
		if s.Translator == nil || s.Services == nil || s.Services.Key(services.NVIDIA) == "" {
			problem = "set an NVIDIA API key in Settings to translate"
		} else {
			for i := 0; i < len(want) && problem == ""; i += translateBatch {
				if problem, err = s.translateBatch(r.Context(), want[i:min(i+translateBatch, len(want))], out); err != nil {
					writeErr(w, http.StatusInternalServerError, "internal error")
					return
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"names": out, "problem": problem})
}

const (
	trLang      = "zh-Hant"
	trFailedFor = 7 * 24 * time.Hour // a name whose translation came back unusable is not sent again for this long
)

// savedTranslations puts what is kept for names into out, and returns the
// names still to send. A name that failed lately is neither.
func (s *server) savedTranslations(ctx context.Context, names []string, out map[string]string) ([]string, error) {
	var left []string
	failed := time.Now().Add(-trFailedFor).UnixMilli()
	for _, n := range names {
		var t string
		var at int64
		err := s.Store.DB.QueryRowContext(ctx, `SELECT text, at FROM translations WHERE source=? AND lang=?`, n, trLang).Scan(&t, &at)
		switch {
		case err == nil && t != "":
			out[n] = t
		case err == nil && at > failed:
		case err == nil, errors.Is(err, sql.ErrNoRows):
			left = append(left, n)
		default:
			return nil, err
		}
	}
	return left, nil
}

// translateBatch sends one batch, one batch at a time across all calls, so a
// name is never sent twice; what another call kept meanwhile is not sent.
func (s *server) translateBatch(ctx context.Context, part []string, out map[string]string) (problem string, err error) {
	s.trMu.Lock()
	defer s.trMu.Unlock()
	if part, err = s.savedTranslations(ctx, part, out); err != nil || len(part) == 0 {
		return "", err
	}
	tctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	got, terr := s.Translator.Translate(tctx, part)
	cancel()
	if terr == nil && len(got) != len(part) {
		terr = metadata.ErrBlocked
	}
	keep := func(n, t string) error {
		_, err := s.Store.DB.Exec(`INSERT OR REPLACE INTO translations(source, lang, text, at) VALUES(?,?,?,?)`, n, trLang, t, time.Now().UnixMilli())
		return err
	}
	switch {
	case errors.Is(terr, metadata.ErrBlocked):
		// Unusable answer: kept as a failure, so these are not sent again and again.
		for _, n := range part {
			if err := keep(n, ""); err != nil {
				return "", err
			}
		}
		return "some names could not be translated; they are tried again in a week", nil
	case errors.Is(terr, services.ErrLimit):
		return "the NVIDIA allowance is used up for now; names translated before still show", nil
	case terr != nil:
		return terr.Error(), nil
	}
	for j, n := range part {
		t := strings.TrimSpace(got[j])
		if utf8.RuneCountInString(t) > 3*maxNameLen {
			t = ""
		}
		if err := keep(n, t); err != nil {
			return "", err
		}
		if t != "" {
			out[n] = t
		}
	}
	return "", nil
}
