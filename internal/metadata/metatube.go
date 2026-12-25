package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// MetaTube is a program of its own (github.com/metatube-community) that asks
// some thirty shops and databases about a JAV code; its plugins for Jellyfin
// and Emby are only a door to it. When one runs beside the app, it is asked as
// well as r18.dev, which knows both names of a tag or an actress but not every
// title.

const (
	tubeTimeout = 100 * time.Second // it waits up to a minute for the slowest shop
	tubeCheck   = 10 * time.Minute
	tubeTries   = 3 // results of one search looked into

	// detailsTube is the details mark of a JAV work MetaTube was asked about.
	detailsTube = 4
)

var errTube = fmt.Errorf("%w (MetaTube)", ErrRefused)

// SetMetaTube says where MetaTube runs ("": nowhere). Before the first lookup.
func (c *Client) SetMetaTube(base, token string) {
	c.tube, c.tubeToken = strings.TrimRight(base, "/"), token
}

// TubeUp reports whether MetaTube is there and answers.
func (c *Client) TubeUp(ctx context.Context) bool {
	if c.tube == "" {
		return false
	}
	c.tubeMu.Lock()
	defer c.tubeMu.Unlock()
	if time.Since(c.tubeAt) < tubeCheck {
		return c.tubeUp
	}
	short, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	b, err := c.askTube(short, "/v1/providers", 1<<20)
	if ctx.Err() != nil { // whoever asked left: that says nothing about it
		return false
	}
	var in struct {
		Data struct {
			Movies map[string]string `json:"movie_providers"`
		} `json:"data"`
	}
	c.tubeUp = err == nil && json.Unmarshal(b, &in) == nil && len(in.Data.Movies) > 0
	c.tubeAt = time.Now()
	return c.tubeUp
}

// tubeSeen is what TubeUp last found, without asking.
func (c *Client) tubeSeen() bool {
	c.tubeMu.Lock()
	defer c.tubeMu.Unlock()
	return c.tubeUp
}

// tubeGone notes that it stopped answering, so that nobody waits for it again
// and again.
func (c *Client) tubeGone() {
	c.tubeMu.Lock()
	c.tubeUp, c.tubeAt = false, time.Now()
	c.tubeMu.Unlock()
}

func (c *Client) askTube(ctx context.Context, path string, most int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.tube+path, nil)
	if err != nil {
		return nil, errTube
	}
	req.Header.Set("User-Agent", userAgent)
	if c.tubeToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.tubeToken)
	}
	h := *c.Direct // it is in the same house: never through the proxy
	h.Timeout = tubeTimeout
	h.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := h.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errTube
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, ErrNotFound
	default:
		return nil, errTube
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, most+1))
	if err != nil || int64(len(b)) > most {
		return nil, errTube
	}
	return b, nil
}

type tubeHit struct {
	ID       string `json:"id"`
	Number   string `json:"number"`
	Provider string `json:"provider"`
}

type tubeMovie struct {
	Number   string   `json:"number"`
	Title    string   `json:"title"`
	Actors   []string `json:"actors"`
	Maker    string   `json:"maker"`
	Series   string   `json:"series"`
	Genres   []string `json:"genres"`
	Score    float64  `json:"score"` // out of five
	Released string   `json:"release_date"`
}

var codePartsRe = regexp.MustCompile(`^([A-Z]+)0*(\d+)$`)

// sameCode compares two codes however they are written: "ssis1", "SSIS-001".
func sameCode(a, b string) bool {
	plain := func(s string) string {
		s = strings.ToUpper(strings.NewReplacer("-", "", "_", "", " ", "").Replace(s))
		if m := codePartsRe.FindStringSubmatch(s); m != nil {
			return m[1] + "-" + m[2]
		}
		return ""
	}
	return plain(a) != "" && plain(a) == plain(b)
}

