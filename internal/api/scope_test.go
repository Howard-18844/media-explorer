package api

import (
	"bufio"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/probe"
	"github.com/davidho/media-explorer/internal/volumes"
)

// secret is in every name a limited account must not get to see.
const secret = "Zsecret"

type limitedLib struct {
	*env
	admin, kid *client
	kidID      int64
	seen, hid  int64 // a video each
}

// newLimited has the folder Kids, which the account kid may see, and names
// with secret beside it, below the folder both are in, and on another drive.
func newLimited(t *testing.T) *limitedLib {
	e := newDrivesEnv(t, listVols{{Root: "media", Online: true}, {Root: "drives", Name: secret + "drive", Rel: secret + "drive", Online: true}})
	l := &limitedLib{env: e, admin: e.login()}
	for _, d := range []string{"Both", "Both/Kids", "Both/Kids/Work", "Both/" + secret, secret, secret + "/W"} {
		e.add(d, "dir", 0, 1, false, "")
		os.MkdirAll(filepath.Join(e.media, d), 0o755)
	}
	e.addIn("drives", secret+"drive", "dir", 0, 1, false, "")
	e.addIn("drives", secret+"drive/x.mp4", "video", 5, 1, false, "")
	l.seen = e.diskFile("Both/Kids/Work/a.mp4", "video")
	e.diskFile("Both/Kids/Work/a.srt", "subtitle")
	l.hid = e.diskFile("Both/"+secret+"/"+secret+".mp4", "video")
	for _, f := range [][2]string{{"Both/" + secret + ".jpg", "image"}, {"Both/folder.jpg", "image"}, {secret + "/W/" + secret + ".mp3", "audio"},
		{secret + "/W/" + secret + ".srt", "subtitle"}, {secret + ".txt", "other"}, {secret + ".mp4", "video"}} {
		e.diskFile(f[0], f[1])
	}
	e.work("Both/Kids/Work", "RJ01000001", "Fine", "tag:Common", "actor:Someone", "maker:Circle")
	e.work(secret+"/W", "RJ01000002", secret+"title", "tag:"+secret+"tag", "actor:"+secret+"cv", "actor:Someone", "maker:Circle", "series:"+secret+"series", "tag:Common")
	e.work("Both/"+secret, "RJ01000003", secret+"title2", "tag:Common", "maker:Circle")
	var lib struct{ ID int64 }
	if c := l.admin.decode("POST", "/api/libraries", `{"name":"`+secret+`lib","type":"movies","icon":"","folders":["media/`+secret+`"]}`, &lib); c > 201 {
		t.Fatal(c)
	}
	if c := l.admin.decode("POST", "/api/libraries", `{"name":"Mixed","type":"movies","icon":"","folders":["media/`+secret+`","media/Both"]}`, nil); c > 201 {
		t.Fatal(c)
	}
	e.exec(`INSERT INTO series(id,name,created_at) VALUES(1,?,1),(2,'Mix',1)`, secret+"set")
	e.exec(`INSERT INTO series_folders(series_id,root,rel,position) VALUES(1,'media',?,0),(2,'media',?,0),(2,'media','Both/Kids/Work',1)`, secret+"/W", secret+"/W")
	e.exec(`INSERT INTO tags(id,name) VALUES(1,?),(2,'mine')`, secret+"own")
	e.exec(`INSERT INTO file_tags(root,rel,tag_id) VALUES('media',?,1),('media','Both/Kids/Work/a.mp4',2)`, secret+".mp4")
	e.exec(`INSERT INTO ranking(period,pos,code,title,circle) SELECT 'week',1,'RJ01000002','T','C'`)
	var a account
	if c := l.admin.decode("POST", "/api/users", `{"username":"kid","password":"password123","isAdmin":false,"limited":true,"folders":["media/Both/Kids"]}`, &a); c != 200 || !a.Limited || len(a.Folders) != 1 {
		t.Fatal(c, a)
	}
	l.kidID = a.ID
	// It once saw everything, and has marks on what is hidden now.
	for _, rel := range []string{secret + ".mp4", "Both/" + secret + "/" + secret + ".mp4", "Both/Kids/Work/a.mp4", secret + "/W/" + secret + ".mp3"} {
		e.exec(`INSERT INTO watch_progress(user_id,root,rel,position_ms,duration_ms,updated_at) VALUES(?,'media',?,5000,90000,1)`, a.ID, rel)
		e.exec(`INSERT INTO play_history(user_id,root,rel,played_at,plays) VALUES(?,'media',?,1,1)`, a.ID, rel)
		e.exec(`INSERT INTO favorites(user_id,root,rel,added_at) VALUES(?,'media',?,1)`, a.ID, rel)
	}
	e.exec(`INSERT INTO favorites(user_id,root,rel,added_at) VALUES(?,'media',?,1),(?,'media','Both/Kids/Work',1)`, a.ID, secret+"/W", a.ID)
	e.exec(`INSERT INTO bookmarks(id,user_id,root,rel,at_ms,created_at) VALUES(7,?,'media',?,1,1)`, a.ID, secret+".mp4")
	e.exec(`INSERT INTO playlists(id,user_id,name,updated_at) VALUES(5,?,'mine',1)`, a.ID)
	e.exec(`INSERT INTO playlist_items(playlist_id,root,rel,pos) VALUES(5,'media',?,1),(5,'media','Both/Kids/Work/a.mp4',2)`, secret+".mp4")
	e.exec(`INSERT INTO playlists(id,user_id,name,updated_at,rule) VALUES(6,?,'smart',1,'{"search":{"q":"mp"},"limit":50}')`, a.ID)
	l.kid = l.signIn()
	return l
}

