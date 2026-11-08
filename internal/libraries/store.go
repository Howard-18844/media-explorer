// Package libraries stores Jellyfin-style libraries: named views over indexed folders.
package libraries

import (
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/pathsafe"
)

// Type is the library type.
type Type string

const (
	TypeMovies Type = "movies"
	TypeTV     Type = "tv"
	TypeMusic  Type = "music"
	TypePhotos Type = "photos"
	TypeMixed  Type = "mixed"
)

// Folder is one source folder of a library; Rel "" means the whole root.
type Folder struct{ Root, Rel string }

// Library is a named set of folders.
type Library struct {
	ID       int64
	Name     string
	Type     Type
	Icon     string
	Position int
	Folders  []Folder
}

// Store persists libraries.
type Store struct {
	DB    *sql.DB
	Roots pathsafe.Roots
	Index index.Store
}

// ErrNotFound means no library has the given id.
var ErrNotFound = errors.New("library not found")

// ValidationError describes an invalid field.
type ValidationError struct{ Field, Msg string }

func (e ValidationError) Error() string { return e.Field + ": " + e.Msg }

// KindsFor returns the media kinds a library of type t shows.
func KindsFor(t Type) []media.Kind {
	switch t {
	case TypeMovies, TypeTV:
		return []media.Kind{media.KindVideo}
	case TypeMusic:
		return []media.Kind{media.KindAudio}
	case TypePhotos:
		return []media.Kind{media.KindImage}
	case TypeMixed:
		return []media.Kind{media.KindVideo, media.KindAudio, media.KindImage}
	}
	return nil
}

type querier interface {
	Query(string, ...any) (*sql.Rows, error)
}

