package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/subs"
)

// ---- translating subtitles: asking for it, and what the translator reads ----

const (
	maxWorkFiles = 200 // files of a whole work in one request
	maxWaiting   = 20  // files an account that is not an admin may have waiting
	msgWaiting   = "You can have at most 20 files waiting for a translation. Try again when some are done."
)

// ownTags are the language tags that say a track is already in a language.
var ownTags = map[string][]string{
	"zh-hant": {"zh", "zh-tw", "zh-hk", "zh-hant"},
	"zh-hans": {"zh", "zh-cn", "zh-sg", "zh-hans"},
	"en":      {"en"},
}

var fromOrder = map[string]int{"added": 0, "beside": 1, "found": 2, "inside": 3}

// bestTrack is the one to translate from: not already in lang, timed, Japanese
// or untagged before another language, a person's own choice before the rest.
func bestTrack(tracks []subTrack, lang string) (subTrack, bool) {
	var can []subTrack
	for _, t := range tracks {
		if !slices.Contains(ownTags[lang], t.Lang) && !t.Forced {
			can = append(can, t)
		}
	}
	rank := func(t subTrack) int {
		n := fromOrder[t.From]
		switch t.Lang {
		case "ja":
		case "":
			n += 10
		default:
			n += 20
		}
		if t.Heard { // a machine's hearing comes after anybody's writing
			n += 50
		}
		if t.Untimed {
			n += 100
		}
		return n
	}
	sort.SliceStable(can, func(i, j int) bool { return rank(can[i]) < rank(can[j]) })
	if len(can) == 0 {
		return subTrack{}, false
	}
	return can[0], true
}

// readTrack gives the translator the lines of a track (a kept key; "": the best).
func (s *server) readTrack(ctx context.Context, root, rel, key, lang string) ([]subs.Cue, string, error) {
	row, err := s.Store.Lookup(root, rel)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", errors.New("the file is gone")
	}
	if err != nil || !s.fileThere(row) {
		return nil, "", subs.ErrLater
	}
	tracks, err := s.tracksOf(ctx, row, auth.User{})
	if err != nil {
		return nil, "", subs.ErrLater
	}
	var t subTrack
	ok := false
	if key == "" {
		if t, ok = bestTrack(tracks, lang); !ok {
			return nil, "", errors.New("there is nothing to translate from")
		}
	} else {
		id := s.trackID(key)
		for _, x := range tracks {
			if x.ID == id {
				t, ok = x, true
			}
		}
		if !ok {
			return nil, "", errors.New("that track is gone")
		}
	}
	vtt, from, err := s.trackVTT(ctx, row, t.ID)
	var se *subError
	switch {
	case errors.As(err, &se) && se.code == http.StatusTooManyRequests:
		return nil, "", subs.ErrLater
	case err != nil:
		return nil, "", err
	}
	cues := subs.ParseVTT(string(vtt))
	if len(cues) == 0 {
		return nil, "", errors.New("there are no lines in this track")
	}
	return cues, fmt.Sprintf("%d-%d", from.Size, from.MTime), nil
}

// trackVTT is the track of row with that id, and the file it came from.
func (s *server) trackVTT(ctx context.Context, row index.FileRow, id string) ([]byte, index.FileRow, error) {
	n, err := strconv.ParseInt(id[1:], 10, 64)
	if err != nil {
		return nil, row, errNoSub
	}
	switch id[0] {
	case 's':
		b, err := s.embeddedVTT(ctx, row, int(n))
		return b, row, err
	case 'a':
		b, err := s.addedVTT(ctx, row, n, "")
		return b, row, err
	}
	f, err := s.Store.Get(n)
	if err != nil {
		return nil, row, errNoSub
	}
	b, err := s.fileVTT(ctx, f, "")
	return b, f, err
}

type translationState struct {
	State   string `json:"state"` // "none", "waiting", "done" or "failed"
	Done    int    `json:"done"`  // lines; of a folder, files
	Total   int    `json:"total"`
	Problem string `json:"problem,omitempty"`
}

