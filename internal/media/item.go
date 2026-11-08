package media

import "sort"

// Child is one entry of a folder, as seen by the indexer.
type Child struct {
	ID             int64
	Name           string
	Kind           Kind
	HasEmbeddedArt bool
}

// Item describes a detected item folder. Zero IDs mean absent.
type Item struct {
	FolderImg, CoverVideo, CoverImage int64
	Main                              []int64 // ordered by natural name order
}

// Source says where a tile or hover preview comes from.
// Kind is one of "image", "video", "generated", "none".
type Source struct {
	Kind     string
	FileID   int64
	Embedded bool
}

var (
	folderImgPref = []string{"jpg", "jpeg", "png", "webp"}
	coverImgPref  = []string{"jpg", "jpeg", "png", "webp"}
)

// rank returns the preference index of ext in pref, or -1.
func rank(pref []string, ext string) int {
	for i, p := range pref {
		if p == ext {
			return i
		}
	}
	return -1
}

// videoRank prefers mp4, then any other video extension.
func videoRank(ext string) int {
	if ext == "mp4" {
		return 0
	}
	return 1
}

// DetectItem applies the item-folder convention to a folder's children.
// It is an item only when folder.* or cover.* exists AND at least one main
// audio/video file exists.
func DetectItem(children []Child) (Item, bool) {
	var it Item
	bestFolder, bestCoverImg, bestCoverVid := 1<<30, 1<<30, 1<<30
	var mains []Child
	for _, c := range children {
		base, ext := splitExt(c.Name)
		switch {
		case base == "folder" && c.Kind == KindImage:
			if r := rank(folderImgPref, ext); r >= 0 && r < bestFolder {
				bestFolder, it.FolderImg = r, c.ID
			}
		case base == "cover" && c.Kind == KindImage:
			if r := rank(coverImgPref, ext); r >= 0 && r < bestCoverImg {
				bestCoverImg, it.CoverImage = r, c.ID
			}
		case base == "cover" && c.Kind == KindVideo:
			if r := videoRank(ext); r < bestCoverVid {
				bestCoverVid, it.CoverVideo = r, c.ID
			}
		case base != "cover" && base != "folder" && (c.Kind == KindAudio || c.Kind == KindVideo):
			mains = append(mains, c)
		}
	}
	if len(mains) == 0 || (it.FolderImg == 0 && it.CoverImage == 0 && it.CoverVideo == 0) {
		return Item{}, false
	}
	sort.SliceStable(mains, func(i, j int) bool { return NaturalLess(mains[i].Name, mains[j].Name) })
	for _, m := range mains {
		it.Main = append(it.Main, m.ID)
	}
	return it, true
}

func find(children []Child, id int64) (Child, bool) {
	for _, c := range children {
		if c.ID == id {
			return c, true
		}
	}
	return Child{}, false
}

// TileSource picks the poster tile: folder image, cover image, cover video
// (first frame), then a generated/embedded fallback from the main file.
func TileSource(it Item, children []Child) Source {
	switch {
	case it.FolderImg != 0:
		return Source{Kind: "image", FileID: it.FolderImg}
	case it.CoverImage != 0:
		return Source{Kind: "image", FileID: it.CoverImage}
	case it.CoverVideo != 0:
		return Source{Kind: "video", FileID: it.CoverVideo}
	}
	if len(it.Main) == 0 {
		return Source{Kind: "none"}
	}
	id := it.Main[0]
	m, ok := find(children, id)
	if ok && m.Kind == KindAudio {
		if m.HasEmbeddedArt {
			return Source{Kind: "image", FileID: id, Embedded: true}
		}
		return Source{Kind: "none"}
	}
	return Source{Kind: "generated", FileID: id}
}

// HoverSource picks the hover preview: cover video, then embedded art (single
// audio main only), then cover image, else none.
func HoverSource(it Item, children []Child) Source {
	if it.CoverVideo != 0 {
		return Source{Kind: "video", FileID: it.CoverVideo}
	}
	if len(it.Main) == 1 {
		if m, ok := find(children, it.Main[0]); ok && m.Kind == KindAudio && m.HasEmbeddedArt {
			return Source{Kind: "image", FileID: m.ID, Embedded: true}
		}
	}
	if it.CoverImage != 0 {
		return Source{Kind: "image", FileID: it.CoverImage}
	}
	return Source{Kind: "none"}
}