func (l *limitedLib) signIn() *client {
	c := l.anon()
	var out struct{ CSRF string }
	if code := c.json("POST", "/api/login", `{"username":"kid","password":"password123"}`, &out); code != 200 {
		l.t.Fatal(code)
	}
	c.csrf = out.CSRF
	return c
}

type listVols []volumes.Volume

func (f listVols) List() []volumes.Volume        { return f }
func (f listVols) Online(root, name string) bool { return true }

// apiRoutes reads the routes from the source: those for everybody signed in.
func apiRoutes(t *testing.T) []string {
	files, _ := filepath.Glob("*.go")
	re := regexp.MustCompile(`(?m)\.Handle(Func)?\("((?:GET|POST|PUT|DELETE) /api/[^"]*)", (.*)$`)
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			if strings.HasPrefix(m[3], "admin(") || strings.Contains(m[3], "adminOnly(") || strings.Contains(m[3], "RequireAdmin(") {
				continue
			}
			out = append(out, m[2])
		}
	}
	if len(out) < 80 {
		t.Fatal("routes not found", len(out))
	}
	return out
}

type try struct {
	path, body string
	code       int // wanted; 0: any
}

// Every route is asked about hidden things; none may answer with one.
func TestLimited_EveryRoute(t *testing.T) {
	l := newLimited(t)
	h := fmt.Sprint(l.hid)
	hp := "media/Both/" + secret + "/" + secret + ".mp4" // a hidden file
	hd := "media/" + secret + "/W"                       // a hidden folder
	id := func(p string) []try { return []try{{p + h, "", 404}} }
	at := func(p string) []try {
		return []try{{p + hp, "", 404}, {p + hd, "", 404}, {p + "drives/" + secret + "drive", "", 404}, {p + "media/Both/Kids/Work", "", 0}, {p + "media/Both", "", 0}}
	}
	free := []try{} // nothing about the library in it
	tries := map[string][]try{
		"GET /api/setup": {{"/api/setup", "", 200}}, "POST /api/setup": free, "POST /api/login": free, "POST /api/logout": free, "PUT /api/me/password": free,
		"POST /api/me/otp/start": free, "POST /api/me/otp/confirm": free, "POST /api/me/otp/off": free, "POST /api/me/otp/codes": free,
		"GET /api/open/{token}/{name}": {{"/api/open/x/y", "", 404}}, "GET /api/zip/{token}/{name}": {{"/api/zip/x/y", "", 404}},
		"GET /api/health": {{"/api/health", "", 200}}, "GET /api/me": {{"/api/me", "", 200}}, "POST /api/active": {{"/api/active", "", 204}},
		"GET /api/roots": {{"/api/roots", "", 200}}, "GET /api/tree": append(at("/api/tree?path="), try{"/api/tree", "", 200}, try{"/api/tree?path=media", "", 200}),
		"GET /api/ls":       append(at("/api/ls?path="), try{"/api/ls?path=media", "", 200}, try{"/api/ls?path=media&below=1", "", 200}),
		"GET /api/settings": {{"/api/settings", "", 200}}, "PUT /api/settings": free,
		"POST /api/zip":             {{"/api/zip", `{"paths":["` + hp + `"]}`, 404}, {"/api/zip", `{"paths":["` + hd + `"]}`, 404}, {"/api/zip", `{"paths":["media/Both"]}`, 200}},
		"GET /api/zip":              {{"/api/zip?path=" + hd, "", 404}, {"/api/zip?path=media/Both", "", 200}},
		"GET /api/offline/manifest": at("/api/offline/manifest?path="),
		"GET /api/cover/{name}":     free, // named after its bytes
		"GET /api/covers":           at("/api/covers?path="), "GET /api/covers/frame": free, "GET /api/covers/frame/best": free, "GET /api/covers/dlsite": at("/api/covers/dlsite?path="), "GET /api/covers/sample": {{"/api/covers/sample?code=RJ01000002", "", 0}},
		"GET /api/text": at("/api/text?path="), "GET /api/files/below": append(at("/api/files/below?path="), try{"/api/files/below?path=media", "", 200}),
		"GET /api/ahead":   {{"/api/ahead", "", 0}},
		"GET /api/helpers": {{"/api/helpers", "", 0}}, "GET /api/helpers/file/{id}": id("/api/helpers/file/"),
		"GET /api/home": {{"/api/home", "", 200}}, "GET /api/home/filter": {{"/api/home/filter", "", 200}}, "PUT /api/home/filter": free,
		"GET /api/home/folders": {{"/api/home/folders?q=" + secret, "", 200}, {"/api/home/folders?q=", "", 0}}, "GET /api/trending": {{"/api/trending", "", 0}},
		"GET /api/libraries": {{"/api/libraries", "", 200}}, "GET /api/volumes": {{"/api/volumes", "", 200}},
		"GET /api/libraries/{id}/items": {{"/api/libraries/1/items", "", 404}, {"/api/libraries/2/items?view=items", "", 200}, {"/api/libraries/2/items?view=files", "", 200}, {"/api/libraries/2/items?view=folders", "", 200}},
		"GET /api/playlists":            {{"/api/playlists", "", 200}}, "POST /api/playlists": {{"/api/playlists", `{"name":"n","paths":["` + hp + `"]}`, 0}, {"/api/playlists", `{"name":"n","rule":{"search":{"q":"mp","in":"` + hd + `"},"limit":5}}`, 400}},
		"GET /api/playlists/{id}": {{"/api/playlists/5", "", 200}, {"/api/playlists/6", "", 200}}, "PUT /api/playlists/{id}": free, "DELETE /api/playlists/{id}": free,
		"POST /api/playlists/{id}/items": {{"/api/playlists/5/items", `{"paths":["` + hd + `"]}`, 404}, {"/api/playlists/5/items", `{"paths":["media/Both"]}`, 0}},
		"PUT /api/rating":                {{"/api/rating", `{"path":"` + hp + `","stars":3}`, 404}},
		"GET /api/bookmarks":             append(at("/api/bookmarks?path="), try{"/api/bookmarks", "", 200}, try{"/api/bookmarks?path=media", "", 200}),
		"POST /api/bookmarks":            {{"/api/bookmarks", `{"path":"` + hp + `","atMs":1}`, 404}},
		"PUT /api/bookmarks/{id}":        {{"/api/bookmarks/7", `{"note":"n"}`, 404}}, "DELETE /api/bookmarks/{id}": {{"/api/bookmarks/7", "", 404}},
		"GET /api/history": {{"/api/history", "", 200}}, "DELETE /api/history": free,
		"GET /api/stats":     {{"/api/stats?range=all", "", 200}, {"/api/stats?range=week&zone=480", "", 200}},
		"PUT /api/watched":   {{"/api/watched", `{"paths":["` + hp + `"],"watched":true}`, 404}},
		"PUT /api/favorite":  {{"/api/favorite", `{"paths":["` + hp + `"],"favorite":true}`, 404}},
		"GET /api/favorites": {{"/api/favorites", "", 200}},
		"GET /api/file/{id}": id("/api/file/"), "POST /api/ticket/{id}": id("/api/ticket/"), "POST /api/warm/{id}": id("/api/warm/"), "GET /api/thumb/{id}": id("/api/thumb/"),
		"GET /api/art/{id}": id("/api/art/"), "GET /api/sprite/{id}": id("/api/sprite/"), "GET /api/preview/{id}": id("/api/preview/"), "GET /api/seek/{id}": id("/api/seek/"),
		"GET /api/events": free, // TestLimited_Events
		"POST /api/pick":  {{"/api/pick", `{}`, 0}, {"/api/pick", `{"answers":[]}`, 0}}, "POST /api/pick/feedback": free,
		"GET /api/pieces/{id}": {{"/api/pieces/" + h + "?at=0", "", 404}}, "GET /api/pieces/{id}/{part}": {{"/api/pieces/" + h + "/list.m3u8", "", 404}}, "POST /api/pieces/leave": free,
		"POST /api/surprise": {{"/api/surprise", `{}`, 200}, {"/api/surprise", `{"in":"media"}`, 200}, {"/api/surprise", `{"in":"media/Both"}`, 200}, {"/api/surprise", `{"in":"` + hd + `"}`, 404}, {"/api/surprise", `{"in":"drives/` + secret + `drive"}`, 404}},
		"GET /api/schedule":  {{"/api/schedule", "", 200}},
		"GET /api/searches":  {{"/api/searches", "", 200}}, "PUT /api/searches": free, "DELETE /api/searches/{id}": free, "GET /api/blocked": {{"/api/blocked", "", 200}}, "PUT /api/blocked": free,
		"POST /api/adult":       {{"/api/adult", `{"ids":[` + h + `],"paths":["` + hd + `"]}`, 0}},
		"POST /api/lengths":     {{"/api/lengths", `{"ids":[1,5]}`, 200}},
		"GET /api/series":       {{"/api/series", "", 0}, {"/api/series?path=" + hd, "", 404}, {"/api/series?path=media/Both", "", 0}},
		"GET /api/series/{id}":  {{"/api/series/1", "", 404}, {"/api/series/2", "", 200}},
		"GET /api/work/guesses": free /* needs a service; it looks the path up first */, "POST /api/translate": free, "GET /api/sound": {{"/api/sound", "", 200}}, "PUT /api/sound": free,
		"GET /api/loudness":  at("/api/loudness?path="),
		"GET /api/silences":  at("/api/silences?path="),
		"POST /api/subs/add": {{"/api/subs/add?path=" + hp + "&name=a.srt", "1\n00:00:01,000 --> 00:00:02,000\nx\n", 0}}, "DELETE /api/subs/added/{id}": {{"/api/subs/added/9", "", 404}},
		"GET /api/subs/matches": at("/api/subs/matches?path="), "PUT /api/subs/offset": {{"/api/subs/offset", `{"path":"` + hp + `","track":"0","ms":5}`, 0}},
		// Without q nothing is sent; id 0 is refused before anything is.
		"GET /api/subs/online": at("/api/subs/online?path="), "POST /api/subs/online": {{"/api/subs/online", `{"path":"` + hp + `","id":0}`, 404}},
		"GET /api/subs/hear": at("/api/subs/hear?path="), "DELETE /api/subs/hear": {{"/api/subs/hear?path=" + hp, "", 404}, {"/api/subs/hear?path=" + hd, "", 404}},
		"POST /api/subs/hear":       {{"/api/subs/hear", `{"path":"` + hp + `","lang":"ja"}`, 404}, {"/api/subs/hear", `{"path":"` + hd + `","lang":"ja"}`, 404}},
		"GET /api/subs/translation": at("/api/subs/translation?lang=zh-hant&path="), "POST /api/subs/translation": {{"/api/subs/translation", `{"path":"` + hp + `","lang":"zh-hant"}`, 0}},
		"GET /api/subtitles/{id}": append(id("/api/subtitles/"), try{fmt.Sprintf("/api/subtitles/%d", l.seen), "", 200}), "GET /api/subtitle/{id}": id("/api/subtitle/"),
		"PUT /api/progress": {{"/api/progress", `{"path":"` + hp + `","positionMs":1,"durationMs":2}`, 404}},
		"GET /api/continue": {{"/api/continue", "", 200}}, "GET /api/tags": {{"/api/tags", "", 200}}, "GET /api/tags/names": {{"/api/tags/names", "", 200}},
		"GET /api/lines":  {{"/api/lines?q=" + secret, "", 200}, {"/api/lines?q=mp", "", 200}, {"/api/lines?q=mp&in=" + hd, "", 404}},
		"GET /api/search": {{"/api/search?q=" + secret, "", 200}, {"/api/search?q=RJ0100000", "", 200}, {"/api/search?q=mp", "", 200}, {"/api/search?q=&tags=Common", "", 0}, {"/api/search?q=mp&in=" + hd, "", 0}, {"/api/search?q=&subs=1", "", 0}},
		"GET /api/folder": at("/api/folder?path="), "GET /api/play/{id}": append(id("/api/play/"), try{fmt.Sprintf("/api/play/%d", l.seen), "", 200}), "GET /api/remux/{id}": append(id("/api/remux/"), try{"/api/remux/" + h + "?audio=1", "", 404}),
		"GET /api/transcode/{id}": append(id("/api/transcode/"), try{"/api/transcode/" + h + "?audio=1", "", 404}), "GET /api/keyframe/{id}": id("/api/keyframe/"),
		"GET /api/work": at("/api/work?path="), "GET /api/work/similar": at("/api/work/similar?path="),
		"GET /api/terms": {{"/api/terms", "", 200}}, "GET /api/work/find": free, "GET /api/work/cover": free, "GET /api/chars": free,
		"GET /api/metadata": {{"/api/metadata", "", 200}},
		"GET /api/follows":  {{"/api/follows", "", 200}}, "GET /api/releases": {{"/api/releases", "", 200}},
		"PUT /api/follows": {{"/api/follows", `{"kind":"actor","name":"` + secret + `cv","on":true}`, 404}, {"/api/follows", `{"kind":"actor","name":"Someone","on":true}`, 204}},
	}
	other := l.user("free") // sees everything: the same requests do find it
	found := 0
	for _, route := range apiRoutes(t) {
		list, ok := tries[route]
		if !ok {
			t.Errorf("%s: say here how a limited account could reach something hidden with it", route)
		}
		method, _, _ := strings.Cut(route, " ")
		for _, x := range list {
			code, body := l.kid.body(method, x.path, x.body)
			if strings.Contains(body, secret) || strings.Contains(body, "RJ01000002") && !strings.Contains(x.path, "trending") || strings.Contains(body, "RJ01000003") {
				t.Errorf("%s %s shows what is hidden: %d %.600s", method, x.path, code, body)
			}
			if x.code != 0 && code != x.code {
				t.Errorf("%s %s: %d, want %d: %.200s", method, x.path, code, x.code, body)
			}
			if method == "GET" {
				if _, b := other.body(method, x.path, ""); strings.Contains(b, secret) {
					found++
				}
			}
		}
	}
	t.Log("requests that show it to others:", found)
	if found < 25 {
		t.Error("the test looks for nothing", found)
	}
}

