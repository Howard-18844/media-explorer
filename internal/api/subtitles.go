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
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/probe"
	"github.com/davidho/media-explorer/internal/subs"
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
	// From is where it is: "beside", "inside" the video, "added" or "found" elsewhere.
	From      string `json:"from,omitempty"`
	Path      string `json:"path,omitempty"`   // where a found file is
	Offset    int64  `json:"offset,omitempty"` // ms later than written; the player applies it
	Untimed   bool   `json:"untimed,omitempty"`
	Removable bool   `json:"removable,omitempty"`
	Heard     bool   `json:"heard,omitempty"` // made from the sound by the app
}

// Text formats ffmpeg can turn into WebVTT. Bitmap subtitles (.idx/.sub VobSub, .sup PGS) can't
// become text, and ffmpeg has no TTML reader.
var subFileExts = map[string]bool{"srt": true, "vtt": true, "ass": true, "ssa": true, "sub": true, "smi": true, "sami": true, "lrc": true}

// Folders next to a video that hold its subtitles.
var subDirNames = map[string]bool{"subs": true, "sub": true, "subtitles": true, "subtitle": true}

const maxSubFile = 10 << 20

// How long a stream may take to get out of a video; a variable for tests.
var subExtractTime = 5 * time.Minute

// Not the track's fault, perhaps: a slow or busy drive.
var errSubSlow = &subError{http.StatusGatewayTimeout, "this subtitle track could not be read"}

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
	return sidecars(siblings, nested)(m)
}

