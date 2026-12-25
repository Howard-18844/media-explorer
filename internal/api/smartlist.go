package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/metadata"
)

// ---- playlists that fill themselves from a rule ----

const (
	maxRuleSize  = 16 << 10
	maxRuleLimit = 500
	fillsItself  = "this playlist fills itself; change its rule instead"
)

// ruleValues is one search parameter: a value, or several of them.
type ruleValues []string

func (v *ruleValues) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*v = ruleValues{one}
		return nil
	}
	return json.Unmarshal(b, (*[]string)(v))
}

// smartRule is what such a playlist holds: the parameters of GET /api/search,
// and how much of what they find, in which order.
type smartRule struct {
	Search  map[string]ruleValues `json:"search"`
	Sort    string                `json:"sort,omitempty"`
	Desc    bool                  `json:"desc,omitempty"`
	Limit   int                   `json:"limit"`
	Shuffle bool                  `json:"shuffle,omitempty"`
}

// ruleParams are the parameters of a search that say what to find.
var ruleParams = func() map[string]bool {
	out := map[string]bool{}
	for _, k := range []string{"q", "kind", "tag", "notag", "any", "released", "age", "lang", "stars", "starsTo",
		"rating", "ratingTo", "minutes", "minutesTo", "progress", "subs", "favorite", "in"} {
		out[k] = true
	}
	for _, k := range metadata.Kinds {
		out[k] = true
	}
	return out
}()

func (r smartRule) values() url.Values {
	out := url.Values{}
	for k, v := range r.Search {
		out[k] = v
	}
	return out
}

// parseRule reads a rule and the search it stands for, for the user uid.
func parseRule(raw []byte, uid int64) (rule smartRule, sf searchFilters, err error) {
	if len(raw) > maxRuleSize {
		return rule, sf, errors.New("the rule is too long")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rule); err != nil {
		return rule, sf, errors.New("invalid rule: " + err.Error())
	}
	if _, err := dec.Token(); err != io.EOF {
		return rule, sf, errors.New("invalid rule")
	}
	for k, v := range rule.Search {
		if !ruleParams[k] {
			return rule, sf, errors.New("invalid rule: unknown field " + strconv.Quote(k))
		}
		if (k == "subs" || k == "favorite") && !slices.Equal(v, ruleValues{"1"}) {
			return rule, sf, errors.New(k + " must be 1")
		}
	}
	if rule.Sort != "" && searchKeys[rule.Sort] == "" {
		return rule, sf, errors.New("invalid sort")
	}
	if rule.Limit < 1 || rule.Limit > maxRuleLimit {
		return rule, sf, errors.New("limit must be 1.." + strconv.Itoa(maxRuleLimit))
	}
	sf, err = searchFiltersOf(rule.values(), uid)
	return rule, sf, err
}

// checkRule is parseRule for saving: the folder must be there too. It answers
// with the rule as it is kept.
func (s *server) checkRule(raw []byte, uid int64) (string, error) {
	rule, _, err := parseRule(raw, uid)
	if err != nil {
		return "", err
	}
	if in := rule.values().Get("in"); in != "" {
		root, rel, code, msg := s.resolveDir(in)
		if code != 0 {
			return "", errors.New(msg)
		}
		// In one spelling: moving the folder rewrites it (fileops.moveRules).
		rule.Search["in"] = ruleValues{join(root.Name, rel)}
	}
	b, err := json.Marshal(rule)
	if err == nil && len(b) > maxRuleSize {
		return "", errors.New("the rule is too long")
	}
	return string(b), err
}

// today is the day a shuffled playlist keeps its order for; tests change it.
var today = func() string { return time.Now().Format(time.DateOnly) }

