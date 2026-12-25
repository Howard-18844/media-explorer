package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/colab"
	"github.com/davidho/media-explorer/internal/hear"
	"github.com/davidho/media-explorer/internal/index"
)

// ---- subtitles made from the sound: asking for them, and setting it up ----

const (
	maxHearFiles   = 500 // files of a folder in one request
	msgHearWaiting = "You can have at most 20 files waiting for subtitles from the sound. Try again when some are done."
	msgHearAway    = "It could not be reached. Check that the program is running there and that its firewall lets this server in."
	msgHearSetup   = "An admin has to set this up in Settings."
	msgNoProgram   = "This server has no speech program."
)

func (s *server) registerHear(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/subs/hear", s.getHear)
	mux.HandleFunc("POST /api/subs/hear", s.postHear)
	mux.HandleFunc("DELETE /api/subs/hear", s.deleteHear)
	mux.Handle("GET /api/hear", s.adminOnly(s.hearSettings))
	mux.Handle("PUT /api/hear", s.adminOnly(s.putHearSettings))
	mux.Handle("POST /api/hear/model", s.adminOnly(s.downloadModel))
	mux.Handle("DELETE /api/hear/model", s.adminOnly(s.cancelModel))
	mux.Handle("POST /api/hear/test", s.adminOnly(s.testHear))
	mux.Handle("POST /api/hear/colab", s.adminOnly(s.colabSignIn))
	mux.Handle("PUT /api/hear/colab", s.adminOnly(s.colabCode))
	mux.Handle("DELETE /api/hear/colab", s.adminOnly(s.colabSignOut))
	mux.Handle("POST /api/hear/colab/test", s.adminOnly(s.colabTest))
}

// hearSource is the file the speech worker listens to.
func (s *server) hearSource(_ context.Context, root, rel string, direct bool) (hear.Source, error) {
	row, err := s.Store.Lookup(root, rel)
	if errors.Is(err, sql.ErrNoRows) {
		return hear.Source{}, hear.ErrGone
	}
	if err != nil || !s.fileThere(row) {
		return hear.Source{}, hear.ErrLater
	}
	r, _, err := s.Roots.Split(root)
	if err != nil {
		return hear.Source{}, hear.ErrLater
	}
	// Only the mount point is asked, so a drive is not woken to find out.
	disk := s.Power.DiskOf(r, row.Rel)
	if !direct && s.Power.Asleep(disk) {
		return hear.Source{}, hear.ErrLater
	}
	abs, err := s.absPath(row)
	if err != nil {
		return hear.Source{}, hear.ErrLater
	}
	return hear.Source{Path: abs, Version: fmt.Sprintf("%d-%d", row.Size, row.MTime), DurationMs: row.DurationMs,
		Done: s.Power.Own(disk)}, nil
}

type hearState struct {
	State   string  `json:"state"` // "none", "waiting", "done" or "failed"
	DoneMs  int64   `json:"doneMs"`
	TotalMs int64   `json:"totalMs"`
	Problem string  `json:"problem,omitempty"`
	Speed   float64 `json:"speed"` // seconds of sound per second, 0: not known yet
	EtaMs   int64   `json:"etaMs"`
	Ready   bool    `json:"ready"`
	Asmr    bool    `json:"asmr"`          // Chinese straight from Japanese voices is set up
	Why     string  `json:"why,omitempty"` // not ready: "program" or "model"
	Lang    string  `json:"lang,omitempty"`
	Track   string  `json:"track,omitempty"` // the subtitle made, when there is one
	Cancel  bool    `json:"cancel"`          // the asker may call it off
	Locked  bool    `json:"locked"`          // somebody else's: the asker may not make it again
	Files   int     `json:"files,omitempty"` // of a folder
	Done    int     `json:"filesDone,omitempty"`
}

