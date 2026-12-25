// Package jsubs looks for subtitles of JAV videos on the web by their code
// (SSIS-001): on Xunlei's shelf first, where people wrote most of them, then on
// subtitlecat.com, where most are translated by machine. Only the code is sent.
// Neither needs an account; when one asks for anything else (a check for bots, a
// pause), it is left alone.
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
	"sync"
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
	Base   string              // subtitlecat; "": the real one; tests replace it
	Xunlei string              // the same for Xunlei
	Gap    time.Duration       // between two requests; 0: three seconds, less: none
	Proxy  func() *url.URL     // nil: none
	Text   func([]byte) []byte // makes a file's letters UTF-8; nil: they are

	turn chan struct{}
	last time.Time

	mu   sync.Mutex
	rest time.Time // Xunlei refused: it is left alone until then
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

// entry is a page of subtitles.
type entry struct {
	u       *url.URL
	rank    int
	chinese bool // its Chinese is what was put there, not a translation of it
}

// entries lists the pages of a code, the ones people liked first.
func (s *Site) entries(ctx context.Context, code string) ([]entry, error) {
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
		e := entry{u: at, chinese: strings.Contains(row, "translated from Chinese")}
		if n := numRe.FindStringSubmatch(row); n != nil {
			e.rank, _ = strconv.Atoi(n[1])
			e.rank = min(e.rank, 100_000)
		}
		if strings.Contains(row, "Rated good") {
			e.rank += 1_000_000
		}
		list = append(list, e)
	}
	slices.SortStableFunc(list, func(a, b entry) int {
		if a.chinese != b.chinese {
			if a.chinese {
				return -1
			}
			return 1
		}
		return b.rank - a.rank
	})
	return list[:min(len(list), maxPages)], nil
}

// File is a subtitle file that was found.
type File struct {
	Lang   string
	Format string // srt or ass
	Body   []byte
	Poor   bool // translated by machine, or not Chinese: better ones may turn up
	Half   bool // Xunlei could not be asked; so too beside ErrNone
}

// Find is the best subtitles for a code that fit a video this long (ms, 0:
// not known). ErrNone when there are none.
func (s *Site) Find(ctx context.Context, code string, durationMs int64) (File, error) {
	var f File
	var good bool
	xerr := ErrRefused
	s.mu.Lock()
	rest := time.Now().Before(s.rest)
	s.mu.Unlock()
	if !rest {
		f, good, xerr = s.xunlei(ctx, code, durationMs)
		if errors.Is(xerr, ErrRefused) {
			s.mu.Lock()
			s.rest = time.Now().Add(time.Hour)
			s.mu.Unlock()
		}
	}
	if good || ctx.Err() != nil {
		return f, ctx.Err()
	}
	other, err := s.subtitlecat(ctx, code, durationMs)
	switch {
	case ctx.Err() != nil:
		return File{}, ctx.Err()
	case err == nil && (!other.Poor || xerr != nil):
		other.Half = errors.Is(xerr, ErrRefused)
		return other, nil
	case xerr == nil:
		return f, nil
	}
	return File{Half: errors.Is(xerr, ErrRefused)}, err
}

func (s *Site) subtitlecat(ctx context.Context, code string, durationMs int64) (File, error) {
	pages, err := s.entries(ctx, code)
	if err != nil {
		return File{}, err
	}
	type offer struct {
		lang    int
		u       *url.URL
		chinese bool
	}
	var offers []offer
	for _, p := range pages {
		b, err := s.get(ctx, p.u, maxPage)
		if errors.Is(err, errOdd) {
			continue
		}
		if err != nil {
			return File{}, err
		}
		for _, m := range fileRe.FindAllStringSubmatch(string(b), -1) {
			if l := slices.Index(langs, m[1]); l >= 0 {
				if u := s.inside(m[2], ".srt"); u != nil {
					offers = append(offers, offer{l, u, p.chinese && strings.HasPrefix(langs[l], "zh")})
				}
			}
		}
	}
	slices.SortStableFunc(offers, func(a, b offer) int {
		if a.chinese != b.chinese {
			if a.chinese {
				return -1
			}
			return 1
		}
		return a.lang - b.lang
	})
	for _, o := range offers[:min(len(offers), maxFiles)] {
		b, err := s.get(ctx, o.u, maxFile)
		if errors.Is(err, errOdd) {
			continue
		}
		if err != nil {
			return File{}, err
		}
		if fits(string(b), durationMs) {
			return File{Lang: langs[o.lang], Format: "srt", Body: b, Poor: !o.chinese || byMachine(string(b))}, nil
		}
	}
	return File{}, ErrNone
}

// fits reports whether a text is subtitles of a video this long.
func fits(text string, durationMs int64) bool {
	re := timeRe
	if strings.Contains(text, "[Events]") {
		re = assRe
	}
	all := re.FindAllStringSubmatch(text, -1)
	if len(all) < 10 {
		return false
	}
	var end int64
	for _, m := range all {
		var n [4]int64
		for i := range n {
			n[i], _ = strconv.ParseInt(m[i+1], 10, 64)
		}
		for range 3 - len(m[4]) { // .5 is half a second
			n[3] *= 10
		}
		end = max(end, ((n[0]*60+n[1])*60+n[2])*1000+n[3])
	}
	return lasts(end, durationMs)
}

// Name is what found subtitles are called.
func (f File) Name(code string) string { return fmt.Sprintf("%s.%s.%s", code, f.Lang, f.Format) }
