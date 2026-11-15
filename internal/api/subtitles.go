package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
)

// ---- subtitles ----
//
// A video's subtitles come from files next to it (Movie.srt, Movie.en.ass, Subs/Movie.zh-TW.srt)
// and from text streams inside it (MKV/MP4). A song's lyrics come from a .lrc next to it.
// Everything is served as WebVTT; the player draws the cues itself.

// subTrack is one choice in the player's subtitle menu.
type subTrack struct {
	ID      string `json:"id"` // "f<file id>" for a file, "s<n>" for the n-th subtitle stream
	Label   string `json:"label"`
	Lang    string `json:"lang,omitempty"`
	Format  string `json:"format"`
	URL     string `json:"url"`
	Default bool   `json:"default,omitempty"`
	Forced  bool   `json:"forced,omitempty"`
}

// Text formats ffmpeg can turn into WebVTT. Bitmap subtitles (.idx/.sub VobSub, .sup PGS) can't
// become text, and ffmpeg has no TTML reader.
var subFileExts = map[string]bool{"srt": true, "vtt": true, "ass": true, "ssa": true, "sub": true, "smi": true, "sami": true, "lrc": true}

// Embedded subtitle codecs that are text.
var textSubCodecs = map[string]bool{"subrip": true, "srt": true, "ass": true, "ssa": true, "webvtt": true, "mov_text": true, "text": true, "microdvd": true, "subviewer": true, "subviewer1": true, "sami": true, "realtext": true, "jacosub": true, "mpl2": true, "pjs": true, "vplayer": true, "stl": true}

// Folders next to a video that hold its subtitles.
var subDirNames = map[string]bool{"subs": true, "sub": true, "subtitles": true, "subtitle": true}

const maxSubFile = 10 << 20

// Demuxer per file extension, so ffmpeg never guesses a format from the content.
var subDemuxer = map[string]string{"srt": "srt", "ass": "ass", "ssa": "ass", "sub": "microdvd", "smi": "sami", "sami": "sami", "lrc": "lrc", "vtt": "webvtt"}

// Subtitle work has its own process limits, so it never takes a slot a video stream needs.
var (
	subConvSem    = make(chan struct{}, 4) // converting subtitle files (small, quick)
	subExtractSem = make(chan struct{}, 1) // extracting from inside a video (reads the whole file)
)

func (s *server) registerSubtitles(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/subtitles/{id}", s.subtitles)
	mux.HandleFunc("GET /api/subtitle/{id}", s.subtitle)
}

func splitExt(name string) (base, ext string) {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 {
		return name, ""
	}
	return name[:dot], strings.ToLower(name[dot+1:])
}

