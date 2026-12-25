package api

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/covers"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/subs"
)

// ---- what people add to the subtitles: files, files found elsewhere, timing ----

const (
	maxAdded  = 4 << 20
	msgAdded  = "That file is over 4 MB."
	maxOffset = 10 * 60 * 1000 // ms, either way
	matchRead = 20             // files opened to see whether their times fit
)

// What accounts may keep in the app's own data; variables so tests can shrink them.
var (
	maxAddedPerFile       = 20        // files added to one video or song
	maxAddedBytes   int64 = 200 << 20 // all of one account's files
)

const (
	msgAddedFull  = "This video or song already has 20 added subtitle files. Remove one first."
	msgAddedQuota = "Your added subtitle files would pass 200 MB. Remove some first."
)

var addExts = map[string]bool{"srt": true, "vtt": true, "ass": true, "lrc": true, "txt": true}

func (s *server) registerSubs(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/subs/add", s.addSub)
	mux.HandleFunc("DELETE /api/subs/added/{id}", s.deleteSub)
	mux.HandleFunc("GET /api/subs/matches", s.subMatches)
	mux.HandleFunc("GET /api/subs/online", s.searchOnline) // subs_online.go
	mux.HandleFunc("POST /api/subs/online", s.keepOnline)
	mux.Handle("PUT /api/subs/link", s.adminOnly(s.linkSub))
	mux.HandleFunc("PUT /api/subs/offset", s.offsetSub)
	mux.HandleFunc("GET /api/subs/translation", s.getTranslation)
	mux.HandleFunc("POST /api/subs/translation", s.postTranslation)
}

// subMedia resolves the video or song ?path= means, on a drive that is there.
func (s *server) subMedia(w http.ResponseWriter, p string) (config.Root, index.FileRow, bool) {
	root, row, code, msg := s.resolveEntry(p)
	if code != 0 {
		writeErr(w, code, msg)
		return root, row, false
	}
	if !isPlayable(row) {
		writeErr(w, http.StatusBadRequest, "not an audio or video file")
		return root, row, false
	}
	if vol, off := s.offlineVolume(row.Root, row.Rel); off {
		writeOffline(w, vol)
		return root, row, false
	}
	return root, row, true
}

// trackKey is a track's id as it is kept: file rows are deleted and their ids
// used again, so a file is named by where it is.
func (s *server) trackKey(id string, row index.FileRow) (string, error) {
	bad := &subError{http.StatusBadRequest, "invalid track"}
	if len(id) < 2 {
		return "", bad
	}
	n, err := strconv.ParseInt(id[1:], 10, 64)
	if err != nil || n < 0 {
		return "", bad
	}
	switch id[0] {
	case 's':
		if row.Kind != media.KindVideo {
			return "", bad
		}
	case 'a':
		var x int
		err := s.Store.DB.QueryRow(`SELECT 1 FROM subtitle_added WHERE id=? AND root=? AND rel=?`, n, row.Root, row.Rel).Scan(&x)
		if errors.Is(err, sql.ErrNoRows) {
			return "", errNoSub
		}
		return id, err
	case 'f':
		f, err := s.Store.Get(n)
		if errors.Is(err, sql.ErrNoRows) || err == nil && f.Kind != media.KindSubtitle {
			return "", errNoSub
		}
		return "f:" + join(f.Root, f.Rel), err
	default:
		return "", bad
	}
	return id, nil
}

// trackID is the public id of a kept key, "" when its file is gone.
func (s *server) trackID(key string) string {
	p, isFile := strings.CutPrefix(key, "f:")
	if !isFile {
		return key
	}
	root, rel, _ := strings.Cut(p, "/")
	f, err := s.Store.Lookup(root, rel)
	if err != nil {
		return ""
	}
	return "f" + strconv.FormatInt(f.ID, 10)
}

func fileTrack(f index.FileRow, from string) subTrack {
	_, e := splitExt(f.Name)
	id := strconv.FormatInt(f.ID, 10)
	return subTrack{ID: "f" + id, Label: f.Name, Format: e, URL: "/api/subtitle/" + id, From: from, Path: join(f.Root, f.Rel)}
}

