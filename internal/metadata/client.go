package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Work is what a lookup found.
type Work struct {
	Source, Code    string
	Title, AltTitle string
	// The titles of its traditional and simplified Chinese editions, when
	// DLsite sells them.
	TitleZht, TitleZhs string
	Released           string // YYYY-MM-DD
	Rating             float64
	Terms              []Term
	Facts              *Facts // nil: not asked for, or not from DLsite
	Full               bool   // JAV: MetaTube was asked too
}

// Term is one tag or credit of a work.
type Term struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Alt  string `json:"alt,omitempty"`
}

// Term kinds.
const (
	KindTag      = "tag"
	KindActor    = "actor" // voice actor or actress
	KindMaker    = "maker" // circle or studio
	KindSeries   = "series"
	KindAuthor   = "author"
	KindScenario = "scenario"
	KindIllust   = "illust"
	KindMusic    = "music"
)

// Kinds is every kind of term.
var Kinds = []string{KindTag, KindActor, KindMaker, KindSeries, KindAuthor, KindScenario, KindIllust, KindMusic}

// credits are the kinds DLsite lists people under, in the order of its pages.
var credits = []struct{ key, kind string }{
	{"created_by", KindAuthor}, {"scenario_by", KindScenario}, {"illust_by", KindIllust}, {"voice_by", KindActor}, {"music_by", KindMusic},
}

var (
	// ErrNotFound: the site has no such work, or none that surely is it.
	ErrNotFound = errors.New("no matching work")
	// ErrRefused: the site did not let us in (blocked, busy or unreachable).
	ErrRefused = errors.New("the site refused the request")
)

const (
	userAgent  = "media-explorer/1.0"
	maxAnswer  = 4 << 20
	proxyStick = time.Hour // how long a site that refused us directly is asked through the proxy first
)

// Client asks the two sites, one request at a time with a pause in between.
// The proxy, when set, is always used for DLsite, which is then never asked
// directly, and for r18.dev when that cannot be reached or refuses a direct
// request.
type Client struct {
	Direct      *http.Client
	Gap         time.Duration
	DLsite, R18 string // base URLs; tests replace them
	Images      string // where DLsite keeps its covers

	proxy    atomic.Pointer[http.Client]
	mu       sync.Mutex
	last     time.Time
	viaProxy map[string]time.Time

	tube, tubeToken string // where MetaTube runs, "": nowhere
	tubeMu          sync.Mutex
	tubeUp          bool // it answered at tubeAt
	tubeAt          time.Time
}

// HTTPClient is a client that goes through p (nil: directly).
func HTTPClient(p *url.URL, timeout time.Duration) *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	if p != nil {
		t.Proxy = http.ProxyURL(p)
	}
	return &http.Client{Transport: t, Timeout: timeout}
}

// NewClient builds a client. proxy may be nil.
func NewClient(proxy *url.URL) *Client {
	c := &Client{Direct: HTTPClient(nil, 30*time.Second), Gap: 2 * time.Second, DLsite: "https://www.dlsite.com", R18: "https://r18.dev", Images: "https://img.dlsite.jp"}
	c.SetProxy(proxy)
	return c
}

// SetProxy changes the proxy (nil: none) while the client is in use.
func (c *Client) SetProxy(p *url.URL) {
	if p == nil {
		c.proxy.Store(nil)
		return
	}
	c.proxy.Store(HTTPClient(p, 30*time.Second))
}

// Proxy is the client that goes through the proxy, nil when there is none.
func (c *Client) Proxy() *http.Client { return c.proxy.Load() }

