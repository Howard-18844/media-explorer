package covers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/idle"
	"github.com/davidho/media-explorer/internal/metadata"
)

const (
	retryAfter = 30 * 24 * time.Hour // a work without a picture is asked about again after this
	maxFails   = 3                   // refusals in a row before a pass ends
	smallSide  = 512                 // longest side of the copy for cards
	maxPixels  = 40_000_000
)

// Service keeps pictures from DLsite in the app's own data, by the hash of
// their bytes, and finds the ones missing in the background.
type Service struct {
	DB   *sql.DB
	Dir  string           // where they are kept
	C    *metadata.Client // nil: DLsite is turned off
	Idle *idle.Gate
	Bus  *events.Bus
}

var nameRe = regexp.MustCompile(`^[0-9a-f]{32}\.(?:jpg|png|gif|webp)$`)

// Path is the file of a kept picture ("" for a name that can't be one); small
// asks for the copy for cards, where there is one.
func (s *Service) Path(name string, small bool) string {
	if !nameRe.MatchString(name) {
		return ""
	}
	p := filepath.Join(s.Dir, name)
	if small {
		if c := smallOf(p); exists(c) {
			return c
		}
	}
	return p
}

func smallOf(p string) string { return strings.TrimSuffix(p, filepath.Ext(p)) + "_s.jpg" }

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// Keep stores a picture and returns its name.
func (s *Service) Keep(b []byte) (string, error) {
	exts, kind := TypeOf(b[:min(len(b), sniffLen)])
	if len(exts) == 0 || kind != "image" {
		return "", ErrType
	}
	var img image.Image
	if exts[0] != "webp" { // the standard library can't read those: kept as they are
		cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxPixels {
			return "", ErrType
		}
		if max(cfg.Width, cfg.Height) > smallSide*5/4 {
			if img, _, err = image.Decode(bytes.NewReader(b)); err != nil {
				return "", ErrType
			}
		}
	}
	sum := sha256.Sum256(b)
	name := hex.EncodeToString(sum[:16]) + "." + exts[0]
	p := filepath.Join(s.Dir, name)
	if exists(p) {
		return name, nil
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return "", err
	}
	if img != nil {
		var out bytes.Buffer
		if err := jpeg.Encode(&out, shrink(img, smallSide), &jpeg.Options{Quality: 85}); err != nil {
			return "", err
		}
		if err := write(smallOf(p), out.Bytes()); err != nil {
			return "", err
		}
	}
	return name, write(p, b)
}

func write(p string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(p), ".part-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

// shrink makes img at most side long, each dot the average of those it covers.
func shrink(img image.Image, side int) image.Image {
	r := img.Bounds()
	w, h := r.Dx(), r.Dy()
	k := max(w, h)
	nw, nh := max(1, w*side/k), max(1, h*side/k)
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		y0, y1 := y*h/nh, max((y+1)*h/nh, y*h/nh+1)
		for x := 0; x < nw; x++ {
			x0, x1 := x*w/nw, max((x+1)*w/nw, x*w/nw+1)
			var cr, cg, cb, ca, n uint64
			for py := y0; py < y1; py++ {
				for px := x0; px < x1; px++ {
					r, g, b, a := img.At(img.Bounds().Min.X+px, img.Bounds().Min.Y+py).RGBA()
					cr, cg, cb, ca, n = cr+uint64(r), cg+uint64(g), cb+uint64(b), ca+uint64(a), n+1
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(cr / n >> 8), uint8(cg / n >> 8), uint8(cb / n >> 8), uint8(ca / n >> 8)})
		}
	}
	return out
}

// Known is what DLsite was last said to show of a work; false: never asked.
func (s *Service) Known(code string) (metadata.Media, bool, error) {
	var pics, vids sql.NullString
	err := s.DB.QueryRow(`SELECT pictures, videos FROM work_media WHERE code=?`, code).Scan(&pics, &vids)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !pics.Valid) {
		return metadata.Media{}, false, nil
	}
	if err != nil {
		return metadata.Media{}, false, err
	}
	var m metadata.Media
	if json.Unmarshal([]byte(pics.String), &m.Pictures) != nil || json.Unmarshal([]byte(vids.String), &m.Videos) != nil {
		return metadata.Media{}, false, nil
	}
	return m, true, nil
}

// Ask is Known, asking DLsite when nothing is known yet, or nothing was there.
func (s *Service) Ask(ctx context.Context, code string) (metadata.Media, error) {
	if m, _, err := s.Known(code); err != nil || len(m.Pictures) > 0 {
		return m, err
	}
	return s.again(ctx, code)
}

func (s *Service) again(ctx context.Context, code string) (metadata.Media, error) {
	m, err := s.C.Media(ctx, code)
	if err != nil && !errors.Is(err, metadata.ErrNotFound) {
		return m, err
	}
	return m, metadata.StoreMedia(s.DB, code, m)
}

// Fetch loads a picture of a work.
func (s *Service) Fetch(ctx context.Context, picture string) ([]byte, error) {
	b, _, err := s.C.Cover(ctx, picture)
	return b, err
}

