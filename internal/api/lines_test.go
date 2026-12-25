package api

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/subsearch"
)

// readLines indexes everything there is to read, as the worker would.
func readLines(t *testing.T, deps Deps) {
	t.Helper()
	x := &subsearch.Indexer{DB: deps.Store.DB}
	s := newServer(deps)
	x.Plan, x.Read = s.linePlan, s.lineTracks
	for i := 0; ; i++ {
		if _, err := x.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(x.Left()) == 0 {
			return
		}
		if i > 100 {
			t.Fatal("not all read", x.Left())
		}
	}
}

func (c *client) lines(t *testing.T, q string, extra ...string) linesResponse {
	t.Helper()
	var out linesResponse
	p := "/api/lines?q=" + url.QueryEscape(q)
	for _, x := range extra {
		p += "&" + x
	}
	if code := c.json("GET", p, "", &out); code != 200 {
		t.Fatal(q, code)
	}
	return out
}

func srtOf(lines ...string) string {
	out := ""
	for i, l := range lines {
		out += fmt.Sprintf("%d\n00:00:%02d,000 --> 00:00:%02d,500\n%s\n\n", i+1, 10*(i+1)%60, 10*(i+1)%60, l)
	}
	return out
}

func TestLines_Sources(t *testing.T) {
	needFFmpeg(t)
	e := newEnv(t)
	c := e.login()
	e.add("A", "dir", 0, 1, false, "")
	e.add("A/Subs", "dir", 0, 1, false, "")
	e.add("B", "dir", 0, 1, false, "")
	movie := e.put("A/movie.mp4", "video", "x")
	e.put("A/movie.zh.srt", "subtitle", srtOf("今天的學習很開心", "窗外下著雨"))
	e.put("A/Subs/movie.ja.srt", "subtitle", srtOf("コーヒーを飲みたいな", "雨の音が聞こえる"))
	song := e.put("B/song.mp3", "audio", "x")
	e.put("B/song.lrc", "subtitle", "[00:05.00]Silver river flowing\n[00:09.00]under \"quiet\" stars\n")
	// One added by hand, one made from the sound.
	e.exec(`INSERT INTO subtitle_added(root,rel,name,format,charset,body,user_id,at) VALUES('media','B/song.mp3','mine.srt','srt','',?,1,1)`, []byte(srtOf("handwritten harbour")))
	e.exec(`INSERT INTO subtitle_added(root,rel,name,format,charset,body,user_id,at,heard) VALUES('media','B/song.mp3','From the sound.srt','srt','',?,1,1,1)`, []byte(srtOf("overheard lantern")))
	e.exec(`INSERT INTO subtitle_added(root,rel,name,format,charset,body,user_id,at) VALUES('media','B/song.mp3','plain.txt','txt','',?,1,1)`, []byte("untimed pelican"))
	// A stream taken out before.
	inside := e.put("B/talk.mkv", "video", "x")
	e.exec(`UPDATE files SET text_subs=1 WHERE id=?`, inside)
	os.MkdirAll(filepath.Join(e.gen.CacheDir, "subs"), 0o755)
	os.WriteFile(filepath.Join(e.gen.CacheDir, "subs", fmt.Sprintf("%d-1-2.vtt", inside)), []byte("WEBVTT\n\n00:00:03.000 --> 00:00:04.000\ncached meadow\n"), 0o644)
	readLines(t, e.deps)

	for q, want := range map[string]struct {
		file    int64
		startMs int64
		track   byte
	}{
		"学习":            {movie, 10000, 'f'}, // simplified finds traditional, two characters
		"窗外下着雨":         {movie, 20000, 'f'},
		"こーひー":          {movie, 10000, 'f'}, // hiragana finds katakana
		"雨":             {movie, 20000, 'f'}, // one character, and the last of a line
		"silver RIVER":  {song, 5000, 'f'},
		`"quiet" stars`: {song, 9000, 'f'},
		"river quiet":   {song, 5000, 'f'}, // in this line and the next
		"harbour":       {song, 10000, 'a'},
		"overheard":     {song, 10000, 'a'},
		"meadow":        {inside, 3000, 's'},
		"ow":            {song, 5000, 'f'},
	} {
		got := c.lines(t, q)
		found := false
		for _, h := range got.Results {
			found = found || h.Entry.ID == want.file && h.StartMs == want.startMs && h.Track[0] == want.track && len(h.Marks) > 0
		}
		if !found {
			t.Errorf("%q: %+v", q, got.Results)
		}
	}
	got := c.lines(t, "quiet")
	if h := got.Results[0]; h.Before != "Silver river flowing" || h.After != "" || h.Marks[0] != [2]int{7, 12} || got.Indexed != 3 || got.Left != 0 {
		t.Errorf("around: %+v", got)
	}
	for _, q := range []string{"pelican", `a" OR "b`, "NEAR(x y)", "*", "%", "_", `\`, "col:term", "-river", "''", "silver harbour"} {
		if got := c.lines(t, q); len(got.Results) != 0 {
			t.Errorf("%q found %+v", q, got.Results)
		}
	}
	if code := c.json("GET", "/api/lines?q=%20", "", nil); code != 400 {
		t.Error("empty", code)
	}
	if got := c.lines(t, "雨", "in=media/B"); len(got.Results) != 0 {
		t.Error("in another folder", got.Results)
	}
	if got := c.lines(t, "雨", "in=media/A"); got.Total != 2 {
		t.Error("in the folder", got)
	}
	// The user's own timing is followed.
	e.exec(`INSERT INTO subtitle_offsets(user_id,root,rel,track,ms) VALUES(1,'media','B/song.mp3','f:media/B/song.lrc',1500)`)
	if got := c.lines(t, "silver"); got.Results[0].StartMs != 6500 {
		t.Error("offset", got.Results)
	}

	// Changed, then removed.
	p := filepath.Join(e.media, "A", "movie.zh.srt")
	os.WriteFile(p, []byte(srtOf("completely rewritten")), 0o644)
	e.exec(`UPDATE files SET size=size+1, mtime=2 WHERE rel='A/movie.zh.srt'`)
	e.exec(`DELETE FROM subtitle_added WHERE heard=1`)
	readLines(t, e.deps)
	if a, b, d := c.lines(t, "学习"), c.lines(t, "rewritten"), c.lines(t, "overheard"); a.Total != 0 || b.Total != 1 || d.Total != 0 {
		t.Error("after a change", a, b, d)
	}
	e.exec(`DELETE FROM files WHERE rel IN ('A/movie.zh.srt','B/song.mp3')`)
	readLines(t, e.deps)
	if a, b := c.lines(t, "rewritten"), c.lines(t, "silver"); a.Total != 0 || b.Total != 0 {
		t.Error("after removal", a, b)
	}
	var orphans int
	e.db.QueryRow(`SELECT COUNT(*) FROM cue_fts WHERE rowid NOT IN (SELECT id FROM sub_cues)`).Scan(&orphans)
	if orphans != 0 {
		t.Error("words left behind", orphans)
	}
}

// The streams of a video that were never taken out are read from the video.
func TestLines_InsideAVideo(t *testing.T) {
	needFFmpeg(t)
	e := newEnv(t)
	c := e.login()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.srt"), []byte(srtOf("buried treasure")), 0o644)
	out := filepath.Join(e.media, "v.mkv")
	if b, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "color=s=64x64:d=15", "-i", filepath.Join(dir, "a.srt"),
		"-c:v", "mpeg4", "-c:s", "srt", out).CombinedOutput(); err != nil {
		t.Skip(string(b))
	}
	id := e.add("v.mkv", "video", 1, 1, false, "")
	e.exec(`UPDATE files SET text_subs=1 WHERE id=?`, id)
	readLines(t, e.deps)
	if got := c.lines(t, "treasure"); len(got.Results) != 1 || got.Results[0].Track != "s0" || got.Results[0].StartMs != 10000 {
		t.Fatalf("%+v", got)
	}
}

func TestLines_Limited(t *testing.T) {
	needFFmpeg(t)
	l := newLimited(t)
	for _, rel := range []string{"Both/Kids/Work/a.mp4", "Both/" + secret + "/" + secret + ".mp4"} {
		l.exec(`INSERT INTO subtitle_added(root,rel,name,format,charset,body,user_id,at) VALUES('media',?,'x.srt','srt','',?,1,1)`, rel, []byte(srtOf("shared words")))
	}
	l.exec(`DELETE FROM files WHERE kind='subtitle'`)
	readLines(t, l.deps)
	if got := l.admin.lines(t, "shared"); got.Total != 2 || got.Indexed != 2 {
		t.Fatalf("admin %+v", got)
	}
	for _, q := range []string{"shared", "sh"} {
		got := l.kid.lines(t, q)
		if got.Total != 1 || got.Indexed != 1 || got.Results[0].Entry.Path != "media/Both/Kids/Work/a.mp4" {
			t.Fatalf("kid %q %+v", q, got)
		}
	}
}

func needFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
}

// A removed added file is gone from the search at once.
func TestLines_Removed(t *testing.T) {
	needFFmpeg(t)
	e := newEnv(t)
	c := e.login()
	e.put("a.mp3", "audio", "x")
	e.exec(`INSERT INTO subtitle_added(id,root,rel,name,format,charset,body,user_id,at) VALUES(5,'media','a.mp3','x.srt','srt','',?,1,1),(6,'media','a.mp3','y.srt','srt','',?,1,1)`,
		[]byte(srtOf("first words")), []byte(srtOf("other words")))
	readLines(t, e.deps)
	if code := c.json("DELETE", "/api/subs/added/5", "", nil); code != 204 {
		t.Fatal(code)
	}
	var n int
	e.db.QueryRow(`SELECT COUNT(*) FROM sub_texts WHERE track='a5'`).Scan(&n)
	e.exec(`DELETE FROM subtitle_added WHERE id=6`) // gone another way
	if got := c.lines(t, "words"); n != 0 || len(got.Results) != 0 {
		t.Fatal(n, got.Results)
	}
}

// Taking too long is not the track's fault.
func TestLines_SlowVideo(t *testing.T) {
	needFFmpeg(t)
	e := newEnv(t)
	v := e.put("v.mkv", "video", "x")
	defer func(d time.Duration) { subExtractTime = d }(subExtractTime)
	subExtractTime = time.Nanosecond
	s := newServer(e.deps)
	row, _ := s.Store.Get(v)
	_, err := s.embeddedVTT(context.Background(), row, 0)
	if !errors.Is(err, errSubSlow) || badFile(err) {
		t.Fatal(err)
	}
}

// One folder with 5,000 songs and their lyrics is planned in one go through.
func TestLines_PlanSpeed(t *testing.T) {
	e := newEnv(t)
	tx, err := e.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := range 5000 {
		for _, f := range [][2]string{{"mp3", "audio"}, {"lrc", "subtitle"}} {
			name := fmt.Sprintf("%04d - a song with a long name.%s", i, f[0])
			if _, err := tx.Exec(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime,has_embedded_art) VALUES('media',?,'all',?,0,?,1,1,0)`, "all/"+name, name, f[1]); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	s := newServer(e.deps)
	start := time.Now()
	got, err := s.linePlan(context.Background())
	took := time.Since(start)
	t.Log("planned in", took)
	if err != nil || len(got) != 5000 || len(got[0].Sources) != 1 || took > 3*time.Second {
		t.Fatal(len(got), took, err)
	}
}
