package metadata

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/fold"
)

// ---- Chinese titles of JAV ----
//
// r18.dev has Japanese and English titles only. The Chinese one is translated,
// each title once, and kept with the other translations.

// ErrNoTranslator: no service to translate with is set up.
var ErrNoTranslator = errors.New("no translator is set up")

const (
	titleBatch  = 20
	titleFailed = 7 * 24 * time.Hour // one that came back unusable is not sent again for this long
)

// WakeTitles has RunTitles look for titles to translate now.
func (s *Service) WakeTitles() {
	select {
	case s.untitledCh() <- struct{}{}:
	default:
	}
}

func (s *Service) untitledCh() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.untitled == nil {
		s.untitled = make(chan struct{}, 1)
	}
	return s.untitled
}

// RunTitles translates titles as they come, until ctx ends. It is apart from
// Run: a translator that rests does not hold up looking things up.
func (s *Service) RunTitles(ctx context.Context) {
	wait, batch := firstWait, titleBatch
	for ctx.Err() == nil {
		err := s.titlePass(ctx, batch)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			wait, batch = firstWait, titleBatch
			t := time.NewTimer(24 * time.Hour)
			select {
			case <-ctx.Done():
			case <-t.C:
			case <-s.untitledCh():
			}
			t.Stop()
			sleep(ctx, rescanGap) // several come together
			continue
		}
		slog.Warn("translating titles paused", "err", err, "wait", wait.String())
		sleep(ctx, wait)
		wait, batch = min(2*wait, maxWait), max(1, batch/2) // a long answer may be what takes too long
	}
}

// titlePass gives the JAV works without a Chinese title theirs.
func (s *Service) titlePass(ctx context.Context, batch int) error {
	if s.Translate == nil {
		return nil
	}
	for {
		if err := s.Idle.Wait(ctx); err != nil {
			return err
		}
		if err := s.keptTitles(ctx); err != nil {
			return err
		}
		rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT title FROM works w WHERE state='ok' AND source='r18' AND title<>'' AND title_zht='' AND title_zhs=''
			AND NOT EXISTS(SELECT 1 FROM translations x WHERE x.source=w.title AND x.lang='zh-Hant' AND x.at>?) ORDER BY random() LIMIT ?`,
			time.Now().Add(-titleFailed).UnixMilli(), batch)
		if err != nil {
			return err
		}
		var titles []string
		for rows.Next() {
			var t string
			if err := rows.Scan(&t); err != nil {
				rows.Close()
				return err
			}
			titles = append(titles, t)
		}
		rows.Close()
		if err := rows.Err(); err != nil || len(titles) == 0 {
			return err
		}
		err = s.translateTitles(ctx, titles)
		if errors.Is(err, ErrNoTranslator) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// translateTitles asks for titles and keeps the answers, "" for one that
// can't be had.
func (s *Service) translateTitles(ctx context.Context, titles []string) error {
	tctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	got, err := s.Translate(tctx, titles)
	cancel()
	if err == nil && len(got) != len(titles) {
		err = ErrBlocked
	}
	if errors.Is(err, ErrBlocked) && len(titles) > 1 {
		// One title it won't have spoils the answer for all: each half apart.
		half := len(titles) / 2
		if err := s.translateTitles(ctx, titles[:half]); err != nil {
			return err
		}
		return s.translateTitles(ctx, titles[half:])
	}
	if errors.Is(err, ErrBlocked) {
		got = []string{""}
	} else if err != nil {
		return err
	}
	for i, t := range titles {
		zh := strings.TrimSpace(got[i])
		if zh == t || !hasHan(zh) || mostlyKana(zh) || len(zh) > 3000 {
			zh = ""
		}
		if _, err := s.DB.ExecContext(ctx, `INSERT OR REPLACE INTO translations(source, lang, text, at) VALUES(?,'zh-Hant',?,?)`, t, zh, time.Now().UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

// mostlyKana: still Japanese. The name of somebody in a Chinese title may
// have some kana.
func mostlyKana(s string) bool {
	n := 0
	for _, r := range s {
		if hasKana(string(r)) {
			n++
		}
	}
	return n*5 > utf8.RuneCountInString(s)
}

// keptTitles puts the translations there are on the works they are of.
func (s *Service) keptTitles(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT w.root, w.rel, w.title, x.text FROM works w JOIN translations x ON x.source=w.title AND x.lang='zh-Hant' AND x.text<>''
		WHERE w.state='ok' AND w.source='r18' AND w.title_zht='' AND w.title_zhs=''`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var all [][4]string
	for rows.Next() {
		var r [4]string
		if err := rows.Scan(&r[0], &r[1], &r[2], &r[3]); err != nil {
			return err
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for part := range slices.Chunk(all, 200) {
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		for _, r := range part {
			if _, err := tx.Exec(`UPDATE works SET title_zht=?, search=search||char(10)||? WHERE root=? AND rel=? AND title=? AND title_zht=''`,
				r[3], fold.String(strings.ToLower(r[3])), r[0], r[1], r[2]); err != nil {
				tx.Rollback()
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		for _, r := range part {
			s.changed(r[0], r[1])
		}
	}
	return nil
}