// tubeHits are the results that are this very code, the best first.
func (c *Client) tubeHits(ctx context.Context, code string) ([]tubeHit, error) {
	b, err := c.askTube(ctx, "/v1/movies/search?q="+url.QueryEscape(code)+"&provider=&fallback=true", maxAnswer)
	if err != nil {
		return nil, err
	}
	var in struct {
		Data []tubeHit `json:"data"`
	}
	if json.Unmarshal(b, &in) != nil {
		return nil, errTube
	}
	var out []tubeHit
	for _, h := range in.Data {
		if h.ID != "" && h.Provider != "" && sameCode(h.Number, code) && len(out) < tubeTries {
			out = append(out, h)
		}
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return out, nil
}

func (h tubeHit) path() string { return url.PathEscape(h.Provider) + "/" + url.PathEscape(h.ID) }

// eachHit tries the results in turn until one gives something. A shop that
// fails says nothing about MetaTube itself.
func (c *Client) eachHit(ctx context.Context, code string, use func(h tubeHit) error) error {
	hits, err := c.tubeHits(ctx, code)
	if err != nil {
		return err
	}
	for _, h := range hits {
		if err = use(h); err == nil || ctx.Err() != nil {
			return err
		}
	}
	return ErrNotFound
}

func (c *Client) tubeWork(ctx context.Context, code string) (w Work, err error) {
	err = c.eachHit(ctx, code, func(h tubeHit) error {
		b, err := c.askTube(ctx, "/v1/movies/"+h.path()+"?lazy=true", maxAnswer)
		if err != nil {
			return err
		}
		var in struct {
			Data tubeMovie `json:"data"`
		}
		if json.Unmarshal(b, &in) != nil || strings.TrimSpace(in.Data.Title) == "" || !sameCode(in.Data.Number, code) {
			return errTube
		}
		m := in.Data
		w = Work{Source: "r18", Code: code, Title: m.bare(code)}
		if d := day(m.Released); d > "1900" { // 0001-01-01: not known
			w.Released = d
		}
		if m.Score > 0 && m.Score <= 5 {
			w.Rating = m.Score
		}
		for _, g := range m.Genres {
			w.add(KindTag, g, "")
		}
		for _, a := range m.Actors {
			w.add(KindActor, a, "")
		}
		w.add(KindMaker, m.Maker, "")
		w.add(KindSeries, m.Series, "")
		return nil
	})
	return w, err
}

// bare is the title without the code some sites put before it.
func (m tubeMovie) bare(code string) string {
	t := strings.TrimSpace(m.Title)
	if first, rest, ok := strings.Cut(t, " "); ok && sameCode(first, code) && strings.TrimSpace(rest) != "" {
		return strings.TrimSpace(rest)
	}
	return t
}

// merge adds to w what o knows besides.
func (w *Work) merge(o Work) {
	if w.Title == "" || !isJapanese(w.Title) && isJapanese(o.Title) {
		if w.AltTitle == "" {
			w.AltTitle = w.Title
		}
		w.Title = o.Title
	}
	if w.Released == "" {
		w.Released = o.Released
	}
	if w.Rating == 0 {
		w.Rating = o.Rating
	}
	had := map[string]bool{}
	for _, t := range w.Terms {
		had[t.Kind] = true
		had[t.Kind+"\n"+strings.ToLower(t.Name)], had[t.Kind+"\n"+strings.ToLower(t.Alt)] = true, true
	}
	for _, t := range o.Terms {
		// One studio and one series: another spelling of it is not a second.
		if (t.Kind == KindMaker || t.Kind == KindSeries) && had[t.Kind] || had[t.Kind+"\n"+strings.ToLower(t.Name)] {
			continue
		}
		w.add(t.Kind, t.Name, t.Alt)
	}
}

func isJapanese(t string) bool {
	for _, r := range t {
		if r >= 0x3041 && r <= 0x30FA || r >= 0x4E00 && r <= 0x9FFF {
			return true
		}
	}
	return false
}

// JAVByCode loads a title by its code ("SSIS-001") from r18.dev and, when it
// runs, from MetaTube. Full in the work, also beside ErrNotFound, says that
// MetaTube was asked.
func (c *Client) JAVByCode(ctx context.Context, code string) (Work, error) {
	w, err := c.r18ByCode(ctx, code)
	if ctx.Err() != nil || !c.TubeUp(ctx) {
		return w, err
	}
	// Somebody who waits gets at least what r18.dev said.
	tctx, cancel := ctx, context.CancelFunc(func() {})
	if end, ok := ctx.Deadline(); ok {
		tctx, cancel = context.WithDeadline(ctx, end.Add(-5*time.Second))
	}
	defer cancel()
	m, merr := c.tubeWork(tctx, code)
	switch {
	case ctx.Err() != nil:
		return Work{}, ctx.Err()
	case tctx.Err() != nil:
		return w, err
	case errors.Is(merr, ErrRefused):
		c.tubeGone()
		return w, err
	case merr == nil && err == nil:
		w.merge(m)
	case merr == nil && errors.Is(err, ErrNotFound):
		w, err = m, nil
	case merr == nil: // r18.dev refuses now: its names are added another time
		return m, nil
	}
	w.Full = err == nil || errors.Is(err, ErrNotFound)
	return w, err
}

// TubeCover is the front of a title's box, as MetaTube cuts it out.
func (c *Client) TubeCover(ctx context.Context, code string) (b []byte, err error) {
	if !c.TubeUp(ctx) {
		return nil, errTube
	}
	err = c.eachHit(ctx, code, func(h tubeHit) error {
		b, err = c.askTube(ctx, "/v1/images/primary/"+h.path(), maxCover)
		return err
	})
	if errors.Is(err, ErrRefused) {
		c.tubeGone()
	}
	return b, err
}
