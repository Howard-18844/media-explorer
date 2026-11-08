package media

import (
	"reflect"
	"testing"
)

func ch(id int64, name string, art ...bool) Child {
	return Child{ID: id, Name: name, Kind: KindOf(name), HasEmbeddedArt: len(art) > 0 && art[0]}
}

func TestDetectItem_VideoItem(t *testing.T) {
	it, ok := DetectItem([]Child{ch(1, "folder.jpg"), ch(2, "cover.mp4"), ch(3, "video.mp4")})
	if !ok || it.FolderImg != 1 || it.CoverVideo != 2 || it.CoverImage != 0 || !reflect.DeepEqual(it.Main, []int64{3}) {
		t.Fatalf("got %+v ok=%v", it, ok)
	}
}

func TestDetectItem_CoverJpgOnly(t *testing.T) {
	it, ok := DetectItem([]Child{ch(1, "cover.jpg"), ch(2, "audio.mp3")})
	if !ok || it.CoverImage != 1 || it.FolderImg != 0 || !reflect.DeepEqual(it.Main, []int64{2}) {
		t.Fatalf("got %+v ok=%v", it, ok)
	}
}

func TestDetectItem_CaseInsensitive(t *testing.T) {
	it, ok := DetectItem([]Child{ch(1, "Folder.JPG"), ch(2, "COVER.MP4"), ch(3, "Video.mp4")})
	if !ok || it.FolderImg != 1 || it.CoverVideo != 2 || !reflect.DeepEqual(it.Main, []int64{3}) {
		t.Fatalf("got %+v ok=%v", it, ok)
	}
}

func TestDetectItem_NoMain(t *testing.T) {
	if _, ok := DetectItem([]Child{ch(1, "folder.jpg"), ch(2, "cover.mp4")}); ok {
		t.Fatal("should not be item")
	}
}

func TestDetectItem_PlainFolder(t *testing.T) {
	if _, ok := DetectItem([]Child{ch(1, "a.jpg"), ch(2, "b.png")}); ok {
		t.Fatal("should not be item")
	}
}

func TestDetectItem_FolderPngWebp(t *testing.T) {
	for _, n := range []string{"folder.png", "folder.webp"} {
		it, ok := DetectItem([]Child{ch(1, n), ch(2, "a.mp3")})
		if !ok || it.FolderImg != 1 {
			t.Errorf("%s: got %+v ok=%v", n, it, ok)
		}
	}
}

func TestDetectItem_PreferenceAndOrder(t *testing.T) {
	it, ok := DetectItem([]Child{
		ch(1, "cover.png"), ch(2, "cover.jpg"), ch(3, "cover.mkv"), ch(4, "cover.mp4"),
		ch(5, "ep10.mp4"), ch(6, "ep2.mp4"), ch(7, "readme.txt"),
	})
	if !ok || it.CoverImage != 2 || it.CoverVideo != 4 || !reflect.DeepEqual(it.Main, []int64{6, 5}) {
		t.Fatalf("got %+v ok=%v", it, ok)
	}
}

func TestTileSource_Order(t *testing.T) {
	main := ch(9, "v.mp4")
	cases := []struct {
		name string
		kids []Child
		want Source
	}{
		{"folder", []Child{ch(1, "folder.jpg"), ch(2, "cover.jpg"), ch(3, "cover.mp4"), main}, Source{Kind: "image", FileID: 1}},
		{"coverjpg", []Child{ch(2, "cover.jpg"), ch(3, "cover.mp4"), main}, Source{Kind: "image", FileID: 2}},
		{"covermp4", []Child{ch(3, "cover.mp4"), main}, Source{Kind: "video", FileID: 3}},
		{"generated video", []Child{main}, Source{Kind: "generated", FileID: 9}},
		{"audio art", []Child{ch(8, "a.mp3", true)}, Source{Kind: "image", FileID: 8, Embedded: true}},
		{"audio no art", []Child{ch(8, "a.mp3")}, Source{Kind: "none"}},
	}
	for _, c := range cases {
		// Fallback cases have no folder.*/cover.* so DetectItem rejects them;
		// build the Item directly from the main files.
		it, ok := DetectItem(c.kids)
		if !ok {
			it = Item{}
			for _, k := range c.kids {
				if k.Kind == KindAudio || k.Kind == KindVideo {
					it.Main = append(it.Main, k.ID)
				}
			}
		}
		if got := TileSource(it, c.kids); got != c.want {
			t.Errorf("%s: got %+v want %+v", c.name, got, c.want)
		}
	}
}

func TestHoverSource_Table(t *testing.T) {
	cases := []struct {
		name string
		kids []Child
		want Source
	}{
		{"art, no mp4", []Child{ch(50, "folder.jpg"), ch(1, "a.mp3", true)}, Source{Kind: "image", FileID: 1, Embedded: true}},
		{"no art, mp4", []Child{ch(50, "folder.jpg"), ch(1, "a.mp3"), ch(2, "cover.mp4")}, Source{Kind: "video", FileID: 2}},
		{"no art, no mp4, jpg", []Child{ch(50, "folder.jpg"), ch(1, "a.mp3"), ch(2, "cover.jpg")}, Source{Kind: "image", FileID: 2}},
		{"art and mp4", []Child{ch(50, "folder.jpg"), ch(1, "a.mp3", true), ch(2, "cover.mp4")}, Source{Kind: "video", FileID: 2}},
		{"video cover.mp4", []Child{ch(50, "folder.jpg"), ch(1, "v.mp4"), ch(2, "cover.mp4")}, Source{Kind: "video", FileID: 2}},
		{"video cover.jpg only", []Child{ch(50, "folder.jpg"), ch(1, "v.mp4"), ch(2, "cover.jpg")}, Source{Kind: "image", FileID: 2}},
		{"video nothing", []Child{ch(50, "folder.jpg"), ch(1, "v.mp4"), ch(2, "folder.jpg")}, Source{Kind: "none"}},
		{"audio multi, art ignored", []Child{ch(50, "folder.jpg"), ch(1, "a.mp3", true), ch(2, "b.mp3")}, Source{Kind: "none"}},
	}
	for _, c := range cases {
		it, ok := DetectItem(c.kids)
		if !ok {
			t.Fatalf("%s: not item", c.name)
		}
		if got := HoverSource(it, c.kids); got != c.want {
			t.Errorf("%s: got %+v want %+v", c.name, got, c.want)
		}
	}
}

func TestDetectItem_PlainFolderWithVideoIsNotItem(t *testing.T) {
	if _, ok := DetectItem([]Child{ch(1, "clip.mkv")}); ok {
		t.Fatal("a lone video must not make an item folder")
	}
}

func TestDetectItem_MixedPhotosAndVideoIsNotItem(t *testing.T) {
	if _, ok := DetectItem([]Child{ch(1, "a.jpg"), ch(2, "b.jpg"), ch(3, "clip.mkv")}); ok {
		t.Fatal("photos plus video without folder.*/cover.* must not be an item")
	}
}

func TestDetectItem_CoverMp4OnlyPlusMainIsItem(t *testing.T) {
	it, ok := DetectItem([]Child{ch(1, "cover.mp4"), ch(2, "audio.mp3")})
	if !ok || it.CoverVideo != 1 || !reflect.DeepEqual(it.Main, []int64{2}) {
		t.Fatalf("got %+v ok=%v", it, ok)
	}
}
