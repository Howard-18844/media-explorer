package metadata

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/services"
)

// ErrUnreadable: a folder's picture is not one this server can read (WebP,
// cut off, too big).
var ErrUnreadable = errors.New("the folder's picture can't be read")

// ErrBlocked: a service would not answer about a picture (its safety rules)
// or could not make sense of it. Asking again would give the same.
var ErrBlocked = errors.New("the service would not read this picture")

// CoverText is what a model read off a cover.
type CoverText struct {
	Title  string `json:"title"`
	Circle string `json:"circle"`
	Code   string `json:"code"`
}

// WebHits is what a picture search found: DLsite codes in the addresses of
// pages showing the picture, and what the picture is thought to be.
type WebHits struct {
	Codes  []string `json:"codes"`
	Labels []string `json:"labels"`
}

// CoverReader reads what a cover says (NVIDIA, Gemini).
type CoverReader interface {
	Service() string
	ReadCover(ctx context.Context, pic []byte) (CoverText, error)
}

// PageFinder finds pages that show a picture (Google Cloud Vision).
type PageFinder interface {
	Service() string
	FindPages(ctx context.Context, pic []byte) (WebHits, error)
}

// CoverResult is what a search by picture gave: the work whose cover is the
// picture, if one is, and the works it may be, closest first.
type CoverResult struct {
	Match   *Scored  `json:"match,omitempty"`
	Guesses []Scored `json:"guesses"`
	Asked   []string `json:"asked"` // the services that were asked (or answered from before)
	// Skipped: a service that is set up could not be asked now (its
	// allowance is used up, or it was out of reach): worth another try later.
	Skipped bool `json:"skipped,omitempty"`
}

// notSetUp is an error of a service that has not been set up: nothing to
// try again for until it is (saving the settings lets every folder go again).
func notSetUp(err error) bool {
	return errors.Is(err, services.ErrNoKey) || errors.Is(err, services.ErrNoProxy)
}

const maxGuesses = 12

