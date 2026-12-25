package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/subs"
	"github.com/davidho/media-explorer/internal/subsearch"
)

// ---- finding the moment in a song or video where words are said ----

const (
	linesDefault = 100
	linesMax     = 200
)

func (s *server) registerLines(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/lines", s.lines)
}

type lineHit struct {
	Entry   Entry    `json:"entry"`
	StartMs int64    `json:"startMs"`
	EndMs   int64    `json:"endMs"`
	Text    string   `json:"text"`
	Before  string   `json:"before,omitempty"`
	After   string   `json:"after,omitempty"`
	Marks   [][2]int `json:"marks"` // of the words in text, in characters
	Track   string   `json:"track"`
}

type linesResponse struct {
	Results []lineHit `json:"results"`
	Total   int       `json:"total"`
	More    bool      `json:"more,omitempty"` // there are more than were counted
	Indexed int       `json:"indexed"`        // videos and songs whose lines were read
	Left    int       `json:"left"`           // and still to read
}

// lines answers ?q= with the lines that have those words, in folder ?in=.
func (s *server) lines(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	words := subsearch.Words(qs.Get("q"))
	if len(words) == 0 {
		writeErr(w, http.StatusBadRequest, "q is required")
		return
	}
	limit, ok := queryLimit(r, linesDefault, linesMax)
	if !ok {
		writeErr(w, http.StatusBadRequest, "limit must be 1..1000")
		return
	}
	q := subsearch.Query{Words: words, Limit: min(limit, linesMax)}
	if in := qs.Get("in"); in != "" {
		root, rel, code, msg := s.resolveDir(in)
		if code != 0 {
			writeErr(w, code, msg)
			return
		}
		q.Root, q.Rel = root.Name, rel
	}
	uid := userID(r)
	fail := func(err error) {
		if r.Context().Err() == nil {
			internalErr(w, "searching subtitles", err)
		}
	}
	block := blockSet{}
	if qs.Get("blocked") != "show" {
		var err error
		if block, err = s.blocked(uid); err != nil {
			fail(err)
			return
		}
	}
	offline := s.offlineFunc()
	q.Keep = func(root, rel string) bool {
		return rel[0] != '.' && !strings.Contains(rel, "/.") && !block.has(root, rel) && !offline(index.FileRow{Root: root, Rel: rel})
	}
	hits, total, more, err := subsearch.Find(r.Context(), s.Store.DB, q)
	if err != nil {
		fail(err)
		return
	}
	out := linesResponse{Results: []lineHit{}, Total: total, More: more}
	if err := s.Store.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM (SELECT DISTINCT root, rel FROM sub_texts WHERE version<>'')`).Scan(&out.Indexed); err != nil {
		fail(err)
		return
	}
	for _, k := range s.Lines.Left() {
		if s.sees(k[0], k[1]) {
			out.Left++
		}
	}
	entries, err := s.hitEntries(r.Context(), uid, hits)
	if err != nil {
		fail(err)
		return
	}
	for _, h := range hits {
		e, ok := entries[h.File]
		if !ok {
			continue
		}
		track, moved, err := s.hitTrack(uid, h)
		if err != nil {
			fail(err)
			return
		}
		if track == "" {
			s.Lines.Wake() // the file it was read from is gone or renamed
			continue
		}
		out.Results = append(out.Results, lineHit{Entry: e, StartMs: max(0, h.StartMs+moved), EndMs: max(0, h.EndMs+moved),
			Text: h.Text, Before: h.Before, After: h.After, Marks: h.Marks, Track: track})
	}
	writeJSON(w, http.StatusOK, out)
}

// hitEntries are the entries of the files found, by their ids.
func (s *server) hitEntries(ctx context.Context, uid int64, hits []subsearch.Hit) (map[int64]Entry, error) {
	var ids []int64
	var keys []string
	out := map[int64]Entry{}
	seen := map[int64]bool{}
	for _, h := range hits {
		if !seen[h.File] {
			seen[h.File] = true
			ids, keys = append(ids, h.File), append(keys, join(h.Root, h.Rel))
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.Store.Select(ctx, `f.id IN `+idSet, "", []any{idsJSON(ids)}, 0, nil)
	if err != nil {
		return nil, err
	}
	entries, err := s.inOrder(uid, rows, keys)
	for _, e := range entries {
		out[e.ID] = e
	}
	return out, err
}

// hitTrack is the player's id of the track a line is from, and how much later
// than written this user has it show.
func (s *server) hitTrack(uid int64, h subsearch.Hit) (id string, moved int64, err error) {
	id, key := h.Track, h.Track
	if n, ok := strings.CutPrefix(h.Track, "a"); ok {
		var there bool
		if err := s.Store.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM subtitle_added WHERE id=? AND root=? AND rel=?)`, n, h.Root, h.Rel).Scan(&there); err != nil || !there {
			return "", 0, err
		}
	}
	if name, ok := strings.CutPrefix(h.Track, "f:"); ok {
		rel := path.Join(path.Dir(h.Rel), name)
		f, err := s.Store.Lookup(h.Root, rel)
		if errors.Is(err, sql.ErrNoRows) {
			return "", 0, nil
		}
		if err != nil {
			return "", 0, err
		}
		id, key = "f"+strconv.FormatInt(f.ID, 10), "f:"+join(h.Root, rel)
	}
	err = s.Store.DB.QueryRow(`SELECT ms FROM subtitle_offsets WHERE user_id=? AND root=? AND rel=? AND track=?`, uid, h.Root, h.Rel, key).Scan(&moved)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return id, moved, err
}

