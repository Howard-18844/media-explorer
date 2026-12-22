package api

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"github.com/davidho/media-explorer/internal/covers"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/thumbs"
	"github.com/davidho/media-explorer/internal/volumes"
)

// ---- chosen covers, covers from DLsite, positions ----

// coverArt is what a listing needs to show each folder's cover: the one
// chosen, else its normal one, else the one DLsite has.
type coverArt struct {
	set   *covers.Set
	found map[covers.Key]covers.Kept // folder -> kept cover of the work it is
	ok    func(covers.Choice) bool
	dirs  func(root, rel string) []string
}

// coverChoices loads the choices, and says which can be used now.
func (d *Deps) coverChoices() (*covers.Set, func(covers.Choice) bool, error) {
	set, err := covers.Load(d.Store.DB)
	if err != nil {
		return nil, nil, err
	}
	offline := d.offlineFunc()
	known := map[covers.Key]bool{}
	return set, func(c covers.Choice) bool {
		if c.Name != "" {
			return true
		}
		ok, seen := known[c.Folder]
		if !seen {
			// A file on the folder's own drive is like any cover of it: offline
			// it still has its small picture. One elsewhere has to be there.
			ok = c.Row.ID != 0 && c.Row.Broken == "" && (d.sameVolume(c.Folder, c.File) || !offline(c.Row)) &&
				(d.Gen == nil || !d.Gen.Failed(c.Row, thumbs.V256))
			known[c.Folder] = ok
		}
		return ok
	}, nil
}

func (d *Deps) sameVolume(a, b covers.Key) bool {
	root, ok := d.rootByName(a.Root)
	return ok && a.Root == b.Root && volumes.VolumeOf(root, a.Rel) == volumes.VolumeOf(root, b.Rel)
}

// keptURL is the address of a picture in the app's own data. Like every
// cover's it can take more parameters.
// SFW mode hides it unless its work is for all ages.
func keptURL(name string, allAges bool) string {
	return "/api/cover/" + name + "?" + ratedParam(allAges)
}

func ratedParam(allAges bool) string {
	if allAges {
		return "rated=1"
	}
	return "rated=0"
}

func choiceURL(c covers.Choice) string {
	if c.Name != "" {
		return keptURL(c.Name, c.AllAges)
	}
	return thumbURL(c.Row, false, "")
}

// coverArt loads the choices and, for the rows that may show it, the covers
// kept from DLsite.
func (d *Deps) coverArt(rows []index.FileRow, l *listing) (*coverArt, error) {
	a := &coverArt{found: map[covers.Key]covers.Kept{}, dirs: d.coverDirs}
	var err error
	if a.set, a.ok, err = d.coverChoices(); err != nil {
		return nil, err
	}
	seen := map[covers.Key]bool{}     // folders asked about
	searched := map[covers.Key]bool{} // folders whose files are done, with the folders above
	pairs := [][2]string{}
	for _, f := range rows {
		at, levels := a.place(f, l)
		if at == "" {
			continue
		}
		if k := (covers.Key{Root: f.Root, Rel: at}); !f.IsDir { // files in one folder share it
			if searched[k] {
				continue
			}
			searched[k] = true
		}
		dirs := d.coverDirs(f.Root, at)
		for _, rel := range dirs[:min(levels, len(dirs))] {
			if k := (covers.Key{Root: f.Root, Rel: rel}); !seen[k] {
				seen[k] = true
				pairs = append(pairs, [2]string{f.Root, rel})
			}
		}
	}
	if len(pairs) == 0 {
		return a, nil
	}
	b, err := json.Marshal(pairs)
	if err != nil {
		return nil, err
	}
	a.found, err = covers.Found(d.Store.DB, string(b))
	return a, err
}

// place is the folder whose cover a row shows and how many folders up it may
// come from; "" when it shows none, or one of its own.
func (a *coverArt) place(f index.FileRow, l *listing) (string, int) {
	if f.IsDir {
		if _, item := l.items[f.ID]; item {
			return "", 0
		}
		if l.audio[f.ID] {
			return f.Rel, coverLevels
		}
		return f.Rel, 1
	}
	if f.Kind != media.KindAudio || f.HasEmbeddedArt {
		return "", 0
	}
	return f.ParentRel, coverLevels
}

