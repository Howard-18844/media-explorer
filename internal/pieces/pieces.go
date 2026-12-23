// Package pieces streams converted media in short pieces. One ffmpeg per
// viewer writes a stream from where the viewer is; it is cut into files of a
// few seconds that can be fetched again, so a jump only makes what is missing.
//
// All runs of the same file and settings put the same moment at the same
// time and cut at the same places, so pieces of different runs fit together.
package pieces

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/jumps"
)

// Length is about how long a piece is, in ms: it is cut at the first
// keyframe at or after each multiple of it.
const Length = 4000

const slack = 5 // ms two runs may differ by about the same moment

var (
	ErrBusy    = errors.New("too many conversions are running")
	ErrChanged = errors.New("the file was changed")
	ErrFailed  = errors.New("ffmpeg could not convert the file")
)

// Spec says how the pieces of one version of a file are made.
type Spec struct {
	Key string // the file, its version and the settings: equal keys share pieces
	// Args are the ffmpeg runs to try in turn; the stream begins at from (ms).
	Args func(from int64) [][]string
	// Copy: the picture is not converted, so the stream can only begin at a
	// keyframe. Points are these, when known.
	Copy   bool
	Points jumps.Points
	// Lead is added when seeking to a keyframe: for most formats ffmpeg aims a
	// little too early and would land on the one before.
	Lead int64
	// Slots limit how many run at once.
	Slots chan struct{}
	// Same says whether the file is still the one the key describes.
	Same func() bool
}

// Streamer makes and keeps pieces. Create it with New.
type Streamer struct {
	Cmd func(ctx context.Context, args ...string) *exec.Cmd // ffmpeg; tests replace it

	// Ahead is how far (ms) a run works ahead of its viewer.
	Ahead int64
	// Parked is how long a run that is far enough ahead waits to be needed.
	Parked time.Duration
	// Keep is how long the pieces of a file nobody watches are kept.
	Keep time.Duration
	// Limit is the most bytes all pieces may take.
	Limit int64
	// SlotWait is how long a request waits for a free slot.
	SlotWait time.Duration

	dir string
	ctx context.Context
	wg  sync.WaitGroup

	mu      sync.Mutex
	streams map[string]*stream
	viewers map[string]*run
	waiting map[chan struct{}]int // requests waiting for a slot
	bytes   int64
	serial  int64
}

type stream struct {
	Spec
	dir     string
	pieces  []*piece // by start; gone ones stay, to know what comes next
	runs    map[*run]struct{}
	attempt int           // of Args, the one that works here
	end     int64         // where the file ends, -1 until known
	news    chan struct{} // closed when something changed
	used    time.Time
}

type piece struct {
	from, start int64 // from is before start when nothing earlier can be shown
	end         int64 // where the next begins; known once done
	head        *head
	path        string
	size        int64
	done, last  bool
	gone        bool // the file is deleted
	readers     int
	used        time.Time
}

type head struct {
	bytes []byte
	mime  string
}

type run struct {
	st      *stream
	target  int64 // what was asked for
	pos     int64 // how far it is
	made    int64 // where the piece it is writing begins, -1: none yet
	cur     *piece
	want    int64 // the furthest moment asked for
	viewers map[string]struct{}
	parked  time.Time // since when it waits, zero: it works
	stop    context.CancelFunc
	ended   chan struct{}
	err     error
	over    bool
}

// New makes a streamer that keeps its pieces in dir, which it empties. Its
// runs end with ctx; Wait returns once they have.
func New(ctx context.Context, dir string) (*Streamer, error) {
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Streamer{
		Cmd: func(ctx context.Context, args ...string) *exec.Cmd {
			return exec.CommandContext(ctx, "ffmpeg", args...)
		},
		Ahead: 60_000, Parked: 45 * time.Second, Keep: 10 * time.Minute, Limit: 2 << 30, SlotWait: 5 * time.Second,
		dir: dir, ctx: ctx, streams: map[string]*stream{}, viewers: map[string]*run{}, waiting: map[chan struct{}]int{},
	}
	s.wg.Add(1)
	go s.janitor()
	return s, nil
}

// Wait blocks until every run has ended after New's ctx did.
func (s *Streamer) Wait() { s.wg.Wait() }

func (s *Streamer) janitor() {
	defer s.wg.Done()
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-t.C:
			s.tidy(time.Now())
		}
	}
}