// Pass gives every recognised work whose folder has no cover one, from DLsite
// or, for JAV, from MetaTube when it runs, and returns once none is left. An
// error says that a site refuses for now.
func (s *Service) Pass(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT w.code, w.source, w.root, w.rel FROM works w
		JOIN files f ON f.root=w.root AND f.rel=w.rel AND f.is_dir=1
		LEFT JOIN work_media m ON m.code=w.code
		WHERE w.state='ok' AND (w.source='dlsite' OR w.source='r18' AND ?) AND w.code<>'' AND COALESCE(m.cover,'')='' AND COALESCE(m.tried_at,0)<?
		AND NOT EXISTS(SELECT 1 FROM files c WHERE c.root=w.root AND c.parent_rel=w.rel AND c.is_dir=0 AND (
			lower(c.name) IN ('folder.jpg','folder.jpeg','folder.png','folder.webp','cover.jpg','cover.jpeg','cover.png','cover.webp')
			OR (c.kind='video' AND c.name LIKE 'cover.%' AND c.name NOT LIKE 'cover.%.%')))
		AND NOT EXISTS(SELECT 1 FROM folder_covers x WHERE x.root=w.root AND x.rel=w.rel)
		ORDER BY w.code, w.root, w.rel`, s.C.TubeUp(ctx), time.Now().Add(-retryAfter).UnixMilli())
	if err != nil {
		return err
	}
	var codes []string
	jav := map[string]bool{}
	at := map[string][]Key{}
	for rows.Next() {
		var code, source string
		var k Key
		if err := rows.Scan(&code, &source, &k.Root, &k.Rel); err != nil {
			rows.Close()
			return err
		}
		if at[code] == nil {
			codes = append(codes, code)
			jav[code] = source == "r18"
		}
		at[code] = append(at[code], k)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	fails := 0
	var refused error
	for i, code := range codes {
		if i > 0 { // pictures too are asked for one at a time, with a pause
			select {
			case <-time.After(s.C.Gap):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if err := s.Idle.Wait(ctx); err != nil {
			return err
		}
		find := s.find
		if jav[code] {
			find = s.findJAV
		}
		name, err := find(ctx, code)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case metadata.Refused(err):
			refused = err
			if fails++; fails >= maxFails {
				return refused
			}
			continue
		case err != nil:
			return err
		}
		fails = 0
		if _, err := s.DB.Exec(`INSERT INTO work_media(code, cover, tried_at) VALUES(?,?,?)
			ON CONFLICT(code) DO UPDATE SET cover=excluded.cover, tried_at=excluded.tried_at`, code, name, time.Now().UnixMilli()); err != nil {
			return err
		}
		if name != "" {
			for _, k := range at[code] {
				s.Bus.Publish(events.Event{Type: "dir", Data: k.Root + "/" + k.Rel})
			}
		}
	}
	return refused
}

// find loads the cover of a work and keeps it; "" when it has none.
func (s *Service) find(ctx context.Context, code string) (string, error) {
	m, err := s.Ask(ctx, code)
	if err != nil || len(m.Pictures) == 0 {
		return "", err
	}
	b, err := s.Fetch(ctx, m.Pictures[0])
	if errors.Is(err, metadata.ErrNotFound) { // the list may be an old one
		first := m.Pictures[0]
		if m, err = s.again(ctx, code); err != nil || len(m.Pictures) == 0 || m.Pictures[0] == first {
			return "", err
		}
		b, err = s.Fetch(ctx, m.Pictures[0])
	}
	if errors.Is(err, metadata.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	name, err := s.Keep(b)
	if errors.Is(err, ErrType) {
		slog.Info("a work's cover can't be read", "code", code)
		return "", nil
	}
	return name, err
}

// findJAV is find for a JAV title.
func (s *Service) findJAV(ctx context.Context, code string) (string, error) {
	b, err := s.C.TubeCover(ctx, code)
	if errors.Is(err, metadata.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	name, err := s.Keep(b)
	if errors.Is(err, ErrType) {
		return "", nil
	}
	return name, err
}

// Kept is a picture kept in the app's own data.
type Kept struct {
	Name    string
	AllAges bool // of a work rated for all ages
}

// Found is the kept cover of the works that the given folders are, by folder.
// pairs is a JSON list of [root, rel].
func Found(db *sql.DB, pairs string) (map[Key]Kept, error) {
	rows, err := db.Query(`SELECT w.root, w.rel, m.cover, COALESCE(x.age,'')='all' FROM json_each(?) j
		CROSS JOIN works w ON w.root=json_extract(j.value,'$[0]') AND w.rel=json_extract(j.value,'$[1]')
		JOIN work_media m ON m.code=w.code LEFT JOIN work_facts x ON x.code=w.code
		WHERE w.state='ok' AND m.cover<>''`, pairs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[Key]Kept{}
	for rows.Next() {
		var k Key
		var kept Kept
		if err := rows.Scan(&k.Root, &k.Rel, &kept.Name, &kept.AllAges); err != nil {
			return nil, err
		}
		out[k] = kept
	}
	return out, rows.Err()
}
