package metadata

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// ---- the new works of followed voice actors and circles ----

// Release is a work DLsite lists for a followed name.
type Release struct {
	Code, Title, Circle string
	Released            string // YYYY-MM-DD, "" when the list does not say
	Cover               string // a path for Client.Cover
}

const (
	releasesKept = 30             // of each name
	releaseAge   = 24 * time.Hour // a name is asked about once a day at most
	releaseRest  = time.Hour      // nothing is asked this long after DLsite refused
	// The part of a search address that orders it by release date, newest first.
	releaseOrder = "order/release_d"
)

// releaseGap is the pause between two names; tests shorten it.
var releaseGap = 5 * time.Second

var releasedRe = regexp.MustCompile(`販売日\s*[:：]?\s*(20\d\d)年\s*(\d\d?)月\s*(\d\d?)日`)

// same is a name or a text as compared: width, case and spaces aside.
func same(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFKC.String(s))
}

// parseReleases reads the works of a search page that really are of the name:
// a search also finds works that only mention it. A page laid out differently
// gives none.
func parseReleases(page, kind, name string) []Release {
	var out []Release
	want := same(name)
	first := func(re *regexp.Regexp, s string) string {
		if m := re.FindStringSubmatch(s); m != nil {
			return plain(m[1])
		}
		return ""
	}
	at := itemRe.FindAllStringIndex(page, -1)
	for i, a := range at {
		end := len(page)
		if i+1 < len(at) {
			end = at[i+1][0]
		}
		item := page[a[0]:end]
		h := parseHits(item)
		if len(h) == 0 || want == "" {
			continue
		}
		r := Release{Code: h[0].code, Title: h[0].title, Circle: first(makerRe, item), Cover: first(thumbRe, item)}
		// The item starts inside its first tag: from the end of that on it is a page.
		text := plain(item[strings.IndexByte(item, '>')+1:])
		if kind == KindMaker && same(r.Circle) != want || kind != KindMaker && !strings.Contains(same(text), want) {
			continue
		}
		if m := releasedRe.FindStringSubmatch(text); m != nil {
			month, _ := strconv.Atoi(m[2])
			d, _ := strconv.Atoi(m[3])
			r.Released = fmt.Sprintf("%s-%02d-%02d", m[1], month, d)
		}
		out = append(out, r)
	}
	return out
}

// NewWorks asks DLsite for the newest works of a voice actor or a circle, in
// both of its shops.
func (c *Client) NewWorks(ctx context.Context, kind, name string) ([]Release, error) {
	var out []Release
	seen := map[string]bool{}
	for _, site := range []string{"maniax", "home"} {
		page, err := c.dlResults(ctx, site, url.QueryEscape(name)+"/"+releaseOrder+"/per_page/30")
		if err != nil {
			return nil, err
		}
		for _, r := range parseReleases(page, kind, name) {
			if !seen[r.Code] {
				seen[r.Code] = true
				out = append(out, r)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Released != b.Released {
			return a.Released > b.Released
		}
		if len(a.Code) != len(b.Code) {
			return len(a.Code) > len(b.Code)
		}
		return a.Code > b.Code
	})
	return out[:min(len(out), releasesKept)], nil
}

// FollowedC receives after Followed.
func (s *Service) FollowedC() <-chan struct{} { return s.followedCh() }

func (s *Service) followedCh() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.followed == nil {
		s.followed = make(chan struct{}, 1)
	}
	return s.followed
}

// Followed says a name was followed, so it is not left until the next look.
func (s *Service) Followed() {
	select {
	case s.followedCh() <- struct{}{}:
	default:
	}
}

// runReleases keeps the works of followed names a day fresh until ctx ends.
func (s *Service) runReleases(ctx context.Context) {
	wake := s.FollowedC()
	for {
		if err := s.releasePass(ctx, time.Now()); err != nil && ctx.Err() == nil {
			slog.Warn("reading new works from DLsite", "err", err)
		}
		t := time.NewTimer(time.Hour)
		select {
		case <-t.C:
		case <-wake:
			t.Stop()
		case <-ctx.Done():
			t.Stop()
			return
		}
	}
}

