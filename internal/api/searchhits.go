package api

import (
	"cmp"
	"context"
	"encoding/json"
	"hash/fnv"
	"slices"
	"strings"

	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
)

// ---- finding and ordering the rows of a search ----

// hit is a row a search found, with only what checking and ordering it takes:
// a search may match every file there is, and shows the first few hundred.
type hit struct {
	id        int64
	root, rel string
	name      string
	kind      media.Kind
	ms        int64   // playing time; of a folder, of everything in it
	num       float64 // what it is ordered by, 0 when it has none
	str       string  // the same for tags
}

func (h hit) dir() bool { return h.kind == media.KindDir }

type searchSort struct {
	key  string
	desc bool
	seed string // of "random": the same seed gives the same order
}

// searchKeys are the orders of a search, each with the SQL value it goes by
// ('0' when that is worked out afterwards).
var searchKeys = map[string]string{
	"name": `0`, "duration": `0`, "tag": `0`, "random": `0`,
	"size": `f.size`, "mtime": `f.mtime`, "added": `f.added_at`,
	"kind":       `instr('audio dir image other subtitle video', f.kind)`,
	"resolution": `COALESCE(f.width*f.height, 0)`,
	"count":      `iif(f.is_dir, 1 + (SELECT COUNT(*) FROM files c WHERE c.root=f.root AND c.parent_rel=f.rel AND c.name NOT LIKE '.%'), 0)`,
	"rating":     `COALESCE((SELECT w.rating FROM works w WHERE w.root=f.root AND w.rel=f.rel AND w.state='ok'), 0)`,
	"released":   `COALESCE((SELECT CAST(replace(w.released, '-', '') AS INTEGER) FROM works w WHERE w.root=f.root AND w.rel=f.rel AND w.state='ok'), 0)`,
	"stars":      `COALESCE((SELECT v.stars FROM ratings v WHERE v.user_id=? AND v.root=f.root AND v.rel=f.rel), 0)`,
}

