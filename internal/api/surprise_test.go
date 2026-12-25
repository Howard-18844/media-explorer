package api

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/volumes"
)

// tree adds files (their kind by extension) and every folder above them.
func (e *env) tree(seen map[string]bool, root string, paths ...string) {
	e.t.Helper()
	for _, p := range paths {
		parts := strings.Split(p, "/")
		for i := range parts {
			rel := strings.Join(parts[:i+1], "/")
			if seen[root+"/"+rel] {
				continue
			}
			seen[root+"/"+rel] = true
			kind := "dir"
			if i == len(parts)-1 {
				kind = map[string]string{"mp3": "audio", "wav": "audio", "mp4": "video", "jpg": "image"}[rel[strings.LastIndexByte(rel, '.')+1:]]
			}
			e.addIn(root, rel, kind, 1, 1, false, "")
		}
	}
}

type surpriseOut struct {
	Entry *Entry
	Left  int
}

func (c *client) surprise(in string, seen []string) (surpriseOut, int) {
	b, _ := json.Marshal(map[string]any{"in": in, "seen": seen})
	var out surpriseOut
	code := c.decode("POST", "/api/surprise", string(b), &out)
	return out, code
}

// everything draws until nothing is unseen and returns the paths, sorted.
func (c *client) everything(t *testing.T, in string) []string {
	t.Helper()
	var seen []string
	for range 100 {
		out, code := c.surprise(in, seen)
		if code != 200 {
			t.Fatal(code)
		}
		if out.Entry == nil {
			return seen
		}
		if slices.Contains(seen, out.Entry.Path) {
			t.Fatal("twice", out.Entry.Path, seen)
		}
		seen = append(seen, out.Entry.Path)
		if out.Left == 0 {
			slices.Sort(seen)
			return seen
		}
	}
	t.Fatal("no end", seen)
	return nil
}

type oneOff struct{ listVols }

func (oneOff) Online(root, name string) bool { return name != "Away" }

func TestSurprise_Candidates(t *testing.T) {
	e := newDrivesEnv(t, oneOff{listVols{volumes.Volume{Root: "media", Online: true}}})
	c := e.login()
	seen := map[string]bool{}
	e.tree(seen, "media",
		"ASMR/W1/mp3/1.mp3", "ASMR/W1/wav/1.wav", "ASMR/intro.mp3", // a work, on a shelf with a file of its own
		"ASMR/Bad/1.mp3", "ASMR/W2/mp3/1.mp3",
		"Music/Album/1.mp3", "Music/Album/Bonus/2.mp3", "Music/Album/Extras/x.mp3",
		"Music/.hidden/1.mp3", "Music/Delete/1.mp3", "Music/Subs/1.mp3", "Music/Extras/1.mp3",
		"Films/a.mp4", "Films/b.mp4", "Films/cover.mp4", "Films/Box/c.mp4", "Films/Box/cover.jpg",
		"One/only.mp4", "Pictures/p.jpg")
	e.tree(seen, "drives", "Away/Set/1.mp3", "Here/Set/1.mp3")
	e.work("ASMR/W1", "RJ1", "One")
	e.work("ASMR/W2", "RJ2", "Two", "tag:Nope")
	e.work("ASMR/Bad", "RJ3", "Three", "tag:Nope")
	e.exec(`INSERT INTO blocked_tags(user_id,name) VALUES(1,'Nope')`)

	want := []string{"drives/Here/Set", "media/ASMR/W1", "media/ASMR/intro.mp3", "media/Films/Box", "media/Films/a.mp4", "media/Films/b.mp4", "media/Music/Album/1.mp3", "media/Music/Album/Bonus", "media/One"}
	if got := c.everything(t, ""); !slices.Equal(got, want) {
		t.Fatal(got)
	}
	// From a folder: it and what is below, the topmost first.
	for in, want := range map[string]string{
		"media/Films":              "[media/Films/Box media/Films/a.mp4 media/Films/b.mp4]",
		"media/Music":              "[media/Music/Album/1.mp3 media/Music/Album/Bonus]",
		"media/Music/Album/Bonus":  "[media/Music/Album/Bonus]",
		"media/ASMR/W1":            "[media/ASMR/W1]",
		"media/ASMR/W1/wav":        "[media/ASMR/W1/wav]",
		"media/Music/Delete":       "[]",
		"media/Pictures":           "[]",
		"drives/Away":              "[]",
		"media/ASMR/W2":            "[]",
		"media/Films/Box":          "[media/Films/Box]",
		"media/Music/Album/Extras": "[]",
	} {
		if got := fmt.Sprint(c.everything(t, in)); got != want {
			t.Error(in, got, want)
		}
	}
	for in, want := range map[string]int{"media/nowhere": 404, "media/One/only.mp4": 400, "../x": 400, "nothing": 404} {
		if _, code := c.surprise(in, nil); code != want {
			t.Error(in, code, want)
		}
	}
	// Home's folder filter holds only without a folder.
	if code, b := c.body("PUT", "/api/home/filter", `{"default":["media/Music"],"rows":{}}`); code != 204 {
		t.Fatal(code, b)
	}
	if got := fmt.Sprint(c.everything(t, "")); got != "[media/Music/Album/1.mp3 media/Music/Album/Bonus]" {
		t.Fatal(got)
	}
	if got := fmt.Sprint(c.everything(t, "media/One")); got != "[media/One]" {
		t.Fatal(got)
	}
}