// apply gives an entry the cover that counts and says which part of it shows.
// queue, when set, has the small picture made.
func (a *coverArt) apply(e *Entry, f index.FileRow, l *listing, queue func(index.FileRow, thumbs.Variant)) {
	if !f.IsDir && (f.Kind != media.KindAudio || f.Broken != "") {
		return
	}
	at := f.Rel
	if !f.IsDir {
		at = f.ParentRel
	}
	set := func(url string) {
		switch {
		case e.Item != nil:
			e.Item.Tile = url
		case f.IsDir:
			e.Cover, e.Mosaic = url, nil
		default:
			e.Thumb = url
		}
	}
	var from string
	if c, ok := a.set.For(f.Root, at, a.ok); ok {
		// Chosen by hand: it also goes before a song's own picture.
		set(choiceURL(c))
		if c.Name == "" && queue != nil {
			queue(c.Row, thumbs.V256)
		}
		clip := ""
		if c.Clip() && !e.Offline {
			clip = "/api/file/" + strconv.FormatInt(c.Row.ID, 10)
		}
		if e.Item != nil {
			e.Item.Hover = nil
			if clip != "" {
				e.Item.Hover = &HoverInfo{Kind: "video", URL: clip}
			}
		} else if !f.IsDir {
			e.CoverVideo, e.CoverStill = clip, clip == ""
		}
		from = c.Folder.Rel
	} else if e.Item != nil {
		from = at
	} else if !f.IsDir && f.HasEmbeddedArt {
		return
	} else {
		normal, has := l.cover[f.ID]
		has = has && (e.Cover != "" || e.Thumb != "")
		if kept, rel := a.near(f, l); kept.Name != "" && (!has || len(rel) > len(normal.ParentRel)) {
			set(keptURL(kept.Name, kept.AllAges))
			from = rel
		} else if has {
			from = normal.ParentRel
		} else {
			return
		}
	}
	// A folder that shows the cover of one above can still lay it its own way.
	p, ok := a.set.Cover[covers.Key{Root: f.Root, Rel: at}]
	if !ok {
		p, ok = a.set.Cover[covers.Key{Root: f.Root, Rel: from}]
	}
	if !ok {
		return
	}
	for _, u := range []*string{&e.Cover, &e.Thumb} {
		if *u != "" {
			*u += "&" + p.Param()
		}
	}
	if e.CoverVideo != "" {
		e.CoverVideo += "?" + p.Param()
	}
	if e.Item != nil && e.Item.Tile != "" {
		e.Item.Tile += "&" + p.Param()
	}
}

// near is the nearest cover kept from DLsite for a row, and the folder it is
// the cover of.
func (a *coverArt) near(f index.FileRow, l *listing) (kept covers.Kept, rel string) {
	at, levels := a.place(f, l)
	if at == "" || len(a.found) == 0 {
		return kept, ""
	}
	dirs := a.dirs(f.Root, at)
	for _, rel := range dirs[:min(levels, len(dirs))] {
		if n := a.found[covers.Key{Root: f.Root, Rel: rel}]; n.Name != "" {
			return n, rel
		}
	}
	return kept, ""
}

// clipOf is the clip that loops for a folder: the chosen one, none when a
// picture was chosen, else its normal one.
func (d *Deps) clipOf(root, rel string, normal int64) (int64, error) {
	set, ok, err := d.coverChoices()
	if err != nil {
		return 0, err
	}
	if c, chosen := set.For(root, rel, ok); chosen {
		if c.Clip() {
			return c.Row.ID, nil
		}
		return 0, nil
	}
	return normal, nil
}

// posParam is the position in a cover's address ("" for none).
func posParam(url string) string {
	if i := strings.LastIndex(url, "&pos="); i >= 0 {
		return url[i+1:]
	}
	return ""
}

// pageArt adds to a folder's page how its pictures lie, and its PV.
func (s *server) pageArt(uid int64, row index.FileRow, out *folderResponse) error {
	set, err := covers.Load(s.Store.DB)
	if err != nil {
		return err
	}
	cover, back := posParam(out.Poster), ""
	if p, ok := set.Backdrops[covers.Key{Root: row.Root, Rel: row.Rel}]; ok {
		back = p.Param()
	}
	lay := func(url *string, p string) {
		if *url != "" && p != "" {
			*url += "?" + p
		}
	}
	lay(&out.Backdrop, back)
	lay(&out.BackdropVideo, cover)
	lay(&out.CoverVideo, cover)
	out.PV, err = s.pvOf(uid, row, out.Work)
	if err == nil && out.PV != nil && out.PV.Entry != nil && out.PV.auto &&
		len(out.Tree) == 0 && len(out.Tracks) == 1 && out.Tracks[0].ID == out.PV.Entry.ID {
		out.PV = nil // it is all there is to play
	}
	return err
}

// ---- PV ----

