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
	"sort"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// Found is one result of a search, for the user to pick from.
type Found struct {
	Source string `json:"source"`
	Code   string `json:"code"`
	Title  string `json:"title"`
	Maker  string `json:"maker,omitempty"`
	Type   string `json:"type,omitempty"`  // "ボイス・ASMR", "マンガ", …
	Cover  string `json:"cover,omitempty"` // a path for Client.Cover
}

var (
	// A text that is a JAV code and nothing else.
	javOnlyRe = regexp.MustCompile(`(?i)^[a-z]{2,6}-?\d{3,5}$`)

	itemRe  = regexp.MustCompile(`data-list_item_product_id="[A-Z]{2}\d+"`)
	makerRe = regexp.MustCompile(`class="maker_name"[^>]*>\s*<a\b[^>]*>([^<]*)</a>`)
	typeRe  = regexp.MustCompile(`class="work_category[^"]*"[^>]*>\s*<a\b[^>]*>([^<]*)</a>`)
	thumbRe = regexp.MustCompile(`//img\.dlsite\.jp(/resize/[\w/-]+\.jpg)`)
	coverRe = regexp.MustCompile(`^/(?:resize|modpub)/[\w/-]+\.(?:jpg|png|webp)$`)
)

// Find lists the works a text could mean: the one with that code, or what
// DLsite finds for it, sound works first.
func (c *Client) Find(ctx context.Context, text string) ([]Found, error) {
	text = strings.TrimSpace(norm.NFC.String(text))
	if code := LooseASMRCode(text); code != "" {
		f, err := c.foundByCode(ctx, code)
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return []Found{f}, nil
	}
	if javOnlyRe.MatchString(norm.NFKC.String(text)) {
		if code := JAVCode(text, true); code != "" {
			w, err := c.JAVByCode(ctx, code)
			if err == nil {
				f := Found{Source: "r18", Code: w.Code, Title: w.Title}
				for _, t := range w.Terms {
					if t.Kind == KindMaker {
						f.Maker = t.Name
					}
				}
				return []Found{f}, nil
			}
			if !errors.Is(err, ErrNotFound) {
				return nil, err
			}
		}
	}
	// As typed; then, for a folder's name, only the part that is the title.
	texts := []string{text}
	if q := Query(text); q != "" && q != text {
		texts = append(texts, q)
	}
	for _, q := range texts {
		for _, site := range []string{"maniax", "home"} {
			page, err := c.dlSearch(ctx, site, q)
			if err != nil {
				return nil, err
			}
			if list := parseFound(page); len(list) > 0 {
				return list, nil
			}
		}
	}
	return nil, nil
}

// parseFound reads the results off a search page.
func parseFound(page string) []Found {
	var out []Found
	sound := map[string]bool{}
	first := func(re *regexp.Regexp, s string) string {
		if m := re.FindStringSubmatch(s); m != nil {
			return strings.TrimSpace(html.UnescapeString(m[1]))
		}
		return ""
	}
	at := itemRe.FindAllStringIndex(page, -1)
	for i, a := range at {
		end := len(page)
		if i+1 < len(at) {
			end = at[i+1][0]
		}
		item := page[a[0]:end]
		h := parseHits(item)
		if len(h) == 0 {
			continue
		}
		out = append(out, Found{Source: "dlsite", Code: h[0].code, Title: h[0].title, Maker: first(makerRe, item), Type: first(typeRe, item), Cover: first(thumbRe, item)})
		sound[h[0].code] = strings.Contains(item, "type_SOU")
	}
	if len(at) == 0 { // laid out differently: the titles will do
		for _, h := range parseHits(page) {
			out = append(out, Found{Source: "dlsite", Code: h.code, Title: h.title})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return sound[out[i].Code] && !sound[out[j].Code] })
	return out
}

// coverOf is the path of a picture on DLsite's picture server ("" for any
// other address).
func coverOf(address string) string {
	if m := thumbRe.FindStringSubmatch(address); m != nil {
		return m[1]
	}
	return ""
}

const maxCover = 4 << 20

// Covers come from a server made for pictures, which a page of results asks
// for many at once: a few at a time instead of one after the other.
var coverSlots = make(chan struct{}, 4)

// Cover loads a picture found by Find, through the proxy when there is one.
func (c *Client) Cover(ctx context.Context, p string) ([]byte, string, error) {
	if !coverRe.MatchString(p) {
		return nil, "", ErrNotFound
	}
	select {
	case coverSlots <- struct{}{}:
		defer func() { <-coverSlots }()
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
	h := *c.Direct
	if px := c.Proxy(); px != nil {
		h = *px
	}
	h.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Images+p, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := h.Do(req)
	if err != nil {
		return nil, "", ErrRefused
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, "", ErrRefused // for now: not a missing picture
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", ErrNotFound
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxCover+1))
	if err != nil {
		return nil, "", ErrRefused
	}
	ct := http.DetectContentType(b)
	if len(b) > maxCover || !strings.HasPrefix(ct, "image/") {
		return nil, "", ErrNotFound
	}
	return b, ct, nil
}

// dlSearch is the results page of one of DLsite's shops ("" for none).
func (c *Client) dlSearch(ctx context.Context, site, q string) (string, error) {
	// "+" for a space: "%20" is answered with 403
	return c.dlResults(ctx, site, url.QueryEscape(q)+"/per_page/30")
}

// dlResults is the list of results for the rest of a search address.
func (c *Client) dlResults(ctx context.Context, site, search string) (string, error) {
	b, err := c.get(ctx, c.DLsite+"/"+site+"/fsr/ajax/=/language/jp/keyword/"+search)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var page struct {
		Result string `json:"search_result"`
	}
	if err := json.Unmarshal(b, &page); err != nil {
		return "", fmt.Errorf("%w (unexpected answer)", ErrRefused)
	}
	return page.Result, nil
}