// get fetches u. Requests are spaced out, whoever asks.
func (c *Client) get(ctx context.Context, u string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	pu, err := url.Parse(u)
	if err != nil {
		return nil, err
	}
	px := c.Proxy()
	if px != nil && strings.HasPrefix(u, c.DLsite+"/") {
		return c.try(ctx, px, u)
	}
	first, second := c.Direct, px
	if px != nil && time.Now().Before(c.viaProxy[pu.Host]) {
		first, second = px, c.Direct
	}
	body, err := c.try(ctx, first, u)
	if second == nil || !errors.Is(err, ErrRefused) || errors.Is(err, errBusy) {
		return body, err
	}
	body, err2 := c.try(ctx, second, u)
	if errors.Is(err2, ErrRefused) {
		return nil, fmt.Errorf("%w; also %s", err, err2)
	}
	if c.viaProxy == nil {
		c.viaProxy = map[string]time.Time{}
	}
	if second == px {
		c.viaProxy[pu.Host] = time.Now().Add(proxyStick)
	} else {
		delete(c.viaProxy, pu.Host)
	}
	return body, err2
}

// errBusy is a request to slow down: going round it through the proxy would
// only make it worse.
var errBusy = errors.New("too many requests")

func (c *Client) try(ctx context.Context, h *http.Client, u string) ([]byte, error) {
	if wait := c.Gap - time.Since(c.last); wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	defer func() { c.last = time.Now() }()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := h.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// The error may spell out the proxy's address: keep only its kind.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("%w (%s: %v)", ErrRefused, via(h != c.Direct), err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
		b, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
		if err != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		} else if err != nil { // cut off half way: the site's trouble, not the end of the pass
			return nil, fmt.Errorf("%w (%s: answer cut off)", ErrRefused, via(h != c.Direct))
		}
		return b, nil
	case resp.StatusCode == http.StatusNotFound, resp.StatusCode == http.StatusGone:
		return nil, ErrNotFound
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, fmt.Errorf("%w (%w)", ErrRefused, errBusy)
	}
	return nil, fmt.Errorf("%w (%s: status %d)", ErrRefused, via(h != c.Direct), resp.StatusCode)
}

func via(proxy bool) string {
	if proxy {
		return "via proxy"
	}
	return "direct"
}

// ---- DLsite ----

type dlName struct {
	Name string `json:"name"`
}

type dlProduct struct {
	Workno   string          `json:"workno"`
	Name     string          `json:"work_name"`
	Type     string          `json:"work_type"`
	Maker    string          `json:"maker_name"`
	MakerEn  string          `json:"maker_name_en"`
	Series   string          `json:"series_name"`
	Released string          `json:"regist_date"`
	Stars    json.RawMessage `json:"rate_average_star"` // 0-50, a number or a string
	Genres   []struct {
		Name string          `json:"name"`
		ID   json.RawMessage `json:"id"`
	} `json:"genres"`
	TypeName string          `json:"work_type_string"`
	Thumb    json.RawMessage `json:"image_thumb"`
	Main     json.RawMessage `json:"image_main"` // these four as they may be: see media
	Samples  json.RawMessage `json:"image_samples"`
	Movies   json.RawMessage `json:"movies"`
	Trials   json.RawMessage `json:"trials"`
	Creators json.RawMessage `json:"creaters"` // an object, or [] when there are none
	Editions []struct {
		Workno string `json:"workno"`
		Lang   string `json:"lang"`
		Label  string `json:"label"`
	} `json:"language_editions"`
	Translation struct {
		Lang     string `json:"lang"`
		Original string `json:"original_workno"`
	} `json:"translation_info"`
	AgeCategory json.RawMessage `json:"age_category"`      // 1 all ages, 2 R-15, 3 adults only
	Votes       json.RawMessage `json:"rate_count_detail"` // {"5": 768, …}
	Site        string          `json:"site_id"`
	Options     json.RawMessage `json:"options"` // "SND#JPN#DLP#REV", its languages among them
}

func (c *Client) dlProduct(ctx context.Context, code, locale string) (dlProduct, error) {
	u := c.DLsite + "/maniax/api/=/product.json?workno=" + url.QueryEscape(code)
	if locale != "" {
		u += "&locale=" + locale
	}
	b, err := c.get(ctx, u)
	if err != nil {
		return dlProduct{}, err
	}
	var list []dlProduct
	if err := json.Unmarshal(b, &list); err != nil {
		return dlProduct{}, fmt.Errorf("%w (unexpected answer)", ErrRefused)
	}
	if len(list) == 0 || list[0].Workno == "" {
		return dlProduct{}, ErrNotFound
	}
	return list[0], nil
}

