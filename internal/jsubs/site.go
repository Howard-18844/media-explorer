// Package jsubs looks for subtitles of JAV videos on subtitlecat.com by their
// code (SSIS-001). Only the code is sent. The site needs no account and lets
// programs in; when it asks for anything else (a check for bots, a pause), it
// is left alone.
package jsubs

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/metadata"
)

var (
	// ErrNone: the site has no subtitles that fit.
	ErrNone = errors.New("No subtitles were found for this video.")
	// ErrRefused: the site could not be asked now. It says nothing more, since
	// a cause may spell out the proxy's address.
	ErrRefused = errors.New("The subtitle site did not answer. Try again later.")
)

// errOdd: one page or file could not be read; the others may be.
var errOdd = errors.New("not readable")

const (
	defaultBase = "https://www.subtitlecat.com"
	userAgent   = "media-explorer/1.0"
	maxPage     = 2 << 20
	maxFile     = 2 << 20
	maxPages    = 4 // entries looked into for one video
	maxFiles    = 5 // files read for one video
)

// langs are the languages taken, the best first.
var langs = []string{"zh-TW", "zh-CN", "ja", "en"}

// Site asks for one thing at a time. NewSite makes one.
type Site struct {
	Base  string          // "": the real one; tests replace it
	Gap   time.Duration   // between two requests; 0: three seconds, less: none
	Proxy func() *url.URL // nil: none

	turn chan struct{}
	last time.Time
}

// NewSite is a Site ready to use.
func NewSite(proxy func() *url.URL) *Site {
	return &Site{Proxy: proxy, turn: make(chan struct{}, 1)}
}

func (s *Site) base() string {
	if s.Base == "" {
		return defaultBase
	}
	return s.Base
}

