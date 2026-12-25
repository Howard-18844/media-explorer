package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/covers"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/probe"
)

// maxRemux is how many ffmpeg remuxes may run at once.
const maxRemux = 3

// maxProbe is how many keyframe lookups (ffprobe) may run at once.
const maxProbe = 2

// slotWait is how long a remux or keyframe request waits for a free slot.
// After a seek the old stream's slot frees only once ffmpeg has exited.
var slotWait = 5 * time.Second

// acquire takes a slot from sem, waiting up to slotWait. It fails when the
// wait runs out or the request ends.
func acquire(ctx context.Context, sem chan struct{}) bool {
	select {
	case sem <- struct{}{}:
		return true
	default:
	}
	t := time.NewTimer(slotWait)
	defer t.Stop()
	select {
	case sem <- struct{}{}:
		return true
	case <-t.C:
		return false
	case <-ctx.Done():
		return false
	}
}

// ---- folder page ----

type folderResponse struct {
	Docs     []Entry `json:"docs,omitempty"` // text and PDF files, for the viewer
	Entry    Entry  `json:"entry"`
	Title    string `json:"title"`
	Backdrop string `json:"backdrop,omitempty"`
	// BackdropVideo is the item folder's cover.mp4, used when there is no backdrop image.
	BackdropVideo string `json:"backdropVideo,omitempty"`
	// CoverVideo is the item folder's cover.mp4 even when there is a backdrop image: songs show it
	// in place of a picture while they play.
	CoverVideo string  `json:"coverVideo,omitempty"`
	Poster     string  `json:"poster,omitempty"`
	Tracks     []Entry `json:"tracks"`
	Folders    []Entry `json:"folders"` // subfolders
	// Work is the details of this folder or of the work it is part of.
	Work *WorkInfo `json:"work,omitempty"`
	workExtras
	PV *pvInfo `json:"pv,omitempty"`
	// Series is as in the listing: "on" shows the folder as a series.
	Series string `json:"series,omitempty"`
}

var (
	backdropNames = []string{"backdrop", "fanart", "background"}
	backdropExts  = []string{"jpg", "jpeg", "png", "webp"}
)

// backdropOf picks the folder's backdrop image among its children:
// backdrop.* before fanart.* before background.*, then by extension.
func backdropOf(children []index.FileRow) (index.FileRow, bool) {
	best, bestRank := index.FileRow{}, -1
	for _, c := range children {
		if c.IsDir || c.Kind != media.KindImage {
			continue
		}
		dot := strings.LastIndexByte(c.Name, '.')
		if dot < 0 {
			continue
		}
		base, ext := strings.ToLower(c.Name[:dot]), strings.ToLower(c.Name[dot+1:])
		bi, ei := indexOf(backdropNames, base), indexOf(backdropExts, ext)
		if bi < 0 || ei < 0 {
			continue
		}
		if rank := bi*len(backdropExts) + ei; bestRank < 0 || rank < bestRank {
			best, bestRank = c, rank
		}
	}
	return best, bestRank >= 0
}

func indexOf(list []string, s string) int {
	for i, v := range list {
		if v == s {
			return i
		}
	}
	return -1
}