// ASMRByCode loads a DLsite work by its number.
func (c *Client) ASMRByCode(ctx context.Context, code string) (Work, error) {
	ja, err := c.dlProduct(ctx, code, "")
	if err != nil {
		return Work{}, err
	}
	w := Work{Source: "dlsite", Code: ja.Workno, Title: ja.Name, Released: day(ja.Released)}
	var stars float64
	if err := json.Unmarshal([]byte(strings.Trim(string(ja.Stars), `"`)), &stars); err == nil {
		w.Rating = stars / 10
	}
	if average, _ := ja.votes(); average > 0 {
		w.Rating = average
	}
	w.Facts = ja.facts()
	// The English answer only adds the other name of each tag.
	english := map[string]string{}
	if en, err := c.dlProduct(ctx, code, "en_US"); err == nil {
		for _, g := range en.Genres {
			english[string(g.ID)] = g.Name
		}
		if en.Name != ja.Name {
			w.AltTitle = en.Name
		}
	} else if !errors.Is(err, ErrNotFound) {
		// Saved without its English names the work would stay that way, and
		// be missed by every search for one: come back for it later.
		return Work{}, err
	}
	for _, g := range ja.Genres {
		name, alt := g.Name, ""
		if e := english[string(g.ID)]; e != "" && e != name {
			name, alt = e, name
		}
		w.add(KindTag, name, alt)
	}
	var people map[string][]dlName
	if json.Unmarshal(ja.Creators, &people) == nil {
		for _, c := range credits {
			for _, p := range people[c.key] {
				w.add(c.kind, p.Name, "")
			}
		}
	}
	w.add(KindMaker, ja.Maker, ja.MakerEn)
	w.add(KindSeries, ja.Series, "")
	if w.TitleZht, w.TitleZhs, err = c.chineseTitles(ctx, ja); err != nil {
		return Work{}, err
	}
	return w, nil
}

// chineseTitles reads the titles of a work's Chinese editions, each from the
// edition itself in its own language: asked in Japanese, DLsite gives the
// Japanese title for those too. An edition not sold here is left out.
func (c *Client) chineseTitles(ctx context.Context, p dlProduct) (zht, zhs string, err error) {
	codes := map[string]string{}
	for _, e := range p.Editions {
		codes[e.Lang] = e.Workno
	}
	if l := p.Translation.Lang; l == "CHI_HANT" || l == "CHI_HANS" {
		codes[l] = p.Workno // the work itself is one
	}
	for _, e := range []struct {
		lang, locale string
		dst          *string
	}{{"CHI_HANT", "zh_TW", &zht}, {"CHI_HANS", "zh_CN", &zhs}} {
		code := codes[e.lang]
		if code == "" {
			continue
		}
		ed, err := c.dlProduct(ctx, code, e.locale)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return "", "", err
		}
		if t := editionRe.ReplaceAllString(strings.TrimSpace(ed.Name), ""); isChinese(t) {
			*e.dst = strings.TrimSpace(t)
		}
	}
	return zht, zhs, nil
}

// editionRe is the note of which edition a title is ("【繁體中文版】").
var editionRe = regexp.MustCompile(`^\s*[【\[]\s*[^】\]]{0,6}中文版\s*[】\]]\s*`)

// isChinese reports whether a title is written in Chinese rather than
// Japanese: (almost) no kana among its characters.
func isChinese(t string) bool {
	var kana, han int
	for _, r := range t {
		switch {
		case r >= 0x3041 && r <= 0x3096, r >= 0x30A1 && r <= 0x30FA:
			kana++
		case r >= 0x4E00 && r <= 0x9FFF:
			han++
		}
	}
	return han > 0 && kana <= 2 && kana*10 < han
}

var (
	hitRe = regexp.MustCompile(`<a\b[^>]*product_id/([A-Z]{2}\d+)[^>]*>`)
	ttlRe = regexp.MustCompile(`\btitle="([^"]*)"`)
)