func (s *Site) get(ctx context.Context, u *url.URL, most int64) ([]byte, error) {
	select {
	case s.turn <- struct{}{}:
		defer func() { <-s.turn }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	gap := s.Gap
	if gap == 0 {
		gap = 3 * time.Second
	}
	if rest := gap - time.Since(s.last); rest > 0 {
		select {
		case <-time.After(rest):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	defer func() { s.last = time.Now() }()
	var proxy *url.URL
	if s.Proxy != nil {
		proxy = s.Proxy()
	}
	c := metadata.HTTPClient(proxy, 30*time.Second)
	defer c.CloseIdleConnections()
	left := false
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if r.URL.Host != u.Host || len(via) > 3 {
			left = true
			return errOdd
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, ErrRefused
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if left {
			return nil, errOdd
		}
		return nil, ErrRefused
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusUnauthorized:
		return nil, ErrRefused // it wants to be left alone
	default:
		return nil, errOdd
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, most+1))
	if err != nil || int64(len(b)) > most {
		return nil, errOdd
	}
	return b, nil
}

// inside is an address on the site's own shelf of subtitles, nil for any other.
func (s *Site) inside(href, ext string) *url.URL {
	base, err := url.Parse(s.base() + "/")
	if err != nil {
		return nil
	}
	u, err := base.Parse(html.UnescapeString(href))
	if err != nil || u.Scheme != base.Scheme || u.Host != base.Host || !strings.HasPrefix(u.Path, "/subs/") || !strings.HasSuffix(strings.ToLower(u.Path), ext) {
		return nil
	}
	return u
}

var (
	rowRe  = regexp.MustCompile(`(?s)<tr>.*?</tr>`)
	linkRe = regexp.MustCompile(`<a href="([^"]+)"[^>]*>([^<]*)</a>`)
	numRe  = regexp.MustCompile(`metric-value">(\d+)<span class="sub-table__metric-unit"> downloads`)
	fileRe = regexp.MustCompile(`<a id="download_([A-Za-z-]+)"[^>]*href="([^"]+)"`)
	codeRe = regexp.MustCompile(`^([A-Za-z]+)-0*(\d+)$`)
	timeRe = regexp.MustCompile(`-->\s*(\d{1,2}):(\d\d):(\d\d)[,.](\d{1,3})`)
)

// named matches names with exactly this code in them, however it is written.
func named(code string) *regexp.Regexp {
	m := codeRe.FindStringSubmatch(code)
	if m == nil {
		return nil
	}
	return regexp.MustCompile(`(?i)(?:^|[^a-z0-9])` + m[1] + `[-_ ]?0*` + m[2] + `(?:[^0-9]|$)`)
}

// entries lists the pages of a code, the ones people liked first.
func (s *Site) entries(ctx context.Context, code string) ([]*url.URL, error) {
	is := named(code)
	if is == nil {
		return nil, ErrNone
	}
	u, err := url.Parse(s.base() + "/index.php?search=" + url.QueryEscape(code))
	if err != nil {
		return nil, ErrRefused
	}
	b, err := s.get(ctx, u, maxPage)
	if errors.Is(err, errOdd) { // without the search there is nothing
		err = ErrRefused
	}
	if err != nil {
		return nil, err
	}
	if !strings.Contains(strings.ToLower(string(b)), "subtitle") { // some other page in its place
		return nil, ErrRefused
	}
	type entry struct {
		u    *url.URL
		rank int
	}
	var list []entry
	for _, row := range rowRe.FindAllString(string(b), -1) {
		m := linkRe.FindStringSubmatch(row)
		if m == nil || !is.MatchString(html.UnescapeString(m[2])) {
			continue
		}
		at := s.inside(m[1], ".html")
		if at == nil {
			continue
		}
		e := entry{u: at}
		if n := numRe.FindStringSubmatch(row); n != nil {
			e.rank, _ = strconv.Atoi(n[1])
			e.rank = min(e.rank, 100_000)
		}
		if strings.Contains(row, "Rated good") {
			e.rank += 1_000_000
		}
		list = append(list, e)
	}
	slices.SortStableFunc(list, func(a, b entry) int { return b.rank - a.rank })
	var out []*url.URL
	for _, e := range list[:min(len(list), maxPages)] {
		out = append(out, e.u)
	}
	return out, nil
}

// File is a subtitle file that was found.
type File struct {
	Lang string
	Body []byte
}

// Find is the best subtitles for a code that fit a video this long (ms, 0:
// not known). ErrNone when there are none.
func (s *Site) Find(ctx context.Context, code string, durationMs int64) (File, error) {
	pages, err := s.entries(ctx, code)
	if err != nil {
		return File{}, err
	}
	type offer struct {
		lang int
		u    *url.URL
	}
	var offers []offer
	for _, p := range pages {
		b, err := s.get(ctx, p, maxPage)
		if errors.Is(err, errOdd) {
			continue
		}
		if err != nil {
			return File{}, err
		}
		for _, m := range fileRe.FindAllStringSubmatch(string(b), -1) {
			if l := slices.Index(langs, m[1]); l >= 0 {
				if u := s.inside(m[2], ".srt"); u != nil {
					offers = append(offers, offer{l, u})
				}
			}
		}
	}
	slices.SortStableFunc(offers, func(a, b offer) int { return a.lang - b.lang })
	for _, o := range offers[:min(len(offers), maxFiles)] {
		b, err := s.get(ctx, o.u, maxFile)
		if errors.Is(err, errOdd) {
			continue
		}
		if err != nil {
			return File{}, err
		}
		if fits(string(b), durationMs) {
			return File{Lang: langs[o.lang], Body: b}, nil
		}
	}
	return File{}, ErrNone
}

// fits reports whether a text is subtitles of a video this long: those of one
// part of it, or of a longer cut, are out of step.
func fits(text string, durationMs int64) bool {
	all := timeRe.FindAllStringSubmatch(text, -1)
	if len(all) < 10 {
		return false
	}
	var end int64
	for _, m := range all {
		var n [4]int64
		for i := range n {
			n[i], _ = strconv.ParseInt(m[i+1], 10, 64)
		}
		end = max(end, ((n[0]*60+n[1])*60+n[2])*1000+n[3])
	}
	return durationMs <= 0 || end <= durationMs+60_000 && end >= durationMs*7/10
}

// Name is what found subtitles are called.
func (f File) Name(code string) string { return fmt.Sprintf("%s.%s.srt", code, f.Lang) }
