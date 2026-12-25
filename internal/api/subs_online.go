package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/lyrics"
)

// ---- lyrics found on LRCLIB: nothing is sent until a person searches ----

const (
	maxQuery = 200
	maxName  = 200
	fitMs    = 2000

	msgNoLyrics     = "There are no lyrics with that number."
	msgLyricsBusy   = "The lyrics service has had too many requests. Try again later."
	msgLyricsNoLink = "The lyrics service could not be reached."
)

type onlineResult struct {
	ID       int64   `json:"id"`
	Title    string  `json:"title"`
	Artist   string  `json:"artist"`
	Album    string  `json:"album"`
	Duration float64 `json:"duration"` // seconds
	Synced   bool    `json:"synced"`
	Fits     bool    `json:"fits"`
}

func (s *server) lyricsProxy() *url.URL {
	if s.Services == nil {
		return nil
	}
	return s.Services.Proxy()
}

func writeLyricsErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case r.Context().Err() != nil: // nobody is listening
	case errors.Is(err, lyrics.ErrNotFound):
		writeErr(w, http.StatusNotFound, msgNoLyrics)
	case errors.Is(err, lyrics.ErrBusy):
		writeErr(w, http.StatusTooManyRequests, msgLyricsBusy)
	default:
		writeErr(w, http.StatusBadGateway, msgLyricsNoLink)
	}
}

func hasWords(e lyrics.Entry) bool {
	return !e.Instrumental && (strings.TrimSpace(e.SyncedLyrics) != "" || strings.TrimSpace(e.PlainLyrics) != "")
}