// getHear answers how far the subtitles of ?path= (a video, a song or a
// folder) are.
func (s *server) getHear(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	_, row, code, msg := s.resolveEntry(r.URL.Query().Get("path"))
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	out := hearState{State: "none"}
	if s.Hear == nil {
		out.Why = "program"
		writeJSON(w, http.StatusOK, out)
		return
	}
	why, err := s.Hear.Ready()
	if err != nil {
		internalErr(w, "reading the speech settings", err)
		return
	}
	out.Ready, out.Why = why == "", why
	set, err := s.Hear.Settings()
	if err != nil {
		internalErr(w, "reading the speech settings", err)
		return
	}
	out.Asmr = set.ForAsmr()
	var model string
	if !row.IsDir {
		if out.Locked, err = othersMade(s.Store.DB, u, row); err != nil {
			internalErr(w, "reading who had subtitles made", err)
			return
		}
	}
	if row.IsDir {
		var waiting, failed, mine int
		lo, hi := row.Rel+"/", row.Rel+"0" // what is under the folder
		err = s.Store.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(state='waiting'),0), COALESCE(SUM(state='failed'),0),
			COALESCE(SUM(state='waiting' AND user_id=?),0), COALESCE(SUM(done_ms),0), COALESCE(SUM(total_ms),0),
			COALESCE(MAX(CASE WHEN state='waiting' THEN problem END),''), COALESCE(MAX(CASE WHEN state='waiting' THEN model END),''),
			COALESCE(MAX(CASE WHEN state='waiting' THEN lang END),'')
			FROM hear_tasks k WHERE root=? AND rel>? AND rel<?`+s.onlySeen("k"), u.ID, row.Root, lo, hi).Scan(
			&out.Files, &waiting, &failed, &mine, &out.DoneMs, &out.TotalMs, &out.Problem, &model, &out.Lang)
		out.Done = out.Files - waiting
		switch {
		case out.Files == 0:
		case waiting > 0:
			out.State = "waiting"
		case failed == out.Files:
			out.State = "failed"
		default:
			out.State = "done"
		}
		out.Cancel = waiting > 0 && (u.IsAdmin || mine > 0)
	} else {
		if !isPlayable(row) {
			writeErr(w, http.StatusBadRequest, "not an audio or video file")
			return
		}
		var owner, id int64
		err = s.Store.DB.QueryRow(`SELECT state, done_ms, total_ms, problem, lang, model, user_id FROM hear_tasks
			WHERE root=? AND rel=?`, row.Root, row.Rel).Scan(&out.State, &out.DoneMs, &out.TotalMs, &out.Problem, &out.Lang, &model, &owner)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		} else if err == nil {
			out.Cancel = out.State == "waiting" && (u.IsAdmin || owner == u.ID)
		}
		if out.TotalMs == 0 {
			out.TotalMs = row.DurationMs
		}
		if err == nil {
			err = s.Store.DB.QueryRow(`SELECT id FROM subtitle_added WHERE root=? AND rel=? AND heard=1 ORDER BY id LIMIT 1`, row.Root, row.Rel).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				err = nil
			} else if err == nil {
				out.Track = fmt.Sprintf("a%d", id)
			}
		}
	}
	if err != nil {
		internalErr(w, "reading how far the subtitles are", err)
		return
	}
	if model == "" {
		switch {
		case out.Lang == hear.Asmr:
			model = hear.AsmrKey
		case set.Address != "":
			model = "remote"
		default:
			model = set.Model
		}
	}
	out.Speed = s.Hear.Speed(model)
	if out.State == "waiting" && out.Speed > 0 && out.TotalMs > out.DoneMs {
		out.EtaMs = int64(float64(out.TotalMs-out.DoneMs) / out.Speed)
	}
	writeJSON(w, http.StatusOK, out)
}

// hasSubs reports whether a video or song has words already. Folders are
// remembered in seen, so each is read once.
func (s *server) hasSubs(seen map[string][2][]index.FileRow, f index.FileRow) (bool, error) {
	return s.hasSubsBut(seen, f, false)
}

// hasSubsBut is hasSubs; notWeb: those found on the web (see jsubs) do not count.
func (s *server) hasSubsBut(seen map[string][2][]index.FileRow, f index.FileRow, notWeb bool) (bool, error) {
	var has bool
	err := s.Store.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM subtitle_added WHERE root=?1 AND rel=?2 AND NOT(?4 AND web=1))
		OR EXISTS(SELECT 1 FROM subtitle_links WHERE root=?1 AND rel=?2 AND use=1)
		OR EXISTS(SELECT 1 FROM files WHERE id=?3 AND text_subs>0)`, f.Root, f.Rel, f.ID, notWeb).Scan(&has)
	if err != nil || has {
		return has, err
	}
	key := f.Root + "/" + f.ParentRel
	dir, ok := seen[key]
	if !ok {
		if dir[0], err = s.Store.Children(f.Root, f.ParentRel); err != nil {
			return false, err
		}
		for _, d := range dir[0] {
			if d.IsDir && subDirNames[strings.ToLower(d.Name)] {
				kids, err := s.Store.Children(f.Root, d.Rel)
				if err != nil {
					return false, err
				}
				dir[1] = append(dir[1], kids...)
			}
		}
		seen[key] = dir
	}
	return len(sidecarSubs(f, dir[0], dir[1])) > 0, nil
}