// releasePass asks about the followed names not asked about in a day. A try
// counts whether it worked or not, and what was read before stays when it did
// not.
func (s *Service) releasePass(ctx context.Context, now time.Time) error {
	if now.Before(s.releasesNotBefore) {
		return nil // whoever woke it
	}
	start := time.Now()
	due := now.Add(-releaseAge).UnixMilli()
	// Names nobody follows any more. When one was asked stays for its day, so
	// following it again does not ask again.
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM release_asks WHERE at<=? AND NOT EXISTS(
		SELECT 1 FROM follows f WHERE f.kind=release_asks.kind AND f.name=release_asks.name)`, due); err != nil {
		return err
	}
	for _, q := range []string{
		`DELETE FROM release_of WHERE NOT EXISTS(SELECT 1 FROM follows f WHERE f.kind=release_of.kind AND f.name=release_of.name)
			AND NOT EXISTS(SELECT 1 FROM release_asks a WHERE a.kind=release_of.kind AND a.name=release_of.name)`,
		`DELETE FROM releases WHERE NOT EXISTS(SELECT 1 FROM release_of o WHERE o.code=releases.code)`,
	} {
		if _, err := s.DB.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	tried := map[[2]string]bool{}
	for first := true; ; first = false {
		// One name at a time, so one followed meanwhile gets its turn: those
		// never asked about come first.
		kind, name, err := s.dueName(ctx, due, tried)
		if err != nil || name == "" {
			return err
		}
		tried[[2]string{kind, name}] = true
		if !first && !sleep(ctx, releaseGap) {
			return ctx.Err()
		}
		if err := s.Idle.Wait(ctx); err != nil {
			return err
		}
		// The wait may have taken hours: the day counts from the asking.
		at := now.Add(time.Since(start))
		if _, err := s.DB.Exec(`INSERT INTO release_asks(kind, name, at) VALUES(?,?,?) ON CONFLICT(kind, name) DO UPDATE SET at=excluded.at`,
			kind, name, at.UnixMilli()); err != nil {
			return err
		}
		asked, err := s.searchName(kind, name)
		if err != nil {
			return err
		}
		list, err := s.C.NewWorks(ctx, kind, asked)
		switch {
		case errors.Is(err, ErrRefused):
			s.releasesNotBefore = now.Add(time.Since(start) + releaseRest)
			return err
		case err != nil:
			return err
		}
		if err := s.saveReleases(kind, name, list, at); err != nil {
			return err
		}
	}
}

// dueName is the followed name that has waited longest and is not in tried
// ("" when none is due).
func (s *Service) dueName(ctx context.Context, due int64, tried map[[2]string]bool) (kind, name string, err error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT f.kind, f.name FROM follows f LEFT JOIN release_asks a ON a.kind=f.kind AND a.name=f.name
		WHERE a.at IS NULL OR a.at<=? GROUP BY f.kind, f.name ORDER BY a.at, MIN(f.added_at)`, due)
	if err != nil {
		return "", "", err
	}
	defer rows.Close()
	for rows.Next() {
		var k, n string
		if err := rows.Scan(&k, &n); err != nil {
			return "", "", err
		}
		if !tried[[2]string{k, n}] {
			return k, n, nil
		}
	}
	return "", "", rows.Err()
}

// searchName is what DLsite calls a followed name. A name from a DLsite work
// is its own; one only known from r18.dev is romanized there, and its other
// name is the Japanese one.
func (s *Service) searchName(kind, name string) (string, error) {
	var out string
	err := s.DB.QueryRow(`SELECT CASE WHEN EXISTS(SELECT 1 FROM work_terms t JOIN works w ON w.root=t.root AND w.rel=t.rel
			WHERE t.kind=?1 AND t.name=?2 AND w.source='dlsite') THEN ?2
		ELSE COALESCE((SELECT alt FROM work_terms WHERE kind=?1 AND name=?2 AND alt<>'' LIMIT 1), ?2) END`, kind, name).Scan(&out)
	return out, err
}

// saveReleases replaces what is listed for a name. A page that gave nothing
// changes nothing, and a work keeps the day it was first found.
func (s *Service) saveReleases(kind, name string, list []Release, now time.Time) error {
	if len(list) == 0 {
		return nil
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM release_of WHERE kind=? AND name=?`, kind, name); err != nil {
		return err
	}
	for _, r := range list {
		if _, err := tx.Exec(`INSERT INTO releases(code, title, circle, released, cover, found_at) VALUES(?,?,?,?,?,?)
			ON CONFLICT(code) DO UPDATE SET title=excluded.title, circle=excluded.circle,
				released=COALESCE(NULLIF(excluded.released,''), released), cover=COALESCE(NULLIF(excluded.cover,''), cover)`,
			r.Code, r.Title, r.Circle, r.Released, r.Cover, now.UnixMilli()); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO release_of(kind, name, code) VALUES(?,?,?)`, kind, name, r.Code); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM releases WHERE NOT EXISTS(SELECT 1 FROM release_of o WHERE o.code=releases.code)`); err != nil {
		return err
	}
	return tx.Commit()
}