// searchOnline suggests what to search for (without q), or searches for q.
func (s *server) searchOnline(w http.ResponseWriter, r *http.Request) {
	root, row, ok := s.subMedia(w, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	if !r.URL.Query().Has("q") {
		abs, err := s.Roots.Abs(root, row.Rel)
		if err != nil {
			abs = ""
		}
		writeJSON(w, http.StatusOK, map[string]string{"query": s.suggestLyrics(r.Context(), abs, row)})
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" || utf8.RuneCountInString(q) > maxQuery {
		writeErr(w, http.StatusBadRequest, "Search for 1 to 200 characters.")
		return
	}
	found, err := s.Lyrics.Search(r.Context(), s.lyricsProxy(), q)
	if err != nil {
		writeLyricsErr(w, r, err)
		return
	}
	out := []onlineResult{}
	for _, e := range found {
		if !hasWords(e) {
			continue
		}
		diff := e.Duration*1000 - float64(row.DurationMs)
		out = append(out, onlineResult{ID: e.ID, Title: e.TrackName, Artist: e.ArtistName, Album: e.AlbumName,
			Duration: e.Duration, Synced: strings.TrimSpace(e.SyncedLyrics) != "",
			Fits: row.DurationMs > 0 && e.Duration > 0 && diff >= -fitMs && diff <= fitMs})
	}
	rank := func(x onlineResult) (n int) {
		if x.Fits {
			n += 2
		}
		if x.Synced {
			n++
		}
		return n
	}
	slices.SortStableFunc(out, func(a, b onlineResult) int { return rank(b) - rank(a) })
	writeJSON(w, http.StatusOK, map[string]any{"results": out})
}

// keepOnline keeps the lyrics of one entry as an added file.
func (s *server) keepOnline(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	var in struct {
		Path string `json:"path"`
		ID   int64  `json:"id"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	_, row, ok := s.subMedia(w, in.Path)
	if !ok {
		return
	}
	if in.ID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	e, err := s.Lyrics.Get(r.Context(), s.lyricsProxy(), in.ID)
	if err == nil && !hasWords(e) {
		err = lyrics.ErrNotFound
	}
	if err != nil {
		writeLyricsErr(w, r, err)
		return
	}
	text, ext := e.SyncedLyrics, "lrc"
	if strings.TrimSpace(text) == "" {
		text, ext = e.PlainLyrics, "txt"
	}
	body := []byte(text)
	if len(body) > maxAdded {
		writeErr(w, http.StatusRequestEntityTooLarge, msgAdded)
		return
	}
	name := lyricsName(e.ArtistName, e.TrackName, ext)
	_, format, ok := s.readAdded(w, r, name, body, "utf-8")
	if !ok {
		return
	}
	s.keepAdded(w, row, u, name, format, "utf-8", body)
}

// lyricsName is "<artist> - <title>.<ext>", safe as a file name.
func lyricsName(artist, title, ext string) string {
	clean := func(s string) string {
		return strings.TrimSpace(strings.Map(func(c rune) rune {
			switch {
			case c == '/' || c == '\\':
				return '-'
			case unicode.IsControl(c):
				return ' '
			}
			return c
		}, s))
	}
	name := clean(title)
	if a := clean(artist); a != "" {
		name = a + " - " + name
	}
	if name == "" {
		name = "lyrics"
	}
	if r := []rune(name); len(r) > maxName-len(ext)-1 {
		name = string(r[:maxName-len(ext)-1])
	}
	return name + "." + ext
}

// suggestLyrics is what the search field starts with: the song's own tags,
// else its file name without what is not part of a title.
func (s *server) suggestLyrics(ctx context.Context, abs string, row index.FileRow) string {
	q := ""
	if s.Gen != nil && s.Gen.R != nil && abs != "" {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if out, err := s.Gen.R.Run(ctx, "ffprobe", "-v", "error", "-show_entries", "format_tags:stream_tags", "-of", "json", abs); err == nil {
			q = fromTags(out)
		}
	}
	if q == "" {
		q = cleanSongName(row.Name)
	}
	if r := []rune(q); len(r) > maxQuery {
		q = strings.TrimSpace(string(r[:maxQuery]))
	}
	return q
}

// fromTags is "artist title" of ffprobe's answer, "" without a title.
func fromTags(out []byte) string {
	var p struct {
		Format struct {
			Tags map[string]string `json:"tags"`
		} `json:"format"`
		Streams []struct { // Ogg and Opus keep them here
			Tags map[string]string `json:"tags"`
		} `json:"streams"`
	}
	if json.Unmarshal(out, &p) != nil {
		return ""
	}
	var title, artist string
	tags := p.Format.Tags
	if len(tags) == 0 && len(p.Streams) == 1 {
		tags = p.Streams[0].Tags
	}
	for k, v := range tags {
		switch strings.ToLower(k) {
		case "title":
			title = strings.TrimSpace(v)
		case "artist":
			artist = strings.TrimSpace(v)
		}
	}
	if title == "" {
		return ""
	}
	return strings.TrimSpace(artist + " " + title)
}

var (
	bracketed = regexp.MustCompile(`\([^()]*\)|\[[^\[\]]*\]|\{[^{}]*\}|（[^（）]*）|【[^【】]*】|［[^［］]*］`)
	workCode  = regexp.MustCompile(`(?i)(RJ|VJ|BJ)\d{6,8}`)
	// A number is a track's only with a mark after it or a zero before it:
	// "99 Luftballons" and "7 Rings" are titles.
	trackNo = regexp.MustCompile(`^\s*(\d{1,2}-\d{1,3}[\s._]+|\d{1,3}\s*([._、]\s*|-\s+|\s+-\s*)|0\d{1,2}[\s-]+)`)
)

func cleanSongName(name string) string {
	base, _ := splitExt(name)
	squash := func(s string) string {
		return strings.Trim(strings.Join(strings.Fields(strings.ReplaceAll(s, "_", " ")), " "), " -")
	}
	s := base
	for {
		next := bracketed.ReplaceAllString(s, " ")
		if next == s {
			break
		}
		s = next
	}
	s = squash(trackNo.ReplaceAllString(strings.TrimSpace(workCode.ReplaceAllString(s, " ")), ""))
	if s == "" { // it is all in brackets or a code: better that than nothing
		return squash(base)
	}
	return s
}