// tidy drops the pieces of files nobody watched for a while.
func (s *Streamer) tidy(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, st := range s.streams {
		if len(st.runs) == 0 && now.Sub(st.used) > s.Keep {
			s.drop(st)
		}
	}
}

// drop forgets a stream and deletes its pieces, if nobody is reading them.
func (s *Streamer) drop(st *stream) {
	for _, p := range st.pieces {
		if p.readers > 0 {
			return
		}
	}
	for _, p := range st.pieces {
		s.remove(p)
	}
	if s.streams[st.Key] == st {
		delete(s.streams, st.Key)
	}
	os.RemoveAll(st.dir)
}

func (s *Streamer) remove(p *piece) {
	if p.gone {
		return
	}
	p.gone = true
	s.bytes -= p.size
	if err := os.Remove(p.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("pieces: delete", "err", err)
	}
}

// shrink deletes the pieces used longest ago until all fit in the limit.
func (s *Streamer) shrink() {
	if s.bytes <= s.Limit {
		return
	}
	var all []*piece
	for _, st := range s.streams {
		for _, p := range st.pieces {
			if p.done && !p.gone && p.readers == 0 {
				all = append(all, p)
			}
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].used.Before(all[j].used) })
	for _, p := range all {
		if s.bytes <= s.Limit {
			return
		}
		s.remove(p)
	}
}

func (st *stream) changed() {
	close(st.news)
	st.news = make(chan struct{})
}

func (s *Streamer) stream(sp Spec) *stream {
	st := s.streams[sp.Key]
	if st == nil {
		sum := sha256.Sum256([]byte(sp.Key))
		s.serial++
		st = &stream{runs: map[*run]struct{}{}, end: -1, news: make(chan struct{}),
			dir: filepath.Join(s.dir, hex.EncodeToString(sum[:8])+"-"+strconv.FormatInt(s.serial, 10))}
		s.streams[sp.Key] = st
	}
	st.Spec = sp // the points may be known by now
	st.used = time.Now()
	return st
}

// at is the piece that shows the moment t.
func (st *stream) at(t, tol int64) *piece {
	for i := len(st.pieces) - 1; i >= 0; i-- {
		p := st.pieces[i]
		if p.gone || p.from > t+tol {
			continue
		}
		if p.done {
			if t+tol < p.end {
				return p
			}
			continue
		}
		// Still being written: it is the one unless it will be cut before t.
		if t+tol < st.cut(p.start) {
			return p
		}
	}
	return nil
}

// cut is where the piece that begins at start will surely not have ended yet.
func (st *stream) cut(start int64) int64 {
	next := (start/Length + 1) * Length
	if !st.Copy {
		return next
	}
	if k, ok := st.Points.Before(next); ok && k > start+slack && k >= next-2 {
		return k
	}
	for _, k := range st.Points {
		if k >= next {
			return k
		}
	}
	return next
}

// Request asks for the piece that shows the moment T (ms).
type Request struct {
	Viewer string
	T      int64
	// Tol: a piece that begins this little after T will do as well.
	Tol int64
}

// Get finds the piece, or has it made. It returns io.EOF past the end of the
// file. The piece may still grow while it is read; Close it.
func (s *Streamer) Get(ctx context.Context, sp Spec, q Request) (*Reader, error) {
	q.Tol = max(q.Tol, slack)
	s.mu.Lock()
	defer s.mu.Unlock()
	var mine *run // the run started for this request
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if s.ctx.Err() != nil {
			return nil, s.ctx.Err()
		}
		st := s.stream(sp)
		if p := st.at(q.T, q.Tol); p != nil {
			for r := range st.runs {
				if r.target <= q.T && q.T <= r.pos+s.Ahead {
					s.watch(r, q)
				}
			}
			p.used = time.Now()
			p.readers++
			return &Reader{s: s, st: st, p: p}, nil
		}
		if st.end >= 0 && q.T+q.Tol >= st.end {
			return nil, io.EOF
		}
		if mine != nil && mine.over {
			if mine.err != nil {
				return nil, mine.err
			}
			// It ended well, and what it made does not reach this far.
			return nil, io.EOF
		}
		if mine != nil && mine.made > q.T+q.Tol {
			return nil, ErrFailed // it is past that moment without having shown it
		}
		r := mine
		if r == nil {
			r = st.near(q.T)
		}
		if r != nil {
			s.watch(r, q)
		} else {
			var err error
			if mine, err = s.start(ctx, st, q); err != nil {
				return nil, err
			}
			continue
		}
		news := st.news
		s.mu.Unlock()
		select {
		case <-news:
		case <-ctx.Done():
		case <-s.ctx.Done():
		}
		s.mu.Lock()
	}
}