func folders(q querier, id int64) ([]Folder, error) {
	rows, err := q.Query(`SELECT root, rel FROM library_folders WHERE library_id=? ORDER BY root, rel`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Folder
	for rows.Next() {
		var f Folder
		if err := rows.Scan(&f.Root, &f.Rel); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// List returns all libraries ordered by position.
func (s Store) List() ([]Library, error) {
	rows, err := s.DB.Query(`SELECT id, name, type, icon, position FROM libraries ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	var out []Library
	for rows.Next() {
		var l Library
		var ty string
		if err := rows.Scan(&l.ID, &l.Name, &ty, &l.Icon, &l.Position); err != nil {
			rows.Close()
			return nil, err
		}
		l.Type = Type(ty)
		out = append(out, l)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Folders, err = folders(s.DB, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Get returns one library, or ErrNotFound.
func (s Store) Get(id int64) (Library, error) {
	var l Library
	var ty string
	err := s.DB.QueryRow(`SELECT id, name, type, icon, position FROM libraries WHERE id=?`, id).
		Scan(&l.ID, &l.Name, &ty, &l.Icon, &l.Position)
	if errors.Is(err, sql.ErrNoRows) {
		return Library{}, ErrNotFound
	}
	if err != nil {
		return Library{}, err
	}
	l.Type = Type(ty)
	l.Folders, err = folders(s.DB, id)
	return l, err
}

func (s Store) validate(tx *sql.Tx, l *Library, selfID int64) error {
	l.Name = strings.TrimSpace(l.Name)
	if n := utf8.RuneCountInString(l.Name); n < 1 || n > 64 {
		return ValidationError{"name", "must be 1-64 characters"}
	}
	var taken int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM libraries WHERE name=? AND id<>?`, l.Name, selfID).Scan(&taken); err != nil {
		return err
	}
	if taken > 0 {
		return ValidationError{"name", "already used"}
	}
	if KindsFor(l.Type) == nil {
		return ValidationError{"type", "must be movies, tv, music, photos or mixed"}
	}
	if len(l.Icon) > 8 {
		return ValidationError{"icon", "at most 8 bytes"}
	}
	if len(l.Folders) == 0 {
		return ValidationError{"folders", "at least one folder is required"}
	}
	roots := map[string]bool{}
	for _, r := range s.Roots.List() {
		roots[r.Name] = true
	}
	seen := map[Folder]bool{}
	for _, f := range l.Folders {
		if !roots[f.Root] {
			return ValidationError{"folders", `unknown root "` + f.Root + `"`}
		}
		if seen[f] {
			return ValidationError{"folders", `"` + f.Root + "/" + f.Rel + `" is listed twice`}
		}
		seen[f] = true
		if f.Rel == "" {
			continue
		}
		row, err := s.Index.Lookup(f.Root, f.Rel)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && !row.IsDir) {
			return ValidationError{"folders", `"` + f.Root + "/" + f.Rel + `" is not an indexed folder`}
		}
		if err != nil {
			return err
		}
	}
	for _, f := range l.Folders {
		for _, o := range l.Folders {
			if f.Root == o.Root && f.Rel != o.Rel && (o.Rel == "" || strings.HasPrefix(f.Rel, o.Rel+"/")) {
				return ValidationError{"folders", `"` + f.Root + "/" + f.Rel + `" is inside "` + o.Root + "/" + o.Rel + `"`}
			}
		}
	}
	return nil
}

func insertFolders(tx *sql.Tx, id int64, fs []Folder) error {
	for _, f := range fs {
		if _, err := tx.Exec(`INSERT INTO library_folders(library_id, root, rel) VALUES(?,?,?)`, id, f.Root, f.Rel); err != nil {
			return err
		}
	}
	return nil
}

// Create validates and stores a new library, appended at the end.
func (s Store) Create(l Library) (Library, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return Library{}, err
	}
	defer tx.Rollback()
	if err := s.validate(tx, &l, 0); err != nil {
		return Library{}, err
	}
	var pos int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(position)+1, 0) FROM libraries`).Scan(&pos); err != nil {
		return Library{}, err
	}
	res, err := tx.Exec(`INSERT INTO libraries(name, type, icon, position, created_at) VALUES(?,?,?,?,?)`,
		l.Name, string(l.Type), l.Icon, pos, time.Now().Unix())
	if err != nil {
		return Library{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Library{}, err
	}
	if err := insertFolders(tx, id, l.Folders); err != nil {
		return Library{}, err
	}
	if err := tx.Commit(); err != nil {
		return Library{}, err
	}
	return s.Get(id)
}

// Update replaces a library's name, type, icon and folder set (position is kept).
func (s Store) Update(l Library) (Library, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return Library{}, err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM libraries WHERE id=?`, l.ID).Scan(&exists); err != nil {
		return Library{}, err
	}
	if exists == 0 {
		return Library{}, ErrNotFound
	}
	if err := s.validate(tx, &l, l.ID); err != nil {
		return Library{}, err
	}
	if _, err := tx.Exec(`UPDATE libraries SET name=?, type=?, icon=? WHERE id=?`, l.Name, string(l.Type), l.Icon, l.ID); err != nil {
		return Library{}, err
	}
	if _, err := tx.Exec(`DELETE FROM library_folders WHERE library_id=?`, l.ID); err != nil {
		return Library{}, err
	}
	if err := insertFolders(tx, l.ID, l.Folders); err != nil {
		return Library{}, err
	}
	if err := tx.Commit(); err != nil {
		return Library{}, err
	}
	return s.Get(l.ID)
}

// Delete removes a library and its folder list; files are never touched.
func (s Store) Delete(id int64) error {
	res, err := s.DB.Exec(`DELETE FROM libraries WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Reorder sets positions from ids, which must be a permutation of all library ids.
func (s Store) Reorder(ids []int64) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id FROM libraries`)
	if err != nil {
		return err
	}
	all := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		all[id] = true
	}
	rows.Close()
	bad := ValidationError{"ids", "must list every library exactly once"}
	if len(ids) != len(all) {
		return bad
	}
	seen := map[int64]bool{}
	for _, id := range ids {
		if !all[id] || seen[id] {
			return bad
		}
		seen[id] = true
	}
	for pos, id := range ids {
		if _, err := tx.Exec(`UPDATE libraries SET position=? WHERE id=?`, pos, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