// ---- what there is to read (for subsearch.Indexer) ----

// cachedStreams are the streams of videos already taken out, by "<id>-<mtime>".
func (s *server) cachedStreams() map[string][]int {
	out := map[string][]int{}
	if s.Gen == nil || s.Gen.CacheDir == "" {
		return out
	}
	files, _ := os.ReadDir(filepath.Join(s.Gen.CacheDir, "subs")) // none yet: nothing
	for _, f := range files {
		name, ok := strings.CutSuffix(f.Name(), ".vtt")
		i := strings.LastIndexByte(name, '-')
		if !ok || i < 0 {
			continue
		}
		if n, err := strconv.Atoi(name[i+1:]); err == nil {
			out[name[:i]] = append(out[name[:i]], n)
		}
	}
	return out
}

func lineVersion(f index.FileRow) string {
	return strconv.FormatInt(f.Size, 10) + "-" + strconv.FormatInt(f.MTime, 10)
}

// linePlan lists every video and song with lines, from the index alone.
func (s *server) linePlan(ctx context.Context) ([]subsearch.Media, error) {
	found := map[[2]string][]subsearch.Source{}
	add := func(root, rel string, src subsearch.Source) {
		if rel[0] != '.' && !strings.Contains(rel, "/.") {
			k := [2]string{root, rel}
			found[k] = append(found[k], src)
		}
	}

	// Subtitle files: the folders that have one, itself or in a Subs folder.
	folders := map[[2]string]bool{}
	err := s.lineRows(ctx, `SELECT DISTINCT f.root, f.parent_rel FROM files f`+s.indexedBy("files_subs")+` WHERE f.kind='subtitle'`, func(rows *sql.Rows) error {
		var root, parent string
		if err := rows.Scan(&root, &parent); err != nil {
			return err
		}
		folders[[2]string{root, parent}] = true
		if subDirNames[strings.ToLower(baseName(parent))] {
			folders[[2]string{root, strings.TrimSuffix(strings.TrimSuffix(parent, baseName(parent)), "/")}] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for k := range folders {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		siblings, err := s.Store.Children(k[0], k[1])
		if err != nil {
			return nil, err
		}
		var nested []index.FileRow
		for _, d := range siblings {
			if d.IsDir && subDirNames[strings.ToLower(d.Name)] {
				kids, err := s.Store.Children(k[0], d.Rel)
				if err != nil {
					return nil, err
				}
				nested = append(nested, kids...)
			}
		}
		byID := map[string]index.FileRow{}
		for _, list := range [][]index.FileRow{siblings, nested} {
			for _, f := range list {
				byID["f"+strconv.FormatInt(f.ID, 10)] = f
			}
		}
		subsOf := sidecars(siblings, nested)
		for _, m := range siblings {
			if !isPlayable(m) {
				continue
			}
			for _, t := range subsOf(m) {
				f := byID[t.ID]
				name := f.Name
				if f.ParentRel != m.ParentRel {
					name = baseName(f.ParentRel) + "/" + name
				}
				add(m.Root, m.Rel, subsearch.Source{Key: "f:" + name, Version: lineVersion(f)})
			}
		}
	}

	// Added ones, those made from the sound too. A text without times has no moments.
	err = s.lineRows(ctx, `SELECT a.id, a.root, a.rel, a.at, length(a.body) FROM subtitle_added a
		CROSS JOIN files f ON f.root=a.root AND f.rel=a.rel WHERE a.format<>'txt' AND f.is_dir=0 AND f.kind IN ('audio','video')`, func(rows *sql.Rows) error {
		var id, at, size int64
		var root, rel string
		if err := rows.Scan(&id, &root, &rel, &at, &size); err != nil {
			return err
		}
		add(root, rel, subsearch.Source{Key: "a" + strconv.FormatInt(id, 10), Version: strconv.FormatInt(at, 10) + "-" + strconv.FormatInt(size, 10)})
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Streams inside videos.
	cached := s.cachedStreams()
	err = s.lineRows(ctx, `SELECT f.id, f.root, f.rel, f.size, f.mtime, f.text_subs FROM files f`+s.indexedBy("files_text_subs")+` WHERE f.kind='video' AND f.text_subs>0`, func(rows *sql.Rows) error {
		var f index.FileRow
		var n int
		if err := rows.Scan(&f.ID, &f.Root, &f.Rel, &f.Size, &f.MTime, &n); err != nil {
			return err
		}
		have := len(cached[strconv.FormatInt(f.ID, 10)+"-"+strconv.FormatInt(f.MTime, 10)])
		add(f.Root, f.Rel, subsearch.Source{Key: "s", Version: lineVersion(f), Deep: have < n})
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]subsearch.Media, 0, len(found))
	for k, src := range found {
		out = append(out, subsearch.Media{Root: k[0], Rel: k[1], Sources: src})
	}
	return out, nil
}

func (s *server) lineRows(ctx context.Context, q string, f func(*sql.Rows) error) error {
	rows, err := s.Store.DB.QueryContext(ctx, q)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := f(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// readable says whether f may be read in the background now: its drive is
// there and awake. done ends the read.
func (s *server) readable(f index.FileRow) (done func(), ok bool) {
	r, _, err := s.Roots.Split(f.Root)
	if err != nil || !s.fileThere(f) {
		return nil, false
	}
	// Only the mount point is asked, so a drive is not woken to find out.
	disk := s.Power.DiskOf(r, f.Rel)
	if s.Power.Asleep(disk) {
		return nil, false
	}
	return s.Power.Own(disk), true
}

// badFile: the file was read and holds nothing usable, so it is not read again
// until it changes. Anything else may pass.
func badFile(err error) bool {
	var se *subError
	return errors.As(err, &se) && (se.code == http.StatusUnprocessableEntity || se.code == http.StatusRequestEntityTooLarge || se.code == http.StatusBadRequest)
}

// stillThere says whether the file can still be asked for.
func (s *server) stillThere(f index.FileRow) bool {
	abs, err := s.absPath(f)
	if err != nil {
		return false
	}
	_, err = os.Stat(abs)
	return err == nil
}

// stopOnUse calls stop when the app is used; it ends with ctx.
func (s *server) stopOnUse(ctx context.Context, stop context.CancelFunc) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if s.Idle.Using() > 0 {
				stop()
				return
			}
		}
	}
}

// lineTracks reads one source of a video or song.
func (s *server) lineTracks(ctx context.Context, root, rel, key string) ([]subsearch.Track, error) {
	row, err := s.Store.Lookup(root, rel)
	if err != nil {
		return nil, subsearch.ErrLater // gone: the next plan drops it
	}
	one := func(vtt []byte, err error) ([]subsearch.Track, error) {
		switch {
		case badFile(err):
			return nil, nil
		case err != nil:
			return nil, subsearch.ErrLater
		}
		cues := subs.ParseVTT(string(vtt))
		if len(cues) == 0 {
			return nil, nil
		}
		return []subsearch.Track{{Key: key, Cues: cues}}, nil
	}
	if n, ok := strings.CutPrefix(key, "a"); ok {
		id, err := strconv.ParseInt(n, 10, 64)
		if err != nil {
			return nil, err
		}
		return one(s.addedVTT(ctx, row, id, ""))
	}
	if name, ok := strings.CutPrefix(key, "f:"); ok {
		f, err := s.Store.Lookup(root, path.Join(path.Dir(rel), name))
		if err != nil {
			return nil, subsearch.ErrLater
		}
		done, ok := s.readable(f)
		if !ok {
			return nil, subsearch.ErrLater
		}
		defer done()
		return one(s.fileVTT(ctx, f, ""))
	}
	if row.Kind != media.KindVideo {
		return nil, nil
	}
	// Streams taken out before need no drive.
	streams := s.cachedStreams()[strconv.FormatInt(row.ID, 10)+"-"+strconv.FormatInt(row.MTime, 10)]
	var count int
	if err := s.Store.DB.QueryRowContext(ctx, `SELECT COALESCE(text_subs, 0) FROM files WHERE id=?`, row.ID).Scan(&count); err != nil {
		return nil, err
	}
	cached := len(streams) >= count
	if !cached {
		done, ok := s.readable(row)
		if !ok {
			return nil, subsearch.ErrLater
		}
		defer done()
		// Someone came back: the video is theirs, and so is the one extraction
		// that may run at a time.
		var stop context.CancelFunc
		ctx, stop = context.WithCancel(ctx)
		defer stop()
		go s.stopOnUse(ctx, stop)
		tracks, err := s.filesBeside(ctx, row)
		if err != nil {
			return nil, err
		}
		streams = nil
		for _, t := range tracks {
			if n, err := strconv.Atoi(strings.TrimPrefix(t.ID, "s")); err == nil && strings.HasPrefix(t.ID, "s") {
				streams = append(streams, n)
			}
		}
		if len(streams) == 0 {
			return nil, subsearch.ErrLater // it could not be asked
		}
	}
	var out []subsearch.Track
	for _, n := range streams {
		var vtt []byte
		var err error
		if cached { // read here: nothing is asked of the video's drive
			vtt, err = os.ReadFile(filepath.Join(s.Gen.CacheDir, "subs", fmt.Sprintf("%d-%d-%d.vtt", row.ID, row.MTime, n)))
		} else {
			vtt, err = s.embeddedVTT(ctx, row, n)
		}
		switch {
		case errors.Is(err, errSubSlow):
			return nil, subsearch.ErrSlow
		case badFile(err) && s.stillThere(row): // a drive that dropped out is not the file's fault
			continue
		case err != nil:
			return nil, subsearch.ErrLater
		}
		if cues := subs.ParseVTT(string(vtt)); len(cues) > 0 {
			out = append(out, subsearch.Track{Key: "s" + strconv.Itoa(n), Cues: cues})
		}
	}
	return out, nil
}