// pvInfo is the PV of a folder: a video of the index, or DLsite's sample.
type pvInfo struct {
	Entry *Entry `json:"entry,omitempty"`
	// URL plays small and silent in the page; "" for a video that has to be
	// converted first.
	URL    string `json:"url,omitempty"`
	Sample string `json:"sample,omitempty"`
	auto   bool   // found by its name
}

const maxInside = 300 // pictures and videos of a folder offered to choose from

// inside lists the pictures or videos in a folder, its own first; those in
// the folders below only when deep.
func (s *server) inside(row index.FileRow, deep bool, kinds ...media.Kind) ([]index.FileRow, error) {
	want := func(f index.FileRow) bool {
		if f.IsDir || strings.Contains("/"+f.Rel[len(row.Rel):], "/.") || strings.HasPrefix(f.Name, ".") {
			return false
		}
		for _, k := range kinds {
			if f.Kind == k {
				return true
			}
		}
		return false
	}
	all, err := s.Store.Children(row.Root, row.Rel)
	if err != nil {
		return nil, err
	}
	var out []index.FileRow
	for _, f := range all {
		if want(f) {
			out = append(out, f)
		}
	}
	natural := func(l []index.FileRow) {
		sort.SliceStable(l, func(i, j int) bool { return media.NaturalLess(l[i].Rel, l[j].Rel) })
	}
	natural(out)
	if deep && len(out) < maxInside {
		more, err := s.Store.Select(context.Background(), `f.root=? AND f.rel>? AND f.rel<? AND f.parent_rel<>? AND f.kind IN ('image','video')`,
			"f.rel", []any{row.Root, row.Rel + "/", row.Rel + "0", row.Rel}, maxInside-len(out), want)
		if err != nil {
			return nil, err
		}
		natural(more)
		out = append(out, more...)
	}
	return out[:min(len(out), maxInside)], nil
}

// loops reports whether a page can play a video as it is, without its sound.
func (s *server) loops(f index.FileRow) (bool, error) {
	v, _, err := s.codecs(f.ID)
	if err != nil {
		return false, err
	}
	i := strings.LastIndexByte(f.Name, '.')
	mode, _ := playMode(f.Kind, f.Name[i+1:], v, "", false)
	return mode == "direct", nil
}

// pvOf finds the PV of a folder: the one chosen, else a video whose name says
// so, else the sample DLsite is known to have. nil: none. Only a work's own
// subfolders are looked into: in a folder of works a PV belongs to one of them.
func (s *server) pvOf(uid int64, row index.FileRow, work *WorkInfo) (*pvInfo, error) {
	c, err := covers.PVOf(s.Store.DB, covers.Key{Root: row.Root, Rel: row.Rel})
	if err != nil || c.Choice == covers.PVNone {
		return nil, err
	}
	sample := ""
	if work != nil && work.Source == "dlsite" && s.Covers != nil && s.Covers.C != nil {
		m, _, err := s.Covers.Known(work.Code)
		if err != nil {
			return nil, err
		}
		if len(m.Videos) > 0 {
			sample = "/api/covers/sample?code=" + work.Code + "&" + ratedParam(work.Age == "all")
		}
	}
	if c.Choice == covers.PVSample && sample != "" {
		return &pvInfo{Sample: sample}, nil
	}
	var pv index.FileRow
	auto := true
	if c.Choice == covers.PVFile {
		if f, err := s.Store.Lookup(c.File.Root, c.File.Rel); err == nil && f.Kind == media.KindVideo {
			if _, off := s.offlineVolume(f.Root, f.Rel); !off {
				pv, auto = f, false
			}
		}
	}
	if pv.ID == 0 {
		videos, err := s.inside(row, work != nil, media.KindVideo)
		if err != nil {
			return nil, err
		}
		for _, f := range videos {
			if !media.IsCover(f.Name) && covers.IsPV(f.Rel[len(row.Rel)+1:]) {
				pv = f
				break
			}
		}
	}
	if pv.ID == 0 {
		if sample != "" {
			return &pvInfo{Sample: sample, auto: true}, nil
		}
		return nil, nil
	}
	entries, err := buildEntries(s.Deps, uid, []index.FileRow{pv}, sortSpec{Key: "name"})
	if err != nil {
		return nil, err
	}
	out := &pvInfo{Entry: &entries[0], auto: auto}
	if ok, err := s.loops(pv); err != nil {
		return nil, err
	} else if ok {
		out.URL = "/api/file/" + strconv.FormatInt(pv.ID, 10)
	}
	return out, nil
}
