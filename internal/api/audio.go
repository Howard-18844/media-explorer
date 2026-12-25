package api

// ---- the audio tracks of a file ----
//
// A browser playing a file directly only gives its first track. Another one is
// asked for with ?audio=n (the n-th audio stream, ffmpeg's 0:a:n) on the
// remux, transcode and pieces routes; /api/play picks it, from ?audio= or the
// language the user chose last (user_settings "audioLang").

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/index"
)

type audioTrack struct {
	N        int    `json:"n"`
	Lang     string `json:"lang,omitempty"`
	Title    string `json:"title,omitempty"`
	Codec    string `json:"codec"`
	Channels int    `json:"channels,omitempty"`
	Default  bool   `json:"default,omitempty"`
}

// audioTracks reads the audio streams from ffprobe's JSON.
func audioTracks(probeJSON []byte) []audioTrack {
	var p struct {
		Streams []struct {
			CodecType   string            `json:"codec_type"`
			CodecName   string            `json:"codec_name"`
			Channels    int               `json:"channels"`
			Tags        map[string]string `json:"tags"`
			Disposition struct {
				Default int `json:"default"`
				Comment int `json:"comment"`
			} `json:"disposition"`
		} `json:"streams"`
	}
	if json.Unmarshal(probeJSON, &p) != nil {
		return nil
	}
	var out []audioTrack
	for _, st := range p.Streams {
		if st.CodecType != "audio" {
			continue
		}
		t := audioTrack{N: len(out), Codec: strings.ToLower(st.CodecName), Channels: st.Channels,
			Title: strings.TrimSpace(st.Tags["title"]), Default: st.Disposition.Default == 1}
		if l := normLang(st.Tags["language"]); l != "und" {
			t.Lang = l
		}
		if st.Disposition.Comment == 1 && !isCommentary(t.Title) {
			t.Title = strings.TrimSpace(t.Title + " Commentary")
		}
		out = append(out, t)
	}
	return out
}

func isCommentary(title string) bool { return strings.Contains(strings.ToLower(title), "comment") }

// trackFor is the track to play for a wished language: the first one in it that
// is not a commentary, else any in it, else the first of the file.
func trackFor(tracks []audioTrack, lang string) int {
	if lang == "" {
		return 0
	}
	found := 0
	for i := len(tracks) - 1; i >= 0; i-- {
		if t := tracks[i]; t.Lang == lang && (!isCommentary(t.Title) || found == 0 || tracks[found].Lang != lang) {
			found = i
		}
	}
	return found
}

// trackIn is trackFor, or -1 when the file has no track in the language. The
// track that plays anyway is kept when it is as good.
func trackIn(tracks []audioTrack, lang string) int {
	if lang == "" || len(tracks) == 0 {
		return -1
	}
	if d := defaultTrack(tracks); tracks[d].Lang == lang && !isCommentary(tracks[d].Title) {
		return d
	}
	if n := trackFor(tracks, lang); tracks[n].Lang == lang {
		return n
	}
	return -1
}

// defaultTrack is the one a browser plays from the file itself (Chrome takes
// the one marked default, seen with an MP4 that marks its second).
func defaultTrack(tracks []audioTrack) int {
	for i, t := range tracks {
		if t.Default {
			return i
		}
	}
	return 0
}

type probeCall struct {
	done chan struct{}
	out  []byte
	err  error
}

// streamProbes keeps what ffprobe said about the streams of the files opened
// last, by path and version. Whoever asks while it runs waits for the same run.
var streamProbes = struct {
	sync.Mutex
	m map[string]*probeCall
}{m: map[string]*probeCall{}}

var errProbeBusy = errors.New("too many files are being read")

// streamsOf is ffprobe's list of the streams inside abs, for the subtitles and
// the audio tracks alike.
func (s *server) streamsOf(ctx context.Context, abs string) ([]byte, error) {
	ver, err := version(abs)
	if err != nil {
		return nil, err
	}
	key := abs + "|" + ver
	streamProbes.Lock()
	c := streamProbes.m[key]
	if c == nil {
		if len(streamProbes.m) >= 256 {
			clear(streamProbes.m)
		}
		c = &probeCall{done: make(chan struct{})}
		streamProbes.m[key] = c
		// Not ended with this request: another one may be waiting for it.
		go func(ctx context.Context) {
			defer close(c.done)
			if !acquire(ctx, s.probeSem) {
				c.err = errProbeBusy
			} else {
				pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
				c.out, c.err = s.probeCmd(pctx, "-v", "error",
					"-show_entries", "stream=codec_type,codec_name,channels:stream_tags=language,title:stream_disposition=default,forced,comment",
					"-of", "json", abs).Output()
				cancel()
				<-s.probeSem
			}
			if c.err != nil {
				streamProbes.Lock()
				if streamProbes.m[key] == c {
					delete(streamProbes.m, key)
				}
				streamProbes.Unlock()
			}
		}(context.WithoutCancel(ctx))
	}
	streamProbes.Unlock()
	select {
	case <-c.done:
		return c.out, c.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// tracksIn are the audio tracks of the file at abs; an error when they can't be read.
func (s *server) tracksIn(ctx context.Context, row index.FileRow, abs string) ([]audioTrack, error) {
	b, err := s.streamsOf(ctx, abs)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("audio tracks: ffprobe", "file", row.Rel, "err", err)
		}
		return nil, err
	}
	return audioTracks(b), nil
}

// writeUnread: whether the file has the track asked for is not known now, so the
// request is worth making again.
func writeUnread(w http.ResponseWriter, err error) {
	if errors.Is(err, errProbeBusy) {
		writeErr(w, http.StatusTooManyRequests, "too many files are being read, try again shortly")
		return
	}
	writeErr(w, http.StatusServiceUnavailable, "the file could not be read, try again shortly")
}

var audioNumber = regexp.MustCompile(`^[0-9]{1,3}$`)

// audioParam is ?audio=n; 0, the first track, when it is not given.
func audioParam(q url.Values) (n int, ok bool) {
	if !q.Has("audio") {
		return 0, true
	}
	v := q.Get("audio")
	if !audioNumber.MatchString(v) {
		return 0, false
	}
	n, _ = strconv.Atoi(v)
	return n, true
}

// wantedAudio is the track a stream request asks for and its codec ("" when
// none is named), writing the error itself when the file has no such track.
func (s *server) wantedAudio(w http.ResponseWriter, r *http.Request, row index.FileRow, abs string) (n int, codec string, ok bool) {
	q := r.URL.Query()
	n, ok = audioParam(q)
	if ok && !q.Has("audio") {
		return 0, "", true
	}
	if ok {
		t, err := s.tracksIn(r.Context(), row, abs)
		if n < len(t) {
			return n, t[n].Codec, true
		}
		// The first track can be had even when the file can't be looked into.
		if err != nil {
			if n == 0 {
				return 0, "", true
			}
			writeUnread(w, err)
			return 0, "", false
		}
	}
	writeErr(w, http.StatusBadRequest, "invalid audio")
	return 0, "", false
}

const audioLangKey = "audioLang"

// audioLang is the language of the track the user chose last, "" for none.
func (s *server) audioLang(uid int64) string {
	var v, lang string
	err := s.Store.DB.QueryRow(`SELECT value FROM user_settings WHERE user_id=? AND key=?`, uid, audioLangKey).Scan(&v)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			slog.Warn("audio language", "err", err)
		}
		return ""
	}
	_ = json.Unmarshal([]byte(v), &lang)
	return lang
}