// ByCover looks for the work a folder is, from its name and then from its
// picture: first for free on DLsite, then by what each reader reads off the
// picture, then by pages that show it. It stops at the first work whose cover
// is the picture. A refusing DLsite ends it with ErrRefused.
func (s *Service) ByCover(ctx context.Context, name string, pic []byte) (CoverResult, error) {
	res := CoverResult{Guesses: []Scored{}, Asked: []string{}}
	hash, err := CoverHash(pic)
	if err != nil {
		return res, ErrUnreadable
	}
	sum := sha256.Sum256(pic)
	id := hex.EncodeToString(sum[:])
	// One search per picture at a time, so none is sent anywhere twice.
	unlock, err := s.lockPicture(ctx, id)
	if err != nil {
		return res, err
	}
	defer unlock()
	pool := map[string]bool{}
	// try compares new results with the picture; within is how close a
	// cover must be to count as the picture.
	try := func(list []Found, within int) (bool, error) {
		var fresh []Found
		for _, f := range list {
			if !pool[f.Code] && len(fresh) < maxCompared {
				pool[f.Code] = true
				fresh = append(fresh, f)
			}
		}
		if len(fresh) == 0 {
			return false, nil
		}
		scored, err := s.C.CompareCovers(ctx, hash, fresh)
		if err != nil {
			return false, err
		}
		res.Guesses = append(res.Guesses, scored...)
		best := scored[0]
		// Two that close (volumes of a series often look alike) can't be told
		// apart: both stay guesses.
		twin := len(scored) > 1 && scored[1].Apart >= 0 && scored[1].Apart <= within
		if best.Apart >= 0 && best.Apart <= within && !twin {
			res.Match = &best
			return true, nil
		}
		return false, nil
	}
	done := func() (CoverResult, error) {
		sortGuesses(res.Guesses)
		if len(res.Guesses) > maxGuesses {
			res.Guesses = res.Guesses[:maxGuesses]
		}
		return res, nil
	}

	// 1. The folder's name, for free.
	if q := Query(name); q != "" {
		list, err := s.C.searchAll(ctx, q)
		if err != nil {
			return res, err
		}
		if ok, err := try(list, sameCover); err != nil || ok {
			if err != nil {
				return res, err
			}
			return done()
		}
	}
	// 2. What the picture says, read by each model in turn.
	for _, r := range s.Readers {
		var t CoverText
		known, err := s.cached(id, r.Service(), &t)
		if err != nil {
			return res, err
		}
		if !known {
			t, err = r.ReadCover(ctx, pic)
			if err == nil {
				s.remember(id, r.Service(), t) // counted already: kept even if the wait is over
			}
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			if errors.Is(err, ErrBlocked) {
				s.remember(id, r.Service(), map[string]bool{"blocked": true})
				res.Asked = append(res.Asked, r.Service())
				continue
			}
			if err != nil {
				if !notSetUp(err) {
					res.Skipped = true
					slog.Info("reading a cover", "service", r.Service(), "err", err)
				}
				continue // used up, not set up or out of reach: the next one
			}
		}
		res.Asked = append(res.Asked, r.Service())
		list, err := s.textHits(ctx, t)
		if err != nil {
			return res, err
		}
		if ok, err := try(list, sameCover); err != nil || ok {
			if err != nil {
				return res, err
			}
			return done()
		}
	}
	// 3. Pages that show the picture.
	if p := s.Pages; p != nil {
		var h WebHits
		known, err := s.cached(id, p.Service(), &h)
		if err != nil {
			return res, err
		}
		if !known {
			h, err = p.FindPages(ctx, pic)
			switch {
			case err == nil:
				s.remember(id, p.Service(), h)
				known = true
			case errors.Is(err, ErrBlocked):
				s.remember(id, p.Service(), WebHits{})
				known = true
			case !notSetUp(err):
				res.Skipped = true
				slog.Info("searching for a cover", "service", p.Service(), "err", err)
			}
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
		}
		if known {
			res.Asked = append(res.Asked, p.Service())
			var list []Found
			for i, code := range h.Codes {
				if i == 5 {
					break
				}
				f, err := s.C.foundByCode(ctx, code)
				if errors.Is(err, ErrNotFound) {
					continue
				}
				if err != nil {
					return res, err
				}
				list = append(list, f)
			}
			// Found by its picture already: a close cover will do.
			if ok, err := try(list, closeCover); err != nil || ok {
				if err != nil {
					return res, err
				}
				return done()
			}
			for _, l := range h.Labels {
				if q := Query(l); q != "" {
					list, err := s.C.searchAll(ctx, q)
					if err != nil {
						return res, err
					}
					if ok, err := try(list, sameCover); err != nil || ok {
						if err != nil {
							return res, err
						}
						return done()
					}
					break
				}
			}
		}
	}
	return done()
}

