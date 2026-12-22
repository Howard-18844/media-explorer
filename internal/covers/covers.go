// Package covers keeps which picture or clip stands for a folder, which part
// of it shows, and which video is its PV. What it decides is by path, so it
// outlives a new scan of the drives.
package covers

import (
	"database/sql"
	"fmt"
	"regexp"
	"strings"

	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
)

// Key is a file or folder of the index.
type Key struct{ Root, Rel string }

// Choice is the cover chosen for a folder.
type Choice struct {
	Folder Key
	// Name is a picture in the app's own data; without one it is File.
	Name    string
	AllAges bool // Name is from a work rated for all ages
	File    Key
	Row     index.FileRow // of File; ID 0 when it is not there (any more)
	// Below: the folders inside get it too.
	Below bool
}

// Clip reports whether it is a video.
func (c Choice) Clip() bool { return c.Name == "" && c.Row.Kind == media.KindVideo }

// Position is the part of a picture that always shows, in percent from the
// left and from the top.
type Position struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Param is the position as it travels in the address of a picture: whoever
// shows the picture then knows how to lay it.
func (p Position) Param() string { return fmt.Sprintf("pos=%d-%d", p.X, p.Y) }

// Set is every choice. They are made by hand, so all of them are few.
type Set struct {
	Chosen    map[Key]Choice
	Cover     map[Key]Position
	Backdrops map[Key]Position
}

// Load reads the set.
func Load(db *sql.DB) (*Set, error) {
	s := &Set{Chosen: map[Key]Choice{}, Cover: map[Key]Position{}, Backdrops: map[Key]Position{}}
	rows, err := db.Query(`SELECT c.root, c.rel, c.src_root, c.src_rel, c.name, c.below,
			EXISTS(SELECT 1 FROM works w JOIN work_facts x ON x.code=w.code WHERE w.root=c.root AND w.rel=c.rel AND w.state='ok' AND x.age='all'),
			COALESCE(f.id,0), COALESCE(f.name,''), COALESCE(f.kind,''), COALESCE(f.size,0), COALESCE(f.mtime,0), COALESCE(f.duration_ms,0),
			COALESCE(f.broken,''), COALESCE(f.probed_mtime=f.mtime,0)
		FROM folder_covers c LEFT JOIN files f ON c.source='file' AND f.root=c.src_root AND f.rel=c.src_rel AND f.is_dir=0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c Choice
		var kind string
		if err := rows.Scan(&c.Folder.Root, &c.Folder.Rel, &c.File.Root, &c.File.Rel, &c.Name, &c.Below, &c.AllAges,
			&c.Row.ID, &c.Row.Name, &kind, &c.Row.Size, &c.Row.MTime, &c.Row.DurationMs, &c.Row.Broken, &c.Row.Probed); err != nil {
			return nil, err
		}
		c.Row.Root, c.Row.Rel, c.Row.ParentRel, c.Row.Kind = c.File.Root, c.File.Rel, parent(c.File.Rel), media.Kind(kind)
		s.Chosen[c.Folder] = c
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	pos, err := db.Query(`SELECT root, rel, what, x, y FROM cover_positions`)
	if err != nil {
		return nil, err
	}
	defer pos.Close()
	for pos.Next() {
		var k Key
		var what string
		var p Position
		if err := pos.Scan(&k.Root, &k.Rel, &what, &p.X, &p.Y); err != nil {
			return nil, err
		}
		if what == "backdrop" {
			s.Backdrops[k] = p
		} else {
			s.Cover[k] = p
		}
	}
	return s, pos.Err()
}

func parent(rel string) string { return rel[:max(0, strings.LastIndexByte(rel, '/'))] }

// For is the choice that counts for folder rel: its own, else the nearest
// above that its inside gets too. One that ok refuses (its file is gone) is
// passed over, so the folder looks as it would without it.
func (s *Set) For(root, rel string, ok func(Choice) bool) (Choice, bool) {
	if len(s.Chosen) == 0 {
		return Choice{}, false
	}
	for p := rel; p != ""; p = parent(p) {
		if c, there := s.Chosen[Key{root, p}]; there && (p == rel || c.Below) && ok(c) {
			return c, true
		}
	}
	return Choice{}, false
}

// Choose stores the cover of a folder. Where the old one was laid says
// nothing about the new one, so that goes.
func Choose(db *sql.DB, c Choice) error {
	source := "file"
	if c.Name != "" {
		source = "app"
	}
	return inTx(db, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO folder_covers(root, rel, source, src_root, src_rel, name, below, at) VALUES(?,?,?,?,?,?,?,unixepoch()*1000)
			ON CONFLICT(root, rel) DO UPDATE SET source=excluded.source, src_root=excluded.src_root, src_rel=excluded.src_rel,
				name=excluded.name, below=excluded.below, at=excluded.at`,
			c.Folder.Root, c.Folder.Rel, source, c.File.Root, c.File.Rel, c.Name, c.Below); err != nil {
			return err
		}
		return forgetPosition(tx, c.Folder, "cover")
	})
}