// tracksOf are all the tracks of a video or song for one user: those beside
// and inside it, those found elsewhere and those added.
func (s *server) tracksOf(ctx context.Context, row index.FileRow, u auth.User) ([]subTrack, error) {
	out, err := s.filesBeside(ctx, row)
	if err != nil {
		return nil, err
	}
	listed := map[string]bool{}
	for i := range out {
		listed[out[i].ID] = true
		out[i].From = "beside"
		if strings.HasPrefix(out[i].ID, "s") {
			out[i].From = "inside"
		}
	}
	linked, err := s.linkedFiles(ctx, row, 1)
	if err != nil {
		return nil, err
	}
	for _, f := range linked {
		if t := fileTrack(f, "found"); !listed[t.ID] {
			out = append(out, t)
		}
	}
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT id, name, format, user_id, heard, web, at FROM subtitle_added WHERE root=? AND rel=? ORDER BY heard, id`, row.Root, row.Rel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, owner, at int64
		var name, format string
		var heard, web bool
		if err := rows.Scan(&id, &name, &format, &owner, &heard, &web, &at); err != nil {
			return nil, err
		}
		n := strconv.FormatInt(id, 10)
		lang, again := "", ""
		if web { // looked for again, it has the same id too
			again = "&at=" + strconv.FormatInt(at, 10)
		}
		if heard { // "From the sound (ja).srt" says which
			// Made again, it has the same id: another address, so no kept copy is shown.
			again = "&at=" + strconv.FormatInt(at, 10)
			_, after, _ := strings.Cut(name, "(")
			lang, _, _ = strings.Cut(after, ")")
		}
		out = append(out, subTrack{ID: "a" + n, Label: name, Lang: lang, Heard: heard, Format: format, From: "added",
			URL:     "/api/subtitle/" + strconv.FormatInt(row.ID, 10) + "?added=" + n + again,
			Untimed: format == "txt", Removable: u.IsAdmin || owner == u.ID})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	offsets := map[string]int64{}
	or, err := s.Store.DB.QueryContext(ctx, `SELECT track, ms FROM subtitle_offsets WHERE user_id=? AND root=? AND rel=?`, u.ID, row.Root, row.Rel)
	if err != nil {
		return nil, err
	}
	defer or.Close()
	for or.Next() {
		var k string
		var ms int64
		if err := or.Scan(&k, &ms); err != nil {
			return nil, err
		}
		offsets[k] = ms
	}
	if err := or.Err(); err != nil {
		return nil, err
	}
	or.Close()
	for i := range out {
		if len(offsets) == 0 {
			break
		}
		if k, err := s.trackKey(out[i].ID, row); err == nil {
			out[i].Offset = offsets[k]
		}
	}
	if out == nil {
		out = []subTrack{}
	}
	return out, nil
}

// links are the files elsewhere that somebody said belong to row (use 1) or
// don't (0), on drives that are there.
func (s *server) linkedFiles(ctx context.Context, row index.FileRow, use int) ([]index.FileRow, error) {
	found, err := s.Store.Select(ctx, `f.is_dir=0 AND EXISTS(SELECT 1 FROM subtitle_links l WHERE l.root=? AND l.rel=?
		AND l.from_root=f.root AND l.from_rel=f.rel AND l.use=?)`, "f.name", []any{row.Root, row.Rel, use}, 0, s.fileThere)
	return found, err
}

func (s *server) fileThere(f index.FileRow) bool {
	_, off := s.offlineVolume(f.Root, f.Rel)
	return !off
}

// addSub takes a file a person picked: kept in the app, or (?beside=1, admins)
// saved next to the video or song under its name.
func (s *server) addSub(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	q := r.URL.Query()
	beside := q.Get("beside") == "1"
	if beside && !u.IsAdmin {
		writeErr(w, http.StatusForbidden, "Only an admin can save files in folders.")
		return
	}
	root, row, ok := s.subMedia(w, q.Get("path"))
	if !ok {
		return
	}
	const room = 64 << 10 // the form around the file
	r.Body = http.MaxBytesReader(w, r.Body, maxAdded+room)
	if err := r.ParseMultipartForm(maxAdded + room); err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			writeErr(w, http.StatusRequestEntityTooLarge, msgAdded)
		} else {
			writeErr(w, http.StatusBadRequest, "send the file as a form")
		}
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, head, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "no file")
		return
	}
	defer file.Close()
	if head.Size > maxAdded {
		writeErr(w, http.StatusRequestEntityTooLarge, msgAdded)
		return
	}
	charset := r.FormValue("charset")
	if charset != "" && !knownCharset(charset) {
		writeErr(w, http.StatusBadRequest, "unknown charset")
		return
	}
	name := path.Base(strings.ReplaceAll(head.Filename, `\`, "/"))
	if utf8.RuneCountInString(name) > 200 {
		name = string([]rune(name)[:200])
	}
	body, err := io.ReadAll(file)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "the file did not arrive whole")
		return
	}
	text, format, ok := s.readAdded(w, r, name, body, charset)
	if !ok {
		return
	}
	if !beside {
		s.keepAdded(w, row, u, name, format, charset, body)
		return
	}
	// Only what the list would then show may be saved.
	switch {
	case format == "txt":
		writeErr(w, http.StatusUnprocessableEntity, "A text without times can only be kept in the app.")
		return
	case format == "lrc" && row.Kind != media.KindAudio:
		writeErr(w, http.StatusUnprocessableEntity, "Lyrics can only be saved next to a song.")
		return
	}
	if charset != "" {
		body = text // so it is read the same way from the folder
	}
	dir, err := s.Roots.Abs(root, row.ParentRel)
	if err != nil {
		writeSubErr(w, r, errNoSub)
		return
	}
	base, _ := splitExt(row.Name)
	saved, err := subs.SaveBeside(dir, base, format, body)
	switch {
	case errors.Is(err, covers.ErrReadOnly):
		writeErr(w, http.StatusForbidden, msgReadOnly)
		return
	case errors.Is(err, covers.ErrFull):
		writeErr(w, http.StatusInsufficientStorage, msgFull)
		return
	case errors.Is(err, fs.ErrExist):
		writeErr(w, http.StatusConflict, "there are too many files of that name")
		return
	case err != nil:
		internalErr(w, "saving a subtitle file", err)
		return
	}
	slog.Info("saved a subtitle file", "root", row.Root, "folder", row.ParentRel, "file", saved)
	if s.Rescan != nil {
		// The watcher finds it too, but later or, on some drives, much later.
		done := make(chan error, 1)
		go func() { done <- s.Rescan(context.WithoutCancel(r.Context()), root, row.ParentRel) }()
		select {
		case err := <-done:
			if err != nil {
				slog.Warn("indexing a saved subtitle file", "err", err)
			}
		case <-time.After(saveWait):
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"saved": saved})
}

// readAdded is body as text and its format, when it may be added under name;
// else it has answered.
func (s *server) readAdded(w http.ResponseWriter, r *http.Request, name string, body []byte, charset string) ([]byte, string, bool) {
	_, ext := splitExt(name)
	text := decodeSub(body, charset)
	if !addExts[ext] || strings.IndexByte(string(text), 0) >= 0 {
		writeErr(w, http.StatusUnsupportedMediaType, "Add an SRT, VTT, ASS, LRC or text file.")
		return nil, "", false
	}
	format := subs.Format(string(text))
	vtt, err := s.textVTT(r.Context(), text, format, name)
	if err != nil {
		writeSubErr(w, r, err)
		return nil, "", false
	}
	if len(subs.ParseVTT(string(vtt))) == 0 {
		writeErr(w, http.StatusUnprocessableEntity, "there are no lines in this file")
		return nil, "", false
	}
	return text, format, true
}

// keepAdded keeps a file in the app for row, within the limits, and answers.
func (s *server) keepAdded(w http.ResponseWriter, row index.FileRow, u auth.User, name, format, charset string, body []byte) {
	var id int64
	err := s.Store.DB.QueryRow(`INSERT INTO subtitle_added(root,rel,name,format,charset,body,user_id,at)
		SELECT ?,?,?,?,?,?,?,?
		WHERE (SELECT COUNT(*) FROM subtitle_added WHERE root=? AND rel=? AND heard=0) < ?
		AND (SELECT COALESCE(SUM(length(body)),0) FROM subtitle_added WHERE user_id=? AND heard=0) + ? <= ?
		RETURNING id`, row.Root, row.Rel, name, format, charset, body, u.ID, time.Now().UnixMilli(),
		row.Root, row.Rel, maxAddedPerFile, u.ID, len(body), maxAddedBytes).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) { // one of the two limits
		var n int
		if err := s.Store.DB.QueryRow(`SELECT COUNT(*) FROM subtitle_added WHERE root=? AND rel=? AND heard=0`, row.Root, row.Rel).Scan(&n); err != nil {
			internalErr(w, "keeping a subtitle file", err)
			return
		}
		msg := msgAddedQuota
		if n >= maxAddedPerFile {
			msg = msgAddedFull
		}
		writeErr(w, http.StatusRequestEntityTooLarge, msg)
		return
	}
	if err != nil {
		internalErr(w, "keeping a subtitle file", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": "a" + strconv.FormatInt(id, 10)})
}

// addedVTT is an added file of row as WebVTT.
func (s *server) addedVTT(ctx context.Context, row index.FileRow, id int64, charset string) ([]byte, error) {
	var body []byte
	var name, chosen string
	err := s.Store.DB.QueryRowContext(ctx, `SELECT body, name, charset FROM subtitle_added WHERE id=? AND root=? AND rel=?`,
		id, row.Root, row.Rel).Scan(&body, &name, &chosen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNoSub
	}
	if err != nil {
		return nil, err
	}
	if charset == "" {
		charset = chosen
	}
	text := decodeSub(body, charset)
	return s.textVTT(ctx, text, subs.Format(string(text)), name)
}

// deleteSub removes an added file: who added it or an admin.
func (s *server) deleteSub(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	var root, rel string
	var owner int64
	err = s.Store.DB.QueryRow(`SELECT root, rel, user_id FROM subtitle_added WHERE id=?`, id).Scan(&root, &rel, &owner)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		internalErr(w, "removing a subtitle file", err)
		return
	}
	if owner != u.ID && !u.IsAdmin {
		writeErr(w, http.StatusForbidden, "Only who added it or an admin can remove it.")
		return
	}
	// Its id may be used again, so what hangs on it goes too.
	key := "a" + strconv.FormatInt(id, 10)
	for _, q := range []string{
		`DELETE FROM subtitle_offsets WHERE root=? AND rel=? AND track=?`,
		`DELETE FROM subtitle_tasks WHERE root=? AND rel=? AND track=?`,
	} {
		if _, err := s.Store.DB.Exec(q, root, rel, key); err != nil {
			internalErr(w, "removing a subtitle file", err)
			return
		}
	}
	// The one made from the sound: it is no longer "made" once it is gone.
	if _, err := s.Store.DB.Exec(`DELETE FROM hear_tasks WHERE root=? AND rel=? AND state='done'
		AND EXISTS(SELECT 1 FROM subtitle_added WHERE id=? AND heard=1)`, root, rel, id); err != nil {
		internalErr(w, "removing a subtitle file", err)
		return
	}
	// Its words for searching too. The whole database: a limited account only
	// sees that table through a view.
	if _, err := s.whole.DB.Exec(`DELETE FROM sub_texts WHERE root=? AND rel=? AND track=?`, root, rel, key); err != nil {
		internalErr(w, "removing a subtitle file", err)
		return
	}
	if _, err := s.Store.DB.Exec(`DELETE FROM subtitle_added WHERE id=?`, id); err != nil {
		internalErr(w, "removing a subtitle file", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type subMatch struct {
	Path  string   `json:"path"`
	Name  string   `json:"name"`
	Score int      `json:"score"`
	Why   []string `json:"why"`
}

// subMatches lists files anywhere on the drives that may belong to ?path=,
// best first.
func (s *server) subMatches(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	_, row, ok := s.subMedia(w, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	listed, err := s.tracksOf(r.Context(), row, u)
	if err != nil {
		internalErr(w, "listing subtitles", err)
		return
	}
	skip := map[string]bool{}
	for _, t := range listed {
		skip[t.ID] = true
	}
	refused, err := s.linkedFiles(r.Context(), row, 0)
	if err != nil {
		internalErr(w, "finding subtitles", err)
		return
	}
	for _, f := range refused {
		skip[fileTrack(f, "").ID] = true
	}
	found, err := s.matching(r.Context(), row, skip)
	if err != nil {
		if r.Context().Err() == nil {
			internalErr(w, "finding subtitles", err)
		}
		return
	}
	writeJSON(w, http.StatusOK, found)
}

// matching rates every subtitle file by its name, then reads the best ones to
// see whether their times fit.
func (s *server) matching(ctx context.Context, row index.FileRow, skip map[string]bool) ([]subMatch, error) {
	code := subs.CodeIn(row.Rel)
	type cand struct {
		f index.FileRow
		m subs.Match
	}
	var cands []cand
	_, err := s.Store.Select(ctx, `f.is_dir=0 AND f.kind='subtitle'`, "f.root, f.rel", nil, 0, func(f index.FileRow) bool {
		if _, e := splitExt(f.Name); !subFileExts[e] || skip["f"+strconv.FormatInt(f.ID, 10)] || !s.fileThere(f) {
			return false
		}
		same := f.Root == row.Root && row.ParentRel != "" && (f.ParentRel == row.ParentRel || path.Dir(f.ParentRel) == row.ParentRel) ||
			code != "" && subs.CodeIn(f.Rel) == code
		// A file a little short of likely may get there by its times.
		if m := subs.Rate(row.Name, f.Name, same); m.Score >= subs.Likely-20 {
			cands = append(cands, cand{f, m})
		}
		return false // nothing to collect
	})
	if err != nil {
		return nil, err
	}
	best := func(i, j int) bool { return cands[i].m.Score > cands[j].m.Score }
	sort.SliceStable(cands, best)
	cands = cands[:min(len(cands), matchRead)]
	for i := range cands {
		if raw, err := s.readSub(cands[i].f); err == nil {
			cands[i].m.Fit(subs.LastTime(decodeSub(raw, "")), row.DurationMs)
		}
	}
	sort.SliceStable(cands, best)
	out := []subMatch{}
	for _, c := range cands {
		if c.m.Score >= subs.Likely {
			out = append(out, subMatch{Path: join(c.f.Root, c.f.Rel), Name: c.f.Name, Score: c.m.Score, Why: c.m.Why})
		}
	}
	return out, nil
}

// linkSub says that a file elsewhere belongs to a video or song, or does not.
func (s *server) linkSub(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	var in struct {
		Path string `json:"path"`
		From string `json:"from"`
		Use  bool   `json:"use"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	_, row, ok := s.subMedia(w, in.Path)
	if !ok {
		return
	}
	_, from, code, msg := s.resolveEntry(in.From)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	if _, e := splitExt(from.Name); from.IsDir || from.Kind != media.KindSubtitle || !subFileExts[e] {
		writeErr(w, http.StatusBadRequest, "not a subtitle file")
		return
	}
	_, err := s.Store.DB.Exec(`INSERT INTO subtitle_links(root,rel,from_root,from_rel,use,user_id,at) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(root,rel,from_root,from_rel) DO UPDATE SET use=excluded.use, user_id=excluded.user_id, at=excluded.at`,
		row.Root, row.Rel, from.Root, from.Rel, in.Use, u.ID, time.Now().UnixMilli())
	if err != nil {
		internalErr(w, "linking a subtitle file", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// offsetSub keeps how much later a user wants a track to come.
func (s *server) offsetSub(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	var in struct {
		Path  string `json:"path"`
		Track string `json:"track"`
		MS    int64  `json:"ms"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if in.MS < -maxOffset || in.MS > maxOffset {
		writeErr(w, http.StatusBadRequest, "that is too far to move it")
		return
	}
	_, row, ok := s.subMedia(w, in.Path)
	if !ok {
		return
	}
	key, err := s.trackKey(in.Track, row)
	if err != nil {
		writeSubErr(w, r, err)
		return
	}
	if in.MS == 0 {
		_, err = s.Store.DB.Exec(`DELETE FROM subtitle_offsets WHERE user_id=? AND root=? AND rel=? AND track=?`, u.ID, row.Root, row.Rel, key)
	} else {
		_, err = s.Store.DB.Exec(`INSERT INTO subtitle_offsets(user_id,root,rel,track,ms) VALUES(?,?,?,?,?)
			ON CONFLICT(user_id,root,rel,track) DO UPDATE SET ms=excluded.ms`, u.ID, row.Root, row.Rel, key, in.MS)
	}
	if err != nil {
		internalErr(w, "moving a subtitle track", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// translated puts what is kept of a translation into the cues of a track;
// a line without one stays as it is.
func (s *server) translated(ctx context.Context, vtt []byte, lang string, both bool) ([]byte, error) {
	cues := subs.ParseVTT(string(vtt))
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT n, text FROM subtitle_lines WHERE doc=? AND lang=?`, subs.Doc(cues), lang)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var n int
		var text string
		if err := rows.Scan(&n, &text); err != nil {
			return nil, err
		}
		if n < 0 || n >= len(cues) || text == "" {
			continue
		}
		if both {
			text = cues[n].Text + "\n" + text
		}
		cues[n].Text = text
	}
	return subs.WriteVTT(cues), rows.Err()
}