// What it may see works, with numbers of only that.
func TestLimited_SeesItsOwn(t *testing.T) {
	l := newLimited(t)
	out, code := l.kid.ls("path=media")
	if code != 200 || fmt.Sprint(names(out.Entries)) != "[Both]" {
		t.Fatal(code, names(out.Entries))
	}
	if out, _ = l.kid.ls("path=media/Both"); fmt.Sprint(names(out.Entries)) != "[Kids]" {
		t.Fatal(names(out.Entries))
	}
	if code, b := l.kid.body("GET", fmt.Sprintf("/api/file/%d", l.seen), ""); code != 200 || b != "x" {
		t.Fatal(code, b)
	}
	if code, _ := l.kid.body("PUT", "/api/progress", `{"path":"media/Both/Kids/Work/a.mp4","positionMs":20000,"durationMs":90000}`); code >= 300 {
		t.Fatal(code)
	}
	if code, _ := l.kid.body("PUT", "/api/favorite", `{"paths":["media/Both/Kids/Work/a.mp4"],"favorite":true}`); code >= 300 {
		t.Fatal(code)
	}
	if code, b := l.kid.body("GET", "/api/search?q=a", ""); code != 200 || !strings.Contains(b, "Both/Kids/Work/a.mp4") {
		t.Fatal(code, b)
	}
	if _, b := l.kid.body("GET", "/api/roots", ""); strings.Contains(b, "drives") {
		t.Fatal(b)
	}
	if _, b := l.kid.body("GET", "/api/playlists", ""); !strings.Contains(b, `"count":1`) {
		t.Fatal(b)
	}
	for _, rel := range []string{"Both/Kids/Work/a.mp4", "Both/" + secret + "/" + secret + ".mp4"} {
		l.exec(`INSERT INTO subtitle_tasks(root,rel,track,lang,state,at) VALUES('media',?,'','en','waiting',1)`, rel)
	}
	if _, b := l.kid.body("GET", "/api/subs/translation?path=media/Both&lang=en", ""); !strings.Contains(b, `"total":1`) {
		t.Fatal(b)
	}
	if code, _ := l.kid.body("PUT", "/api/work", `{"path":"media/Both/Kids/Work","code":""}`); code != 403 {
		t.Fatal(code)
	}
}

