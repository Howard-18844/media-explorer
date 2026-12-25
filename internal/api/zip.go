package api

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/index"
)

// ---- folders and selections as one ZIP ----
//
// Nothing is written to disk and nothing is packed (media does not shrink):
// the files go through as they are read. A browser downloads it from a link
// that works for a short while.

const (
	zipLife     = 15 * time.Minute
	zipAtOnce   = 2
	zipMaxFiles = 100_000
	zipMaxLinks = 100 // unused links; the oldest go first
	zipBusy     = "Two ZIP downloads are already running. Try again when one has finished."
	zipMine     = "You already have a ZIP download running. Try again when it has finished."
)

// zipStall is how long a client may take nothing before the download is given
// up; a variable so tests can shorten it.
var zipStall = 60 * time.Second

type zipLink struct {
	paths []string
	user  int64
	until time.Time
}

type zips struct {
	mu      sync.Mutex
	links   map[string]zipLink
	running map[int64]bool // who has a ZIP being made; one each
}

func (z *zips) add(paths []string, user int64) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(b)
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.links == nil {
		z.links = map[string]zipLink{}
	}
	oldest := ""
	for k, v := range z.links {
		if time.Now().After(v.until) {
			delete(z.links, k)
		} else if oldest == "" || v.until.Before(z.links[oldest].until) {
			oldest = k
		}
	}
	if len(z.links) >= zipMaxLinks {
		delete(z.links, oldest)
	}
	z.links[tok] = zipLink{paths: paths, user: user, until: time.Now().Add(zipLife)}
	return tok, nil
}

// get answers what a link is for, and whose it is.
func (z *zips) get(tok string) (paths []string, user int64, ok bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	v, ok := z.links[tok]
	if !ok || time.Now().After(v.until) {
		return nil, 0, false
	}
	return v.paths, v.user, true
}

// drop ends every link a user made.
func (z *zips) drop(user int64) {
	z.mu.Lock()
	defer z.mu.Unlock()
	for k, v := range z.links {
		if v.user == user {
			delete(z.links, k)
		}
	}
}

// take claims a place for user's download and answers "", or why not. Give it
// back.
func (z *zips) take(user int64) string {
	z.mu.Lock()
	defer z.mu.Unlock()
	switch {
	case z.running[user]:
		return zipMine
	case len(z.running) >= zipAtOnce:
		return zipBusy
	}
	if z.running == nil {
		z.running = map[int64]bool{}
	}
	z.running[user] = true
	return ""
}

func (z *zips) give(user int64) {
	z.mu.Lock()
	defer z.mu.Unlock()
	delete(z.running, user)
}

type zipItem struct {
	name string // inside the ZIP; a folder's ends in "/"
	row  index.FileRow
	size int64
}

type zipPlan struct {
	name    string // of the ZIP itself
	items   []zipItem
	files   int
	size    int64
	missing []string // paths of files that are offline or gone
}

