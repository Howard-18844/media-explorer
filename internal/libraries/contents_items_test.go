package libraries

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/pathsafe"
)

// indexedStore scans the given files under a single root "media".
func indexedStore(t *testing.T, files ...string) Store {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, files...)
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	roots := []config.Root{{Name: "media", Path: dir}}
	sc := &index.Scanner{Store: index.Store{DB: d}, Roots: pathsafe.New(roots), Q: jobs.New(d, 1), Bus: events.NewBus()}
	if err := sc.ScanAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	return Store{DB: d, Roots: sc.Roots, Index: sc.Store}
}

func itemNames(t *testing.T, s Store, typ Type, folder string) []string {
	t.Helper()
	lib := Library{Name: "x", Type: typ, Folders: []Folder{{"media", folder}}}
	rows, _, err := s.Contents(context.Background(), lib, ViewItems, nil)
	if err != nil {
		t.Fatal(err)
	}
	return names(rows)
}

var mixedFiles = []string{
	"Lib/Film/video.mp4", "Lib/Film/cover.mp4", // video item
	"Lib/Album/track.mp3", "Lib/Album/folder.jpg", // audio item
	"Lib/loose.mp3", "Lib/pic.jpg", "Lib/clip.mp4",
}

func TestContents_ItemMainKindFilters(t *testing.T) {
	s := indexedStore(t, mixedFiles...)
	// An audio item is not a movie, and a movie item is not music.
	eq(t, itemNames(t, s, TypeMovies, "Lib"), "media/Lib/Film", "media/Lib/clip.mp4")
	eq(t, itemNames(t, s, TypeMusic, "Lib"), "media/Lib/Album", "media/Lib/loose.mp3")
	eq(t, itemNames(t, s, TypePhotos, "Lib"), "media/Lib/pic.jpg")
}

func TestContents_MixedIncludesAnyMainKind(t *testing.T) {
	s := indexedStore(t, mixedFiles...)
	eq(t, itemNames(t, s, TypeMixed, "Lib"), "media/Lib/Film", "media/Lib/Album",
		"media/Lib/loose.mp3", "media/Lib/pic.jpg", "media/Lib/clip.mp4")
}

func TestContents_LibraryFolderIsItem(t *testing.T) {
	s := indexedStore(t, "Lib/Film/video.mp4", "Lib/Film/cover.mp4", "Lib/Film/extra.mp4",
		"Lib/Film/Sub/plain.mp4")
	// The folder itself is an item, so nothing inside it is loose, not even
	// the files of a plain subdirectory.
	eq(t, itemNames(t, s, TypeMovies, "Lib/Film"))
	// The same files seen from the parent folder: Film is one item.
	eq(t, itemNames(t, s, TypeMovies, "Lib"), "media/Lib/Film")
}

func TestContents_PlainDirsInsideItemsAreNotLoose(t *testing.T) {
	s := indexedStore(t,
		"Lib/Movie (2020)/movie.mkv", "Lib/Movie (2020)/cover.jpg",
		"Lib/Movie (2020)/Extras/featurette.mkv", "Lib/Movie (2020)/Extras/Deep/b.mkv",
		"Lib/Movie (2020)/Extras/Bonus/bonus.mkv", "Lib/Movie (2020)/Extras/Bonus/cover.jpg",
		"Lib/Plain/loose.mkv")
	// Extras (and below) belong to the item; a nested item is still listed;
	// a plain folder outside any item keeps its loose files.
	eq(t, itemNames(t, s, TypeMovies, "Lib"), "media/Lib/Movie (2020)",
		"media/Lib/Movie (2020)/Extras/Bonus", "media/Lib/Plain/loose.mkv")
}

func TestContents_LooseFilesInNonItemSubdir(t *testing.T) {
	s := indexedStore(t, "Music/song.mp3", "Music/album/track.flac", "Music/album/deep/x.mp3")
	eq(t, itemNames(t, s, TypeMusic, ""), "media/Music/song.mp3", "media/Music/album/track.flac",
		"media/Music/album/deep/x.mp3")
}

func TestContents_ManyNonItemDirsCrossBatches(t *testing.T) {
	var files []string
	for i := 0; i < 1203; i++ { // > 2 batches of 500 with the folder itself
		files = append(files, fmt.Sprintf("Lib/d%04d/clip.mp4", i))
	}
	s := indexedStore(t, files...)
	got := itemNames(t, s, TypeMovies, "Lib")
	if len(got) != 1203 {
		t.Fatalf("got %d rows, want 1203", len(got))
	}
}

func plan(t *testing.T, s Store, q string, args ...any) string {
	t.Helper()
	rs, err := s.DB.Query(`EXPLAIN QUERY PLAN `+q, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	var out []string
	for rs.Next() {
		var a, b, c int
		var detail string
		if err := rs.Scan(&a, &b, &c, &detail); err != nil {
			t.Fatal(err)
		}
		out = append(out, detail)
	}
	return strings.Join(out, "; ")
}

func TestContents_ItemQueriesUseIndexes(t *testing.T) {
	s := fixture(t)
	where, args := subtreeWhere(Folder{"media", "Movies"})
	p := plan(t, s, itemDirsSQL(where), args...)
	for _, bad := range []string{"SCAN f", "SCAN m", "SCAN i"} {
		if strings.Contains(p, bad) {
			t.Fatalf("item dir plan has %q: %s", bad, p)
		}
	}
	if !strings.Contains(p, "SEARCH m USING INTEGER PRIMARY KEY") {
		t.Fatalf("main file join is not by primary key: %s", p)
	}
	lp := plan(t, s, looseSQL(3, "?"), "media", "a", "b", "c", "video")
	if !strings.Contains(lp, "files_parent") || strings.Contains(lp, "SCAN f") {
		t.Fatalf("loose plan: %s", lp)
	}
}
