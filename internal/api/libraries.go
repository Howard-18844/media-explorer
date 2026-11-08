package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/libraries"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/volumes"
)

// registerLibraries adds the library and volume routes. The mux is already
// behind the auth middleware; mutations also need an admin.
func (s *server) registerLibraries(mux *http.ServeMux) {
	admin := func(h http.HandlerFunc) http.Handler { return s.Auth.RequireAdmin(h) }
	mux.HandleFunc("GET /api/libraries", s.listLibraries)
	mux.Handle("POST /api/libraries", admin(s.createLibrary))
	mux.Handle("PUT /api/libraries/order", admin(s.reorderLibraries))
	mux.Handle("PUT /api/libraries/{id}", admin(s.updateLibrary))
	mux.Handle("DELETE /api/libraries/{id}", admin(s.deleteLibrary))
	mux.HandleFunc("GET /api/libraries/{id}/items", s.libraryItems)
	mux.HandleFunc("GET /api/volumes", s.listVolumes)
}

type libFolderJSON struct {
	Root  string `json:"root"`
	Rel   string `json:"rel"`
	Path  string `json:"path"`
	State string `json:"state"`
}

type libraryJSON struct {
	ID      int64           `json:"id"`
	Name    string          `json:"name"`
	Type    libraries.Type  `json:"type"`
	Icon    string          `json:"icon"`
	Folders []libFolderJSON `json:"folders"`
}

type libraryItemsResponse struct {
	Library libraryJSON     `json:"library"`
	Folders []libFolderJSON `json:"folders"`
	Entries []Entry         `json:"entries"`
}

func writeInvalid(w http.ResponseWriter, field, msg string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid", "field": field, "msg": msg})
}

// nameTaken reports a UNIQUE failure on libraries.name: two creates (or
// renames) that both passed validation.
func nameTaken(err error) bool {
	return strings.Contains(err.Error(), "UNIQUE constraint failed: libraries.name")
}

// writeLibErr maps a libraries.Store error to a response.
func writeLibErr(w http.ResponseWriter, err error) {
	var ve libraries.ValidationError
	switch {
	case errors.As(err, &ve):
		writeInvalid(w, ve.Field, ve.Msg)
	case errors.Is(err, libraries.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not found")
	case nameTaken(err):
		writeInvalid(w, "name", "already used")
	default:
		writeErr(w, http.StatusInternalServerError, "internal error")
	}
}

// folderState mirrors libraries.Contents' per-folder state: "missing" when the
// root is unknown or the folder is not an indexed directory, "offline" when
// its volume is offline, else "ok".
func (s *server) folderState(f libraries.Folder) (string, error) {
	root, ok := s.rootByName(f.Root)
	if !ok {
		return "missing", nil
	}
	if f.Rel != "" {
		row, err := s.Store.Lookup(f.Root, f.Rel)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && !row.IsDir) {
			return "missing", nil
		}
		if err != nil {
			return "", err
		}
	}
	if !s.online(f.Root, volumes.VolumeOf(root, f.Rel)) {
		return "offline", nil
	}
	return "ok", nil
}

func libJSON(l libraries.Library, states []libraries.FolderState) libraryJSON {
	return libraryJSON{ID: l.ID, Name: l.Name, Type: l.Type, Icon: l.Icon, Folders: foldersJSON(states)}
}

func foldersJSON(states []libraries.FolderState) []libFolderJSON {
	out := make([]libFolderJSON, 0, len(states))
	for _, st := range states {
		out = append(out, libFolderJSON{Root: st.Root, Rel: st.Rel, Path: join(st.Root, st.Rel), State: st.State})
	}
	return out
}

// withStates renders l with the current state of each folder.
func (s *server) withStates(l libraries.Library) (libraryJSON, error) {
	states := make([]libraries.FolderState, 0, len(l.Folders))
	for _, f := range l.Folders {
		st, err := s.folderState(f)
		if err != nil {
			return libraryJSON{}, err
		}
		states = append(states, libraries.FolderState{Folder: f, State: st})
	}
	return libJSON(l, states), nil
}

func libID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return 0, false
	}
	return id, true
}

// libraryBody decodes {name,type,icon,folders:[path]}; folder paths use the
// "<root>/<rel>" client form of /api/ls.
func (s *server) libraryBody(w http.ResponseWriter, r *http.Request) (libraries.Library, bool) {
	var in struct {
		Name    string   `json:"name"`
		Type    string   `json:"type"`
		Icon    string   `json:"icon"`
		Folders []string `json:"folders"`
	}
	if !decodeBody(w, r, &in, true) {
		return libraries.Library{}, false
	}
	l := libraries.Library{Name: in.Name, Type: libraries.Type(in.Type), Icon: in.Icon}
	for _, p := range in.Folders {
		root, rel, err := s.Roots.Split(p)
		switch {
		case errors.Is(err, pathsafe.ErrUnknownRoot):
			writeInvalid(w, "folders", strconv.Quote(p)+" is not under a known root")
			return l, false
		case err != nil:
			writeInvalid(w, "folders", strconv.Quote(p)+" is not a valid path")
			return l, false
		}
		l.Folders = append(l.Folders, libraries.Folder{Root: root.Name, Rel: rel})
	}
	return l, true
}

