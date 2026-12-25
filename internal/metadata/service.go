package metadata

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/fold"
	"github.com/davidho/media-explorer/internal/idle"
	"github.com/davidho/media-explorer/internal/media"
)

const (
	retryNone = 30 * 24 * time.Hour // a name without a match is tried again after this
	details   = 3                   // raised when more is kept of a DLsite work, so the ones saved before are looked up again
	maxDepth  = 3                   // folders below an ASMR folder that may be named after a work
	firstWait = time.Minute         // after the site refused; doubles up to maxWait
	maxWait   = 6 * time.Hour
	rescanGap = 30 * time.Second // a burst of folder events causes one search for new names
)

// Service fills the works tables in the background.
type Service struct {
	DB  *sql.DB
	C   *Client
	Bus *events.Bus
	// ASMRNames and JAVNames are lower-case words; a folder whose name
	// contains one says what is below it.
	ASMRNames, JAVNames []string
	// Resting reports a folder on a resting drive, whose picture is not read
	// now; nil: none does.
	Resting             func(root, rel string) bool
	// Reading marks our own read of a folder's picture, so it does not count
	// as use of the drive; call what it returns when done. nil: no mark.
	Reading             func(root, rel string) (done func())
	Idle                *idle.Gate // lookups wait until nobody uses the app; nil: they never wait
	// Readers read what a folder's picture says, in turn; Pages finds pages
	// showing it (nil: none). Both are asked only when the name found nothing.
	Readers []CoverReader
	Pages   PageFinder
	// ReadFile reads a file of the index; nil: pictures are not used.
	ReadFile func(root, rel string) ([]byte, error)
	// Translate turns titles into traditional Chinese, for JAV, whose shops have
	// none; ErrNoTranslator: not set up. nil: JAV keeps its Japanese titles.
	Translate func(ctx context.Context, titles []string) ([]string, error)
	// Then is more to do once the lookups are done (the covers); nil: nothing.
	Then func(ctx context.Context) error

	mu       sync.Mutex
	untitled chan struct{} // a JAV work without a Chinese title was stored
	wake     chan struct{}
	followed chan struct{} // a name was followed: ask for it soon
	// releasesNotBefore rests the asking for new works after a refusal; only
	// that goroutine uses it.
	releasesNotBefore time.Time
	pictures map[string]chan struct{} // pictures being searched with now
	waiting  int
	lastErr  string
	// titles remembers what each title search gave (nil: no match) since the
	// start, so folders of the same name ask once. Only Run's goroutine uses it.
	titles map[string]titleHit
	// tagless are the works already asked for the Chinese names of their tags.
	// Only Run's goroutine uses it.
	tagless map[string]bool
}

// titleHit is what a title search gave (w nil: no match), and when.
type titleHit struct {
	w  *Work
	at time.Time
}

// maxFails is how many lookups in a row a site may refuse before it is left
// alone until the next pass. One name it chokes on does not stop the rest.
const maxFails = 3

// Status is the state shown in the settings.
type Status struct {
	On       bool   `json:"on"`
	Found    int    `json:"found"`
	None     int    `json:"none"`
	Waiting  int    `json:"waiting"`
	Proxy    bool   `json:"proxy"`
	MetaTube bool   `json:"metaTube"` // it answered when last asked
	WhenIdle bool   `json:"whenIdle"` // the rest is looked up while nobody uses the app
	Error    string `json:"error,omitempty"`
}

// Status counts what has been looked up.
func (s *Service) Status() (Status, error) {
	st := Status{On: true, Proxy: s.C.Proxy() != nil, WhenIdle: s.Idle != nil}
	err := s.DB.QueryRow(`SELECT COUNT(CASE state WHEN 'ok' THEN 1 END), COUNT(CASE state WHEN 'none' THEN 1 END) FROM works`).Scan(&st.Found, &st.None)
	st.MetaTube = s.C.tubeSeen()
	s.mu.Lock()
	st.Waiting, st.Error = s.waiting, s.lastErr
	s.mu.Unlock()
	return st, err
}

