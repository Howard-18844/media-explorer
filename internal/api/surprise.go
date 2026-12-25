package api

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/volumes"
	"github.com/davidho/media-explorer/internal/works"
)

// ---- "Surprise me" ----

const (
	// filmsMin is how many videos lying loose make a folder a folder of films,
	// whose videos are offered one by one.
	filmsMin = 2
	// Not played for this long counts freshWeight times as much as played lately.
	surpriseLately = 30 * 24 * time.Hour
	freshWeight    = 3
)

// surpriseIntn draws a number below n; tests set their own.
var surpriseIntn = rand.IntN

func (s *server) registerSurprise(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/surprise", s.surprise)
}

// surprise answers with one thing to play, from everywhere (within Home's
// folders) or from a folder and below. seen are those already offered: they are
// passed over until there is nothing else. left counts what is still unseen.
func (s *server) surprise(w http.ResponseWriter, r *http.Request) {
	var in struct {
		In   string   `json:"in"`
		Seen []string `json:"seen"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	uid := userID(r)
	var from within
	if in.In != "" {
		root, rel, code, msg := s.resolveDir(in.In)
		if code != 0 {
			writeErr(w, code, msg)
			return
		}
		from = within{{Root: root.Name, Rel: rel}}
	} else {
		filter, err := s.homeFilter(uid)
		if err != nil {
			internalErr(w, "surprise", err)
			return
		}
		from = s.within(filter.Default)
	}
	// Everything takes long to list, so it is kept a while; a folder is read anew.
	sig := ""
	if in.In == "" {
		sig = fmt.Sprintf("%d %#v", s.shared.limits.Load(), from)
	}
	out := struct {
		Entry *Entry `json:"entry"`
		Left  int    `json:"left"`
	}{}
	for {
		all, kept := s.drawn.get(uid, sig)
		if !kept {
			var err error
			if all, err = s.surprises(from); err != nil {
				internalErr(w, "surprise", err)
				return
			}
			s.drawn.put(uid, sig, all)
		}
		all, err := s.playableNow(uid, all)
		if err != nil {
			internalErr(w, "surprise", err)
			return
		}
		pool := unseen(all, in.Seen)
		if len(pool) == 0 {
			break
		}
		lately, err := s.playedSince(uid, time.Now().Add(-surpriseLately))
		if err != nil {
			internalErr(w, "surprise", err)
			return
		}
		k := pool[drawWeighted(pool, lately)]
		entries, err := s.entriesOf(uid, []works.Key{k})
		if err != nil {
			internalErr(w, "surprise", err)
			return
		}
		if e, ok := entries[k]; ok {
			out.Entry, out.Left = &e, len(pool)-1
			break
		}
		if !kept {
			break
		}
		s.drawn.drop(uid) // the kept list has something that is gone
	}
	writeJSON(w, http.StatusOK, out)
}

// unseen leaves out what was offered. When that is all there is, it starts
// over, but not with the same one twice in a row.
func unseen(all []works.Key, offered []string) []works.Key {
	seen := make(map[string]bool, len(offered))
	for _, p := range offered {
		seen[p] = true
	}
	pool := make([]works.Key, 0, len(all))
	for _, k := range all {
		if !seen[join(k.Root, k.Rel)] {
			pool = append(pool, k)
		}
	}
	if len(pool) > 0 {
		return pool
	}
	if len(all) < 2 {
		return all
	}
	last := offered[len(offered)-1]
	return slices.DeleteFunc(slices.Clone(all), func(k works.Key) bool { return join(k.Root, k.Rel) == last })
}

// ---- the list of everything, kept a while ----

const surpriseKept = 32 // accounts whose list is kept at once

// surpriseTTL is how long a list is used; tests shorten it.
var surpriseTTL = time.Minute

type surpriseList struct {
	sig  string // what it was made from: the folders, and the accounts' limits
	at   time.Time
	keys []works.Key
}

type surpriseCache struct {
	mu sync.Mutex
	m  map[int64]surpriseList
}

// get returns the list kept for user, not to be changed. An empty sig is never kept.
func (c *surpriseCache) get(user int64, sig string) ([]works.Key, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.m[user]
	if !ok || sig == "" || l.sig != sig || time.Since(l.at) >= surpriseTTL {
		return nil, false
	}
	return l.keys, true
}

func (c *surpriseCache) put(user int64, sig string, keys []works.Key) {
	if sig == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[int64]surpriseList{}
	}
	if _, ok := c.m[user]; !ok && len(c.m) >= surpriseKept {
		var oldest int64
		var at time.Time
		for u, l := range c.m {
			if at.IsZero() || l.at.Before(at) {
				oldest, at = u, l.at
			}
		}
		delete(c.m, oldest)
	}
	c.m[user] = surpriseList{sig, time.Now(), keys}
}

func (c *surpriseCache) drop(user int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, user)
}

// drawWeighted picks an index of pool, what was not played lately more often.
func drawWeighted(pool []works.Key, lately map[works.Key]bool) int {
	weight := func(k works.Key) int {
		if lately[k] {
			return 1
		}
		return freshWeight
	}
	total := 0
	for _, k := range pool {
		total += weight(k)
	}
	n := surpriseIntn(total)
	for i, k := range pool {
		if n -= weight(k); n < 0 {
			return i
		}
	}
	return len(pool) - 1
}

// playedSince is everything the user played since t, and the folders above it.
func (s *server) playedSince(uid int64, t time.Time) (map[works.Key]bool, error) {
	rows, err := s.Store.DB.Query(`SELECT root, rel FROM play_history WHERE user_id=? AND played_at>?`, uid, t.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[works.Key]bool{}
	for rows.Next() {
		var k works.Key
		if err := rows.Scan(&k.Root, &k.Rel); err != nil {
			return nil, err
		}
		for !out[k] {
			out[k] = true
			if k.Rel == "" {
				break
			}
			k.Rel = parentRel(k.Rel)
		}
	}
	return out, rows.Err()
}

// notOffered: hidden, or one of the folders that are not for playing.
func notOffered(rel string) bool {
	for name := range strings.SplitSeq(rel, "/") {
		if strings.HasPrefix(name, ".") || strings.EqualFold(name, volumes.TrashDir) || strings.EqualFold(name, "Extras") || strings.EqualFold(name, "Subs") {
			return true
		}
	}
	return false
}

// playableFile keeps out hidden files, clips that are covers, and broken ones.
const playableFile = `f.is_dir=0 AND substr(f.name,1,1)<>'.' AND lower(substr(f.name,1,6))<>'cover.' AND COALESCE(f.broken,'')=''`

// notIndexed reads the whole table, which is quicker than by an index for most
// of its rows. The files of a limited account are a view, where that can't be said.
func (d *Deps) notIndexed() string {
	if d.limited != 0 {
		return ""
	}
	return " NOT INDEXED"
}

// folderSpan is the condition that the folder col of alias's row is within from, one
// folder. The paths below a folder are those from "rel/" up to "rel0".
func folderSpan(alias, col string, from works.Key) (string, []any) {
	q, args := alias+".root=?", []any{from.Root}
	if from.Rel != "" {
		c := alias + "." + col
		q += " AND (" + c + "=? OR (" + c + ">? AND " + c + "<?))"
		args = append(args, from.Rel, from.Rel+"/", from.Rel+"0")
	}
	return q, args
}

// looseFile is a file to play lying in a folder.
type looseFile struct {
	name  string
	video bool
}

// surprises lists everything that can come up within from, in a steady order.
// A work or an item folder is one thing, and nothing inside it is offered. A
// plain folder is offered whole when it has nothing to play in folders below;
// otherwise its own files are offered one by one, as are the videos of a folder
// of films. It reads the library in a few queries, never one for each folder.
func (s *server) surprises(from within) ([]works.Key, error) {
	each := func(q string, args []any, row func(scan func(...any) error) error) error {
		rows, err := s.Store.DB.Query(q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := row(rows.Scan); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	// One folder is read by its part of the indexes; anything wider reads all.
	// only names the condition for a table, all everything that is read else.
	one := len(from) == 1 && from[0].Rel != ""
	only := func(alias, col string) (string, []any) {
		if one {
			return folderSpan(alias, col, from[0])
		}
		return "1", nil
	}
	usable := func(k works.Key) bool { return from.has(k) && !notOffered(k.Rel) }

	art := map[works.Key]bool{} // clips put there to be covers
	where, args := only("c", "rel")
	err := each(`SELECT c.root, c.rel FROM cover_files c WHERE `+where, args, func(scan func(...any) error) error {
		var k works.Key
		err := scan(&k.Root, &k.Rel)
		art[k] = true
		return err
	})
	if err != nil {
		return nil, err
	}
	direct := map[works.Key][]looseFile{} // folders with audio or video in them
	// In whatever order is quickest: the files of a folder mostly follow each
	// other, so a folder is looked at once.
	var last works.Key
	lastOK := false
	table := "files f"
	if where, args = only("f", "parent_rel"); !one {
		table += s.notIndexed()
	}
	err = each(`SELECT f.root, f.parent_rel, f.name, f.kind='video' FROM `+table+`
		WHERE `+where+` AND `+playableFile+` AND f.kind IN ('audio','video')`, args,
		func(scan func(...any) error) error {
			var k works.Key
			var f looseFile
			if err := scan(&k.Root, &k.Rel, &f.name, &f.video); err != nil {
				return err
			}
			if k != last {
				last, lastOK = k, usable(k)
			}
			if lastOK && !(f.video && art[fileIn(k, f.name)]) {
				direct[k] = append(direct[k], f)
			}
			return nil
		})
	if err != nil {
		return nil, err
	}

	below := map[works.Key]bool{} // folders with something to play in folders under them
	for k := range direct {
		eachAbove(k, func(p works.Key) bool {
			had := below[p]
			below[p] = true
			return !had
		})
	}

	// whole are the works and item folders: each is one thing.
	whole := map[works.Key]bool{}
	shelf := map[works.Key]bool{} // folders that hold works
	where, args = only("w", "rel")
	err = each(`SELECT w.root, w.rel FROM works w WHERE w.state='ok' AND `+where, args, func(scan func(...any) error) error {
		var k works.Key
		err := scan(&k.Root, &k.Rel)
		if err == nil && k.Rel != "" && (below[k] || len(direct[k]) > 0) && usable(k) {
			whole[k] = true
			eachAbove(k, func(p works.Key) bool {
				had := shelf[p]
				shelf[p] = true
				return !had
			})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	where, args = only("f", "rel")
	err = each(`SELECT f.root, f.rel FROM item_folders i JOIN files f ON f.id=i.dir_id WHERE `+where, args, func(scan func(...any) error) error {
		var k works.Key
		err := scan(&k.Root, &k.Rel)
		// One that holds works is a shelf, whatever lies beside them.
		if err == nil && k.Rel != "" && len(direct[k]) > 0 && !shelf[k] {
			whole[k] = true
		}
		return err
	})
	if err != nil {
		return nil, err
	}

	covered := func(k works.Key) (yes bool) {
		eachAbove(k, func(p works.Key) bool {
			yes = whole[p]
			return !yes
		})
		return yes
	}
	var out []works.Key
	for k := range whole {
		if !covered(k) {
			out = append(out, k)
		}
	}
	for k, files := range direct {
		if whole[k] || covered(k) {
			continue
		}
		films := len(files) >= filmsMin && !slices.ContainsFunc(files, func(f looseFile) bool { return !f.video })
		if k.Rel != "" && !below[k] && !films {
			out = append(out, k)
			continue
		}
		for _, f := range files {
			out = append(out, fileIn(k, f.name))
		}
	}
	slices.SortFunc(out, func(a, b works.Key) int {
		if c := strings.Compare(a.Root, b.Root); c != 0 {
			return c
		}
		return strings.Compare(a.Rel, b.Rel)
	})
	return out, nil
}

// fileIn is the file name in folder dir.
func fileIn(dir works.Key, name string) works.Key {
	if dir.Rel == "" {
		return works.Key{Root: dir.Root, Rel: name}
	}
	return works.Key{Root: dir.Root, Rel: dir.Rel + "/" + name}
}

// eachAbove calls fn for each folder above k while it says so, the root itself left out.
func eachAbove(k works.Key, fn func(works.Key) bool) {
	for k.Rel = parentRel(k.Rel); k.Rel != "" && fn(k); k.Rel = parentRel(k.Rel) {
	}
}

// playableNow leaves out of all what has a tag the user blocked, in it or
// around it, and what is on a drive that is away. all is not changed.
func (s *server) playableNow(uid int64, all []works.Key) ([]works.Key, error) {
	block, err := s.blocked(uid)
	if err != nil {
		return nil, err
	}
	blockedBelow := map[works.Key]bool{}
	for p := range block {
		root, rel, _ := strings.Cut(p, "\x00")
		eachAbove(works.Key{Root: root, Rel: rel}, func(k works.Key) bool {
			blockedBelow[k] = true
			return true
		})
	}
	offline := s.offlineFunc()
	return slices.DeleteFunc(slices.Clone(all), func(k works.Key) bool {
		_, known := s.rootByName(k.Root)
		return !known || block.has(k.Root, k.Rel) || blockedBelow[k] || offline(index.FileRow{Root: k.Root, Rel: k.Rel})
	}), nil
}