// SetBelow changes whether the folders inside get the chosen cover too.
func SetBelow(db *sql.DB, folder Key, below bool) (bool, error) {
	res, err := db.Exec(`UPDATE folder_covers SET below=? WHERE root=? AND rel=?`, below, folder.Root, folder.Rel)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Forget goes back to the folder's normal cover.
func Forget(db *sql.DB, folder Key) error {
	return inTx(db, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM folder_covers WHERE root=? AND rel=?`, folder.Root, folder.Rel); err != nil {
			return err
		}
		return forgetPosition(tx, folder, "cover")
	})
}

func forgetPosition(tx *sql.Tx, k Key, what string) error {
	_, err := tx.Exec(`DELETE FROM cover_positions WHERE root=? AND rel=? AND what=?`, k.Root, k.Rel, what)
	return err
}

// Place stores which part of the cover or the backdrop shows (nil: as it was
// before anyone moved it).
func Place(db *sql.DB, folder Key, what string, p *Position) error {
	if p == nil {
		_, err := db.Exec(`DELETE FROM cover_positions WHERE root=? AND rel=? AND what=?`, folder.Root, folder.Rel, what)
		return err
	}
	_, err := db.Exec(`INSERT INTO cover_positions(root, rel, what, x, y) VALUES(?,?,?,?,?)
		ON CONFLICT(root, rel, what) DO UPDATE SET x=excluded.x, y=excluded.y`, folder.Root, folder.Rel, what, p.X, p.Y)
	return err
}

func inTx(db *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// AddFile notes a file put into a folder as its cover: it is not a track.
func AddFile(db *sql.DB, f Key) error {
	_, err := db.Exec(`INSERT OR IGNORE INTO cover_files(root, rel) VALUES(?,?)`, f.Root, f.Rel)
	return err
}

// DropFile takes that back.
func DropFile(db *sql.DB, f Key) error {
	_, err := db.Exec(`DELETE FROM cover_files WHERE root=? AND rel=?`, f.Root, f.Rel)
	return err
}

// NotArt leaves out the clips that were put into a folder as its cover.
func NotArt(db *sql.DB, rows []index.FileRow) ([]index.FileRow, error) {
	q, err := db.Query(`SELECT root, rel FROM cover_files`)
	if err != nil {
		return nil, err
	}
	defer q.Close()
	art := map[Key]bool{}
	for q.Next() {
		var k Key
		if err := q.Scan(&k.Root, &k.Rel); err != nil {
			return nil, err
		}
		art[k] = true
	}
	if err := q.Err(); err != nil || len(art) == 0 {
		return rows, err
	}
	out := make([]index.FileRow, 0, len(rows))
	for _, f := range rows {
		if f.Kind != media.KindVideo || !art[Key{f.Root, f.Rel}] {
			out = append(out, f)
		}
	}
	return out, nil
}

// ---- PV ----

var (
	// Latin words stand alone ("RJ1_PV2" yes, "mpv" no); the others may touch
	// what is around them.
	pvLatin = regexp.MustCompile(`(?i)(?:^|[^a-z])(?:pv|cm|trailer|teaser|preview|promo|sample)s?(?:[^a-z]|$)`)
	pvOther = regexp.MustCompile(`予告|プロモ|サンプル|ティザー|體驗|体験版|预告|預告|宣傳|宣传|試看|试看|樣片|样片`)
)

// IsPV reports whether a video's path inside its folder says it is a PV: its
// own name, or that of a folder it is in.
func IsPV(inside string) bool {
	if i := strings.LastIndexByte(inside, '.'); i > strings.LastIndexByte(inside, '/') {
		inside = inside[:i]
	}
	return pvLatin.MatchString(inside) || pvOther.MatchString(inside)
}

// PV choices.
const (
	PVAuto   = "auto" // the first whose name says so
	PVFile   = "file"
	PVSample = "sample"
	PVNone   = "none"
)

// PVChoice is what was chosen for a folder.
type PVChoice struct {
	Choice string
	File   Key
}

// PVOf loads it.
func PVOf(db *sql.DB, folder Key) (PVChoice, error) {
	c := PVChoice{Choice: PVAuto}
	err := db.QueryRow(`SELECT choice, src_root, src_rel FROM folder_pv WHERE root=? AND rel=?`, folder.Root, folder.Rel).Scan(&c.Choice, &c.File.Root, &c.File.Rel)
	if err == sql.ErrNoRows {
		err = nil
	}
	return c, err
}

// SetPV stores it.
func SetPV(db *sql.DB, folder Key, c PVChoice) error {
	if c.Choice == PVAuto {
		_, err := db.Exec(`DELETE FROM folder_pv WHERE root=? AND rel=?`, folder.Root, folder.Rel)
		return err
	}
	_, err := db.Exec(`INSERT INTO folder_pv(root, rel, choice, src_root, src_rel) VALUES(?,?,?,?,?)
		ON CONFLICT(root, rel) DO UPDATE SET choice=excluded.choice, src_root=excluded.src_root, src_rel=excluded.src_rel`,
		folder.Root, folder.Rel, c.Choice, c.File.Root, c.File.Rel)
	return err
}