// sidecars is sidecarSubs for every file of a folder: the folder is gone
// through once, so one with thousands of songs takes no longer for each.
func sidecars(siblings, nested []index.FileRow) func(m index.FileRow) []subTrack {
	all := append(append([]index.FileRow{}, siblings...), nested...)
	idx := map[string]bool{} // VobSub pairs: a .sub with an .idx is a bitmap
	for _, f := range all {
		b, e := splitExt(f.Name)
		if e == "idx" {
			idx[f.ParentRel+"/"+strings.ToLower(b)] = true
		}
	}
	var files []index.FileRow       // the subtitle files
	named := map[string][]int{}     // of files, by each name they may belong to
	ofKind := map[media.Kind]int{}  // how many of each kind are beside
	longer := map[string][]string{} // media names that begin with the key and more
	here := map[int64]bool{}
	for _, f := range all {
		if b, e := splitExt(f.Name); !f.IsDir && f.Kind == media.KindSubtitle && subFileExts[e] && !(e == "sub" && idx[f.ParentRel+"/"+strings.ToLower(b)]) {
			for _, n := range namesIn(b) {
				named[foldKey(n)] = append(named[foldKey(n)], len(files))
			}
			files = append(files, f)
		}
	}
	for _, f := range siblings {
		if f.IsDir {
			continue
		}
		ofKind[f.Kind]++
		here[f.ID] = true
		if f.Kind == media.KindAudio || f.Kind == media.KindVideo {
			b, _ := splitExt(f.Name)
			for _, n := range namesIn(b)[1:] {
				longer[foldKey(n)] = append(longer[foldKey(n)], foldKey(b))
			}
		}
	}
	return func(m index.FileRow) []subTrack {
		mBase, _ := splitExt(m.Name)
		others := ofKind[m.Kind]
		if here[m.ID] {
			others--
		}
		alone := others == 0
		// Other media files with a longer name than m's that also start with it ("Song MV.mp4" next
		// to "Song.flac"): a subtitle named after one of them is theirs, not m's.
		theirs := map[string]bool{}
		for _, k := range longer[foldKey(mBase)] {
			theirs[k] = true
		}
		pick := named[foldKey(mBase)]
		if alone {
			pick = make([]int, len(files))
			for i := range pick {
				pick[i] = i
			}
		}
		var out []subTrack
		for _, i := range pick {
			f := files[i]
			b, e := splitExt(f.Name)
			// Lyrics go with songs; a song can also have ordinary subtitles (a talk, an audiobook).
			if e == "lrc" && m.Kind != media.KindAudio ||
				len(theirs) > 0 && slices.ContainsFunc(namesIn(b), func(n string) bool { return theirs[foldKey(n)] }) {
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
}

// namesIn is name itself and every start of it that nameTagged would accept.
func namesIn(name string) []string {
	out := []string{name}
	for i := 1; i < len(name); i++ {
		if strings.IndexByte("._- ", name[i]) >= 0 {
			out = append(out, name[:i])
		}
	}
	return out
}

// foldKey is the same for two names exactly when strings.EqualFold says so.
func foldKey(s string) string {
	return strings.Map(func(r rune) rune {
		low := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			low = min(low, f)
		}
		return low
	}, s)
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
		CodecType   string            `json:"codec_type"`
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
	n := -1
	for _, st := range p.Streams {
		if st.CodecType != "" && st.CodecType != "subtitle" {
			continue
		}
		n++
		if !probe.IsTextSub(st.CodecName) {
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
	u, _ := auth.UserFrom(r.Context())
	out, err := s.tracksOf(r.Context(), row, u)
	if err != nil {
		internalErr(w, "listing subtitles", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// filesBeside are the subtitle files next to a video or song, and the text
// streams inside a video.
func (s *server) filesBeside(ctx context.Context, row index.FileRow) ([]subTrack, error) {
	siblings, err := s.Store.Children(row.Root, row.ParentRel)
	if err != nil {
		return nil, err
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
		if abs, err := s.absPath(row); err == nil {
			b, err := s.streamsOf(ctx, abs)
			if err == nil {
				out = append(out, embeddedSubs(row.ID, b)...)
			} else if ctx.Err() == nil {
				slog.Warn("subtitles: ffprobe", "file", row.Rel, "err", err)
			}
		}
	}
	return out, nil
}

// subError is why a track can't be given, with the status for it.
type subError struct {
	code int
	msg  string
}

func (e *subError) Error() string { return e.msg }

func writeSubErr(w http.ResponseWriter, r *http.Request, err error) {
	var se *subError
	switch {
	case r.Context().Err() != nil: // nobody is listening
	case errors.As(err, &se):
		writeErr(w, se.code, se.msg)
	default:
		internalErr(w, "reading subtitles", err)
	}
}

var errNoSub = &subError{http.StatusNotFound, "not found"}

// subtitle serves one track as WebVTT: a subtitle file by its id, or of the video or song with
// that id the n-th subtitle stream (?stream=n) or an added file (?added=n).
// ?charset= reads a file as that encoding; ?lang=&show= puts a translation in.
func (s *server) subtitle(w http.ResponseWriter, r *http.Request) {
	row, ok := s.rowByID(w, r)
	if !ok {
		return
	}
	if vol, off := s.offlineVolume(row.Root, row.Rel); off {
		writeOffline(w, vol)
		return
	}
	q := r.URL.Query()
	charset := q.Get("charset")
	if charset != "" && !knownCharset(charset) {
		writeErr(w, http.StatusBadRequest, "unknown charset")
		return
	}
	lang, show := q.Get("lang"), q.Get("show")
	if lang != "" && (!subs.Langs[lang] || show != "" && show != "translation" && show != "both") {
		writeErr(w, http.StatusBadRequest, "unknown language or show")
		return
	}
	var out []byte
	var err error
	switch {
	case q.Get("stream") != "":
		n, aerr := strconv.Atoi(q.Get("stream"))
		if aerr != nil || n < 0 || n > 999 || row.Kind != media.KindVideo {
			writeErr(w, http.StatusBadRequest, "invalid stream")
			return
		}
		out, err = s.embeddedVTT(r.Context(), row, n)
	case q.Get("added") != "":
		id, aerr := strconv.ParseInt(q.Get("added"), 10, 64)
		if aerr != nil || !isPlayable(row) {
			writeErr(w, http.StatusBadRequest, "invalid track")
			return
		}
		out, err = s.addedVTT(r.Context(), row, id, charset)
	default:
		out, err = s.fileVTT(r.Context(), row, charset)
	}
	if err != nil {
		writeSubErr(w, r, err)
		return
	}
	if lang == "" {
		writeVTT(w, r, out)
		return
	}
	if out, err = s.translated(r.Context(), out, lang, show == "both"); err != nil {
		writeSubErr(w, r, err)
		return
	}
	// It fills while the translation goes on, so no copy is kept.
	writeVTTHeader(w, r, out, "no-store")
}

// fileVTT is a subtitle file as WebVTT.
func (s *server) fileVTT(ctx context.Context, row index.FileRow, charset string) ([]byte, error) {
	_, ext := splitExt(row.Name)
	if row.IsDir || row.Kind != media.KindSubtitle || !subFileExts[ext] {
		return nil, &subError{http.StatusBadRequest, "not a subtitle file"}
	}
	raw, err := s.readSub(row)
	if err != nil {
		return nil, err
	}
	return s.textVTT(ctx, decodeSub(raw, charset), ext, row.Rel)
}

func (s *server) readSub(row index.FileRow) ([]byte, error) {
	abs, err := s.absPath(row)
	if err != nil {
		return nil, errNoSub
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, errNoSub
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxSubFile+1))
	if err != nil {
		return nil, errNoSub
	}
	if len(raw) > maxSubFile {
		return nil, &subError{http.StatusRequestEntityTooLarge, "subtitle file too large"}
	}
	return raw, nil
}

var errBadSub = &subError{http.StatusUnprocessableEntity, "this subtitle file could not be read"}

// textVTT turns UTF-8 text of the format ext into WebVTT.
func (s *server) textVTT(ctx context.Context, text []byte, ext, name string) ([]byte, error) {
	switch ext {
	case "vtt":
		return text, nil
	case "txt":
		return subs.WriteVTT(subs.Plain(string(text))), nil
	}
	if !acquire(ctx, subConvSem) {
		return nil, &subError{http.StatusTooManyRequests, "busy, try again shortly"}
	}
	defer func() { <-subConvSem }()
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// The text goes in as UTF-8 on stdin, read with the demuxer its extension names.
	out, err := s.ffmpegOutput(cctx, bytes.NewReader(text), []string{"-hide_banner", "-loglevel", "error",
		"-protocol_whitelist", "pipe", "-f", subDemuxer[ext], "-i", "pipe:0", "-map", "0:s:0", "-f", "webvtt", "pipe:1"})
	if err != nil || len(out) == 0 {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		slog.Warn("subtitle: convert", "file", name, "err", err)
		return nil, errBadSub
	}
	return out, nil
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

// embeddedVTT extracts a subtitle stream. ffmpeg has to read the whole video for it, so
// the result is kept in the thumbnail cache (per file version).
func (s *server) embeddedVTT(ctx context.Context, row index.FileRow, n int) ([]byte, error) {
	abs, err := s.absPath(row)
	if err != nil {
		return nil, errNoSub
	}
	var cachePath string
	if s.Gen != nil && s.Gen.CacheDir != "" {
		cachePath = filepath.Join(s.Gen.CacheDir, "subs", fmt.Sprintf("%d-%d-%d.vtt", row.ID, row.MTime, n))
		if b, err := os.ReadFile(cachePath); err == nil {
			return b, nil
		}
	}
	if !acquire(ctx, subExtractSem) {
		return nil, &subError{http.StatusTooManyRequests, "another subtitle track is being read, try again shortly"}
	}
	defer func() { <-subExtractSem }()
	cctx, cancel := context.WithTimeout(ctx, subExtractTime)
	defer cancel()
	out, err := s.ffmpegOutput(cctx, nil, []string{"-hide_banner", "-loglevel", "error",
		"-protocol_whitelist", "file", "-i", abs, "-map", "0:s:" + strconv.Itoa(n), "-vn", "-an", "-dn", "-f", "webvtt", "pipe:1"})
	if err != nil || len(out) == 0 {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			return nil, errSubSlow
		}
		slog.Warn("subtitle: extract", "file", row.Rel, "stream", n, "err", err)
		return nil, &subError{http.StatusUnprocessableEntity, "this subtitle track could not be read"}
	}
	if cachePath != "" {
		cacheWrite(cachePath, out)
	}
	return out, nil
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

func writeVTT(w http.ResponseWriter, r *http.Request, b []byte) {
	writeVTTHeader(w, r, b, "private, max-age=300")
}

func writeVTTHeader(w http.ResponseWriter, r *http.Request, b []byte, cache string) {
	h := w.Header()
	h.Set("Content-Type", "text/vtt; charset=utf-8")
	h.Set("Cache-Control", cache)
	h.Set("X-Content-Type-Options", "nosniff")
	// ServeContent answers Range requests, for a download that goes on.
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}