func (s *server) publishLibrary(id int64) {
	s.Bus.Publish(events.Event{Type: "library", Data: id})
}

func (s *server) listLibraries(w http.ResponseWriter, r *http.Request) {
	libs, err := s.Libs.List()
	if err != nil {
		writeLibErr(w, err)
		return
	}
	out := make([]libraryJSON, 0, len(libs))
	for _, l := range libs {
		j, err := s.withStates(l)
		if err != nil {
			writeLibErr(w, err)
			return
		}
		out = append(out, j)
	}
	writeJSON(w, http.StatusOK, out)
}

// saved answers a create or update with the stored library and announces it.
func (s *server) saved(w http.ResponseWriter, code int, l libraries.Library) {
	s.publishLibrary(l.ID)
	j, err := s.withStates(l)
	if err != nil {
		writeLibErr(w, err)
		return
	}
	writeJSON(w, code, j)
}

func (s *server) createLibrary(w http.ResponseWriter, r *http.Request) {
	l, ok := s.libraryBody(w, r)
	if !ok {
		return
	}
	l, err := s.Libs.Create(l)
	if err != nil {
		writeLibErr(w, err)
		return
	}
	s.saved(w, http.StatusCreated, l)
}

func (s *server) updateLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := libID(w, r)
	if !ok {
		return
	}
	l, ok := s.libraryBody(w, r)
	if !ok {
		return
	}
	l.ID = id
	l, err := s.Libs.Update(l)
	if err != nil {
		writeLibErr(w, err)
		return
	}
	s.saved(w, http.StatusOK, l)
}

func (s *server) deleteLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := libID(w, r)
	if !ok {
		return
	}
	if err := s.Libs.Delete(id); err != nil {
		writeLibErr(w, err)
		return
	}
	s.publishLibrary(id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) reorderLibraries(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if err := s.Libs.Reorder(in.IDs); err != nil {
		writeLibErr(w, err)
		return
	}
	s.publishLibrary(0)
	w.WriteHeader(http.StatusNoContent)
}

// defaultSort is a library type's sort when the request names none: newest
// first for photos, natural name order otherwise.
func defaultSort(t libraries.Type) (key, order string) {
	if t == libraries.TypePhotos {
		return "mtime", "desc"
	}
	return "name", "asc"
}

func (s *server) libraryItems(w http.ResponseWriter, r *http.Request) {
	id, ok := libID(w, r)
	if !ok {
		return
	}
	lib, err := s.Libs.Get(id)
	if err != nil {
		writeLibErr(w, err)
		return
	}
	q := r.URL.Query()
	view := libraries.View(q.Get("view"))
	if view == "" {
		view = libraries.ViewItems
	}
	sortKey, order := q.Get("sort"), q.Get("order")
	if sortKey == "" {
		var def string
		sortKey, def = defaultSort(lib.Type)
		if order == "" {
			order = def
		}
	}
	if order == "" {
		order = "asc"
	}
	if !validSort(sortKey) {
		writeErr(w, http.StatusBadRequest, "invalid sort")
		return
	}
	if order != "asc" && order != "desc" {
		writeErr(w, http.StatusBadRequest, "invalid order")
		return
	}
	rows, states, err := s.Libs.Contents(r.Context(), lib, view, s.online)
	if err != nil {
		writeLibErr(w, err)
		return
	}
	if err := s.sortListing(rows, sortKey, order == "desc", false); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	entries, err := buildEntries(s.Deps, rows)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	roots := map[string]config.Root{}
	for _, rt := range s.Roots.List() {
		roots[rt.Name] = rt
	}
	for i, f := range rows {
		if root, ok := roots[f.Root]; ok {
			entries[i].Location = volumeLabel(root, f.Rel)
		}
	}
	writeJSON(w, http.StatusOK, libraryItemsResponse{Library: libJSON(lib, states), Folders: foldersJSON(states), Entries: entries})
}

func (s *server) listVolumes(w http.ResponseWriter, r *http.Request) {
	out := []volumes.Volume{}
	if s.Vols != nil {
		out = append(out, s.Vols.List()...)
	}
	writeJSON(w, http.StatusOK, out)
}
