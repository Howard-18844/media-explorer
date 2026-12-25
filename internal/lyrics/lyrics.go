// Package lyrics asks LRCLIB (https://lrclib.net) for the words of songs.
package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/metadata"
)

var (
	// ErrNotFound: there is nothing with that id.
	ErrNotFound = errors.New("no such lyrics")
	// ErrBusy: the service asked to be left alone for a while.
	ErrBusy = errors.New("too many requests")
	// ErrUnreachable: the service could not be asked, or its answer not read.
	// It says nothing more, since a cause may spell out the proxy's address.
	ErrUnreachable = errors.New("the lyrics service could not be reached")
)

// Entry is one song as LRCLIB keeps it.
type Entry struct {
	ID           int64   `json:"id"`
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	AlbumName    string  `json:"albumName"`
	Duration     float64 `json:"duration"` // seconds
	Instrumental bool    `json:"instrumental"`
	PlainLyrics  string  `json:"plainLyrics"`
	SyncedLyrics string  `json:"syncedLyrics"`
}

const (
	defaultBase    = "https://lrclib.net"
	userAgent      = "media-explorer/1.0"
	timeout        = 15 * time.Second
	maxAnswer      = 4 << 20
	defaultBackoff = time.Minute
	maxBackoff     = time.Hour
)

// Client sends one request at a time. The zero value is ready to use.
type Client struct {
	Base string // "" is LRCLIB; tests replace it

	once sync.Once
	turn chan struct{} // held by the one request under way; guards what follows

	busyUntil time.Time
	proxy     string
	http      *http.Client
}

// Search is what LRCLIB knows that fits q, through proxy (nil: directly).
func (c *Client) Search(ctx context.Context, proxy *url.URL, q string) ([]Entry, error) {
	var out []Entry
	err := c.get(ctx, proxy, "/api/search?q="+url.QueryEscape(q), &out)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return out, err
}

// Get is the entry with that id.
func (c *Client) Get(ctx context.Context, proxy *url.URL, id int64) (Entry, error) {
	var out Entry
	err := c.get(ctx, proxy, "/api/get/"+strconv.FormatInt(id, 10), &out)
	return out, err
}

func (c *Client) get(ctx context.Context, proxy *url.URL, path string, v any) error {
	// The wait for another's request counts too.
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c.once.Do(func() { c.turn = make(chan struct{}, 1) })
	select {
	case c.turn <- struct{}{}:
	case <-ctx.Done():
		return ErrUnreachable
	}
	defer func() { <-c.turn }()
	if time.Now().Before(c.busyUntil) {
		return ErrBusy
	}
	key := ""
	if proxy != nil {
		key = proxy.String()
	}
	if c.http == nil || key != c.proxy {
		if c.http != nil {
			c.http.CloseIdleConnections()
		}
		c.http, c.proxy = metadata.HTTPClient(proxy, timeout), key
	}
	base := c.Base
	if base == "" {
		base = defaultBase
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+path, nil)
	if err != nil {
		return ErrUnreachable
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return ErrUnreachable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusTooManyRequests:
		c.busyUntil = time.Now().Add(backoff(resp.Header.Get("Retry-After")))
		return ErrBusy
	default:
		return ErrUnreachable
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil || len(body) > maxAnswer || json.Unmarshal(body, v) != nil {
		return ErrUnreachable
	}
	return nil
}

// backoff is how long a Retry-After header asks to wait.
func backoff(h string) time.Duration {
	d := defaultBackoff
	if n, err := strconv.ParseInt(h, 10, 64); err == nil && n >= 0 {
		d = time.Duration(min(n, int64(maxBackoff/time.Second))) * time.Second
	} else if at, err := http.ParseTime(h); err == nil {
		d = time.Until(at)
	}
	return min(d, maxBackoff)
}