// sidecarSubs picks the subtitle files that belong to m among the files of its folder (siblings)
// and of a Subs/ folder inside it (nested). A file belongs when its name starts with the
// video's name ("Movie.srt", "Movie.en.forced.srt"); when m is the only video (or song) there,
// every subtitle file does.
func sidecarSubs(m index.FileRow, siblings, nested []index.FileRow) []subTrack {
	mBase, _ := splitExt(m.Name)
	alone := true
	idx := map[string]bool{} // VobSub pairs: a .sub with an .idx is a bitmap
	for _, f := range append(append([]index.FileRow{}, siblings...), nested...) {
		b, e := splitExt(f.Name)
		if e == "idx" {
			idx[f.ParentRel+"/"+strings.ToLower(b)] = true
		}
	}
	// Other media files with a longer name than m's that also start with it ("Song MV.mp4" next
	// to "Song.flac"): a subtitle named after one of them is theirs, not m's.
	var longer []string
	for _, f := range siblings {
		if f.ID == m.ID || f.IsDir {
			continue
		}
		if f.Kind == m.Kind {
			alone = false
		}
		if f.Kind == media.KindAudio || f.Kind == media.KindVideo {
			if ob, _ := splitExt(f.Name); len(ob) > len(mBase) && nameTagged(ob, mBase) {
				longer = append(longer, ob)
			}
		}
	}
	theirs := func(b string) bool {
		for _, ob := range longer {
			if strings.EqualFold(b, ob) || nameTagged(b, ob) {
				return true
			}
		}
		return false
	}
	var out []subTrack
	for _, f := range append(append([]index.FileRow{}, siblings...), nested...) {
		if f.IsDir || f.Kind != media.KindSubtitle {
			continue
		}
		b, e := splitExt(f.Name)
		if !subFileExts[e] || (e == "sub" && idx[f.ParentRel+"/"+strings.ToLower(b)]) || theirs(b) {
			continue
		}
		// Lyrics go with songs; a song can also have ordinary subtitles (a talk, an audiobook).
		if e == "lrc" && m.Kind != media.KindAudio {
			continue
		}
		// Compared without lowercasing: that can change byte lengths, and the tag is cut by bytes.
		var tag string
		switch {
		case strings.EqualFold(b, mBase):
		case nameTagged(b, mBase):
			tag = b[len(mBase)+1:]
		case alone:
			tag = b
		default:
			continue
		}
		t := subTrack{ID: "f" + strconv.FormatInt(f.ID, 10), Format: e, URL: "/api/subtitle/" + strconv.FormatInt(f.ID, 10)}
		t.Label, t.Lang, t.Forced = describeTag(tag)
		if t.Label == "" && e == "lrc" {
			t.Label = "Lyrics"
		} else if t.Label == "" {
			t.Label = strings.ToUpper(e)
		} else {
			t.Label += " (" + strings.ToUpper(e) + ")"
		}
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

// nameTagged reports whether name is base followed by a separator and more ("Movie.en").
// Compared without lowercasing: that can change byte lengths, and the tag is cut by bytes.
func nameTagged(name, base string) bool {
	return len(name) > len(base) && strings.EqualFold(name[:len(base)], base) && strings.ContainsRune("._- ", rune(name[len(base)]))
}

var langCode = regexp.MustCompile(`^[a-z]{2,3}([-_][a-z0-9]{2,4})?$`)

var langNames = map[string]string{
	"en": "English", "eng": "English",
	"zh": "Chinese", "chi": "Chinese", "zho": "Chinese",
	"zh-tw": "Chinese (Traditional)", "zh-hk": "Chinese (Traditional)", "zh-hant": "Chinese (Traditional)", "cht": "Chinese (Traditional)", "tc": "Chinese (Traditional)", "big5": "Chinese (Traditional)",
	"zh-cn": "Chinese (Simplified)", "zh-sg": "Chinese (Simplified)", "zh-hans": "Chinese (Simplified)", "chs": "Chinese (Simplified)", "sc": "Chinese (Simplified)", "gb": "Chinese (Simplified)",
	"yue": "Cantonese", "ja": "Japanese", "jp": "Japanese", "jpn": "Japanese", "ko": "Korean", "kor": "Korean",
	"fr": "French", "fre": "French", "fra": "French", "de": "German", "ger": "German", "deu": "German",
	"es": "Spanish", "spa": "Spanish", "it": "Italian", "ita": "Italian", "pt": "Portuguese", "por": "Portuguese",
	"ru": "Russian", "rus": "Russian", "th": "Thai", "tha": "Thai", "vi": "Vietnamese", "vie": "Vietnamese",
	"id": "Indonesian", "ind": "Indonesian", "ms": "Malay", "may": "Malay", "ar": "Arabic", "ara": "Arabic",
	"nl": "Dutch", "dut": "Dutch", "pl": "Polish", "pol": "Polish", "tr": "Turkish", "tur": "Turkish",
	"sv": "Swedish", "swe": "Swedish", "hi": "Hindi", "hin": "Hindi",
}

// Three-letter codes (MKV tags, "Movie.eng.srt") as their two-letter form, so a language chosen
// once is found again whichever way the next file names it.
var lang3 = map[string]string{
	"eng": "en", "chi": "zh", "zho": "zh", "jpn": "ja", "kor": "ko", "fre": "fr", "fra": "fr", "ger": "de", "deu": "de",
	"spa": "es", "ita": "it", "por": "pt", "rus": "ru", "tha": "th", "vie": "vi", "ind": "id", "may": "ms", "msa": "ms",
	"ara": "ar", "dut": "nl", "nld": "nl", "pol": "pl", "tur": "tr", "swe": "sv", "hin": "hi", "jp": "ja",
	"cht": "zh-tw", "tc": "zh-tw", "big5": "zh-tw", "zh-hk": "zh-hk", "zh-hant": "zh-tw",
	"chs": "zh-cn", "sc": "zh-cn", "gb": "zh-cn", "zh-hans": "zh-cn",
}

func normLang(l string) string {
	l = strings.ToLower(strings.ReplaceAll(l, "_", "-"))
	if n, ok := lang3[l]; ok {
		return n
	}
	return l
}

// describeTag turns the part of a subtitle name after the video's name ("en.forced",
// "zh-TW", "Commentary") into a label, a language code and whether it is forced.
func describeTag(tag string) (label, lang string, forced bool) {
	var words []string
	for _, p := range strings.FieldsFunc(tag, func(r rune) bool { return r == '.' || r == ' ' }) {
		lp := strings.ToLower(strings.ReplaceAll(p, "_", "-"))
		switch {
		case lp == "forced":
			forced = true
			words = append(words, "forced")
		case lp == "sdh" || lp == "cc" || (lp == "hi" && lang != ""):
			words = append(words, "SDH")
		case lang == "" && langNames[lp] != "":
			lang = normLang(lp)
			words = append(words, langNames[lp])
		case lang == "" && langCode.MatchString(lp) && langNames[lp[:strings.IndexAny(lp+"-", "-")]] != "":
			lang = normLang(lp)
			words = append(words, langNames[lp[:strings.IndexAny(lp+"-", "-")]]+" ("+p+")")
		default:
			words = append(words, p)
		}
	}
	return strings.Join(words, " · "), lang, forced
}

type ffSubStreams struct {
	Streams []struct {
		CodecName   string            `json:"codec_name"`
		Tags        map[string]string `json:"tags"`
		Disposition struct {
			Default int `json:"default"`
			Forced  int `json:"forced"`
		} `json:"disposition"`
	} `json:"streams"`
}

// embeddedSubs lists the text subtitle streams inside a video, from ffprobe's JSON. n counts every
// subtitle stream (bitmap ones too), so it can be used as ffmpeg's 0:s:n.
func embeddedSubs(id int64, probeJSON []byte) []subTrack {
	var p ffSubStreams
	if json.Unmarshal(probeJSON, &p) != nil {
		return nil
	}
	var out []subTrack
	for n, st := range p.Streams {
		if !textSubCodecs[strings.ToLower(st.CodecName)] {
			continue
		}
		lang := normLang(st.Tags["language"])
		if lang == "und" {
			lang = ""
		}
		label := langNames[lang]
		if label == "" {
			label = strings.ToUpper(lang)
		}
		if title := strings.TrimSpace(st.Tags["title"]); title != "" {
			if label == "" || strings.EqualFold(title, label) {
				label = title
			} else {
				label += " · " + title
			}
		}
		if label == "" {
			label = fmt.Sprintf("Track %d", n+1)
		}
		if st.Disposition.Forced == 1 && !strings.Contains(strings.ToLower(label), "forced") {
			label += " · forced"
		}
		out = append(out, subTrack{
			ID: "s" + strconv.Itoa(n), Label: label + " (embedded)", Lang: lang, Format: strings.ToLower(st.CodecName),
			URL:     "/api/subtitle/" + strconv.FormatInt(id, 10) + "?stream=" + strconv.Itoa(n),
			Default: st.Disposition.Default == 1, Forced: st.Disposition.Forced == 1,
		})
	}
	return out
}

// subtitles lists a video's or song's subtitle tracks.
func (s *server) subtitles(w http.ResponseWriter, r *http.Request) {
	row, ok := s.rowByID(w, r)
	if !ok {
		return
	}
	if !isPlayable(row) {
		writeErr(w, http.StatusBadRequest, "not an audio or video file")
		return
	}
	if vol, off := s.offlineVolume(row.Root, row.Rel); off {
		writeOffline(w, vol)
		return
	}
	siblings, err := s.Store.Children(row.Root, row.ParentRel)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	var nested []index.FileRow
	for _, d := range siblings {
		if d.IsDir && subDirNames[strings.ToLower(d.Name)] {
			if kids, err := s.Store.Children(row.Root, d.Rel); err == nil {
				nested = append(nested, kids...)
			}
		}
	}
	out := sidecarSubs(row, siblings, nested)
	if row.Kind == media.KindVideo {
		if abs, err := s.absPath(row); err == nil && acquire(r.Context(), s.probeSem) {
			ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
			b, err := s.probeCmd(ctx, "-v", "error", "-select_streams", "s",
				"-show_entries", "stream=codec_name:stream_tags=language,title:stream_disposition=default,forced",
				"-of", "json", abs).Output()
			cancel()
			<-s.probeSem
			if err == nil {
				out = append(out, embeddedSubs(row.ID, b)...)
			} else if r.Context().Err() == nil {
				slog.Warn("subtitles: ffprobe", "file", row.Rel, "err", err)
			}
		}
	}
	if out == nil {
		out = []subTrack{}
	}
	writeJSON(w, http.StatusOK, out)
}

// subtitle serves one track as WebVTT: a subtitle file by its id, or (?stream=n) the n-th
// subtitle stream of the video with that id.
func (s *server) subtitle(w http.ResponseWriter, r *http.Request) {
	row, ok := s.rowByID(w, r)
	if !ok {
		return
	}
	if vol, off := s.offlineVolume(row.Root, row.Rel); off {
		writeOffline(w, vol)
		return
	}
	abs, err := s.absPath(row)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if q := r.URL.Query().Get("stream"); q != "" {
		n, err := strconv.Atoi(q)
		if err != nil || n < 0 || n > 999 || row.Kind != media.KindVideo {
			writeErr(w, http.StatusBadRequest, "invalid stream")
			return
		}
		s.embeddedSubtitle(w, r, row, abs, n)
		return
	}
	_, ext := splitExt(row.Name)
	if row.IsDir || row.Kind != media.KindSubtitle || !subFileExts[ext] {
		writeErr(w, http.StatusBadRequest, "not a subtitle file")
		return
	}
	f, err := os.Open(abs)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxSubFile+1))
	f.Close()
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if len(raw) > maxSubFile {
		writeErr(w, http.StatusRequestEntityTooLarge, "subtitle file too large")
		return
	}
	text := toUTF8(raw)
	if ext == "vtt" {
		writeVTT(w, text)
		return
	}
	if !acquire(r.Context(), subConvSem) {
		writeErr(w, http.StatusTooManyRequests, "busy, try again shortly")
		return
	}
	defer func() { <-subConvSem }()
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	// The text goes in as UTF-8 on stdin, read with the demuxer its extension names.
	out, err := s.ffmpegOutput(ctx, bytes.NewReader(text), []string{"-hide_banner", "-loglevel", "error",
		"-protocol_whitelist", "pipe", "-f", subDemuxer[ext], "-i", "pipe:0", "-map", "0:s:0", "-f", "webvtt", "pipe:1"})
	if err != nil || len(out) == 0 {
		if r.Context().Err() == nil {
			slog.Warn("subtitle: convert", "file", row.Rel, "err", err)
			writeErr(w, http.StatusUnprocessableEntity, "this subtitle file could not be read")
		}
		return
	}
	writeVTT(w, out)
}