// getTranslation answers how far the translation of ?path= (a video or song:
// lines; a folder: files) is.
func (s *server) getTranslation(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lang := q.Get("lang")
	if !subs.Langs[lang] {
		writeErr(w, http.StatusBadRequest, "unknown language")
		return
	}
	_, row, code, msg := s.resolveEntry(q.Get("path"))
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	out := translationState{State: "none"}
	var err error
	if row.IsDir {
		var waiting, failed int
		lo, hi := row.Rel+"/", row.Rel+"0" // what is under the folder
		err = s.Store.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(state='waiting'),0), COALESCE(SUM(state='failed'),0),
			COALESCE(MAX(CASE WHEN state='waiting' THEN problem END),'')
			FROM subtitle_tasks k WHERE root=? AND rel>? AND rel<? AND lang=?`+s.onlySeen("k"), row.Root, lo, hi, lang).Scan(&out.Total, &waiting, &failed, &out.Problem)
		out.Done = out.Total - waiting
		switch {
		case out.Total == 0:
		case waiting > 0:
			out.State = "waiting"
		case failed == out.Total:
			out.State = "failed"
		default:
			out.State = "done"
		}
	} else {
		key := ""
		if id := q.Get("track"); id != "" {
			if key, err = s.trackKey(id, row); err != nil {
				writeSubErr(w, r, err)
				return
			}
		}
		var doc string
		// The task of this track, else the one that chose for itself.
		err = s.Store.DB.QueryRow(`SELECT state, total, problem, doc FROM subtitle_tasks
			WHERE root=? AND rel=? AND lang=? AND track IN (?, '') ORDER BY track='' LIMIT 1`,
			row.Root, row.Rel, lang, key).Scan(&out.State, &out.Total, &out.Problem, &doc)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		} else if err == nil {
			err = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM subtitle_lines WHERE doc=? AND lang=? AND n<?`, doc, lang, out.Total).Scan(&out.Done)
		}
	}
	if err != nil {
		internalErr(w, "reading a translation's state", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// postTranslation asks for a track of a video or song, at once, or for every
// song and video of a folder, when the app is idle.
func (s *server) postTranslation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path  string `json:"path"`
		Track string `json:"track"`
		Lang  string `json:"lang"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if !subs.Langs[in.Lang] {
		writeErr(w, http.StatusBadRequest, "unknown language")
		return
	}
	if s.Subs == nil {
		writeErr(w, http.StatusServiceUnavailable, "translation is not available")
		return
	}
	root, row, code, msg := s.resolveEntry(in.Path)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	if vol, off := s.offlineVolume(root.Name, row.Rel); off {
		writeOffline(w, vol)
		return
	}
	files := []index.FileRow{row}
	key, direct := "", !row.IsDir
	var err error
	switch {
	case row.IsDir:
		// Those not yet asked for come first, so asking again reaches the rest.
		files, err = s.Store.Select(r.Context(), `f.is_dir=0 AND f.kind IN ('audio','video') AND f.root=? AND f.rel>? AND f.rel<?`,
			`EXISTS(SELECT 1 FROM subtitle_tasks k WHERE k.root=f.root AND k.rel=f.rel AND k.track='' AND k.lang=? AND k.state<>'failed'), f.rel`,
			[]any{row.Root, row.Rel + "/", row.Rel + "0", in.Lang}, maxWorkFiles, s.fileThere)
	case !isPlayable(row):
		writeErr(w, http.StatusBadRequest, "not an audio or video file")
		return
	case in.Track != "":
		key, err = s.trackKey(in.Track, row)
	}
	if err != nil {
		writeSubErr(w, r, err)
		return
	}
	if len(files) == 0 {
		writeErr(w, http.StatusBadRequest, "there is nothing to translate here")
		return
	}
	u, _ := auth.UserFrom(r.Context())
	switch err = s.queueTranslation(u, files, key, in.Lang, direct); {
	case errors.Is(err, errWaiting):
		writeErr(w, http.StatusTooManyRequests, msgWaiting)
		return
	case err != nil:
		internalErr(w, "asking for a translation", err)
		return
	}
	s.Subs.Wake()
	writeJSON(w, http.StatusOK, map[string]int{"files": len(files)})
}

var errWaiting = errors.New("too many files waiting")

// queueTranslation makes a task wait for each file, all or none of them. A
// file that already waits stays with whoever asked first and counts once.
func (s *server) queueTranslation(u auth.User, files []index.FileRow, key, lang string, direct bool) error {
	s.transMu.Lock() // so two requests can't both take the last places
	defer s.transMu.Unlock()
	tx, err := s.Store.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if !u.IsAdmin {
		var waiting, fresh int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM subtitle_tasks WHERE state='waiting' AND user_id=?`, u.ID).Scan(&waiting); err != nil {
			return err
		}
		for _, f := range files {
			var n int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM subtitle_tasks WHERE state='waiting' AND root=? AND rel=? AND track=? AND lang=?`,
				f.Root, f.Rel, key, lang).Scan(&n); err != nil {
				return err
			}
			fresh += 1 - n
		}
		if fresh > 0 && waiting+fresh > maxWaiting {
			return errWaiting
		}
	}
	now := time.Now().UnixMilli()
	for _, f := range files {
		// Asked again: lines no service would do get another try.
		if _, err := tx.Exec(`DELETE FROM subtitle_lines WHERE text='' AND lang=? AND doc IN
			(SELECT doc FROM subtitle_tasks WHERE root=? AND rel=? AND track=? AND lang=?)`, lang, f.Root, f.Rel, key, lang); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO subtitle_tasks(root,rel,track,lang,state,direct,at,user_id) VALUES(?,?,?,?,'waiting',?,?,?)
			ON CONFLICT(root,rel,track,lang) DO UPDATE SET state='waiting', problem='', direct=max(direct, excluded.direct),
			user_id=CASE WHEN state='waiting' THEN user_id ELSE excluded.user_id END`,
			f.Root, f.Rel, key, lang, direct, now, u.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