func TestLimited_Changes(t *testing.T) {
	l := newLimited(t)
	set := func(body string, want int) {
		t.Helper()
		if c, b := l.admin.body("PUT", fmt.Sprintf("/api/users/%d/folders", l.kidID), body); c != want {
			t.Fatal(c, b)
		}
	}
	list := func() string {
		out, _ := l.kid.ls("path=media")
		return fmt.Sprint(names(out.Entries))
	}
	var link struct{ URL string }
	l.kid.json("POST", fmt.Sprintf("/api/ticket/%d", l.seen), "", &link)
	if c, _ := l.anon().body("GET", link.URL, ""); c != 200 {
		t.Fatal(c)
	}
	var zip struct{ URL string }
	l.kid.json("POST", "/api/zip", `{"paths":["media/Both"]}`, &zip)
	if c, b := l.anon().body("GET", zip.URL, ""); c != 200 || strings.Contains(b, secret) || !strings.Contains(b, "a.mp4") {
		t.Fatal(c)
	}

	// Others can't change it, and nonsense is refused.
	if c, _ := l.kid.body("PUT", fmt.Sprintf("/api/users/%d/folders", l.kidID), `{"limited":false}`); c != 403 {
		t.Fatal(c)
	}
	for _, b := range []string{`{"limited":true,"folders":[]}`, `{"limited":true,"folders":["media/none"]}`, `{"limited":true,"folders":["media/../media"]}`,
		`{"limited":true,"folders":["media/` + secret + `.mp4"]}`, `{"limited":true,"folders":[""]}`} {
		set(b, 400)
	}
	if c, _ := l.admin.body("PUT", "/api/users/1/folders", `{"limited":true,"folders":["media"]}`); c != 409 {
		t.Fatal(c)
	}
	if c, _ := l.admin.body("PUT", "/api/users/99/folders", `{"limited":false}`); c != 404 {
		t.Fatal(c)
	}

	set(`{"limited":true,"folders":["media/`+secret+`"]}`, 204)
	if got := list(); got != "["+secret+"]" {
		t.Fatal(got)
	}
	for _, u := range []string{link.URL, zip.URL} {
		if c, _ := l.anon().body("GET", u, ""); c != 404 {
			t.Fatal("a link outlived the limit", c)
		}
	}
	set(`{"limited":true,"folders":["drives","media/`+secret+`"]}`, 204)
	if _, b := l.kid.body("GET", "/api/volumes", ""); !strings.Contains(b, secret+"drive") {
		t.Fatal(b)
	}

	// The last folder goes: nothing is left, not everything.
	l.exec(`DELETE FROM account_folders WHERE user_id=?`, l.kidID)
	if out, c := l.kid.ls("path=media"); c != 404 || len(out.Entries) > 0 {
		t.Fatal(c, out)
	}
	for _, p := range []string{"/api/search?q=a", "/api/home", "/api/terms", "/api/libraries", "/api/volumes", "/api/roots"} {
		if c, b := l.kid.body("GET", p, ""); c != 200 || strings.Contains(b, "media") {
			t.Error(p, c, b)
		}
	}
	set(`{"limited":false}`, 204)
	if got := list(); !strings.Contains(got, "Both") || !strings.Contains(got, secret) {
		t.Fatal(got)
	}
	if c, _ := l.admin.body("DELETE", fmt.Sprintf("/api/users/%d", l.kidID), ""); c != 204 {
		t.Fatal(c)
	}
}

