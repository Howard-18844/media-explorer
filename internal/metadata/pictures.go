package metadata

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// Media is what DLsite shows of a work: paths for Client.Cover, its cover
// first, and addresses for Client.Video.
type Media struct {
	Pictures []string `json:"pictures"`
	Videos   []string `json:"videos"`
}

const maxPictures = 40

var (
	pictureRe = regexp.MustCompile(`^(?:https?:)?//img\.dlsite\.jp(/(?:resize|modpub)/[\w/-]+\.(?:jpg|png|webp))$`)
	// Only the servers this client talks to anyway.
	videoRe = regexp.MustCompile(`^(?:https?:)?//((?:img\.dlsite\.jp|www\.dlsite\.com)/[\w/-]+\.mp4)$`)
)

// media reads them from DLsite's answer. How it lists them is not documented,
// so every address in the fields that may hold some is looked at; whatever
// has another form is left out.
func (p dlProduct) media() Media {
	var m Media
	seen := map[string]bool{}
	add := func(s string) {
		if g := pictureRe.FindStringSubmatch(s); g != nil {
			if p := fullCover(g[1]); !seen[p] && len(m.Pictures) < maxPictures {
				seen[p] = true
				m.Pictures = append(m.Pictures, p)
			}
		} else if g := videoRe.FindStringSubmatch(s); g != nil && !seen[g[1]] {
			seen[g[1]] = true
			m.Videos = append(m.Videos, g[1])
		}
	}
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case string:
			add(v)
		case []any:
			for _, x := range v {
				walk(x)
			}
		case map[string]any:
			// One picture may be listed with several addresses of itself.
			if u, ok := v["url"].(string); ok {
				add(u)
				return
			}
			for _, x := range v {
				if _, text := x.(string); !text {
					walk(x)
				}
			}
		}
	}
	for _, raw := range []json.RawMessage{p.Main, p.Thumb, p.Samples, p.Movies, p.Trials} {
		var v any
		if json.Unmarshal(raw, &v) == nil {
			walk(v)
		}
	}
	return m
}

// Media asks DLsite for the pictures and sample videos of a work.
func (c *Client) Media(ctx context.Context, code string) (Media, error) {
	p, err := c.dlProduct(ctx, code, "")
	if err != nil {
		return Media{}, err
	}
	return p.media(), nil
}

// StoreMedia keeps them by the work's code.
func StoreMedia(db interface {
	Exec(string, ...any) (sql.Result, error)
}, code string, m Media) error {
	pics, _ := json.Marshal(append([]string{}, m.Pictures...)) // "[]", not "null": it was asked
	vids, _ := json.Marshal(append([]string{}, m.Videos...))
	_, err := db.Exec(`INSERT INTO work_media(code, pictures, videos) VALUES(?,?,?)
		ON CONFLICT(code) DO UPDATE SET pictures=excluded.pictures, videos=excluded.videos`, code, string(pics), string(vids))
	return err
}

// Video opens a sample video found by Media, from where rng says ("" for all
// of it), through the proxy when there is one. The caller closes the body.
func (c *Client) Video(ctx context.Context, address, rng string) (*http.Response, error) {
	if !videoRe.MatchString("//" + address) {
		return nil, ErrNotFound
	}
	host, p, _ := strings.Cut(address, "/")
	base := c.Images
	if host == "www.dlsite.com" {
		base = c.DLsite
	}
	h := *c.Direct
	if px := c.Proxy(); px != nil {
		h = *px
	}
	h.Timeout = 0 // it is read as fast as it plays; ctx ends it
	h.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/"+p, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := h.Do(req)
	if err != nil {
		return nil, ErrRefused
	}
	ok := resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent
	if !ok || !strings.HasPrefix(resp.Header.Get("Content-Type"), "video/") {
		io.CopyN(io.Discard, resp.Body, 4<<10)
		resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			return nil, ErrRefused
		}
		return nil, ErrNotFound
	}
	return resp, nil
}

// Refused reports whether err means a site is unreachable or busy, not that
// what was asked for does not exist.
func Refused(err error) bool { return errors.Is(err, ErrRefused) }