const maxVTT = 32 << 20

// ffmpegOutput runs ffmpeg (stdin: in, when not nil) and returns its stdout. Output over 32 MB
// is an error rather than a silently cut file.
func (s *server) ffmpegOutput(ctx context.Context, in io.Reader, args []string) ([]byte, error) {
	var out, stderr bytes.Buffer
	if in == nil {
		args = append([]string{"-nostdin"}, args...)
	}
	c := s.remuxCmd(ctx, args...)
	c.WaitDelay = 2 * time.Second
	c.Stdin = in
	lw := &limitedWriter{w: &out, n: maxVTT + 1}
	c.Stdout = lw
	c.Stderr = &limitedWriter{w: &stderr, n: 2048}
	if err := c.Run(); err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if out.Len() > maxVTT {
		return nil, errors.New("subtitle output too large")
	}
	return out.Bytes(), nil
}

// embeddedSubtitle extracts a subtitle stream. ffmpeg has to read the whole video for it, so
// the result is kept in the thumbnail cache (per file version).
func (s *server) embeddedSubtitle(w http.ResponseWriter, r *http.Request, row index.FileRow, abs string, n int) {
	var cachePath string
	if s.Gen != nil && s.Gen.CacheDir != "" {
		cachePath = filepath.Join(s.Gen.CacheDir, "subs", fmt.Sprintf("%d-%d-%d.vtt", row.ID, row.MTime, n))
		if b, err := os.ReadFile(cachePath); err == nil {
			writeVTT(w, b)
			return
		}
	}
	if !acquire(r.Context(), subExtractSem) {
		writeErr(w, http.StatusTooManyRequests, "another subtitle track is being read, try again shortly")
		return
	}
	defer func() { <-subExtractSem }()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	out, err := s.ffmpegOutput(ctx, nil, []string{"-hide_banner", "-loglevel", "error",
		"-protocol_whitelist", "file", "-i", abs, "-map", "0:s:" + strconv.Itoa(n), "-vn", "-an", "-dn", "-f", "webvtt", "pipe:1"})
	if err != nil || len(out) == 0 {
		if r.Context().Err() == nil {
			slog.Warn("subtitle: extract", "file", row.Rel, "stream", n, "err", err)
			writeErr(w, http.StatusUnprocessableEntity, "this subtitle track could not be read")
		}
		return
	}
	if cachePath != "" {
		cacheWrite(cachePath, out)
	}
	writeVTT(w, out)
}

// cacheWrite stores b at p through a temp file of its own, so concurrent writers can't mix.
func cacheWrite(p string, b []byte) {
	if os.MkdirAll(filepath.Dir(p), 0o755) != nil {
		return
	}
	f, err := os.CreateTemp(filepath.Dir(p), "sub-*.tmp")
	if err != nil {
		return
	}
	_, werr := f.Write(b)
	cerr := f.Close()
	if werr != nil || cerr != nil || os.Rename(f.Name(), p) != nil {
		os.Remove(f.Name())
	}
}

func writeVTT(w http.ResponseWriter, b []byte) {
	h := w.Header()
	h.Set("Content-Type", "text/vtt; charset=utf-8")
	h.Set("Cache-Control", "private, max-age=300")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	w.Write(b)
}