func TestLimited_Events(t *testing.T) {
	l := newLimited(t)
	read := func() (<-chan string, func()) {
		req, _ := http.NewRequest("GET", l.srv.URL+"/api/events", nil)
		resp, err := l.kid.hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		out := make(chan string, 20)
		go func() {
			defer close(out)
			for sc := bufio.NewScanner(resp.Body); sc.Scan(); {
				if d, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
					out <- d
				}
			}
		}()
		return out, func() { resp.Body.Close() }
	}
	ch, end := read()
	defer end()
	l.bus.Publish(events.Event{Type: "dir", Data: "media/" + secret})
	l.bus.Publish(events.Event{Type: "volume", Data: volumes.Volume{Root: "drives", Name: secret + "drive", Rel: secret + "drive"}})
	l.bus.Publish(events.Event{Type: "dir", Data: "media/Both/Kids"})
	if got := <-ch; got != `"media/Both/Kids"` {
		t.Fatal(got)
	}
	l.exec(`UPDATE account_folders SET rel='Both/Kids/Work'`)
	if c, _ := l.admin.body("PUT", fmt.Sprintf("/api/users/%d/folders", l.kidID), `{"limited":true,"folders":["media/Both/Kids"]}`); c != 204 {
		t.Fatal(c)
	}
	l.bus.Publish(events.Event{Type: "dir", Data: "media/Both/Kids"})
	select {
	case got, open := <-ch:
		if open {
			t.Fatal("still the old connection", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the connection stays with its old limits")
	}
}

func TestLimited_ProbeIsKept(t *testing.T) {
	l := newLimited(t)
	s := newServer(l.deps)
	t.Cleanup(s.closeScopes)
	u, err := s.Auth.User(l.kidID)
	if err != nil {
		t.Fatal(err)
	}
	k, _, err := s.forUser(u)
	if err != nil || k == s {
		t.Fatal(err)
	}
	if k.shared != s.shared || k.remuxSem == nil || k.remuxSem != s.remuxSem {
		t.Fatal("limits on what runs at once must be shared")
	}
	row := l.row(l.seen)
	if err := k.whole.SetProbe(row.ID, probeResult, row.MTime); err != nil {
		t.Fatal(err)
	}
	if got, err := k.Store.Get(row.ID); err != nil || got.DurationMs != probeResult.DurationMs {
		t.Fatal(got, err)
	}
	if !slices.Equal(k.Roots.List(), s.Roots.List()[:1]) {
		t.Fatal(k.Roots.List())
	}
}

var probeResult = probe.Result{DurationMs: 1234}