// smartEntries works out what is in a playlist with a rule: what the search
// finds, a folder as the tracks in it, up to the limit.
func (s *server) smartEntries(ctx context.Context, uid, id int64, raw string) ([]Entry, error) {
	rule, sf, err := parseRule([]byte(raw), uid)
	if err != nil {
		return []Entry{}, nil // kept by a newer version: nothing rather than the wrong things
	}
	ord := searchSort{key: rule.Sort, desc: rule.Desc}
	if ord.key == "" {
		ord.key = "name"
	}
	if rule.Shuffle || ord.key == "random" {
		ord = searchSort{key: "random", seed: today() + "/" + strconv.FormatInt(id, 10)}
	}
	var scope *config.Root
	var rel string
	if in := rule.values().Get("in"); in != "" {
		root, rl, code, _ := s.resolveDir(in)
		if code != 0 {
			return []Entry{}, nil // gone, or no longer the account's to see
		}
		scope, rel = &root, rl
	}
	where, args := searchWhere(sf, scope, rel)
	hits, _, err := s.searchHits(ctx, sf, where, args, ord, false)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(hits, ord.compare)
	ids, keys, err := s.ruleTracks(ctx, sf, hits, rule.Limit)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []Entry{}, nil
	}
	rows, err := s.Store.Select(ctx, `f.id IN `+idSet, "", []any{idsJSON(ids)}, 0, nil)
	if err != nil {
		return nil, err
	}
	return s.inOrder(uid, rows, keys)
}

// ruleTracks turns the hits, in their order, into up to limit files: a file is
// itself, a folder is what is in it that the search does not rule out.
func (s *server) ruleTracks(ctx context.Context, sf searchFilters, hits []hit, limit int) (ids []int64, keys []string, err error) {
	at := map[int64]int{}    // file id -> place of the first hit that gives it
	dirs := map[string]int{} // pathKey of a folder that was found -> its place
	var files []hit
	for i, h := range hits {
		switch {
		case h.dir():
			dirs[pathKey(h.root, h.rel)] = i
		case h.kind == media.KindAudio || h.kind == media.KindVideo:
			at[h.id] = i
			files = append(files, h)
		}
	}
	if len(dirs) > 0 {
		inside, place, err := s.tracksInside(ctx, dirs)
		if err != nil {
			return nil, nil, err
		}
		if inside, err = s.ruledOut(ctx, sf, inside, place, hits); err != nil {
			return nil, nil, err
		}
		for _, t := range inside {
			i, found := at[t.id]
			if !found {
				files = append(files, t)
			}
			if !found || place[t.id] < i {
				at[t.id] = place[t.id]
			}
		}
	}
	block, err := s.blocked(sf.uid)
	if err != nil {
		return nil, nil, err
	}
	offline := s.offlineFunc()
	given := make([][]hit, len(hits))
	for _, f := range files {
		given[at[f.id]] = append(given[at[f.id]], f)
	}
	for _, list := range given { // only as many are sorted as are needed
		slices.SortFunc(list, func(a, b hit) int {
			switch {
			case media.NaturalLess(a.rel, b.rel):
				return -1
			case media.NaturalLess(b.rel, a.rel):
				return 1
			}
			return 0
		})
		for _, f := range list {
			if len(ids) >= limit {
				return ids, keys, nil
			}
			if !block.has(f.root, f.rel) && !offline(index.FileRow{Root: f.root, Rel: f.rel}) {
				ids, keys = append(ids, f.id), append(keys, join(f.root, f.rel))
			}
		}
	}
	return ids, keys, nil
}

// above calls fn with the pathKey of every folder that holds (root, rel), the
// nearest first, until fn says to stop.
func above(root, rel string, fn func(k string) (stop bool)) {
	k := pathKey(root, rel)
	for i := strings.LastIndexByte(k, '/'); i > len(root); i = strings.LastIndexByte(k[:i], '/') {
		if fn(k[:i]) {
			return
		}
	}
}