func (s *server) folder(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	root, row, code, msg := s.resolveEntry(p)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	if !row.IsDir {
		writeErr(w, http.StatusBadRequest, "not a directory")
		return
	}
	if vol, off := s.offlineVolume(root.Name, row.Rel); off {
		writeOffline(w, vol)
		return
	}
	uid := userID(r)
	children, err := s.Store.Children(root.Name, row.Rel)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	if children, err = covers.NotArt(s.Store.DB, children); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	it, isItem, err := s.Store.Item(row.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	var tracks, folders []index.FileRow
	for _, c := range children {
		if c.IsDir && !strings.HasPrefix(c.Name, ".") {
			folders = append(folders, c)
		}
	}
	if isItem {
		main := map[int64]bool{}
		for _, id := range it.Main {
			main[id] = true
		}
		for _, c := range children {
			if main[c.ID] {
				tracks = append(tracks, c)
			}
		}
	} else {
		for _, c := range children {
			// cover.mp4 is the folder's art, not something to play.
			if isPlayable(c) && !strings.HasPrefix(c.Name, ".") && !media.IsCover(c.Name) {
				tracks = append(tracks, c)
			}
		}
	}
	// One call for the folder, its tracks and its subfolders: they share the
	// tags, marks and progress it loads.
	rows := append(append([]index.FileRow{row}, tracks...), folders...)
	all, err := buildEntries(s.Deps, uid, rows, sortSpec{Key: "name"})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	var self Entry
	trackEntries, folderEntries := []Entry{}, []Entry{}
	for _, e := range all {
		switch {
		case e.ID == row.ID:
			self = e
		case e.Kind == string(media.KindDir):
			folderEntries = append(folderEntries, e)
		default:
			trackEntries = append(trackEntries, e)
		}
	}
	if err := s.unblockInside(uid, root.Name, row.Rel, folderEntries); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	coverVid := it.CoverVideo
	if coverVid == 0 {
		// A subfolder of audio uses the clip of the folder above, like its picture.
		if coverVid, err = s.coverVideoNear(root.Name, row.Rel); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
	}
	if coverVid, err = s.clipOf(root.Name, row.Rel, coverVid); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	out := folderResponse{Entry: self, Title: row.Name, Tracks: trackEntries, Folders: folderEntries}
	if out.Entry.Label != "" {
		out.Title = out.Entry.Label
	}
	if out.Work, out.workExtras, err = s.workPage(uid, row, tracks, folders); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	if out.Docs, err = s.docsIn(uid, row, out.Work != nil); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	if out.Series, err = s.seriesState(row); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	if b, ok := backdropOf(children); ok {
		out.Backdrop = "/api/file/" + strconv.FormatInt(b.ID, 10)
	} else if coverVid != 0 {
		out.BackdropVideo = "/api/file/" + strconv.FormatInt(coverVid, 10)
	}
	if coverVid != 0 {
		out.CoverVideo = "/api/file/" + strconv.FormatInt(coverVid, 10)
	}
	if out.Entry.Item != nil {
		out.Poster = out.Entry.Item.Tile
	}
	if out.Poster == "" {
		out.Poster = out.Entry.Cover
	}
	// No cover anywhere: the first track's own picture (a frame or embedded art).
	for i := 0; i < len(trackEntries) && out.Poster == ""; i++ {
		out.Poster = trackEntries[i].Thumb
	}
	if err := s.pageArt(uid, row, &out); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- playback decision ----

type playResponse struct {
	Mode       string `json:"mode"` // direct | remux | transcode | unsupported
	URL        string `json:"url,omitempty"`
	DurationMs int64  `json:"durationMs"`
	Reason     string `json:"reason,omitempty"`
	// Video is the codec of a video file's picture, "" when it has none or
	// that is not known: a player that shows no picture can tell it should.
	Video string `json:"video,omitempty"`
	// VideoCopy is set for transcode: true when only the audio is converted.
	VideoCopy *bool `json:"videoCopy,omitempty"`
	// Pieces is where the same stream can be had in short pieces, for a player
	// that puts them together itself; "" when it can't.
	Pieces string `json:"pieces,omitempty"`
	// Qualities are the choices for the player's quality menu (videos only).
	Qualities []string `json:"qualities,omitempty"`
	// AudioTracks are the choices for the sound, given when there are two or
	// more; Audio is the one this answer plays.
	AudioTracks []audioTrack `json:"audioTracks,omitempty"`
	Audio       int          `json:"audio,omitempty"`
}

var (
	directVideoExt = map[string]bool{"mp4": true, "m4v": true, "mov": true, "webm": true}
	remuxVideoExt  = map[string]bool{"mkv": true, "ts": true, "m2ts": true, "mts": true, "avi": true}
	directAudioExt = map[string]bool{"mp3": true, "m4a": true, "aac": true, "flac": true, "wav": true, "ogg": true, "oga": true, "opus": true}
	// audio codecs a browser plays inside MP4 (what a remux produces)
	mp4Audio = map[string]bool{"aac": true, "mp3": true, "opus": true, "flac": true}
)

func videoOK(codec string, hevc bool) bool {
	switch codec {
	case "h264", "vp8", "vp9", "av1":
		return true
	case "hevc":
		return hevc
	}
	return false
}

// playMode decides how a file can reach the browser: "direct", "remux" or
// "transcode" (vcopy: only the audio is converted). Empty codecs (not probed
// yet) are given the benefit of the doubt.
func playMode(kind media.Kind, ext, vcodec, acodec string, hevc bool) (mode string, vcopy bool) {
	ext = strings.ToLower(ext)
	aOK := func(inMP4 bool) bool {
		if acodec == "" {
			return true
		}
		if inMP4 {
			return mp4Audio[acodec]
		}
		return mp4Audio[acodec] || acodec == "vorbis" || strings.HasPrefix(acodec, "pcm_")
	}
	if kind == media.KindAudio {
		switch {
		case directAudioExt[ext] && aOK(false):
			return "direct", false
		case mp4Audio[acodec]:
			return "remux", false
		}
		return "transcode", true
	}
	if vcodec != "" && !videoOK(vcodec, hevc) {
		return "transcode", false
	}
	switch {
	case directVideoExt[ext]:
		if ext == "webm" && acodec != "" && acodec != "opus" && acodec != "vorbis" {
			return "transcode", true
		}
		if ext != "webm" && !aOK(true) {
			return "transcode", true
		}
		return "direct", false
	case remuxVideoExt[ext], vcodec != "":
		if !aOK(true) {
			return "transcode", true
		}
		return "remux", false
	}
	return "transcode", false // unknown container, not probed yet: let ffmpeg try
}

func (s *server) codecs(id int64) (video, audio string, err error) {
	var raw sql.NullString
	if err := s.Store.DB.QueryRow(`SELECT codecs FROM files WHERE id=?`, id).Scan(&raw); err != nil {
		return "", "", err
	}
	if !raw.Valid || raw.String == "" {
		return "", "", nil
	}
	var c struct{ Video, Audio string }
	if err := json.Unmarshal([]byte(raw.String), &c); err != nil {
		return "", "", nil // unreadable: treat as not probed
	}
	return strings.ToLower(c.Video), strings.ToLower(c.Audio), nil
}

func (s *server) play(w http.ResponseWriter, r *http.Request) {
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
	row = s.probeNow(r.Context(), row)
	v, a, err := s.codecs(row.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	q := r.URL.Query()
	ext := strings.TrimPrefix(path.Ext(row.Name), ".")
	out := playResponse{DurationMs: row.DurationMs}
	canTranscode := s.transcodeSem != nil
	pick, ok := audioParam(q)
	var tracks []audioTrack
	var unread error
	// Reading them takes a moment, so only videos and requests that name one.
	if ok && (row.Kind == media.KindVideo || q.Has("audio")) {
		if abs, err := s.absPath(row); err == nil {
			tracks, unread = s.tracksIn(r.Context(), row, abs)
		}
	}
	// The first track can be had without reading them, so a failed look does not refuse it.
	if ok && pick > 0 && unread != nil {
		writeUnread(w, unread)
		return
	}
	if !ok || (q.Has("audio") && pick >= len(tracks) && unread == nil) {
		writeErr(w, http.StatusBadRequest, "invalid audio")
		return
	}
	// wanted is the track asked for, -1: none, so the file plays as it is.
	wanted, byDefault := -1, defaultTrack(tracks)
	if q.Has("audio") && len(tracks) > 0 {
		wanted = pick
	} else if len(tracks) > 1 {
		wanted = trackIn(tracks, s.audioLang(userID(r)))
	}
	// A wished language is no reason to leave a file unplayable (VP8 can't be copied into MP4).
	if v == "vp8" && !canTranscode && !q.Has("audio") {
		wanted = -1
	}
	if pick = max(wanted, 0); wanted >= 0 {
		a = tracks[pick].Codec
	}
	mode, vcopy := playMode(row.Kind, ext, v, a, q.Get("hevc") == "1")
	switch {
	case mode == "direct" && wanted < 0:
		pick = byDefault
	// Played directly, a file gives the track it marks as default, else the first.
	case mode == "direct" && wanted != byDefault, mode == "remux" && v == "vp8" && pick > 0:
		switch {
		case v == "vp8":
			mode = "transcode"
		case a != "" && !mp4Audio[a]:
			mode, vcopy = "transcode", true
		default:
			mode = "remux"
		}
	}
	if len(tracks) > 1 {
		out.AudioTracks, out.Audio = tracks, pick
	}
	height := 0
	// A video file with only sound in it has no picture to convert or scale.
	picture := row.Kind == media.KindVideo && (v != "" || a == "")
	// With transcoding off there is no quality to choose, and a requested
	// height is ignored: a file that plays direct never becomes unsupported.
	if row.Kind == media.KindVideo {
		out.Video = v
	}
	if picture && canTranscode {
		out.Qualities = qualities(row.Height)
		if h, err := strconv.Atoi(q.Get("q")); err == nil && indexOf(out.Qualities, q.Get("q")) > 0 {
			height = h
		}
	}
	// A lower quality, or a player that could not show the video as it is
	// (copied next to converted sound included), means converting it too.
	force := q.Get("force") == "1" && (mode == "direct" || mode == "remux" || vcopy)
	switch {
	case picture && canTranscode && (height > 0 || force):
		mode, vcopy = "transcode", false
	case force && row.Kind == media.KindAudio:
		mode, vcopy = "transcode", true
	}
	id := strconv.FormatInt(row.ID, 10)
	switch mode {
	case "direct":
		out.URL = "/api/file/" + id
	case "remux":
		out.URL = "/api/remux/" + id
		if pick > 0 {
			out.URL += "?audio=" + strconv.Itoa(pick)
		}
	case "transcode":
		if !vcopy && s.transcodeSem == nil {
			mode = "unsupported"
			out.Reason = "this video needs transcoding, which is turned off on this server (ME_TRANSCODE_LIMIT=0)"
			break
		}
		u := "/api/transcode/" + id + "?vcopy=0"
		if vcopy {
			u = "/api/transcode/" + id + "?vcopy=1"
		}
		if height > 0 {
			u += "&q=" + strconv.Itoa(height)
		}
		if pick > 0 {
			u += "&audio=" + strconv.Itoa(pick)
		}
		out.URL = u
		out.VideoCopy = &vcopy
	}
	// Asked for the file as it is: a copy that plays directly is better than converting.
	// force: it was tried and did not show, so the original is converted.
	if u := s.helperURL(r, row, v, q.Get("hevc") == "1"); u != "" && height == 0 && pick == 0 && q.Get("force") != "1" {
		mode, out.URL, out.VideoCopy = "direct", u, nil
	}
	out.Mode = mode
	if (mode == "remux" || mode == "transcode") && s.Pieces != nil && row.DurationMs > 0 {
		out.Pieces = "/api/pieces/" + id + "?mode=remux"
		if pick > 0 {
			out.Pieces += "&audio=" + strconv.Itoa(pick)
		}
		if mode == "transcode" {
			out.Pieces = strings.Replace(out.URL, "/api/transcode/", "/api/pieces/", 1)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// qualities are the quality choices for a video of the given height:
// "original" plus the standard heights below it (both when unknown).
func qualities(height int) []string {
	out := []string{"original"}
	for _, h := range []int{1080, 720} {
		if height == 0 || height > h {
			out = append(out, strconv.Itoa(h))
		}
	}
	return out
}

// ---- remux ----

// Streams are cut into half-second fragments rather than one per keyframe:
// the browser can only start playing once a whole fragment has arrived, and
// a film with a 10 s keyframe interval at 15 Mb/s would need ~17 MB first.
const (
	fragMovflags = "empty_moov+default_base_moof"
	fragDuration = "500000" // µs
)

// probeNow probes a file the background indexer hasn't reached yet, so
// playback knows its length and codecs (a piped stream can't tell the
// browser how long it is). The result is stored like a probe job's. On any
// failure the row is returned unchanged and playback goes on without it.
func (s *server) probeNow(ctx context.Context, row index.FileRow) index.FileRow {
	if row.Probed || s.Gen == nil || s.Gen.R == nil {
		return row
	}
	abs, err := s.absPath(row)
	if err != nil {
		return row
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res := probe.Probe(ctx, s.Gen.R, abs)
	// A broken result could be a drive hiccup: leave that to the probe job,
	// which checks the volume before recording it.
	if res.Canceled || res.Broken != "" {
		return row
	}
	if err := s.whole.SetProbe(row.ID, res, row.MTime); err != nil {
		slog.Warn("play: store probe result", "err", err)
		return row
	}
	if u, err := s.Store.Get(row.ID); err == nil {
		return u
	}
	return row
}

// remuxArgs are ffmpeg's arguments to repackage abs (from second t) as
// fragmented MP4 on stdout without re-encoding.
func remuxArgs(abs string, t float64, audioOnly, adts bool) []string {
	return remuxTrackArgs(abs, t, audioOnly, adts, 0)
}

// remuxTrackArgs is remuxArgs with the n-th audio track instead of the first.
func remuxTrackArgs(abs string, t float64, audioOnly, adts bool, n int) []string {
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	if t > 0 {
		args = append(args, "-ss", strconv.FormatFloat(t, 'f', 3, 64))
	}
	args = append(args, "-i", abs)
	if audioOnly {
		args = append(args, "-map", "0:a:"+strconv.Itoa(n), "-vn")
	} else {
		args = append(args, "-map", "0:v:0?", "-map", "0:a:"+strconv.Itoa(n)+"?")
	}
	args = append(args, "-c", "copy", "-sn", "-dn")
	if adts {
		args = append(args, "-bsf:a", "aac_adtstoasc")
	}
	return append(args,
		"-movflags", fragMovflags, "-frag_duration", fragDuration, "-f", "mp4", "pipe:1")
}

// absPath is the symlink-resolved absolute path of row, checked to stay
// inside its root.
func (s *server) absPath(row index.FileRow) (string, error) {
	root, _, err := s.Roots.Split(row.Root)
	if err != nil {
		return "", err
	}
	abs, err := s.Roots.Abs(root, row.Rel)
	if err != nil {
		return "", err
	}
	evalRoot, err := filepath.EvalSymlinks(root.Path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(evalRoot, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("outside root")
	}
	return resolved, nil
}

func defaultRemuxCmd(ctx context.Context, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "ffmpeg", args...)
}

func (s *server) remux(w http.ResponseWriter, r *http.Request) {
	row, ok := s.rowByID(w, r)
	if !ok {
		return
	}
	if !isPlayable(row) {
		writeErr(w, http.StatusBadRequest, "not an audio or video file")
		return
	}
	var t float64
	if v := r.URL.Query().Get("t"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 || f != f || f > 1e7 {
			writeErr(w, http.StatusBadRequest, "invalid t")
			return
		}
		t = f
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
	n, track, ok := s.wantedAudio(w, r, row, abs)
	if !ok {
		return
	}
	if !acquire(r.Context(), s.remuxSem) {
		writeErr(w, http.StatusTooManyRequests, "too many videos are being prepared, try again shortly")
		return
	}
	defer func() { <-s.remuxSem }()
	_, acodec, _ := s.codecs(row.ID)
	if track != "" {
		acodec = track
	}
	s.streamFFmpeg(w, r, row, [][]string{remuxTrackArgs(abs, t, row.Kind == media.KindAudio, adts(row, acodec), n)},
		"this file could not be repackaged for the browser")
}

// streamFFmpeg runs ffmpeg with each argument list in turn until one produces
// output, and streams that output as MP4. The headers are held back until
// output exists, so a failure can still be answered with an error (failMsg,
// 422) and the next attempt can take over.
func (s *server) streamFFmpeg(w http.ResponseWriter, r *http.Request, row index.FileRow, attempts [][]string, failMsg string) {
	var (
		cmd    *exec.Cmd
		stdout io.Reader
		stderr bytes.Buffer
		n      int
		rerr   error
	)
	buf := make([]byte, 64<<10)
	for i, args := range attempts {
		stderr.Reset()
		c := s.remuxCmd(r.Context(), args...)
		c.WaitDelay = 2 * time.Second
		c.Stderr = &limitedWriter{w: &stderr, n: 4096}
		p, err := c.StdoutPipe()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
		if err := c.Start(); err != nil {
			slog.Error("start ffmpeg", "err", err)
			writeErr(w, http.StatusInternalServerError, "could not start ffmpeg")
			return
		}
		n, rerr = io.ReadAtLeast(p, buf, 1)
		if n > 0 {
			cmd, stdout = c, p
			break
		}
		werr := c.Wait()
		if r.Context().Err() != nil {
			return
		}
		slog.Warn("ffmpeg produced no output", "file", row.Rel, "attempt", i+1, "of", len(attempts),
			"err", werr, "rerr", rerr, "stderr", strings.TrimSpace(stderr.String()))
	}
	if cmd == nil {
		writeErr(w, http.StatusUnprocessableEntity, failMsg)
		return
	}
	h := w.Header()
	if row.Kind == media.KindAudio {
		h.Set("Content-Type", "audio/mp4")
	} else {
		h.Set("Content-Type", "video/mp4")
	}
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	for {
		if _, err := w.Write(buf[:n]); err != nil {
			break // client went away; the context kills ffmpeg
		}
		if flusher != nil {
			flusher.Flush()
		}
		if rerr != nil {
			break
		}
		n, rerr = stdout.Read(buf)
		if n == 0 && rerr != nil {
			break
		}
	}
	if err := cmd.Wait(); err != nil && r.Context().Err() == nil {
		slog.Warn("ffmpeg ended with error", "file", row.Rel, "err", err, "stderr", strings.TrimSpace(stderr.String()))
	}
}

// limitedWriter keeps the first n bytes written to it.
type limitedWriter struct {
	w io.Writer
	n int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}

// ---- keyframe ----

// Stream copy can only start on a keyframe, so a remux asked to start at t
// really starts at the keyframe before t. The player asks for that time first
// and uses it as the stream's offset, so the shown time matches the picture.

func defaultProbeCmd(ctx context.Context, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "ffprobe", args...)
}

// keyframeArgs lists the video keyframes in the 30 s before t.
func keyframeArgs(abs string, t float64) []string {
	from := t - 30
	if from < 0 {
		from = 0
	}
	f := func(x float64) string { return strconv.FormatFloat(x, 'f', 3, 64) }
	return []string{"-v", "error", "-select_streams", "v:0", "-skip_frame", "nokey",
		"-read_intervals", f(from) + "%" + f(t+0.05),
		"-show_entries", "frame=pts_time,best_effort_timestamp_time:format=start_time",
		"-of", "json", abs}
}

// keyframeBefore picks the last keyframe at or before t from ffprobe's JSON,
// as a time from the start of the file (ffprobe times include start_time,
// ffmpeg's -ss does not). It returns t when nothing usable is found.
func keyframeBefore(out []byte, t float64) float64 {
	var v struct {
		Frames []struct {
			PTS  string `json:"pts_time"`
			Best string `json:"best_effort_timestamp_time"`
		} `json:"frames"`
		Format struct {
			Start string `json:"start_time"`
		} `json:"format"`
	}
	if json.Unmarshal(out, &v) != nil {
		return t
	}
	start, _ := strconv.ParseFloat(v.Format.Start, 64)
	best := -1.0
	for _, fr := range v.Frames {
		s := fr.PTS
		if s == "" || s == "N/A" {
			s = fr.Best
		}
		x, err := strconv.ParseFloat(s, 64)
		if err != nil {
			continue
		}
		x -= start
		if x <= t+0.001 && x > best {
			best = x
		}
	}
	if best < 0 {
		return t
	}
	return best
}

// keyframe answers GET /api/keyframe/{id}?t= with {"t": seconds}.
func (s *server) keyframe(w http.ResponseWriter, r *http.Request) {
	row, ok := s.rowByID(w, r)
	if !ok {
		return
	}
	t, err := strconv.ParseFloat(r.URL.Query().Get("t"), 64)
	if err != nil || t < 0 || t != t || t > 1e7 {
		writeErr(w, http.StatusBadRequest, "invalid t")
		return
	}
	if row.Kind != media.KindVideo || t == 0 {
		writeJSON(w, http.StatusOK, map[string]float64{"t": t})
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
	if k, ok := s.points(r.Context(), row, abs).Before(int64(math.Round(t * 1000))); ok {
		writeJSON(w, http.StatusOK, map[string]float64{"t": float64(k) / 1000})
		return
	}
	// The file has no list of them: look near t.
	// When every probe slot is busy, fall back to t: the shown time may then be a little off.
	if !acquire(r.Context(), s.probeSem) {
		writeJSON(w, http.StatusOK, map[string]float64{"t": t})
		return
	}
	defer func() { <-s.probeSem }()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	out, err := s.probeCmd(ctx, keyframeArgs(abs, t)...).Output()
	if err != nil {
		slog.Debug("keyframe probe failed", "err", err)
		out = nil
	}
	writeJSON(w, http.StatusOK, map[string]float64{"t": keyframeBefore(out, t)})
}