// planZip works out what the ZIP of paths holds. Folders called Delete are
// left out, unless one of them is what was asked for.
func (s *server) planZip(ctx context.Context, paths []string) (zipPlan, int, string) {
	var p zipPlan
	if len(paths) == 0 {
		return p, http.StatusBadRequest, "path is required"
	}
	offline := s.offlineFunc()
	used := map[string]bool{}
	// unique keeps two things of one name (found in different folders) apart.
	unique := func(name string) string {
		out := name
		for i := 2; used[strings.ToLower(out)]; i++ {
			ext := ""
			if dot := strings.LastIndexByte(name, '.'); dot > 0 {
				ext = name[dot:]
			}
			out = strings.TrimSuffix(name, ext) + " (" + strconv.Itoa(i) + ")" + ext
		}
		used[strings.ToLower(out)] = true
		return out
	}
	add := func(row index.FileRow, name string) {
		if row.IsDir {
			p.items = append(p.items, zipItem{name: name + "/", row: row})
			return
		}
		var st os.FileInfo
		abs, err := s.absPath(row)
		if err == nil {
			st, err = os.Stat(abs)
		}
		if err != nil || offline(row) {
			p.missing = append(p.missing, join(row.Root, row.Rel))
			return
		}
		p.items = append(p.items, zipItem{name: name, row: row, size: st.Size()})
		p.files++
		p.size += st.Size()
	}
	for _, path := range paths {
		_, row, code, msg := s.resolveEntry(path)
		if code != 0 {
			return p, code, msg
		}
		// Chosen along with others (Ctrl+A), it is still left out.
		if len(paths) > 1 && row.IsDir && strings.EqualFold(row.Name, "Delete") {
			continue
		}
		base := unique(strings.ReplaceAll(row.Name, `\`, "_"))
		if p.name == "" {
			p.name = base
		}
		if !row.IsDir {
			add(row, base)
			continue
		}
		below, err := s.Store.Select(ctx, `f.root=? AND f.rel > ? AND f.rel < ?`, "",
			[]any{row.Root, row.Rel + "/", row.Rel + "0"}, zipMaxFiles+1, nil)
		if err != nil {
			return p, http.StatusInternalServerError, "internal error"
		}
		if len(below)+len(p.items) > zipMaxFiles {
			return p, http.StatusRequestEntityTooLarge, "Too many files for one ZIP. Choose a smaller folder."
		}
		add(row, base)
	next:
		for _, f := range below {
			rest := strings.ReplaceAll(f.Rel[len(row.Rel)+1:], `\`, "_")
			parts := strings.Split(rest, "/")
			if !f.IsDir {
				parts = parts[:len(parts)-1]
			}
			for _, dir := range parts {
				if strings.EqualFold(dir, "Delete") {
					continue next
				}
			}
			add(f, base+"/"+rest)
		}
	}
	if len(paths) > 1 {
		p.name = "files"
	}
	p.name = strings.TrimSuffix(p.name, ".") + ".zip"
	return p, 0, ""
}

// postZip says what a ZIP of the paths would hold and gives a link to it.
func (s *server) postZip(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paths []string `json:"paths"`
	}
	if !decodeBody(w, r, &body, true) {
		return
	}
	me, _ := auth.UserFrom(r.Context())
	// Planning a big folder is work too, so it needs the place already.
	if msg := s.zips.take(me.ID); msg != "" {
		writeErr(w, http.StatusTooManyRequests, msg)
		return
	}
	p, code, msg := s.planZip(r.Context(), body.Paths)
	s.zips.give(me.ID) // before the answer: the download asks for it next
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	tok, err := s.zips.add(body.Paths, me.ID)
	if err != nil {
		internalErr(w, "making a ZIP link", err)
		return
	}
	missing := p.missing
	if missing == nil {
		missing = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"url": "/api/zip/" + tok + "/" + url.PathEscape(p.name), "name": p.name,
		"files": p.files, "size": p.size, "missing": missing,
	})
}

// getZip is the signed-in way in, for ?path=…&path=…
func (s *server) getZip(w http.ResponseWriter, r *http.Request) {
	me, _ := auth.UserFrom(r.Context())
	s.sendZip(w, r, r.URL.Query()["path"], me.ID)
}

// openZip serves a link from postZip. Like /api/open it needs no session.
func (s *server) openZip(w http.ResponseWriter, r *http.Request) {
	paths, user, ok := s.zips.get(r.PathValue("token"))
	var of *server
	if ok {
		var err error
		of, err = s.forLink(user)
		ok = err == nil
	}
	if !ok {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	of.sendZip(w, r, paths, user)
}

func (s *server) sendZip(w http.ResponseWriter, r *http.Request, paths []string, user int64) {
	if msg := s.zips.take(user); msg != "" {
		writeErr(w, http.StatusTooManyRequests, msg)
		return
	}
	defer s.zips.give(user)
	p, code, msg := s.planZip(r.Context(), paths)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": p.name}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		return
	}
	rc := http.NewResponseController(w)
	// The deadline would otherwise stay on a connection that is used again.
	// What is still buffered is sent first, while it still counts.
	defer func() {
		_ = rc.Flush()
		_ = rc.SetWriteDeadline(time.Time{})
	}()
	if err := s.writeZip(r.Context(), &stalling{&playing{w, s.Idle}, rc}, p); err != nil {
		if r.Context().Err() == nil {
			slog.Warn("zip", "err", err)
		}
		// Cut the connection: a ZIP that is short of a file must not look whole.
		panic(http.ErrAbortHandler)
	}
}

func (s *server) writeZip(ctx context.Context, w io.Writer, p zipPlan) error {
	z := zip.NewWriter(w)
	gone := p.missing
	buf := make([]byte, 256<<10)
	for _, it := range p.items {
		if err := ctx.Err(); err != nil {
			return err
		}
		head := &zip.FileHeader{Name: it.name, Method: zip.Store, Modified: time.UnixMilli(it.row.MTime)}
		if it.row.IsDir {
			if _, err := z.CreateHeader(head); err != nil {
				return err
			}
			continue
		}
		f, st, code, _ := s.openRow(it.row)
		if code != 0 {
			gone = append(gone, join(it.row.Root, it.row.Rel))
			continue
		}
		head.Modified = st.ModTime()
		out, err := z.CreateHeader(head)
		if err == nil {
			_, err = io.CopyBuffer(out, &ctxReader{ctx, f}, buf)
		}
		f.Close()
		if err != nil {
			return err
		}
	}
	if len(gone) > 0 {
		out, err := z.CreateHeader(&zip.FileHeader{Name: "_missing files.txt", Method: zip.Store, Modified: time.Now()})
		if err != nil {
			return err
		}
		if _, err := io.WriteString(out, "These files could not be read:\r\n"+strings.Join(gone, "\r\n")+"\r\n"); err != nil {
			return err
		}
	}
	return z.Close()
}

// ctxReader stops reading the disk when the one downloading has gone.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(b)
}

// stalling gives up when the client takes nothing for zipStall: each write
// gets that long, however long the whole download is.
type stalling struct {
	w  io.Writer
	rc *http.ResponseController
}

func (s *stalling) Write(b []byte) (int, error) {
	_ = s.rc.SetWriteDeadline(time.Now().Add(zipStall)) // unsupported: no limit
	return s.w.Write(b)
}