type target struct {
	root, rel, name string
	isDir           bool
	code            string // "" = look up by title
	source          string // "dlsite" or "r18"
	depth           int    // of a folder below its ASMR folder, from 1
	refresh, manual bool   // found before with fewer details; by a typed-in code
}

type key struct{ root, rel string }

// Run looks up everything that needs it, then again whenever folders change,
// until ctx ends.
func (s *Service) Run(ctx context.Context) {
	ch, stop := s.Bus.Subscribe()
	defer stop()
	wait := firstWait
	for ctx.Err() == nil {
		done, err := s.pass(ctx)
		if err == nil {
			err = s.coverPass(ctx)
		}
		if err == nil {
			// Names of tags are extra: without them the covers still get their turn.
			tags := s.tagPass(ctx)
			if s.Then != nil && ctx.Err() == nil {
				err = s.Then(ctx)
			}
			if err == nil {
				err = tags
			}
		}
		if done > 0 {
			wait = firstWait // it works again, or still does
		}
		if ctx.Err() != nil {
			return
		}
		s.mu.Lock()
		s.lastErr = ""
		if err != nil {
			s.lastErr = err.Error()
		}
		s.mu.Unlock()
		if err != nil {
			slog.Warn("looking up details paused", "err", err, "wait", wait.String())
			if !sleep(ctx, wait) {
				return
			}
			wait = min(2*wait, maxWait)
			continue
		}
		wait = firstWait
		// Wait for a change (or the day to turn, for names due another try).
		day := time.NewTimer(24 * time.Hour)
		wake := s.wakeCh()
		tube := time.NewTicker(tubeCheck + time.Second)
	idle:
		for {
			select {
			case <-ctx.Done():
				day.Stop()
				tube.Stop()
				return
			case <-day.C:
				break idle
			case <-wake:
				break idle
			case <-tube.C: // MetaTube may have started after this did
				if s.C.tube != "" && !s.C.tubeSeen() && s.C.TubeUp(ctx) {
					break idle
				}
			case e, ok := <-ch:
				if !ok {
					return
				}
				if e.Type == "dir" {
					break idle
				}
			}
		}
		day.Stop()
		tube.Stop()
		if !sleep(ctx, rescanGap) {
			return
		}
		for drained := false; !drained; {
			select {
			case <-ch:
			default:
				drained = true
			}
		}
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// pass looks up targets until none are left, and returns how many it settled.
// A site that refuses several in a row is skipped while the other goes on;
// the error then says why some are still waiting.
func (s *Service) pass(ctx context.Context) (settled int, refused error) {
	fails := map[string]int{}
	skip := map[key]bool{} // refused in this pass
	for {
		// A folder that is not a work makes its subfolders candidates, so
		// the list is made again after each round.
		if err := s.Idle.Wait(ctx); err != nil {
			return settled, err
		}
		list, err := s.targets(ctx)
		if err != nil {
			return settled, err
		}
		left, tried, stale := len(list), 0, false
		s.setWaiting(left)
		for _, t := range list {
			k := key{t.root, t.rel}
			if skip[k] || fails[t.source] >= maxFails {
				continue
			}
			if s.Idle.Busy() {
				// Whoever uses the app may change what is left to look up.
				stale = true
				break
			}
			tried++
			err := s.lookup(ctx, t)
			switch {
			case err == nil:
				fails[t.source] = 0
				settled++
				left--
				s.setWaiting(left)
			case errors.Is(err, ErrRefused) && ctx.Err() == nil:
				fails[t.source]++
				skip[k] = true
				refused = err
			default:
				return settled, err
			}
		}
		if tried == 0 && !stale {
			return settled, refused
		}
	}
}

func (s *Service) setWaiting(n int) {
	s.mu.Lock()
	s.waiting = n
	s.mu.Unlock()
}

func (s *Service) lookup(ctx context.Context, t target) error {
	var w Work
	var err error
	checked := time.Now() // a shared miss keeps its date, so it is asked again when that is due
	if t.code != "" {
		// A file and its folder, or two copies, share one lookup.
		if w, err = s.known(t.code); errors.Is(err, sql.ErrNoRows) {
			var at int64
			if at, err = s.missed(t.source, t.code); err == nil && at > 0 && !t.refresh {
				checked, err = time.UnixMilli(at), ErrNotFound
				w.Full = t.source == "r18" && s.level("r18") == detailsTube // missed goes by that
			} else if err == nil {
				w, err = s.fetch(ctx, t.source, t.code)
			}
		}
	} else {
		w, checked, err = s.byTitle(ctx, t.name)
	}
	switch {
	case errors.Is(err, ErrNotFound) && t.refresh:
		// No longer sold: what was found back then stays.
		if t.source == "r18" && !w.Full {
			return errTube
		}
		_, err := s.DB.Exec(`UPDATE works SET details=? WHERE root=? AND rel=? AND code=?`, s.level(t.source), t.root, t.rel, t.code)
		return err
	case errors.Is(err, ErrNotFound):
		// No longer sold, but found once under another path (the folder was
		// moved or copied since).
		if t.code != "" {
			if w, err := s.saved(t.code, 0); err == nil {
				if err = s.save(t.root, t.rel, w, "ok", false); err == nil {
					s.changed(t.root, t.rel)
				}
				return err
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if err := s.save(t.root, t.rel, Work{Source: t.source, Code: t.code, Full: w.Full}, "none", false); err != nil {
			return err
		}
		_, err := s.DB.Exec(`UPDATE works SET checked_at=? WHERE root=? AND rel=?`, checked.UnixMilli(), t.root, t.rel)
		return err
	case err != nil:
		return err
	}
	if t.refresh && t.source == "r18" && !w.Full {
		return errTube // it went away meanwhile: nothing new to keep
	}
	if t.refresh {
		err = s.replace(t, w)
	} else {
		err = s.save(t.root, t.rel, w, "ok", false)
	}
	if err != nil {
		return err
	}
	s.changed(t.root, t.rel)
	return nil
}

// byTitle is a title search, remembered by what is searched for.
func (s *Service) byTitle(ctx context.Context, name string) (Work, time.Time, error) {
	q := squash(name)
	if h, ok := s.titles[q]; ok && h.w != nil {
		return *h.w, h.at, nil
	} else if ok && time.Since(h.at) < retryNone {
		return Work{}, h.at, ErrNotFound
	}
	w, err := s.C.ASMRByTitle(ctx, name)
	now := time.Now()
	if s.titles == nil || len(s.titles) > 20000 {
		s.titles = map[string]titleHit{}
	}
	if err == nil {
		s.titles[q] = titleHit{&w, now}
	} else if errors.Is(err, ErrNotFound) {
		s.titles[q] = titleHit{nil, now}
	}
	return w, now, err
}

// missed reports when a code was last looked up without success (ms), 0 if
// not lately.
func (s *Service) missed(source, code string) (int64, error) {
	var at int64
	err := s.DB.QueryRow(`SELECT COALESCE(MAX(checked_at), 0) FROM works WHERE state='none' AND source=? AND code=? AND checked_at>? AND details>=?`,
		source, code, time.Now().Add(-retryNone).UnixMilli(), s.level(source)).Scan(&at)
	return at, err
}

func (s *Service) fetch(ctx context.Context, source, code string) (Work, error) {
	if source == "r18" {
		return s.C.JAVByCode(ctx, code)
	}
	return s.C.ASMRByCode(ctx, code)
}

// changed lets open listings of the parent folder and of the folder itself
// refresh.
func (s *Service) changed(root, rel string) {
	s.Bus.Publish(events.Event{Type: "dir", Data: root + "/" + rel})
}

// SetCode looks a code typed in by the user up and stores it for (root, rel);
// "" forgets the details and keeps the automatic lookup away.
func (s *Service) SetCode(ctx context.Context, root, rel, code string) error {
	code = strings.TrimSpace(code)
	if code == "" {
		if err := s.save(root, rel, Work{}, "none", true); err != nil {
			return err
		}
		s.changed(root, rel)
		return nil
	}
	source, c := "dlsite", LooseASMRCode(code)
	if c == "" {
		if source, c = "r18", JAVCode(code, true); c == "" {
			return ErrNotFound
		}
	}
	w, err := s.fetch(ctx, source, c)
	if err != nil {
		return err
	}
	if err := s.save(root, rel, w, "ok", true); err != nil {
		return err
	}
	s.changed(root, rel)
	return nil
}

func (s *Service) known(code string) (Work, error) {
	w, err := s.saved(code, details)
	if err == nil && w.Source == "r18" && s.level("r18") > 0 {
		return s.saved(code, detailsTube)
	}
	return w, err
}

// level is the details mark a work of a source has once all there is to know
// was asked for. It counts for JAV only while MetaTube is there to be asked.
func (s *Service) level(source string) int {
	switch {
	case source == "dlsite":
		return details
	case source == "r18" && s.C != nil && s.C.TubeUp(context.Background()):
		return detailsTube
	}
	return 0
}

// saved is a work found before under its code, with at least these details.
func (s *Service) saved(code string, atLeast int) (Work, error) {
	var w Work
	var root, rel string
	var mark int
	err := s.DB.QueryRow(`SELECT root, rel, details, source, code, title, alt_title, title_zht, title_zhs, released, rating FROM works
		WHERE state='ok' AND code=? AND (source<>'dlsite' AND ?2<>? OR details>=?2) ORDER BY details DESC LIMIT 1`, code, atLeast, detailsTube).Scan(&root, &rel, &mark, &w.Source, &w.Code, &w.Title, &w.AltTitle, &w.TitleZht, &w.TitleZhs, &w.Released, &w.Rating)
	if err != nil {
		return Work{}, err
	}
	w.Full = w.Source == "r18" && mark >= detailsTube
	rows, err := s.DB.Query(`SELECT kind, name, alt FROM work_terms WHERE root=? AND rel=? ORDER BY pos`, root, rel)
	if err != nil {
		return Work{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var t Term
		if err := rows.Scan(&t.Kind, &t.Name, &t.Alt); err != nil {
			return Work{}, err
		}
		w.Terms = append(w.Terms, t)
	}
	return w, rows.Err()
}

func (s *Service) save(root, rel string, w Work, state string, manual bool) error {
	return s.store(root, rel, w, state, manual, nil)
}

// replace saves a work looked up again, unless the user changed or removed it
// since the list of targets was made.
func (s *Service) replace(t target, w Work) error {
	level := s.level(t.source) // not within: it may ask MetaTube
	return s.store(t.root, t.rel, w, "ok", t.manual, func(tx *sql.Tx) (same bool, err error) {
		err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM works WHERE root=? AND rel=? AND state='ok' AND source=? AND code=? AND details<?)`,
			t.root, t.rel, t.source, t.code, level).Scan(&same)
		return same, err
	})
}

// store writes a work and its terms; only, when set, decides inside the
// transaction whether it still may.
func (s *Service) store(root, rel string, w Work, state string, manual bool, only func(*sql.Tx) (bool, error)) error {
	text := []string{w.Code, w.Title, w.AltTitle, w.TitleZht, w.TitleZhs}
	for _, t := range w.Terms {
		text = append(text, t.Name, t.Alt)
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if only != nil {
		if ok, err := only(tx); err != nil || !ok {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM work_terms WHERE root=? AND rel=?`, root, rel); err != nil {
		return err
	}
	if w.Source == "r18" && w.TitleZht == "" && w.Title != "" { // translated before
		err := tx.QueryRow(`SELECT text FROM translations WHERE source=? AND lang='zh-Hant'`, w.Title).Scan(&w.TitleZht)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		text = append(text, w.TitleZht)
	}
	mark := details
	if w.Full {
		mark = detailsTube
	}
	res, err := tx.Exec(`INSERT INTO works(root, rel, state, source, code, title, alt_title, title_zht, title_zhs, released, rating, manual, checked_at, search, details)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(root, rel) DO UPDATE SET state=excluded.state, source=excluded.source, code=excluded.code,
			title=excluded.title, alt_title=excluded.alt_title, title_zht=excluded.title_zht, title_zhs=excluded.title_zhs,
			released=excluded.released, rating=excluded.rating,
			manual=excluded.manual, checked_at=excluded.checked_at, search=excluded.search, details=excluded.details
		WHERE excluded.manual=1 OR works.manual=0`,
		root, rel, state, w.Source, w.Code, w.Title, w.AltTitle, w.TitleZht, w.TitleZhs, w.Released, w.Rating, manual, time.Now().UnixMilli(),
		fold.String(strings.ToLower(strings.Join(text, "\n"))), mark)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err // a code typed in meanwhile wins (the deferred rollback keeps its terms)
	}
	for i, t := range w.Terms {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO work_terms(root, rel, kind, name, alt, pos) VALUES(?,?,?,?,?,?)`,
			root, rel, t.Kind, t.Name, t.Alt, i); err != nil {
			return err
		}
	}
	if w.Facts != nil && w.Code != "" {
		if err := storeFacts(tx, w.Code, w.Facts); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if w.Source == "r18" && w.TitleZht == "" && state == "ok" {
		s.WakeTitles()
	}
	return nil
}

// hasWord reports whether name contains one of words as a word of its own:
// "JAV 2" and "ASMR作品" do, "Java" does not.
func hasWord(name string, words []string) bool {
	name = strings.ToLower(name)
	letter := func(i int) bool { return i >= 0 && i < len(name) && name[i] >= 'a' && name[i] <= 'z' }
	for _, w := range words {
		for from := 0; ; {
			i := strings.Index(name[from:], w)
			if i < 0 {
				break
			}
			i += from
			if !letter(i-1) && !letter(i+len(w)) {
				return true
			}
			from = i + len(w)
		}
	}
	return false
}

// holds reports whether a folder's name says what it holds. A word in
// brackets does not count: "【ASMR】title" is a work, not a collection.
func holds(name string, words []string) bool {
	return hasWord(bracketsRe.ReplaceAllString(name, " "), words)
}

func stem(name string) string { return strings.TrimSuffix(name, path.Ext(name)) }

// targets lists what needs a lookup now, shallow folders first.
func (s *Service) targets(ctx context.Context) ([]target, error) {
	// What has been looked up: true is settled, false is a miss whose
	// subfolders may be works.
	done := map[key]bool{}
	tube := s.level("r18") // 0: no MetaTube
	rows, err := s.DB.QueryContext(ctx, `SELECT root, rel, state, manual, checked_at, source='r18' AND details<? FROM works`, tube)
	if err != nil {
		return nil, err
	}
	due := time.Now().Add(-retryNone).UnixMilli()
	for rows.Next() {
		var k key
		var state string
		var manual, less bool // less: MetaTube was not asked, and may know it
		var at int64
		if err := rows.Scan(&k.root, &k.rel, &state, &manual, &at, &less); err != nil {
			rows.Close()
			return nil, err
		}
		if state == "ok" || manual {
			done[k] = true
		} else if at > due && !less {
			done[k] = false
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Every folder, and the playable files. Path order puts a folder before
	// what it holds, except that names sorting below '/' come in between;
	// the maps below do not depend on it.
	type dir struct {
		name  string
		audio bool // some audio anywhere below
	}
	dirs := map[key]*dir{}
	var order []key
	type file struct {
		key
		name string
		kind media.Kind
	}
	var files []file
	rows, err = s.DB.QueryContext(ctx, `SELECT root, rel, name, is_dir, kind FROM files
		WHERE (is_dir=1 OR kind IN ('audio','video')) AND rel NOT LIKE '.%' AND rel NOT LIKE '%/.%' ORDER BY root, rel`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k key
		var name, kind string
		var isDir bool
		if err := rows.Scan(&k.root, &k.rel, &name, &isDir, &kind); err != nil {
			return nil, err
		}
		if isDir {
			dirs[k] = &dir{name: name}
			order = append(order, k)
		} else if c := strings.ToLower(stem(name)); c != "cover" {
			files = append(files, file{k, name, media.Kind(kind)})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, f := range files {
		if f.kind != media.KindAudio {
			continue
		}
		for p := parent(f.rel); p != ""; p = parent(p) {
			d := dirs[key{f.root, p}]
			if d == nil {
				continue
			}
			if d.audio {
				break
			}
			d.audio = true
		}
	}

	// below is how many levels rel is under the topmost folder named with one
	// of words (0: not under one). Topmost, since a work's own title may well
	// have the word in it.
	below := func(k key, words []string) int {
		n, top := 0, 0
		for p := parent(k.rel); p != ""; p = parent(p) {
			n++
			if d := dirs[key{k.root, p}]; d != nil && holds(d.name, words) {
				top = n
			}
		}
		return top
	}
	// A folder above that is a work covers everything inside it.
	covered := func(k key) bool {
		for p := parent(k.rel); p != ""; p = parent(p) {
			if settled, ok := done[key{k.root, p}]; ok && settled {
				return true
			}
		}
		return false
	}

	var out []target
	add := func(t target) {
		if _, seen := done[key{t.root, t.rel}]; !seen {
			out = append(out, t)
		}
	}
	for _, k := range order {
		d := dirs[k]
		code := ASMRCode(d.name)
		if code == "" && below(k, s.ASMRNames) > 0 { // elsewhere R123456 may be a date or a label's number
			code = LooseASMRCode(d.name)
		}
		if code != "" {
			if !covered(k) {
				add(target{root: k.root, rel: k.rel, name: d.name, isDir: true, code: code, source: "dlsite"})
			}
			continue
		}
		depth := below(k, s.ASMRNames)
		if !d.audio || depth == 0 || depth > maxDepth || covered(k) {
			continue
		}
		// Below the first level only once the folder above turned out not to
		// be a work itself.
		if depth > 1 {
			if settled, tried := done[key{k.root, parent(k.rel)}]; !tried || settled {
				continue
			}
		}
		if Query(d.name) != "" {
			add(target{root: k.root, rel: k.rel, name: d.name, isDir: true, source: "dlsite", depth: depth})
		}
	}
	javDirs := map[key]string{}
	for _, f := range files {
		if covered(f.key) && f.kind == media.KindAudio {
			continue
		}
		if f.kind == media.KindAudio {
			// A work that is a single file straight in the ASMR folder.
			if below(f.key, s.ASMRNames) == 1 {
				t := target{root: f.root, rel: f.rel, name: stem(f.name), code: LooseASMRCode(stem(f.name)), source: "dlsite"}
				if t.code != "" || Query(t.name) != "" {
					add(t)
				}
			}
			continue
		}
		loose := below(f.key, s.JAVNames) > 0
		code := JAVCode(stem(f.name), loose)
		// The folder may carry the code while the file is called anything.
		pk := key{f.root, parent(f.rel)}
		if d := dirs[pk]; d != nil {
			// Outside a JAV folder only when the file says the same.
			if pc := JAVCode(d.name, loose); pc != "" && (code == pc || (code == "" && loose)) {
				javDirs[pk], code = pc, pc
			}
		}
		if code != "" {
			add(target{root: f.root, rel: f.rel, name: f.name, code: code, source: "r18"})
		}
	}
	for _, k := range order {
		if c := javDirs[k]; c != "" {
			add(target{root: k.root, rel: k.rel, name: dirs[k].name, isDir: true, code: c, source: "r18"})
		}
	}

	old, err := s.DB.QueryContext(ctx, `SELECT w.root, w.rel, w.code, w.manual, w.source FROM works w
		JOIN files f ON f.root=w.root AND f.rel=w.rel WHERE w.state='ok' AND w.code<>'' AND w.details<CASE w.source WHEN 'dlsite' THEN ? WHEN 'r18' THEN ? END
		ORDER BY w.source, w.code`, details, tube)
	if err != nil {
		return nil, err
	}
	defer old.Close()
	for old.Next() {
		t := target{refresh: true}
		if err := old.Scan(&t.root, &t.rel, &t.code, &t.manual, &t.source); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if err := old.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func parent(rel string) string {
	i := strings.LastIndexByte(rel, '/')
	if i < 0 {
		return ""
	}
	return rel[:i]
}