// near is a run that will get to t sooner than a new one would.
func (st *stream) near(t int64) *run {
	reach := int64(3000)
	if st.Copy {
		reach = 12_000
	}
	for r := range st.runs {
		// What it wrote before made is there already, or deleted again.
		if !r.over && max(r.target, r.made) <= t+slack && t <= max(r.pos, r.target)+reach {
			return r
		}
	}
	return nil
}

// watch notes that the viewer needs what r makes, and lets go of the run the
// viewer had before.
func (s *Streamer) watch(r *run, q Request) {
	r.want = max(r.want, q.T)
	if old := s.viewers[q.Viewer]; old != r {
		s.leave(q.Viewer)
		s.viewers[q.Viewer] = r
		r.viewers[q.Viewer] = struct{}{}
	}
	r.st.changed() // it may be waiting to be needed
}

func (s *Streamer) leave(viewer string) *run {
	r := s.viewers[viewer]
	if r == nil {
		return nil
	}
	delete(s.viewers, viewer)
	delete(r.viewers, viewer)
	if len(r.viewers) == 0 {
		r.stop()
	}
	return r
}

// Leave stops what is being made for a viewer who has gone.
func (s *Streamer) Leave(viewer string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.leave(viewer)
}

// start begins a run at q.T. The lock is released while it waits for a slot.
func (s *Streamer) start(ctx context.Context, st *stream, q Request) (*run, error) {
	old := s.leave(q.Viewer)
	s.mu.Unlock()
	err := s.slot(ctx, st.Slots, old)
	s.mu.Lock()
	if err != nil {
		return nil, err
	}
	if s.ctx.Err() != nil {
		<-st.Slots
		return nil, s.ctx.Err()
	}
	if s.streams[st.Key] != st {
		<-st.Slots
		return nil, ErrChanged // dropped while this waited
	}
	s.leave(q.Viewer) // another request of the same viewer was faster
	rctx, stop := context.WithCancel(s.ctx)
	r := &run{st: st, target: q.T, pos: q.T, made: -1, want: q.T, viewers: map[string]struct{}{q.Viewer: {}}, stop: stop, ended: make(chan struct{})}
	st.runs[r] = struct{}{}
	s.viewers[q.Viewer] = r
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		err := s.work(rctx, r)
		stop()
		s.mu.Lock()
		s.finish(r, err)
		s.mu.Unlock()
		<-st.Slots
		close(r.ended)
	}()
	return r, nil
}