// Only a work or an item folder takes in what is below it.
func TestSurprise_Shelves(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	e.tree(map[string]bool{}, "media",
		"Music/stray.mp3", "Music/A/1.mp3", "Music/B/1.mp3",
		"Item/main.mp3", "Item/cover.jpg", "Item/Sub/1.mp3",
		"Work/intro.mp3", "Work/mp3/1.mp3", "Work/wav/1.wav")
	e.work("Work", "RJ1", "One")
	e.exec(`INSERT INTO item_folders(dir_id,main_ids) SELECT id,'[]' FROM files WHERE rel='Item'`)
	for in, want := range map[string]string{
		"":            "[media/Item media/Music/A media/Music/B media/Music/stray.mp3 media/Work]",
		"media":       "[media/Item media/Music/A media/Music/B media/Music/stray.mp3 media/Work]",
		"media/Music": "[media/Music/A media/Music/B media/Music/stray.mp3]",
		"media/Work":  "[media/Work]",
	} {
		if got := fmt.Sprint(c.everything(t, in)); got != want {
			t.Error(in, got, want)
		}
	}
}

// The list of everything is kept a while; what is gone or blocked since is not offered.
func TestSurprise_Kept(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	seen := map[string]bool{}
	e.tree(seen, "media", "A/1.mp3", "B/1.mp3")
	if got := fmt.Sprint(c.everything(t, "")); got != "[media/A media/B]" {
		t.Fatal(got)
	}
	e.tree(seen, "media", "C/1.mp3")
	if got := fmt.Sprint(c.everything(t, "")); got != "[media/A media/B]" {
		t.Fatal("not kept", got)
	}
	e.exec(`INSERT INTO tags(id,name) VALUES(1,'no')`)
	e.exec(`INSERT INTO file_tags(root,rel,tag_id) VALUES('media','A',1)`)
	e.exec(`INSERT INTO blocked_tags(user_id,name) VALUES(1,'no')`)
	if got := fmt.Sprint(c.everything(t, "")); got != "[media/B]" {
		t.Fatal(got)
	}
	e.exec(`DELETE FROM files WHERE rel IN ('B','B/1.mp3')`)
	if got := fmt.Sprint(c.everything(t, "")); got != "[media/C]" {
		t.Fatal(got)
	}
}

func TestSurprise_SeenAndWeight(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	e.tree(map[string]bool{}, "media", "A/1.mp3", "B/1.mp3", "C/1.mp3")
	old := surpriseIntn
	t.Cleanup(func() { surpriseIntn = old })
	var total, draw int
	surpriseIntn = func(n int) int { total = n; return min(draw, n-1) }
	pick := func(seen ...string) (string, int) {
		out, code := c.surprise("", seen)
		if code != 200 || out.Entry == nil {
			t.Fatal(code, out)
		}
		return out.Entry.Path, out.Left
	}
	if p, left := pick(); p != "media/A" || left != 2 || total != 9 {
		t.Fatal(p, left, total)
	}
	// A was played yesterday, B long ago: A has one chance, the others three.
	now := time.Now()
	e.exec(`INSERT INTO play_history(user_id,root,rel,played_at) VALUES(1,'media','A/1.mp3',?),(1,'media','B/1.mp3',?)`,
		now.Add(-24*time.Hour).UnixMilli(), now.Add(-40*24*time.Hour).UnixMilli())
	draw = 1
	if p, _ := pick(); p != "media/B" || total != 7 {
		t.Fatal(p, total)
	}
	draw = 0
	if p, left := pick("media/A", "media/C"); p != "media/B" || left != 0 {
		t.Fatal(p, left)
	}
	// All seen: from the start, without the one just shown.
	if p, left := pick("media/B", "media/C", "media/A"); p != "media/B" || left != 1 {
		t.Fatal(p, left)
	}
}

func TestSurprise_Limited(t *testing.T) {
	l := newLimited(t)
	if got := fmt.Sprint(l.kid.everything(t, "")); got != "[media/Both/Kids/Work]" {
		t.Fatal(got)
	}
}

func TestSurprise_Fast(t *testing.T) {
	if testing.Short() {
		t.Skip("big library")
	}
	e := newEnv(t)
	c := e.login()
	e.bigLibrary()
	var best time.Duration
	for range 3 {
		at := time.Now()
		out, code := c.surprise("", nil)
		d := time.Since(at)
		if code != 200 || out.Entry == nil || out.Left != 6999 {
			t.Fatal(code, out)
		}
		if best == 0 || d < best {
			best = d
		}
	}
	t.Log("surprise over the big library:", best)
	// Generous: other tests run beside it.
	if best > 10*time.Second {
		t.Error("too slow", best)
	}
}