// searchHits finds what matches where and the filters SQL can't check well,
// and counts what was left out for a blocked tag.
func (s *server) searchHits(ctx context.Context, sf searchFilters, where string, args []any, ord searchSort, showBlocked bool) (hits []hit, hidden int, err error) {
	var marks *progressMarks
	if len(sf.progress) > 0 {
		if marks, err = s.progressMarks(sf.uid); err != nil {
			return nil, 0, err
		}
		if !slices.Contains(sf.progress, progressNew) { // only the few files and folders with a mark can match
			where += ` AND f.id IN (SELECT x.id FROM json_each(?) j CROSS JOIN files x ON x.root=json_extract(j.value,'$[0]') AND x.rel=json_extract(j.value,'$[1]'))`
			args = append(args, marks.pairs())
		}
	}
	if ord.key == "stars" {
		args = append([]any{sf.uid}, args...)
	}
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT f.id, f.root, f.rel, f.name, f.kind, iif(f.is_dir, 0, COALESCE(f.duration_ms, 0)), `+searchKeys[ord.key]+`
		FROM files f WHERE `+where, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	offline := s.offlineFunc()
	for rows.Next() {
		var h hit
		var kind string
		if err := rows.Scan(&h.id, &h.root, &h.rel, &h.name, &kind, &h.ms, &h.num); err != nil {
			return nil, 0, err
		}
		h.kind = media.Kind(kind)
		// Hidden files and anything in a hidden folder, as listings hide them.
		if h.rel[0] != '.' && !strings.Contains(h.rel, "/.") && !offline(index.FileRow{Root: h.root, Rel: h.rel}) {
			hits = append(hits, h)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	if marks != nil {
		if hits, err = s.withProgress(hits, marks, sf.progress); err != nil {
			return nil, 0, err
		}
	}
	if sf.subs {
		if hits, err = s.withSubs(ctx, hits); err != nil {
			return nil, 0, err
		}
	}
	block, err := s.blocked(sf.uid)
	if err != nil {
		return nil, 0, err
	}
	if sf.minutes.set() || ord.key == "duration" {
		var dirs []folderRef
		for _, h := range hits {
			if h.dir() {
				dirs = append(dirs, folderRef{h.id, h.root, h.rel})
			}
		}
		ms, err := s.lengths(ctx, dirs)
		if err != nil {
			return nil, 0, err
		}
		for i := range hits {
			if hits[i].dir() {
				hits[i].ms = ms[hits[i].id]
			}
		}
		if sf.minutes.set() {
			hits = slices.DeleteFunc(hits, func(h hit) bool { return !sf.minutes.holds(float64(h.ms) / 60000) })
		}
	}
	if len(block) > 0 && !showBlocked {
		n := len(hits)
		hits = slices.DeleteFunc(hits, func(h hit) bool { return block.has(h.root, h.rel) })
		hidden = n - len(hits)
	}
	return hits, hidden, s.orderValues(hits, ord)
}

// orderValues fills in what SQL did not know to order by.
func (s *server) orderValues(hits []hit, ord searchSort) error {
	switch ord.key {
	case "duration":
		for i := range hits {
			hits[i].num = float64(hits[i].ms)
		}
	case "random":
		for i := range hits {
			h := fnv.New32a()
			h.Write([]byte(ord.seed + "\x00" + hits[i].root + "/" + hits[i].rel))
			hits[i].num = float64(mix(h.Sum32()))
		}
	case "tag":
		tags, err := s.allTags()
		if err != nil {
			return err
		}
		for i := range hits {
			if t := tags[pathKey(hits[i].root, hits[i].rel)]; len(t) > 0 {
				hits[i].str = strings.ToLower(t[0])
			}
		}
	}
	return nil
}

// mix spreads a hash, so names that differ in their last letter only do not
// end up next to each other.
func mix(h uint32) uint32 {
	h ^= h >> 16
	h *= 0x85ebca6b
	h ^= h >> 13
	h *= 0xc2b2ae35
	return h ^ h>>16
}

// compare orders two hits. By name, folders come first, or the tracks of a
// work would bury it; what has nothing to go by comes last either way.
func (o searchSort) compare(a, b hit) int {
	byName := func() int {
		switch {
		case media.NaturalLess(a.name, b.name):
			return -1
		case media.NaturalLess(b.name, a.name):
			return 1
		}
		return cmp.Or(cmp.Compare(a.rel, b.rel), cmp.Compare(a.id, b.id))
	}
	flip := func(c int) int {
		if o.desc {
			return -c
		}
		return c
	}
	switch o.key {
	case "name":
		if a.dir() != b.dir() {
			if a.dir() {
				return -1
			}
			return 1
		}
		return flip(byName())
	case "tag":
		if (a.str == "") != (b.str == "") {
			return cmp.Compare(b.str, a.str) // "" last
		}
		return cmp.Or(flip(cmp.Compare(a.str, b.str)), byName())
	case "random":
		return cmp.Or(cmp.Compare(a.num, b.num), byName())
	}
	if (a.num == 0) != (b.num == 0) {
		if a.num == 0 {
			return 1
		}
		return -1
	}
	return cmp.Or(flip(cmp.Compare(a.num, b.num)), byName())
}

// firstHits is the first n of hits in order, without sorting all of them.
func firstHits(hits []hit, n int, ord searchSort) []hit {
	if len(hits) <= 2*n {
		slices.SortFunc(hits, ord.compare)
		return hits[:min(n, len(hits))]
	}
	top := slices.Clone(hits[:n])
	slices.SortFunc(top, ord.compare)
	for _, h := range hits[n:] {
		if ord.compare(h, top[n-1]) >= 0 {
			continue
		}
		i, _ := slices.BinarySearchFunc(top, h, ord.compare)
		copy(top[i+1:], top[i:n-1])
		top[i] = h
	}
	return top
}

// ---- progress ----

// progressMarks is what a user has finished and started, with the folders
// above each.
type progressMarks struct {
	markSet
	started map[string]bool // pathKey of files with a saved place, and of the folders above
}

func (s *server) progressMarks(uid int64) (*progressMarks, error) {
	m, err := s.userMarks(uid)
	if err != nil {
		return nil, err
	}
	places, err := s.userProgress(uid)
	if err != nil {
		return nil, err
	}
	out := &progressMarks{m, map[string]bool{}}
	for k := range places {
		root := strings.IndexByte(k, 0)
		for i := len(k); i > root; i = strings.LastIndexByte(k[:i], '/') {
			out.started[k[:i]] = true
		}
	}
	return out, nil
}

// pairs is every file and folder with a mark, as JSON [root, rel] pairs.
func (m *progressMarks) pairs() string {
	list := [][2]string{}
	add := func(k string) {
		root, rel, _ := strings.Cut(k, "\x00")
		list = append(list, [2]string{root, rel})
	}
	for k := range m.started {
		add(k)
	}
	for k := range m.watched {
		if !m.started[k] {
			add(k)
		}
	}
	for k := range m.below {
		if !m.started[k] && !m.watched[k] {
			add(k)
		}
	}
	b, _ := json.Marshal(list)
	return string(b)
}

// withProgress keeps the hits that are as far as want says. A folder is
// finished when everything in it is.
func (s *server) withProgress(hits []hit, m *progressMarks, want []string) ([]hit, error) {
	var part []int64
	for _, h := range hits {
		if h.dir() && m.below[pathKey(h.root, h.rel)] > 0 {
			part = append(part, h.id)
		}
	}
	total, err := s.mediaTotals(part)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(hits, func(h hit) bool {
		k := pathKey(h.root, h.rel)
		state := progressNew
		switch below := m.below[k]; {
		case m.watched[k], h.dir() && below > 0 && below >= total[h.id]:
			state = progressDone
		case m.started[k], below > 0:
			state = progressStarted
		}
		return !slices.Contains(want, state)
	}), nil
}

// ---- subtitles ----

// withSubs keeps the files that have a subtitle or lyrics file, the videos
// with text subtitles inside, and the folders with either somewhere below.
func (s *server) withSubs(ctx context.Context, hits []hit) ([]hit, error) {
	files := map[string][]string{} // pathKey of a folder -> its subtitle files, and those of its Subs folder
	below := map[string]bool{}     // pathKey of every folder with one below
	mark := func(root, k string) { // the folder k and all above it
		for i := len(k); i > len(root) && !below[k[:i]]; i = strings.LastIndexByte(k[:i], '/') {
			below[k[:i]] = true
		}
	}
	inside, err := s.textSubVideos(ctx, mark)
	if err != nil {
		return nil, err
	}
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT f.root, f.parent_rel, f.name FROM files f`+s.indexedBy("files_subs")+` WHERE f.kind='subtitle' AND f.name NOT LIKE '.%'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var root, parent, name string
		if err := rows.Scan(&root, &parent, &name); err != nil {
			return nil, err
		}
		k := pathKey(root, parent)
		mark(root, k)
		files[k] = append(files[k], name)
		if subDirNames[strings.ToLower(baseName(parent))] {
			up := pathKey(root, strings.TrimSuffix(strings.TrimSuffix(parent, baseName(parent)), "/"))
			files[up] = append(files[up], name)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	alone, err := s.aloneIn(files)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(hits, func(h hit) bool {
		if h.dir() {
			return !below[pathKey(h.root, h.rel)]
		}
		if inside[h.id] {
			return false
		}
		parent := pathKey(h.root, strings.TrimSuffix(strings.TrimSuffix(h.rel, h.name), "/"))
		base, _ := splitExt(h.name)
		for _, sub := range files[parent] {
			b, ext := splitExt(sub)
			if !subFileExts[ext] || (ext == "lrc" && h.kind != media.KindAudio) {
				continue
			}
			if strings.EqualFold(b, base) || nameTagged(b, base) || alone[parent+"\x00"+string(h.kind)] {
				return false
			}
		}
		return true
	}), nil
}

// textSubVideos are the videos with text subtitles inside, by id; mark is
// told the folder of each.
func (s *server) textSubVideos(ctx context.Context, mark func(root, k string)) (map[int64]bool, error) {
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT f.id, f.root, f.parent_rel FROM files f`+s.indexedBy("files_text_subs")+` WHERE f.kind='video' AND f.text_subs>0 AND f.name NOT LIKE '.%'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		var root, parent string
		if err := rows.Scan(&id, &root, &parent); err != nil {
			return nil, err
		}
		out[id] = true
		mark(root, pathKey(root, parent))
	}
	return out, rows.Err()
}

// aloneIn tells the folders that hold one file of a kind (pathKey, NUL, kind):
// every subtitle there is that file's, whatever it is called.
func (s *server) aloneIn(dirs map[string][]string) (map[string]bool, error) {
	list := make([][2]string, 0, len(dirs))
	for k := range dirs {
		root, rel, _ := strings.Cut(k, "\x00")
		list = append(list, [2]string{root, rel})
	}
	b, _ := json.Marshal(list)
	rows, err := s.Store.DB.Query(`SELECT c.root, c.parent_rel, c.kind FROM json_each(?) j CROSS JOIN files c
		ON c.root=json_extract(j.value,'$[0]') AND c.parent_rel=json_extract(j.value,'$[1]')
		WHERE `+mediaWhere+` GROUP BY 1, 2, 3 HAVING COUNT(*)=1`, string(b))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var root, rel, kind string
		if err := rows.Scan(&root, &rel, &kind); err != nil {
			return nil, err
		}
		out[pathKey(root, rel)+"\x00"+kind] = true
	}
	return out, rows.Err()
}