// postHear asks for subtitles from the sound of a video or song, at once, or
// of every one below a folder that has none, when the app is idle.
func (s *server) postHear(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
		Lang string `json:"lang"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if !hear.Langs[in.Lang] {
		writeErr(w, http.StatusBadRequest, "unknown language")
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
	if s.Hear == nil {
		writeErr(w, http.StatusServiceUnavailable, msgNoProgram)
		return
	}
	why, err := s.Hear.Ready()
	if in.Lang == hear.Asmr && err == nil {
		var set hear.Settings
		if set, err = s.Hear.Settings(); !set.ForAsmr() {
			why = "asmr"
		} else {
			why = ""
		}
	}
	switch {
	case err != nil:
		internalErr(w, "reading the speech settings", err)
		return
	case why == "program":
		writeErr(w, http.StatusServiceUnavailable, msgNoProgram)
		return
	case why != "":
		writeErr(w, http.StatusServiceUnavailable, msgHearSetup)
		return
	}
	files := []index.FileRow{row}
	switch {
	case row.IsDir:
		seen := map[string][2][]index.FileRow{}
		var failed error
		var err error
		// Those not yet asked for come first, so asking again reaches the rest.
		files, err = s.Store.Select(r.Context(), `f.is_dir=0 AND f.kind IN ('audio','video') AND f.root=? AND f.rel>? AND f.rel<?
			AND NOT EXISTS(SELECT 1 FROM hear_tasks k WHERE k.root=f.root AND k.rel=f.rel AND k.state<>'failed')`,
			`EXISTS(SELECT 1 FROM hear_tasks k WHERE k.root=f.root AND k.rel=f.rel), f.rel`,
			[]any{row.Root, row.Rel + "/", row.Rel + "0"}, 0, s.fileThere)
		if err == nil {
			// The rows are all read by now, so more can be asked of the database.
			var without []index.FileRow
			for _, f := range files {
				has, herr := s.hasSubs(seen, f)
				if herr != nil {
					failed = herr
					break
				}
				if !has {
					if without = append(without, f); len(without) == maxHearFiles {
						break
					}
				}
			}
			files = without
		}
		if err = errors.Join(err, failed); err != nil {
			internalErr(w, "listing a folder", err)
			return
		}
	case !isPlayable(row):
		writeErr(w, http.StatusBadRequest, "not an audio or video file")
		return
	}
	if len(files) == 0 {
		writeErr(w, http.StatusBadRequest, "everything here has subtitles or is waiting for them")
		return
	}
	u, _ := auth.UserFrom(r.Context())
	restarted, err := s.queueHear(u, files, in.Lang, !row.IsDir)
	switch {
	case errors.Is(err, errOthers):
		writeErr(w, http.StatusForbidden, "Somebody else is waiting for this file in another language.")
		return
	case errors.Is(err, errMade):
		writeErr(w, http.StatusForbidden, "Somebody else had these subtitles made. Only they or an admin can make them again.")
		return
	case errors.Is(err, errWaiting):
		writeErr(w, http.StatusTooManyRequests, msgHearWaiting)
		return
	case err != nil:
		internalErr(w, "asking for subtitles from the sound", err)
		return
	}
	for _, id := range restarted {
		s.Hear.Stop(id)
	}
	if !row.IsDir { // asked for again: all its attempts anew
		var id int64
		if s.Store.DB.QueryRow(`SELECT id FROM hear_tasks WHERE root=? AND rel=?`, row.Root, row.Rel).Scan(&id) == nil {
			s.Hear.Forget(id)
		}
	}
	s.Hear.Wake()
	writeJSON(w, http.StatusOK, map[string]int{"files": len(files)})
}

var (
	errOthers = errors.New("another account waits for it")
	errMade   = errors.New("another account had it made")
)

// othersMade reports whether what was made for f is not u's to make again: the
// subtitle, which everybody sees, or the finished task is another's. An account
// that is gone leaves its subtitle to the admins.
func othersMade(q interface {
	QueryRow(string, ...any) *sql.Row
}, u auth.User, f index.FileRow) (bool, error) {
	var others bool
	err := q.QueryRow(`SELECT EXISTS(SELECT 1 FROM subtitle_added WHERE root=?1 AND rel=?2 AND heard=1 AND user_id<>?3)
		OR EXISTS(SELECT 1 FROM hear_tasks WHERE root=?1 AND rel=?2 AND state='done' AND user_id<>?3)`, f.Root, f.Rel, u.ID).Scan(&others)
	return others && !u.IsAdmin, err
}

// queueHear makes a task wait for each file, all or none of them. One that
// failed or waits keeps what was heard; one that is done, or is asked for in
// another language, starts over. It answers the tasks started over.
func (s *server) queueHear(u auth.User, files []index.FileRow, lang string, direct bool) ([]int64, error) {
	s.transMu.Lock() // so two requests can't both take the last places
	defer s.transMu.Unlock()
	tx, err := s.Store.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if !u.IsAdmin {
		var waiting, fresh int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM hear_tasks WHERE state='waiting' AND user_id=?`, u.ID).Scan(&waiting); err != nil {
			return nil, err
		}
		for _, f := range files {
			var n int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM hear_tasks WHERE state='waiting' AND root=? AND rel=?`, f.Root, f.Rel).Scan(&n); err != nil {
				return nil, err
			}
			fresh += 1 - n
		}
		if fresh > 0 && waiting+fresh > maxWaiting {
			return nil, errWaiting
		}
	}
	var restarted []int64
	now := time.Now().UnixMilli()
	for _, f := range files {
		var id, owner int64
		var state, was string
		err := tx.QueryRow(`SELECT id, state, lang, user_id FROM hear_tasks WHERE root=? AND rel=?`, f.Root, f.Rel).Scan(&id, &state, &was, &owner)
		if err == nil && state == "waiting" && was != lang && owner != u.ID && !u.IsAdmin {
			return nil, errOthers
		}
		// Joining a task that waits in the same language changes nothing of theirs.
		if joins := err == nil && state == "waiting" && was == lang; !joins {
			made, merr := othersMade(tx, u, f)
			if merr != nil {
				return nil, merr
			}
			if made {
				return nil, errMade
			}
		}
		switch {
		case errors.Is(err, sql.ErrNoRows):
			_, err = tx.Exec(`INSERT INTO hear_tasks(root,rel,lang,state,direct,user_id,at) VALUES(?,?,?,'waiting',?,?,?)`, f.Root, f.Rel, lang, direct, u.ID, now)
		case err != nil:
		case state == "done" || was != lang:
			restarted = append(restarted, id)
			if _, err = tx.Exec(`DELETE FROM hear_parts WHERE task=?`, id); err == nil {
				_, err = tx.Exec(`UPDATE hear_tasks SET lang=?, model='', state='waiting', direct=?, gen=gen+1, version='', found='', done_ms=0,
					problem='', user_id=?, at=? WHERE id=?`, lang, direct, u.ID, now, id)
			}
		default: // waiting stays with who asked first
			_, err = tx.Exec(`UPDATE hear_tasks SET problem='', direct=max(direct,?1), state='waiting',
				user_id=CASE WHEN state='waiting' THEN user_id ELSE ?2 END, at=CASE WHEN state='waiting' THEN at ELSE ?3 END WHERE id=?4`,
				direct, u.ID, now, id)
		}
		if err != nil {
			return nil, err
		}
	}
	return restarted, tx.Commit()
}

// deleteHear calls off what waits for ?path=: who asked, or an admin.
func (s *server) deleteHear(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	_, row, code, msg := s.resolveEntry(r.URL.Query().Get("path"))
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	where, args := `root=? AND rel=?`, []any{row.Root, row.Rel}
	if row.IsDir {
		where, args = `state='waiting' AND root=? AND rel>? AND rel<?`, []any{row.Root, row.Rel + "/", row.Rel + "0"}
	}
	rows, err := s.Store.DB.Query(`SELECT id, user_id FROM hear_tasks k WHERE `+where+s.onlySeen("k"), args...)
	if err != nil {
		internalErr(w, "calling off subtitles", err)
		return
	}
	var ids []int64
	others := 0
	for rows.Next() {
		var id, owner int64
		if err = rows.Scan(&id, &owner); err != nil {
			break
		}
		if u.IsAdmin || owner == u.ID {
			ids = append(ids, id)
		} else {
			others++
		}
	}
	if err = errors.Join(err, rows.Close()); err != nil {
		internalErr(w, "calling off subtitles", err)
		return
	}
	if len(ids) == 0 && others > 0 {
		writeErr(w, http.StatusForbidden, "Only who asked for it or an admin can call it off.")
		return
	}
	for _, id := range ids {
		if _, err := s.Store.DB.Exec(`DELETE FROM hear_tasks WHERE id=?`, id); err != nil {
			internalErr(w, "calling off subtitles", err)
			return
		}
		if s.Hear != nil {
			s.Hear.Stop(id)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- setting it up (admins) ----

type hearSetup struct {
	hear.Settings
	Program     bool          `json:"program"` // whisper-cli is here
	Models      []hear.State  `json:"models"`
	Download    hear.Progress `json:"download"`
	RemoteSpeed float64       `json:"remoteSpeed"`
	AsmrSpeed   float64       `json:"asmrSpeed"`
	ColabSpeed  float64       `json:"colabSpeed"`
	Google      colab.Status  `json:"google"`
}

func (s *server) hearOn(w http.ResponseWriter) bool {
	if s.Hear == nil {
		writeErr(w, http.StatusServiceUnavailable, msgNoProgram)
		return false
	}
	return true
}

func (s *server) hearSettings(w http.ResponseWriter, r *http.Request) {
	if !s.hearOn(w) {
		return
	}
	set, err := s.Hear.Settings()
	if err != nil {
		internalErr(w, "reading the speech settings", err)
		return
	}
	out := hearSetup{Settings: set, Program: s.Hear.Binary != "", Models: s.Hear.States(), Download: s.Hear.Downloading(),
		RemoteSpeed: s.Hear.Speed("remote"), AsmrSpeed: s.Hear.Speed(hear.AsmrKey), ColabSpeed: s.Hear.Speed(hear.ColabKey)}
	if s.Colab != nil {
		out.Google = s.Colab.Status()
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) putHearSettings(w http.ResponseWriter, r *http.Request) {
	if !s.hearOn(w) {
		return
	}
	in, err := s.Hear.Settings() // what is not sent stays as it is
	if err != nil {
		internalErr(w, "reading the speech settings", err)
		return
	}
	had := in.Colab // a sign-in that ended must not stand in the way of the rest
	if !decodeBody(w, r, &in, true) {
		return
	}
	if err := s.Hear.Check(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.Colab && !had && (s.Colab == nil || !s.Colab.SignedIn()) {
		writeErr(w, http.StatusBadRequest, "Sign in to Google first.")
		return
	}
	if err := s.Hear.SetSettings(in); err != nil {
		internalErr(w, "saving the speech settings", err)
		return
	}
	s.hearSettings(w, r)
}

func (s *server) downloadModel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Model string `json:"model"`
	}
	if !s.hearOn(w) || !decodeBody(w, r, &in, true) {
		return
	}
	switch err := s.Hear.Download(in.Model); {
	case errors.Is(err, hear.ErrBusy):
		writeErr(w, http.StatusConflict, "A model is being downloaded already.")
	case errors.Is(err, hear.ErrNoRoom):
		writeErr(w, http.StatusInsufficientStorage, "There is not enough room on the disk for this model.")
	case err != nil:
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		s.hearSettings(w, r)
	}
}

func (s *server) cancelModel(w http.ResponseWriter, r *http.Request) {
	if !s.hearOn(w) {
		return
	}
	s.Hear.CancelDownload()
	s.hearSettings(w, r)
}

// testHear tries the second computer with a second of silence.
func (s *server) testHear(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Address string `json:"address"`
		Asmr    bool   `json:"asmr"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	a, err := hear.CleanAddress(in.Address)
	if err != nil || a == "" {
		writeErr(w, http.StatusBadRequest, "Enter an address such as http://192.168.1.20:8080, without a name or password.")
		return
	}
	out := struct {
		OK     bool   `json:"ok"`
		Detail string `json:"detail"`
	}{true, "It works."}
	lang, bad := "en", "It did not answer as a speech server does."
	if in.Asmr {
		lang, bad = hear.Asmr, "It did not answer as the ASMR program does."
	}
	if err := hear.Test(r.Context(), a, lang); err != nil {
		if errors.Is(err, hear.ErrUnreachable) {
			bad = msgHearAway
		}
		out.OK, out.Detail = false, bad
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- Google Colab ----

func (s *server) colabOn(w http.ResponseWriter) bool {
	if s.Hear == nil || s.Colab == nil || !s.Colab.Status().Program {
		writeErr(w, http.StatusServiceUnavailable, "This server does not have Google's Colab tool.")
		return false
	}
	return true
}

// colabSignIn answers Google's page for signing in, which shows a code.
func (s *server) colabSignIn(w http.ResponseWriter, r *http.Request) {
	if !s.colabOn(w) {
		return
	}
	link, err := s.Colab.SignIn()
	if err != nil {
		slog.Warn("signing in to Google Colab", "err", err)
		writeErr(w, http.StatusBadGateway, "Google's sign-in could not be started. Try again.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": link})
}

// colabCode takes that code, and puts Colab to use.
func (s *server) colabCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !s.colabOn(w) || !decodeBody(w, r, &in, true) {
		return
	}
	in.Code = strings.TrimSpace(in.Code)
	if in.Code == "" || len(in.Code) > 2000 || strings.ContainsAny(in.Code, "\r\n") {
		writeErr(w, http.StatusBadRequest, "Paste the code Google showed.")
		return
	}
	if err := s.Colab.Code(in.Code); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.setColab(w, r, true)
}

func (s *server) setColab(w http.ResponseWriter, r *http.Request, on bool) {
	set, err := s.Hear.Settings()
	if err == nil {
		set.Colab = on
		err = s.Hear.SetSettings(set)
	}
	if err != nil {
		internalErr(w, "saving the speech settings", err)
		return
	}
	s.hearSettings(w, r)
}

func (s *server) colabSignOut(w http.ResponseWriter, r *http.Request) {
	if !s.colabOn(w) {
		return
	}
	s.Hear.Stop(0) // what is being made may be made there
	s.Colab.SignOut()
	s.setColab(w, r, false)
}

// colabTest starts a session, which takes minutes: the settings tell how it goes.
func (s *server) colabTest(w http.ResponseWriter, r *http.Request) {
	if !s.colabOn(w) {
		return
	}
	if !s.Colab.SignedIn() {
		writeErr(w, http.StatusBadRequest, "Sign in to Google first.")
		return
	}
	s.Colab.TryNow()
	s.Colab.Start()
	s.hearSettings(w, r)
}
