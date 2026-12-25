package metadata

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Periods are the ranking lists DLsite has, shortest first.
var Periods = []string{"day", "week", "month", "year"}

// Ranked is a place on a ranking list.
type Ranked struct{ Code, Title, Circle string }

const (
	rankingAge = 24 * time.Hour // a list is asked for once a day at most
	rankingMax = 100
)

var (
	rankLink   = regexp.MustCompile(`(?s)<a\s[^>]*?/product_id/(RJ\d{6,8})\.html[^>]*>(.*?)</a>`)
	rankCircle = regexp.MustCompile(`(?s)class="[^"]*maker_name[^"]*"[^>]*>.*?<a\s[^>]*>(.*?)</a>`)
	rankCode   = regexp.MustCompile(`RJ\d{6,8}`)
	htmlTag    = regexp.MustCompile(`<[^>]*>`)
)

func plain(s string) string {
	return strings.TrimSpace(html.UnescapeString(htmlTag.ReplaceAllString(s, "")))
}

// parseRanking reads the works of a ranking page, in order. It goes by the
// links to them, and by the bare codes if the page has no such links.
func parseRanking(page string) []Ranked {
	var out []Ranked
	at := map[string]int{}
	var starts []int // where each work of out first shows
	add := func(code string, pos int) int {
		i, ok := at[code]
		if !ok {
			i = len(out)
			at[code] = i
			out = append(out, Ranked{Code: code})
			starts = append(starts, pos)
		}
		return i
	}
	for _, m := range rankLink.FindAllStringSubmatchIndex(page, -1) {
		i := add(page[m[2]:m[3]], m[0])
		if out[i].Title == "" {
			out[i].Title = plain(page[m[4]:m[5]])
		}
	}
	if len(out) == 0 {
		for _, m := range rankCode.FindAllStringIndex(page, -1) {
			add(page[m[0]:m[1]], m[0])
		}
	}
	for i := range out {
		end := len(page)
		if i+1 < len(out) {
			end = starts[i+1]
		}
		if m := rankCircle.FindStringSubmatch(page[starts[i]:end]); m != nil {
			out[i].Circle = plain(m[1])
		}
	}
	return out[:min(len(out), rankingMax)]
}

// Ranking asks DLsite for its list of a period (see Periods).
func (c *Client) Ranking(ctx context.Context, period string) ([]Ranked, error) {
	b, err := c.get(ctx, c.DLsite+"/maniax/ranking/"+period)
	if err != nil {
		return nil, err
	}
	list := parseRanking(string(b))
	if len(list) == 0 {
		return nil, errors.New("no works found on the ranking page")
	}
	return list, nil
}

// RunRankings keeps the ranking lists a day fresh until ctx ends.
func (s *Service) RunRankings(ctx context.Context) {
	// The new works of followed people and circles are read beside it.
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() { s.runReleases(ctx) })
	for {
		if err := s.rankingPass(ctx, time.Now()); err != nil && ctx.Err() == nil {
			slog.Warn("reading DLsite's ranking", "err", err)
		}
		if !sleep(ctx, time.Hour) {
			return
		}
	}
}

// rankingPass asks for the lists not asked for in a day. A try counts whether
// it worked or not, and what was read before stays when it did not.
func (s *Service) rankingPass(ctx context.Context, now time.Time) error {
	var failed error
	for _, p := range Periods {
		var recent bool
		if err := s.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM ranking_tries WHERE period=? AND at>?)`, p, now.Add(-rankingAge).UnixMilli()).Scan(&recent); err != nil {
			return err
		}
		if recent {
			continue
		}
		if err := s.Idle.Wait(ctx); err != nil {
			return err
		}
		if _, err := s.DB.Exec(`INSERT INTO ranking_tries(period, at) VALUES(?,?) ON CONFLICT(period) DO UPDATE SET at=excluded.at`, p, now.UnixMilli()); err != nil {
			return err
		}
		list, err := s.C.Ranking(ctx, p)
		if err == nil {
			err = s.saveRanking(p, list)
		}
		if err != nil {
			failed = fmt.Errorf("%s: %w", p, err)
		}
	}
	return failed
}

func (s *Service) saveRanking(period string, list []Ranked) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM ranking WHERE period=?`, period); err != nil {
		return err
	}
	for i, r := range list {
		if _, err := tx.Exec(`INSERT INTO ranking(period, pos, code, title, circle) VALUES(?,?,?,?,?)`, period, i+1, r.Code, r.Title, r.Circle); err != nil {
			return err
		}
	}
	return tx.Commit()
}
