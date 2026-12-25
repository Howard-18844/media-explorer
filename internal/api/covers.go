package api

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"strconv"
	"time"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/covers"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/metadata"
)

// registerCovers adds choosing a folder's cover, its position and its PV.
func (s *server) registerCovers(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/cover/{name}", s.keptCover)
	mux.HandleFunc("GET /api/covers", s.getCovers)
	mux.Handle("PUT /api/covers", s.adminOnly(s.putCover))
	mux.Handle("PUT /api/covers/position", s.adminOnly(s.putPosition))
	mux.Handle("PUT /api/covers/pv", s.adminOnly(s.putPV))
	mux.HandleFunc("GET /api/covers/dlsite", s.dlsiteMedia)
	mux.HandleFunc("GET /api/covers/sample", s.sampleVideo)
	mux.Handle("GET /api/covers/frame", s.adminOnly(s.coverFrame))
	mux.Handle("GET /api/covers/frame/best", s.adminOnly(s.coverFrameBest))
	mux.Handle("POST /api/covers/upload", s.Auth.RequireAdmin(http.HandlerFunc(s.uploadCover)))
}

const (
	msgReadOnly = "This drive or folder is read-only, so nothing can be saved in it."
	msgFull     = "The drive is full."
	msgType     = "That is not a picture or video that can be a cover. Use JPG, PNG, WebP, GIF, MP4 or WebM."
	msgTooLarge = "That file is too large. Pictures can have up to 32 MB, videos up to 512 MB."
	msgNoLoop   = "This video can't loop in a browser as it is. Choose an MP4 or WebM."
	saveWait    = 20 * time.Second // for a file just saved to be indexed
)