// slot waits for a place to run. Whoever is far enough ahead gives way.
func (s *Streamer) slot(ctx context.Context, slots chan struct{}, old *run) error {
	select {
	case slots <- struct{}{}:
		return nil
	default:
	}
	s.mu.Lock()
	s.waiting[slots]++
	for _, st := range s.streams {
		st.changed() // so the others look whether they are far enough
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.waiting[slots]--; s.waiting[slots] == 0 {
			delete(s.waiting, slots)
		}
		s.mu.Unlock()
	}()
	if old != nil {
		select { // being stopped, it only has to end
		case <-old.ended:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	limit := time.NewTimer(s.SlotWait)
	defer limit.Stop()
	for {
		select {
		case slots <- struct{}{}:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-limit.C:
			return ErrBusy
		}
	}
}

// finish notes that r has ended.
func (s *Streamer) finish(r *run, err error) {
	st := r.st
	r.over = true
	delete(st.runs, r)
	for v := range r.viewers {
		if s.viewers[v] == r {
			delete(s.viewers, v)
		}
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		r.err = err
		slog.Warn("pieces: ffmpeg", "err", err)
	} else if err != nil {
		r.err = context.Canceled
	}
	if errors.Is(err, ErrChanged) {
		s.drop(st)
	}
	st.changed()
}

// tooFar says whether r should wait: far ahead of its viewer, or less far
// while others need the slot.
func (s *Streamer) tooFar(r *run) (wait, give bool) {
	if r.cur != nil && r.cur.readers > 0 {
		return false, false // somebody waits for the rest of it
	}
	ahead := r.pos - r.want
	if s.waiting[r.st.Slots] > 0 && ahead > 3*Length {
		return true, true
	}
	return ahead > s.Ahead, false
}

// hold blocks a run while it is far enough ahead. ffmpeg waits by itself when
// nobody takes its output. It fails when nobody needed the run for long.
func (s *Streamer) hold(ctx context.Context, r *run) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer func() { r.parked = time.Time{} }()
	for {
		wait, give := s.tooFar(r)
		if !wait {
			return ctx.Err()
		}
		if give {
			return context.Canceled
		}
		if r.parked.IsZero() {
			r.parked = time.Now()
		}
		left := s.Parked - time.Since(r.parked)
		if left <= 0 {
			return context.Canceled
		}
		news := r.st.news
		s.mu.Unlock()
		t := time.NewTimer(left)
		select {
		case <-news:
		case <-t.C:
		case <-ctx.Done():
		}
		t.Stop()
		s.mu.Lock()
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

// seek is where ffmpeg is told to begin for the moment t; early asks for a
// spot that much earlier, after it landed too late.
func (sp Spec) seek(t, early int64) int64 {
	if !sp.Copy || t <= 0 {
		return max(0, t-1) // t was rounded, and its picture must not be left out
	}
	if early > 0 {
		return max(0, t-early)
	}
	if k, ok := sp.Points.Before(t); ok {
		if k == 0 {
			return 0
		}
		return k + sp.Lead
	}
	return t + sp.Lead
}

var errLate = errors.New("landed too late")

// work runs ffmpeg for r until the file or the need for it ends.
func (s *Streamer) work(ctx context.Context, r *run) error {
	st := r.st
	if err := os.MkdirAll(st.dir, 0o755); err != nil {
		return err
	}
	s.mu.Lock()
	first, sp := st.attempt, st.Spec
	s.mu.Unlock()
	var last error
	for i := first; ; i++ {
		var err error
		none := false
		steps := []int64{0, 3000, 20_000, 120_000}
		for n, early := range steps {
			from := sp.seek(r.target, early)
			args := sp.Args(from)
			if i >= len(args) {
				return last
			}
			none, err = s.once(ctx, r, args[i], from == 0 || n == len(steps)-1)
			if !errors.Is(err, errLate) {
				break
			}
		}
		if err == nil || !none || ctx.Err() != nil {
			if err == nil {
				s.mu.Lock()
				st.attempt = i
				s.mu.Unlock()
			}
			return err
		}
		last = err
	}
}

// once runs ffmpeg one time. none: it ended before anything came out.
func (s *Streamer) once(ctx context.Context, r *run, args []string, fromStart bool) (none bool, err error) {
	stopped := ctx.Err
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := s.Cmd(ctx, args...)
	cmd.WaitDelay = 2 * time.Second
	stderr := &tail{}
	cmd.Stderr = stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return true, err
	}
	if err := cmd.Start(); err != nil {
		return true, err
	}
	w := &writer{s: s, r: r, fromStart: fromStart}
	err = w.copy(ctx, out)
	if err != nil {
		cancel()
	}
	werr := cmd.Wait()
	if err == nil && werr != nil {
		err = errors.Join(ErrFailed, werr, errors.New(strings.TrimSpace(stderr.String())))
	}
	// Killed because nobody wants it any more: ffmpeg then ends like a failed one, which
	// would be told to whoever waits and make the player give up pieces.
	if err != nil && stopped() != nil {
		err = stopped()
	}
	if cerr := w.close(err == nil); err == nil {
		err = cerr
	}
	return !w.any, err
}

// writer cuts what one ffmpeg writes into pieces.
type writer struct {
	s         *Streamer
	r         *run
	fromStart bool // this run began as early as it can
	h         header
	head      *head
	p         *piece
	f         *os.File
	any       bool
}

func (w *writer) copy(ctx context.Context, out io.Reader) error {
	var start []byte
	for {
		if err := w.s.hold(ctx, w.r); err != nil {
			return err
		}
		kind, b, err := readBox(out)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.Join(ErrFailed, err)
		}
		switch kind {
		case "ftyp":
			start = b
		case "moov":
			if w.h, err = parseHeader(b); err != nil {
				return err
			}
			w.head = &head{bytes: append(start, b...), mime: w.h.mime()}
		case "moof":
			if w.head == nil {
				return errStream
			}
			next, data, err := readBox(out)
			if err != nil || next != "mdat" {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return errors.Join(ErrFailed, err)
			}
			if err := w.add(w.h.fragment(b), b, data); err != nil {
				return err
			}
		}
	}
}

func (w *writer) add(f fragment, moof, mdat []byte) error {
	s, r := w.s, w.r
	st := r.st
	if w.p == nil {
		if !f.has || !f.key {
			return nil // nothing to show with yet
		}
		if st.Copy && w.h.video && !w.fromStart && f.start > r.target+slack && !w.known(f.start) {
			return errLate
		}
	}
	if f.has && f.key && (w.p == nil || f.start/Length > w.p.start/Length) {
		if err := w.next(f.start); err != nil {
			return err
		}
	}
	for _, b := range [][]byte{moof, mdat} {
		if _, err := w.f.Write(b); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := int64(len(moof) + len(mdat))
	w.p.size += n
	s.bytes += n
	if f.has {
		r.pos = max(r.pos, f.end)
	}
	st.changed()
	return nil
}

// known: no keyframe is known between what was asked for and start, so an
// earlier try would end up in the same place.
func (w *writer) known(start int64) bool {
	k, ok := w.r.st.Points.Before(w.r.target)
	return len(w.r.st.Points) > 0 && !ok || ok && k >= start-slack
}

// next ends the piece that is being written and begins one at start.
func (w *writer) next(start int64) error {
	from := start
	if w.p == nil {
		from = min(start, w.r.target)
	} else if err := w.end(start, false); err != nil {
		return err
	}
	s, st := w.s, w.r.st
	s.mu.Lock()
	s.serial++
	name := filepath.Join(st.dir, strconv.FormatInt(s.serial, 10)+".m4s")
	s.mu.Unlock()
	f, err := os.Create(name)
	if err != nil {
		return err
	}
	w.f, w.any = f, true
	w.p = &piece{from: from, start: start, head: w.head, path: name, used: time.Now()}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := sort.Search(len(st.pieces), func(i int) bool { return st.pieces[i].from > from })
	st.pieces = append(st.pieces, nil)
	copy(st.pieces[i+1:], st.pieces[i:])
	st.pieces[i] = w.p
	w.r.made, w.r.cur = start, w.p
	return nil
}

func (w *writer) end(at int64, last bool) error {
	if err := w.f.Close(); err != nil {
		return err
	}
	if !w.r.st.Same() {
		return ErrChanged
	}
	s := w.s
	s.mu.Lock()
	defer s.mu.Unlock()
	w.p.end, w.p.last, w.p.done = at, last, true
	w.r.cur = nil
	if last {
		w.r.st.end = at
	}
	w.r.st.changed()
	s.shrink()
	return nil
}

// close ends the last piece, if the run ended well, or deletes what there is
// of it.
func (w *writer) close(ok bool) error {
	if w.p == nil {
		if ok && w.r.target > 0 { // there is nothing this late in the file
			w.s.mu.Lock()
			w.r.st.end = w.r.target
			w.s.mu.Unlock()
			return nil
		}
		if ok {
			return ErrFailed
		}
		return nil
	}
	if w.p.done {
		return nil
	}
	var err error
	if ok {
		if err = w.end(max(w.r.pos, w.p.start+1), true); err == nil {
			return nil
		}
	} else {
		w.f.Close()
	}
	s := w.s
	s.mu.Lock()
	defer s.mu.Unlock()
	st := w.r.st
	s.remove(w.p)
	for i, p := range st.pieces {
		if p == w.p {
			st.pieces = append(st.pieces[:i], st.pieces[i+1:]...)
			break
		}
	}
	st.changed()
	return err
}

// tail keeps the beginning of what ffmpeg complains about.
type tail struct{ b bytes.Buffer }

func (t *tail) Write(p []byte) (int, error) {
	t.b.Write(p[:min(len(p), max(0, 2048-t.b.Len()))])
	return len(p), nil
}
func (t *tail) String() string { return t.b.String() }

// Cuts are where the pieces of a copied stream with these keyframes begin.
func Cuts(points jumps.Points) []int64 {
	var out []int64
	for _, k := range points {
		if len(out) == 0 || k/Length > out[len(out)-1]/Length {
			out = append(out, k)
		}
	}
	return out
}

// End says where the piece that begins at start ends, waiting for it if it is
// still being made; last when the file ends there. known is false when there
// is no such piece.
func (s *Streamer) End(ctx context.Context, key string, start int64) (end int64, last, known bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.streams[key]
	if st == nil {
		return 0, false, false
	}
	for _, p := range st.pieces {
		if p.start != start {
			continue
		}
		r := &Reader{s: s, st: st, p: p}
		for !p.done {
			if r.wait(ctx) != nil {
				return 0, false, false
			}
		}
		return p.end, p.last, true
	}
	return 0, false, false
}