// textHits lists the works a cover's text may be.
func (s *Service) textHits(ctx context.Context, t CoverText) ([]Found, error) {
	var out []Found
	if code := LooseASMRCode(t.Code); code != "" {
		f, err := s.C.foundByCode(ctx, code)
		if err == nil {
			out = append(out, f)
		} else if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	for _, q := range []string{Query(t.Title), Query(strings.TrimSpace(t.Circle + " " + t.Title))} {
		if q == "" {
			continue
		}
		list, err := s.C.searchAll(ctx, q)
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
		if len(list) > 0 {
			break
		}
	}
	return out, nil
}

func sortGuesses(g []Scored) {
	// Compared ones first, closest first; the rest in the order found.
	for i := 1; i < len(g); i++ {
		for j := i; j > 0 && closer(g[j], g[j-1]); j-- {
			g[j], g[j-1] = g[j-1], g[j]
		}
	}
}

func closer(a, b Scored) bool {
	if (a.Apart < 0) != (b.Apart < 0) {
		return b.Apart < 0
	}
	return a.Apart >= 0 && a.Apart < b.Apart
}

// cached reads what a service said about a picture before into out.
func (s *Service) cached(id, service string, out any) (bool, error) {
	var answer string
	err := s.DB.QueryRow(`SELECT answer FROM cover_reads WHERE hash=? AND service=?`, id, service).Scan(&answer)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	json.Unmarshal([]byte(answer), out) // a block reads as nothing found
	return true, nil
}

func (s *Service) remember(id, service string, answer any) {
	b, err := json.Marshal(answer)
	if err == nil {
		_, err = s.DB.Exec(`INSERT INTO cover_reads(hash, service, answer, at) VALUES(?,?,?,?)
			ON CONFLICT(hash, service) DO UPDATE SET answer=excluded.answer, at=excluded.at`, id, service, string(b), time.Now().UnixMilli())
	}
	if err != nil {
		slog.Warn("keeping a cover's reading", "err", err)
	}
}

// lockPicture waits until no other search uses the picture, and takes it.
func (s *Service) lockPicture(ctx context.Context, id string) (func(), error) {
	for {
		s.mu.Lock()
		if s.pictures == nil {
			s.pictures = map[string]chan struct{}{}
		}
		busy, ok := s.pictures[id]
		if !ok {
			done := make(chan struct{})
			s.pictures[id] = done
			s.mu.Unlock()
			return func() {
				s.mu.Lock()
				delete(s.pictures, id)
				s.mu.Unlock()
				close(done)
			}, nil
		}
		s.mu.Unlock()
		select {
		case <-busy:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// HasPicture reports whether a folder has a picture of its own.
func (s *Service) HasPicture(root, rel string) bool {
	_, err := s.picturePath(root, rel)
	return err == nil && s.ReadFile != nil
}

// Picture reads a folder's own picture (folder.jpg, cover.jpg and the like);
// ErrNotFound when it has none.
func (s *Service) Picture(root, rel string) ([]byte, error) {
	if s.ReadFile == nil {
		return nil, ErrNotFound
	}
	p, err := s.picturePath(root, rel)
	if err != nil {
		return nil, err
	}
	return s.ReadFile(root, p)
}

func (s *Service) picturePath(root, rel string) (string, error) {
	var p string
	err := s.DB.QueryRow(`SELECT rel FROM files WHERE root=? AND parent_rel=? AND is_dir=0 AND kind='image'
		AND lower(name) IN ('folder.jpg','folder.jpeg','folder.png','cover.jpg','cover.jpeg','cover.png')
		ORDER BY lower(name) LIKE 'folder.%' DESC, lower(name) LIMIT 1`, root, rel).Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return p, err
}

// Guesses are the works a folder may be, kept from its last search by
// picture.
func (s *Service) Guesses(root, rel string) ([]Scored, error) {
	var list string
	err := s.DB.QueryRow(`SELECT list FROM work_guesses WHERE root=? AND rel=?`, root, rel).Scan(&list)
	if errors.Is(err, sql.ErrNoRows) {
		return []Scored{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Scored
	if err := json.Unmarshal([]byte(list), &out); err != nil || out == nil {
		return []Scored{}, nil
	}
	return out, nil
}

func (s *Service) keepGuesses(root, rel string, g []Scored) error {
	if len(g) == 0 {
		_, err := s.DB.Exec(`DELETE FROM work_guesses WHERE root=? AND rel=?`, root, rel)
		return err
	}
	b, err := json.Marshal(g)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`INSERT INTO work_guesses(root, rel, list, at) VALUES(?,?,?,?)
		ON CONFLICT(root, rel) DO UPDATE SET list=excluded.list, at=excluded.at`, root, rel, string(b), time.Now().UnixMilli())
	return err
}

// SearchByCover runs ByCover for a folder now, keeps the guesses and, when
// a cover matched, nothing else: the user picks.
func (s *Service) SearchByCover(ctx context.Context, root, rel, name string) (CoverResult, error) {
	pic, err := s.Picture(root, rel)
	if err != nil {
		return CoverResult{Guesses: []Scored{}, Asked: []string{}}, err
	}
	res, err := s.ByCover(ctx, name, pic)
	if err != nil {
		return res, err
	}
	g := res.Guesses
	if res.Match != nil {
		g = append([]Scored{*res.Match}, without(g, res.Match.Code)...)
	}
	return res, s.keepGuesses(root, rel, g)
}

func without(g []Scored, code string) []Scored {
	var out []Scored
	for _, x := range g {
		if x.Code != code {
			out = append(out, x)
		}
	}
	return out
}

// coverPass searches by picture for folders no other lookup settled, and
// saves a work when its cover is the folder's picture.
func (s *Service) coverPass(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT w.root, w.rel, f.name FROM works w
		JOIN files f ON f.root=w.root AND f.rel=w.rel AND f.is_dir=1
		WHERE w.state='none' AND w.manual=0 AND w.source='dlsite' AND w.cover_tried<?
		AND NOT EXISTS(SELECT 1 FROM works p WHERE p.root=w.root AND p.state='ok' AND w.rel > p.rel || '/' AND w.rel < p.rel || '0')
		ORDER BY length(w.rel)-length(replace(w.rel, '/', '')), w.rel`, time.Now().Add(-retryNone).UnixMilli())
	if err != nil {
		return err
	}
	type item struct{ root, rel, name string }
	var list []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.root, &it.rel, &it.name); err != nil {
			rows.Close()
			return err
		}
		list = append(list, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, it := range list {
		if err := s.Idle.Wait(ctx); err != nil {
			return err
		}
		if s.Resting != nil && s.Resting(it.root, it.rel) {
			continue // asked again when the drive is awake
		}
		read := func() {}
		if s.Reading != nil {
			read = s.Reading(it.root, it.rel)
		}
		pic, err := s.Picture(it.root, it.rel)
		read()
		if err == nil {
			var res CoverResult
			res, err = s.ByCover(ctx, it.name, pic)
			switch {
			case errors.Is(err, ErrUnreadable):
				slog.Info("a folder's picture can't be read", "root", it.root, "rel", it.rel)
			case err != nil:
				return err
			default:
				if err := s.settleByCover(ctx, it.root, it.rel, res); err != nil {
					return err
				}
				if res.Skipped && res.Match == nil {
					// A service could not be asked (used up for now): the rest
					// waits for the next pass rather than a month.
					return nil
				}
			}
		} else if !errors.Is(err, ErrNotFound) {
			slog.Info("reading a folder's picture", "root", it.root, "rel", it.rel, "err", err)
		}
		if _, err := s.DB.Exec(`UPDATE works SET cover_tried=? WHERE root=? AND rel=? AND state='none'`, time.Now().UnixMilli(), it.root, it.rel); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) settleByCover(ctx context.Context, root, rel string, res CoverResult) error {
	if res.Match == nil {
		return s.keepGuesses(root, rel, res.Guesses)
	}
	w, err := s.C.ASMRByCode(ctx, res.Match.Code)
	if errors.Is(err, ErrNotFound) {
		return s.keepGuesses(root, rel, res.Guesses)
	}
	if err != nil {
		return err
	}
	if err := s.save(root, rel, w, "ok", false); err != nil {
		return err
	}
	s.changed(root, rel)
	return s.keepGuesses(root, rel, nil)
}

// AgainByCover lets folders searched by picture before be searched again,
// for when a service has been set up since. What services said before is
// kept, so nothing is asked twice.
func (s *Service) AgainByCover() error {
	_, err := s.DB.Exec(`UPDATE works SET cover_tried=0 WHERE state='none' AND cover_tried>0`)
	s.Wake()
	return err
}

// Wake has Run look again now.
func (s *Service) Wake() {
	s.mu.Lock()
	if s.wake == nil {
		s.wake = make(chan struct{}, 1)
	}
	ch := s.wake
	s.mu.Unlock()
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (s *Service) wakeCh() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wake == nil {
		s.wake = make(chan struct{}, 1)
	}
	return s.wake
}

// foundByCode is the work with that code as a search result.
func (c *Client) foundByCode(ctx context.Context, code string) (Found, error) {
	p, err := c.dlProduct(ctx, code, "")
	if err != nil {
		return Found{}, err
	}
	f := Found{Source: "dlsite", Code: p.Workno, Title: p.Name, Maker: p.Maker, Type: p.TypeName}
	var thumb string
	if json.Unmarshal(p.Thumb, &thumb) == nil {
		f.Cover = coverOf(thumb)
	}
	return f, nil
}

// searchAll is what both of DLsite's shops find for q, sound works first.
func (c *Client) searchAll(ctx context.Context, q string) ([]Found, error) {
	var out []Found
	for _, site := range []string{"maniax", "home"} {
		page, err := c.dlSearch(ctx, site, q)
		if err != nil {
			return nil, err
		}
		out = append(out, parseFound(page)...)
	}
	return out, nil
}