// keptCover serves a picture kept in the app's own data.
func (s *server) keptCover(w http.ResponseWriter, r *http.Request) {
	p := ""
	if s.Covers != nil {
		p = s.Covers.Path(r.PathValue("name"), r.URL.Query().Get("v") != "")
	}
	if p == "" {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", immutableCache) // named after its bytes
	http.ServeFile(&quiet404{ResponseWriter: w}, r, p)
}

// quiet404 keeps a missing picture from being remembered as missing.
type quiet404 struct{ http.ResponseWriter }

func (q *quiet404) WriteHeader(code int) {
	if code >= 400 {
		q.Header().Set("Cache-Control", "no-store")
	}
	q.ResponseWriter.WriteHeader(code)
}

type coverFile struct {
	Entry Entry `json:"entry"`
	Loops bool  `json:"loops,omitempty"` // a video that can be a cover
}

type dlPicture struct {
	Picture string `json:"picture"` // what to choose it by
	URL     string `json:"url"`
}

type coversResponse struct {
	// Cover is what the folder shows now; Source says why: "chosen", "above"
	// (chosen for a folder above), "folder" (its own or a near one's file),
	// "dlsite", or "" without a cover.
	Cover    string `json:"cover"`
	Clip     bool   `json:"clip,omitempty"`
	Source   string `json:"source"`
	File     string `json:"file,omitempty"`    // the chosen file's path
	Missing  bool   `json:"missing,omitempty"` // the chosen file is not there now
	Below    bool   `json:"below,omitempty"`
	Folders  int    `json:"folders"` // subfolders
	Backdrop string `json:"backdrop,omitempty"`
	// Position and BackdropPosition are set once somebody moved them.
	Position         *covers.Position `json:"position,omitempty"`
	BackdropPosition *covers.Position `json:"backdropPosition,omitempty"`
	Files            []coverFile      `json:"files"`
	// DLsite: the folder is a work of it; Pictures are the ones known, null
	// until it was asked.
	DLsite   bool        `json:"dlsite"`
	Pictures []dlPicture `json:"pictures"`
	Sample   bool        `json:"sample,omitempty"`
	CanSave  bool        `json:"canSave"` // may put files into folders
	PVChoice string      `json:"pvChoice"`
	PVFile   string      `json:"pvFile,omitempty"`
	PV       *pvInfo     `json:"pv,omitempty"`
}

// coverFolder resolves the folder a request is about, writing the error
// itself. touch: its drive has to be there.
func (s *server) coverFolder(w http.ResponseWriter, p string, touch bool) (config.Root, index.FileRow, bool) {
	root, row, code, msg := s.resolveEntry(p)
	if code != 0 {
		writeErr(w, code, msg)
		return root, row, false
	}
	if !row.IsDir {
		writeErr(w, http.StatusBadRequest, "not a directory")
		return root, row, false
	}
	if vol, off := s.offlineVolume(root.Name, row.Rel); touch && off {
		writeOffline(w, vol)
		return root, row, false
	}
	return root, row, true
}

func keyOf(f index.FileRow) covers.Key { return covers.Key{Root: f.Root, Rel: f.Rel} }

func internalErr(w http.ResponseWriter, what string, err error) {
	slog.Error(what, "err", err)
	writeErr(w, http.StatusInternalServerError, "internal error")
}

func pictures(m metadata.Media, allAges bool) []dlPicture {
	out := []dlPicture{}
	for _, p := range m.Pictures {
		out = append(out, dlPicture{p, "/api/work/cover?p=" + url.QueryEscape(p) + "&" + ratedParam(allAges)})
	}
	return out
}

// getCovers is everything the "Cover and PV" window shows.
func (s *server) getCovers(w http.ResponseWriter, r *http.Request) {
	_, row, ok := s.coverFolder(w, r.URL.Query().Get("path"), false)
	if !ok {
		return
	}
	out, err := s.coversOf(r, row)
	if err != nil {
		internalErr(w, "covers of a folder", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) coversOf(r *http.Request, row index.FileRow) (coversResponse, error) {
	var out coversResponse
	uid := userID(r)
	u, _ := auth.UserFrom(r.Context())
	out.CanSave = u.IsAdmin
	self, err := buildEntries(s.Deps, uid, []index.FileRow{row}, sortSpec{Key: "name"})
	if err != nil {
		return out, err
	}
	out.Cover = self[0].Cover
	if self[0].Item != nil {
		out.Cover = self[0].Item.Tile
	}
	set, usable, err := s.coverChoices()
	if err != nil {
		return out, err
	}
	if c, ok := set.For(row.Root, row.Rel, usable); ok {
		out.Source, out.Clip = "above", c.Clip()
		if c.Folder == keyOf(row) {
			out.Source = "chosen"
		}
	} else if len(out.Cover) > 11 && out.Cover[:11] == "/api/cover/" {
		out.Source = "dlsite"
	} else if out.Cover != "" {
		out.Source = "folder"
	}
	if c, ok := set.Chosen[keyOf(row)]; ok {
		out.Below, out.Missing = c.Below, !usable(c)
		if c.Name == "" {
			out.File = join(c.File.Root, c.File.Rel)
		}
	}
	if p, ok := set.Cover[keyOf(row)]; ok {
		out.Position = &p
	}
	if p, ok := set.Backdrops[keyOf(row)]; ok {
		out.BackdropPosition = &p
	}
	children, err := s.Store.Children(row.Root, row.Rel)
	if err != nil {
		return out, err
	}
	for _, c := range children {
		if c.IsDir && c.Name[0] != '.' {
			out.Folders++
		}
	}
	if b, ok := backdropOf(children); ok {
		out.Backdrop = thumbURL(b, false, "")
		s.want(b, "512")
	}
	work, _, err := s.workNear(row.Root, row.Rel)
	if err != nil {
		return out, err
	}
	files, err := s.inside(row, true, media.KindImage)
	if err != nil {
		return out, err
	}
	clips, err := s.inside(row, true, media.KindVideo) // of their own: many pictures must not crowd them out
	if err != nil {
		return out, err
	}
	files = append(files, clips...)
	order := make(map[int64]int, len(files))
	for i, f := range files {
		order[f.ID] = i
	}
	entries, err := buildEntries(s.Deps, uid, files, sortSpec{Key: "name"})
	if err != nil {
		return out, err
	}
	out.Files = make([]coverFile, len(files))
	for i, e := range entries { // files was sorted along with them
		cf := coverFile{Entry: e}
		if e.Kind == string(media.KindVideo) {
			if cf.Loops, err = s.loops(files[i]); err != nil {
				return out, err
			}
		}
		out.Files[order[e.ID]] = cf
	}
	if work != nil && work.Source == "dlsite" && s.Covers != nil && s.Covers.C != nil {
		out.DLsite = true
		m, known, err := s.Covers.Known(work.Code)
		if err != nil {
			return out, err
		}
		if known {
			out.Pictures, out.Sample = pictures(m, work.Age == "all"), len(m.Videos) > 0
		}
	}
	pv, err := covers.PVOf(s.Store.DB, keyOf(row))
	if err != nil {
		return out, err
	}
	out.PVChoice = pv.Choice
	if pv.Choice == covers.PVFile {
		out.PVFile = join(pv.File.Root, pv.File.Rel)
	}
	out.PV, err = s.pvOf(uid, row, work)
	return out, err
}

// coversChanged tells open pages and answers with how it is now.
func (s *server) coversChanged(w http.ResponseWriter, r *http.Request, row index.FileRow) {
	// Not "dir": the folders inside may show it too.
	s.Bus.Publish(events.Event{Type: "covers", Data: join(row.Root, row.Rel)})
	out, err := s.coversOf(r, row)
	if err != nil {
		internalErr(w, "covers of a folder", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// dlsiteWork is the DLsite work a folder is or is part of, writing
// the error itself.
func (s *server) dlsiteWork(w http.ResponseWriter, row index.FileRow) (*WorkInfo, bool) {
	if s.Covers == nil || s.Covers.C == nil {
		writeErr(w, http.StatusConflict, metaOff)
		return nil, false
	}
	work, _, err := s.workNear(row.Root, row.Rel)
	if err != nil {
		internalErr(w, "work of a folder", err)
		return nil, false
	}
	if work == nil || work.Source != "dlsite" {
		writeErr(w, http.StatusNotFound, "This folder is not known as a DLsite work.")
		return nil, false
	}
	return work, true
}

func dlsiteErr(w http.ResponseWriter, err error) {
	switch {
	case metadata.Refused(err), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusBadGateway, siteRefused)
	case errors.Is(err, metadata.ErrNotFound):
		writeErr(w, http.StatusNotFound, "DLsite no longer has that picture.")
	default:
		saveErr(w, err)
	}
}

// saveErr explains why a file could not be saved.
func saveErr(w http.ResponseWriter, err error) {
	var big *http.MaxBytesError
	switch {
	case errors.Is(err, covers.ErrReadOnly):
		writeErr(w, http.StatusForbidden, msgReadOnly)
	case errors.Is(err, covers.ErrFull):
		writeErr(w, http.StatusInsufficientStorage, msgFull)
	case errors.Is(err, covers.ErrType):
		writeErr(w, http.StatusUnsupportedMediaType, msgType)
	case errors.Is(err, covers.ErrTooLarge), errors.As(err, &big):
		writeErr(w, http.StatusRequestEntityTooLarge, msgTooLarge)
	default:
		internalErr(w, "saving a cover", err)
	}
}

// dlsiteMedia lists the pictures DLsite has of a folder's work, asking it the
// first time.
func (s *server) dlsiteMedia(w http.ResponseWriter, r *http.Request) {
	_, row, ok := s.coverFolder(w, r.URL.Query().Get("path"), false)
	if !ok {
		return
	}
	work, ok := s.dlsiteWork(w, row)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	m, err := s.Covers.Ask(ctx, work.Code)
	if err != nil {
		dlsiteErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pictures": pictures(m, work.Age == "all"), "sample": len(m.Videos) > 0})
}

// putCover chooses a folder's cover: a file, a picture of DLsite, or "" for
// the normal one. Without a source only below changes.
func (s *server) putCover(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path    string  `json:"path"`
		Source  *string `json:"source"` // "file", "dlsite", "frame" (a picture of a video, saved as folder.jpg) or ""
		File    string  `json:"file"`
		At      int64   `json:"at"` // of a frame, ms
		Picture string  `json:"picture"`
		Save    bool    `json:"save"` // the picture goes into the folder as folder.jpg
		Below   bool    `json:"below"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	root, row, ok := s.coverFolder(w, in.Path, in.Save || in.Source != nil && *in.Source == "frame")
	if !ok {
		return
	}
	c := covers.Choice{Folder: keyOf(row), Below: in.Below}
	switch {
	case in.Source == nil:
		there, err := covers.SetBelow(s.Store.DB, c.Folder, in.Below)
		if err != nil {
			internalErr(w, "changing a cover", err)
			return
		}
		if !there {
			writeErr(w, http.StatusNotFound, "No cover was chosen for this folder.")
			return
		}
		s.coversChanged(w, r, row)
		return
	case *in.Source == "":
		if err := covers.Forget(s.Store.DB, c.Folder); err != nil {
			internalErr(w, "changing a cover", err)
			return
		}
		s.coversChanged(w, r, row)
		return
	case *in.Source == "file":
		fr, f, code, msg := s.resolveEntry(in.File)
		if code != 0 {
			writeErr(w, code, msg)
			return
		}
		if f.Kind != media.KindImage && f.Kind != media.KindVideo {
			writeErr(w, http.StatusBadRequest, "Choose a picture or a video.")
			return
		}
		if vol, off := s.offlineVolume(fr.Name, f.Rel); off {
			writeOffline(w, vol)
			return
		}
		if f.Broken != "" {
			writeErr(w, http.StatusBadRequest, "That file can't be read.")
			return
		}
		if f.Kind == media.KindVideo {
			if ok, err := s.loops(f); err != nil {
				internalErr(w, "changing a cover", err)
				return
			} else if !ok {
				writeErr(w, http.StatusBadRequest, msgNoLoop)
				return
			}
		}
		c.File = keyOf(f)
	case *in.Source == "dlsite":
		if u, _ := auth.UserFrom(r.Context()); in.Save && !u.IsAdmin {
			writeErr(w, http.StatusForbidden, "Only an admin can save files in folders.")
			return
		}
		work, ok := s.dlsiteWork(w, row)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		defer cancel()
		m, err := s.Covers.Ask(ctx, work.Code)
		if err != nil {
			dlsiteErr(w, err)
			return
		}
		if !slices.Contains(m.Pictures, in.Picture) {
			writeErr(w, http.StatusBadRequest, "That picture is not one of this work's.")
			return
		}
		b, err := s.Covers.Fetch(ctx, in.Picture)
		if err != nil {
			dlsiteErr(w, err)
			return
		}
		if in.Save {
			if c.File, err = s.saveIn(r.Context(), root, row, "folder"+path.Ext(in.Picture), bytes.NewReader(b)); err != nil {
				saveErr(w, err)
				return
			}
		} else if c.Name, err = s.Covers.Keep(b); err != nil {
			saveErr(w, err)
			return
		}
	case *in.Source == "frame":
		if u, _ := auth.UserFrom(r.Context()); !u.IsAdmin {
			writeErr(w, http.StatusForbidden, "Only an admin can save files in folders.")
			return
		}
		v, abs, ok := s.frameVideo(w, r, in.File)
		if !ok {
			return
		}
		b, err := s.frameOf(r.Context(), v, abs, in.At, 0)
		if err != nil {
			frameErr(w, r, err)
			return
		}
		if c.File, err = s.saveIn(r.Context(), root, row, "folder.jpg", bytes.NewReader(b)); err != nil {
			saveErr(w, err)
			return
		}
	default:
		writeErr(w, http.StatusBadRequest, "source must be file, dlsite, frame or empty")
		return
	}
	if err := covers.Choose(s.Store.DB, c); err != nil {
		internalErr(w, "changing a cover", err)
		return
	}
	s.coversChanged(w, r, row)
}

// saveIn puts a picture or clip into a folder and has it indexed.
func (s *server) saveIn(ctx context.Context, root config.Root, dir index.FileRow, name string, body io.Reader) (covers.Key, error) {
	abs, err := s.Roots.Abs(root, dir.Rel)
	if err != nil {
		return covers.Key{}, err
	}
	var k covers.Key
	final, err := covers.SaveIn(abs, name, body, func(final string) error {
		k = covers.Key{Root: root.Name, Rel: dir.Rel + "/" + final}
		return covers.AddFile(s.Store.DB, k)
	})
	if err != nil {
		if k.Rel != "" {
			_ = covers.DropFile(s.Store.DB, k)
		}
		return covers.Key{}, err
	}
	slog.Info("saved a cover", "root", root.Name, "folder", dir.Rel, "file", final)
	if s.Rescan == nil {
		return k, nil
	}
	// The watcher finds it too, but later or, on some drives, much later.
	done := make(chan error, 1)
	go func() { done <- s.Rescan(context.WithoutCancel(ctx), root, dir.Rel) }()
	select {
	case err := <-done:
		if err != nil {
			slog.Warn("indexing a saved cover", "err", err)
		}
	case <-time.After(saveWait):
	}
	return k, nil
}

// unsave takes back a file saveIn has just made, and nobody uses yet.
func (s *server) unsave(root config.Root, k covers.Key) {
	abs, err := s.Roots.Abs(root, k.Rel)
	if err == nil {
		err = os.Remove(abs)
	}
	if err != nil {
		slog.Warn("removing a cover that was not used", "root", k.Root, "rel", k.Rel, "err", err)
		return
	}
	_ = covers.DropFile(s.Store.DB, k)
	if s.Rescan != nil {
		go s.Rescan(context.Background(), root, path.Dir(k.Rel))
	}
}

// uploadCover saves the body as a file in the folder and makes it the cover.
func (s *server) uploadCover(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	root, row, ok := s.coverFolder(w, q.Get("path"), true)
	if !ok {
		return
	}
	if r.ContentLength > covers.MaxClip {
		writeErr(w, http.StatusRequestEntityTooLarge, msgTooLarge)
		return
	}
	k, err := s.saveIn(r.Context(), root, row, q.Get("name"), http.MaxBytesReader(w, r.Body, covers.MaxClip+1))
	if err != nil {
		if r.Context().Err() != nil { // stopped half way: nobody is listening
			return
		}
		saveErr(w, err)
		return
	}
	if media.KindOf(k.Rel) == media.KindVideo {
		f, err := s.Store.Lookup(k.Root, k.Rel)
		if err == nil {
			f = s.probeNow(context.WithoutCancel(r.Context()), f)
			if ok, err := s.loops(f); err == nil && !ok {
				s.unsave(root, k)
				writeErr(w, http.StatusUnprocessableEntity, "Browsers can't play this video's format, so it was not saved. Use an MP4 with H.264, or a WebM.")
				return
			}
		}
	}
	if r.Context().Err() != nil { // called off while it was being indexed
		s.unsave(root, k)
		return
	}
	if err := covers.Choose(s.Store.DB, covers.Choice{Folder: keyOf(row), File: k, Below: q.Get("below") == "1"}); err != nil {
		internalErr(w, "changing a cover", err)
		return
	}
	s.coversChanged(w, r, row)
}

// putPosition stores which part of the cover or backdrop shows; without a
// position it goes back to the usual one.
func (s *server) putPosition(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path     string           `json:"path"`
		What     string           `json:"what"`
		Position *covers.Position `json:"position"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if in.What != "cover" && in.What != "backdrop" {
		writeErr(w, http.StatusBadRequest, "what must be cover or backdrop")
		return
	}
	if p := in.Position; p != nil && (p.X < 0 || p.X > 100 || p.Y < 0 || p.Y > 100) {
		writeErr(w, http.StatusBadRequest, "x and y must be 0..100")
		return
	}
	_, row, ok := s.coverFolder(w, in.Path, false)
	if !ok {
		return
	}
	if err := covers.Place(s.Store.DB, keyOf(row), in.What, in.Position); err != nil {
		internalErr(w, "moving a cover", err)
		return
	}
	s.coversChanged(w, r, row)
}

// putPV chooses the PV of a folder.
func (s *server) putPV(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path   string `json:"path"`
		Choice string `json:"choice"`
		File   string `json:"file"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	_, row, ok := s.coverFolder(w, in.Path, false)
	if !ok {
		return
	}
	c := covers.PVChoice{Choice: in.Choice}
	switch in.Choice {
	case covers.PVAuto, covers.PVNone, covers.PVSample:
	case covers.PVFile:
		_, f, code, msg := s.resolveEntry(in.File)
		if code != 0 {
			writeErr(w, code, msg)
			return
		}
		if f.Kind != media.KindVideo {
			writeErr(w, http.StatusBadRequest, "Choose a video.")
			return
		}
		c.File = keyOf(f)
	default:
		writeErr(w, http.StatusBadRequest, "choice must be auto, file, sample or none")
		return
	}
	if err := covers.SetPV(s.Store.DB, keyOf(row), c); err != nil {
		internalErr(w, "choosing a PV", err)
		return
	}
	s.coversChanged(w, r, row)
}

// sampleVideo passes DLsite's sample video of a work on: pages may only play
// what this server sends, and DLsite may only be reachable from it.
func (s *server) sampleVideo(w http.ResponseWriter, r *http.Request) {
	if s.Covers == nil || s.Covers.C == nil {
		writeErr(w, http.StatusConflict, metaOff)
		return
	}
	code := r.URL.Query().Get("code")
	if s.limited != 0 { // not even that a hidden work is here
		var here bool
		if err := s.Store.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM works WHERE code=?)`, code).Scan(&here); err != nil || !here {
			writeErr(w, http.StatusNotFound, "no sample video")
			return
		}
	}
	m, _, err := s.Covers.Known(code)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && len(m.Videos) == 0) {
		writeErr(w, http.StatusNotFound, "no sample video")
		return
	}
	if err != nil {
		internalErr(w, "sample video", err)
		return
	}
	resp, err := s.Covers.C.Video(r.Context(), m.Videos[0], r.Header.Get("Range"))
	if errors.Is(err, metadata.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "no sample video")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, siteRefused)
		return
	}
	defer resp.Body.Close()
	h := w.Header()
	for _, k := range []string{"Content-Type", "Content-Range", "Accept-Ranges", "Last-Modified"} {
		if v := resp.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	if resp.ContentLength >= 0 {
		h.Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, max-age=3600")
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}