// tracksInside is the audio and video below the folders, with the place of the
// first of them that holds each. One pass over the files, however many folders.
func (s *server) tracksInside(ctx context.Context, dirs map[string]int) ([]hit, map[int64]int, error) {
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT c.id, c.root, c.rel, c.name, c.kind FROM files c WHERE `+mediaWhere)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []hit
	place := map[int64]int{}
	for rows.Next() {
		var h hit
		var kind string
		if err := rows.Scan(&h.id, &h.root, &h.rel, &h.name, &kind); err != nil {
			return nil, nil, err
		}
		h.kind = media.Kind(kind)
		first := -1
		above(h.root, h.rel, func(k string) bool {
			if i, ok := dirs[k]; ok && (first < 0 || i < first) {
				first = i
			}
			return false
		})
		if first >= 0 {
			out, place[h.id] = append(out, h), first
		}
	}
	return out, place, rows.Err()
}

// ruledOut drops the tracks of found folders that the search would not have
// taken: a tag to leave out, on them or above them; a kind not asked for; and
// what they or a folder up to the one found say otherwise themselves (details
// of a work inside, stars, progress, subtitles). What else the folder has,
// its tracks have too.
func (s *server) ruledOut(ctx context.Context, sf searchFilters, tracks []hit, place map[int64]int, hits []hit) ([]hit, error) {
	if slices.Contains(sf.kinds, string(media.KindAudio)) || slices.Contains(sf.kinds, string(media.KindVideo)) {
		tracks = slices.DeleteFunc(tracks, func(h hit) bool { return !slices.Contains(sf.kinds, string(h.kind)) })
	}
	if len(sf.notTags) > 0 && len(tracks) > 0 {
		ids := make([]int64, len(tracks))
		for i, t := range tracks {
			ids[i] = t.id
		}
		cond, args := termCond(metadata.KindTag, sf.notTags, true)
		out := map[int64]bool{}
		rows, err := s.Store.DB.QueryContext(ctx, `SELECT f.id FROM files f WHERE f.id IN `+idSet+` AND `+cond, append([]any{idsJSON(ids)}, args...)...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return nil, err
			}
			out[id] = true
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		tracks = slices.DeleteFunc(tracks, func(h hit) bool { return out[h.id] })
	}
	// found is the folder a track came with: nothing from there up is asked again.
	found := func(t hit) string {
		h := hits[place[t.id]]
		return pathKey(h.root, h.rel)
	}
	if conds, args := workWhere(sf); len(conds) > 0 {
		passes := map[string]bool{} // pathKey of every work
		rows, err := s.Store.DB.QueryContext(ctx, `SELECT h.root, h.rel, COALESCE((`+strings.Join(conds, ` AND `)+`), 0)
			FROM works h LEFT JOIN work_facts k ON k.code=h.code WHERE h.state='ok'`, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var root, rel string
			var ok bool
			if err := rows.Scan(&root, &rel, &ok); err != nil {
				return nil, err
			}
			passes[pathKey(root, rel)] = ok
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		tracks = slices.DeleteFunc(tracks, func(t hit) (drop bool) {
			top := found(t)
			above(t.root, t.rel, func(k string) bool {
				ok, work := passes[k]
				drop = work && !ok && k != top
				return work || k == top
			})
			return drop
		})
	}
	if sf.stars.set() {
		m, err := s.userMarks(sf.uid)
		if err != nil {
			return nil, err
		}
		tracks = slices.DeleteFunc(tracks, func(t hit) (drop bool) {
			to := sf.stars.to
			if to == 0 {
				to = 5
			}
			judge := func(k string) bool {
				n, rated := m.stars[k]
				drop = rated && (float64(n) < sf.stars.from || float64(n) > to)
				return rated || k == found(t)
			}
			if !judge(pathKey(t.root, t.rel)) {
				above(t.root, t.rel, judge)
			}
			return drop
		})
	}
	if len(sf.progress) > 0 {
		marks, err := s.progressMarks(sf.uid)
		if err != nil {
			return nil, err
		}
		if tracks, err = s.withProgress(tracks, marks, sf.progress); err != nil {
			return nil, err
		}
	}
	if sf.subs {
		return s.withSubs(ctx, tracks)
	}
	return tracks, nil
}
