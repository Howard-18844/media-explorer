package subsearch

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	perFile  = 20   // lines of one file in an answer
	maxCount = 500  // matches counted
	maxTerms = 3000 // spelled-out forms of a short word
)

var searchTime = 3 * time.Second

// Hit is a line that was found.
type Hit struct {
	File                int64 // its row in files
	Root, Rel, Track    string
	StartMs, EndMs      int64
	Text, Before, After string
	Marks               [][2]int // of the words in Text, in characters
}

// Query is what to find.
type Query struct {
	Words []string
	// Root and Rel limit it to a folder; Root "": everywhere.
	Root, Rel string
	// Keep says whether a file may be listed; nil: all.
	Keep  func(root, rel string) bool
	Limit int
}

func phrase(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// match is the full-text query for one word. The index knows runs of three
// characters only, so a shorter word is looked up as every run that begins
// with it; "" when there is none.
func match(ctx context.Context, c *sql.Conn, w string) (string, bool, error) {
	if utf8.RuneCountInString(w) >= 3 {
		return phrase(w), false, nil
	}
	if _, err := c.ExecContext(ctx, `CREATE VIRTUAL TABLE IF NOT EXISTS temp.cue_vocab USING fts5vocab('main','cue_fts','row')`); err != nil {
		return "", false, err
	}
	r := []rune(w)
	r[len(r)-1]++
	rows, err := c.QueryContext(ctx, `SELECT term FROM temp.cue_vocab WHERE term>=? AND term<? LIMIT ?`, w, string(r), maxTerms+1)
	if err != nil {
		return "", false, err
	}
	defer rows.Close()
	var all []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return "", false, err
		}
		all = append(all, phrase(t))
	}
	cut := len(all) > maxTerms
	return strings.Join(all[:min(len(all), maxTerms)], " OR "), cut, rows.Err()
}

// rarest is the query of the word in the fewest lines: it finds the lines, and
// the others are checked on those. "" when a word is in none.
func rarest(ctx context.Context, c *sql.Conn, words []string) (m string, cut bool, err error) {
	if len(words) == 1 {
		return match(ctx, c, words[0])
	}
	const enough = 2000
	least := enough + 1
	for _, w := range words {
		one, short, err := match(ctx, c, w)
		if err != nil || one == "" {
			return "", false, err
		}
		var n int
		if err := c.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT 1 FROM cue_fts WHERE cue_fts MATCH ? LIMIT ?)`, one, enough).Scan(&n); err != nil {
			return "", false, err
		}
		if n == 0 {
			return "", false, nil
		}
		if n < least {
			m, cut, least = one, short, n
		}
	}
	return m, cut, nil
}

// has reports whether every word is in one of the lines.
func has(words []string, lines ...string) bool {
	for _, w := range words {
		if !slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, w) }) {
			return false
		}
	}
	return true
}

// Find lists the lines with all the words, each in the line itself or in the
// one next to it. total counts the matches; more says there are others that
// were not counted. d is the database as the asker may see it.
func Find(ctx context.Context, d *sql.DB, q Query) (hits []Hit, total int, more bool, err error) {
	hits = []Hit{}
	if len(q.Words) == 0 {
		return hits, 0, false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, searchTime)
	defer cancel()
	late := func(e error) ([]Hit, int, bool, error) {
		if ctx.Err() == context.DeadlineExceeded {
			return hits, total, true, nil // what was found in the time
		}
		return nil, 0, false, e
	}
	c, err := d.Conn(ctx)
	if err != nil {
		return late(err)
	}
	defer c.Close()
	m, cut, err := rarest(ctx, c, q.Words)
	if err != nil {
		return late(err)
	}
	if m == "" {
		return hits, 0, false, nil // a word is nowhere
	}
	more = cut
	where, args := "", []any{m}
	if q.Root != "" {
		where, args = ` AND t.root=?`, append(args, q.Root)
		if q.Rel != "" {
			where, args = where+` AND t.rel>=? AND t.rel<?`, append(args, q.Rel+"/", q.Rel+"0")
		}
	}
	// CROSS JOIN: the words are looked up first, never every line there is.
	rows, err := c.QueryContext(ctx, `SELECT c.id, t.root, t.rel, t.track, f.id, c.start_ms, c.end_ms, c.text,
			p.text, p.start_ms, n.text, n.end_ms
		FROM cue_fts x CROSS JOIN sub_cues c ON c.id=x.rowid CROSS JOIN sub_texts t ON t.id=c.text_id
		CROSS JOIN files f ON f.root=t.root AND f.rel=t.rel
		LEFT JOIN sub_cues p ON p.id=c.id-1 AND p.text_id=c.text_id
		LEFT JOIN sub_cues n ON n.id=c.id+1 AND n.text_id=c.text_id
		WHERE x.cue_fts MATCH ? AND t.version<>''`+where, args...)
	if err != nil {
		return late(err)
	}
	defer rows.Close()
	seen := map[string]bool{} // the same words at the same moment in two tracks
	pairs := map[int64]bool{} // the first line of two that were listed together
	files := map[int64]int{}
	keep := map[int64]bool{}
	for rows.Next() {
		var h Hit
		var id int64
		var p, n sql.NullString
		var pStart, nEnd sql.NullInt64
		if err := rows.Scan(&id, &h.Root, &h.Rel, &h.Track, &h.File, &h.StartMs, &h.EndMs, &h.Text, &p, &pStart, &n, &nEnd); err != nil {
			return late(err)
		}
		ok, asked := keep[h.File]
		if !asked {
			ok = q.Keep == nil || q.Keep(h.Root, h.Rel)
			keep[h.File] = ok
		}
		if !ok {
			continue
		}
		h.Before, h.After = p.String, n.String
		if len(q.Words) > 1 {
			cur, first := Norm(h.Text), id
			switch {
			case has(q.Words, cur):
			case n.Valid && has(q.Words, cur, Norm(n.String)):
				h.EndMs = nEnd.Int64
			case p.Valid && has(q.Words, cur, Norm(p.String)):
				h.StartMs, first = pStart.Int64, id-1
			default:
				continue
			}
			if pairs[first] {
				continue
			}
			pairs[first] = true
		}
		k := strconv.FormatInt(h.File, 10) + "\x00" + strconv.FormatInt(h.StartMs/1000, 10) + "\x00" + Norm(h.Text)
		if seen[k] {
			continue
		}
		seen[k] = true
		if total == maxCount {
			return hits, total, true, nil
		}
		total++
		if len(hits) >= q.Limit || files[h.File] >= perFile {
			continue
		}
		files[h.File]++
		h.Marks = marks(h.Text, q.Words)
		hits = append(hits, h)
	}
	if err := rows.Err(); err != nil {
		return late(err)
	}
	return hits, total, more, nil
}