func parseHits(page string) []hit {
	var out []hit
	seen := map[string]bool{}
	for _, m := range hitRe.FindAllStringSubmatch(page, -1) {
		t := ttlRe.FindStringSubmatch(m[0])
		if t == nil || t[1] == "" || seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		out = append(out, hit{m[1], html.UnescapeString(t[1])})
	}
	return out
}

// ASMRByTitle finds the work a folder is named after. It answers ErrNotFound
// rather than guess.
func (c *Client) ASMRByTitle(ctx context.Context, name string) (Work, error) {
	q := Query(name)
	if q == "" {
		return Work{}, ErrNotFound
	}
	for _, site := range []string{"maniax", "home"} { // adult works, then all-ages ones
		page, err := c.dlSearch(ctx, site, q)
		if err != nil {
			return Work{}, err
		}
		if h, ok := bestHit(name, parseHits(page)); ok {
			return c.ASMRByCode(ctx, h.code)
		}
	}
	return Work{}, ErrNotFound
}

// ---- r18.dev ----

type r18Person struct {
	Kanji  string `json:"name_kanji"`
	Romaji string `json:"name_romaji"`
}

type r18Movie struct {
	ContentID  string      `json:"content_id"`
	TitleEn    string      `json:"title_en"`
	TitleJa    string      `json:"title_ja"`
	Released   string      `json:"release_date"`
	MakerEn    string      `json:"maker_name_en"`
	MakerJa    string      `json:"maker_name_ja"`
	SeriesEn   string      `json:"series_name_en"`
	SeriesJa   string      `json:"series_name_ja"`
	Actresses  []r18Person `json:"actresses"`
	Categories []struct {
		En string `json:"name_en"`
		Ja string `json:"name_ja"`
	} `json:"categories"`
}

// r18ByCode loads a title by its code from r18.dev.
func (c *Client) r18ByCode(ctx context.Context, code string) (Work, error) {
	base := c.R18 + "/videos/vod/movies/detail/-/"
	b, err := c.get(ctx, base+"dvd_id="+url.PathEscape(code)+"/json")
	if err != nil {
		return Work{}, err
	}
	var id struct {
		ContentID string `json:"content_id"`
	}
	if err := json.Unmarshal(b, &id); err != nil {
		return Work{}, fmt.Errorf("%w (unexpected answer)", ErrRefused)
	}
	if id.ContentID == "" {
		return Work{}, ErrNotFound
	}
	if b, err = c.get(ctx, base+"combined="+url.PathEscape(id.ContentID)+"/json"); err != nil {
		return Work{}, err
	}
	var m r18Movie
	if err := json.Unmarshal(b, &m); err != nil {
		return Work{}, fmt.Errorf("%w (unexpected answer)", ErrRefused)
	}
	w := Work{Source: "r18", Code: code, Title: m.TitleJa, AltTitle: m.TitleEn, Released: day(m.Released)}
	if w.Title == "" {
		w.Title, w.AltTitle = m.TitleEn, ""
	}
	if w.Title == "" {
		return Work{}, ErrNotFound
	}
	for _, g := range m.Categories {
		w.add2(KindTag, g.En, g.Ja)
	}
	for _, a := range m.Actresses {
		w.add2(KindActor, a.Romaji, a.Kanji)
	}
	w.add2(KindMaker, m.MakerEn, m.MakerJa)
	w.add2(KindSeries, m.SeriesEn, m.SeriesJa)
	return w, nil
}

// add appends a term, leaving out empty and repeated names.
func (w *Work) add(kind, name, alt string) {
	name, alt = strings.TrimSpace(name), strings.TrimSpace(alt)
	if name == "" {
		return
	}
	if alt == name {
		alt = ""
	}
	for _, t := range w.Terms {
		if t.Kind == kind && strings.EqualFold(t.Name, name) {
			return
		}
	}
	w.Terms = append(w.Terms, Term{kind, name, alt})
}

// add2 is add for a pair of names of which either may be missing.
func (w *Work) add2(kind, name, alt string) {
	if strings.TrimSpace(name) == "" {
		name, alt = alt, ""
	}
	w.add(kind, name, alt)
}

func day(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return ""
}
