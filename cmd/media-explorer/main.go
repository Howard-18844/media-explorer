// Command media-explorer is the self-hosted media browser server.
package main

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/davidho/media-explorer/internal/ai"
	"github.com/davidho/media-explorer/internal/api"
	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/colab"
	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/covers"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/dupes"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/fileops"
	"github.com/davidho/media-explorer/internal/hear"
	"github.com/davidho/media-explorer/internal/helpers"
	"github.com/davidho/media-explorer/internal/idle"
	"github.com/davidho/media-explorer/internal/jsubs"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/jumps"
	"github.com/davidho/media-explorer/internal/libraries"
	"github.com/davidho/media-explorer/internal/logbook"
	"github.com/davidho/media-explorer/internal/loudness"
	"github.com/davidho/media-explorer/internal/metadata"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/pieces"
	"github.com/davidho/media-explorer/internal/power"
	"github.com/davidho/media-explorer/internal/services"
	"github.com/davidho/media-explorer/internal/subs"
	"github.com/davidho/media-explorer/internal/subsearch"
	"github.com/davidho/media-explorer/internal/thumbs"
	"github.com/davidho/media-explorer/internal/volumes"
	"github.com/davidho/media-explorer/web"
)

// version is overridable via -ldflags "-X main.version=...".
var version = "dev"

// volumeCheckEvery is how often the drive monitor re-checks; tests shorten it.
var volumeCheckEvery = 15 * time.Second

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		os.Exit(1)
	}
	ln, err := net.Listen("tcp", ":"+strconv.Itoa(cfg.Port))
	if err != nil {
		slog.Error("listen failed", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	slog.Info("starting", "version", version, "addr", ln.Addr().String())
	if err := run(ctx, cfg, ln); err != nil {
		slog.Error("run failed", "err", err)
		stop()
		os.Exit(1)
	}
}

// run wires every package together and serves on ln until ctx is canceled.
func run(ctx context.Context, cfg config.Config, ln net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	dataDir, err := filepath.Abs(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("data dir: %w", err)
	}
	cacheDir := filepath.Join(dataDir, "cache", "thumbs")
	backupDir := filepath.Join(dataDir, "backup")
	for _, d := range []string{dataDir, cacheDir, backupDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", d, err)
		}
	}
	database, err := db.Open(filepath.Join(dataDir, "me.db"))
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer database.Close()
	log, err := logbook.Open(filepath.Join(dataDir, "log"), cfg.LogDays)
	if err != nil {
		slog.Warn("no log of actions is kept", "err", err)
	}
	defer log.Close()
	if before := slog.Default(); log != nil {
		slog.SetDefault(slog.New(log.Handler(before.Handler())))
		defer slog.SetDefault(before)
	}
	log.Add(logbook.Entry{Do: "start", With: map[string]any{"version": version}})
	defer log.Add(logbook.Entry{Do: "stop"})

	roots := pathsafe.New(cfg.Roots)
	authSvc := &auth.Service{DB: database}
	store := index.Store{DB: database}
	bus := events.NewBus()
	runner := execx.OS{Nice: 10}

	monitor := volumes.NewMonitor(database, roots, volumes.NewChecker(cfg.VolumeCheck), bus, time.Now)

	vaapi := thumbs.DetectVAAPI(ctx, runner)
	gen := &thumbs.Gen{CacheDir: cacheDir, R: runner, Store: store, Roots: roots, Bus: bus, Live: monitor}

	q := jobs.New(database, cfg.ThumbWorkers)
	q.BackgroundLimit = cfg.BackgroundWorkers
	gate := idle.New(cfg.IdleWait)
	drives := power.New()
	if schedule, err := idle.Load(database); err != nil {
		slog.Warn("background work runs at any time", "err", err)
	} else {
		gate.SetSchedule(schedule)
		drives.SetEnabled(schedule.Rest())
	}
	q.Hold = gate.Left
	gen.Busy = q.Urgent
	// Resting drives: their background jobs stay queued, and the reads of the
	// jobs that do run are marked as our own.
	q.Skip = func() (string, []any) { return drives.Filter(roots.List()) }
	q.Reading = func(j jobs.Job) func() {
		if row, err := store.Get(j.TargetID); err == nil {
			if root, _, err := roots.Split(row.Root); err == nil {
				return drives.Own(drives.DiskOf(root, row.Rel))
			}
		}
		return func() {}
	}
	resting := func(name, rel string) bool {
		root, _, err := roots.Split(name)
		return err == nil && drives.Asleep(drives.DiskOf(root, rel))
	}
	meter := &loudness.Meter{Store: store, Roots: roots, Live: gen.Live, R: runner, Q: q,
		Resting: func(f index.FileRow) bool { return resting(f.Root, f.Rel) }}
	registerJobs(q, store, roots, runner, gen, bus, meter)
	// Read jump points and make helper copies ahead of time, while nobody uses the app.
	points := &jumps.Reader{Store: store, Roots: roots, Live: monitor, R: runner, Q: q, Resting: func(f index.FileRow) bool { return resting(f.Root, f.Rel) }}
	copies := &helpers.Maker{Store: store, Roots: roots, Live: monitor, R: runner, Q: q, Dir: filepath.Join(dataDir, "helpers"), Free: helpers.DiskFree,
		Resting: func(f index.FileRow) bool { return resting(f.Root, f.Rel) }}
	copies.Start()
	q.Handle(jumps.Job, points.Handler())
	q.Handle(helpers.Job, copies.Handler())
	pictures := &thumbs.Ahead{Rest: 3, Others: new(idle.Others).Share, Gen: gen, Q: q, Free: helpers.DiskFree, Resting: func(f index.FileRow) bool { return resting(f.Root, f.Rel) },
		Own: func(f index.FileRow) func() {
			if root, _, err := roots.Split(f.Root); err == nil {
				return drives.Own(drives.DiskOf(root, f.Rel))
			}
			return func() {}
		}}
	q.Handle(thumbs.AheadJob, pictures.Handler())
	// Videos indexed before their subtitle streams were counted.
	inside := &index.SubCounter{Store: store, Roots: roots, Live: monitor, R: runner, Q: q, Resting: func(f index.FileRow) bool { return resting(f.Root, f.Rel) }}
	q.Handle(index.SubCountJob, inside.Handler())
	files := &fileops.Service{DB: database, Roots: roots, Bus: bus, Online: monitor.Online, Renamed: gen.Moved, Keep: []string{dataDir}}
	finder := &dupes.Service{DB: database, Roots: roots, Online: monitor.Online, Q: q, Idle: gate, Files: files}
	q.Handle(dupes.Kind, finder.Handle)
	q.Start(ctx)

	// Drive state must be known before the first scan so an unplugged drive
	// is skipped rather than treated as emptied.
	if err := monitor.Check(ctx); err != nil && ctx.Err() == nil {
		slog.Error("initial volume check failed", "err", err)
	}

	scanner := &index.Scanner{Store: store, Roots: roots, Q: q, Bus: bus, ShowHidden: cfg.ShowHidden, Gate: monitor, Moving: &volumes.Locks{}}
	watcher := index.NewWatcher(scanner, 0, 0, cfg.RescanInterval, func(m string) { slog.Warn("file watching degraded", "reason", m) })
	watcher.Idle = gate
	watcher.Power = drives
	files.Scan, files.Watch = scanner, watcher
	// What was cut off is put right in the background, each root on its own.
	// Until then changes and scans leave that root alone (scanGate).
	recovered := files.RecoverInBackground()
	scanner.Gate = scanGate{monitor, files}
	var wg sync.WaitGroup
	wg.Add(4)
	// Registered after the first Check: drives already online are covered by
	// the initial scan and the watcher's own tree walk. Callbacks run inside
	// Check, so the work is handed to a goroutine (the monitor goroutine is
	// still counted in wg, so Add here cannot race wg.Wait).
	monitor.OnOnline(func(v volumes.Volume) {
		root, _, err := roots.Split(v.Root)
		if err != nil {
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			files.RecoverDrive(root, v.Name)
			watcher.WatchTree(filepath.Join(root.Path, v.Rel))
			if err := watcher.Rescan(ctx, root, v.Rel); err != nil && ctx.Err() == nil {
				slog.Error("rescan of returned volume failed", "root", v.Root, "volume", v.Name, "err", err)
			}
		}()
	})
	go func() { defer wg.Done(); monitor.Run(ctx, volumeCheckEvery) }()
	go func() {
		defer wg.Done()
		// The first scan waits a little for that; a root that takes longer is
		// scanned on its own once it is through.
		var late []string
		soon := time.After(recoverWait)
		for name, done := range recovered {
			select {
			case <-done:
			case <-soon:
				late = append(late, name)
				soon = time.After(0)
			case <-ctx.Done():
			}
		}
		for _, name := range late {
			for _, r := range roots.List() {
				if r.Name != name {
					continue
				}
				wg.Add(1)
				go func() {
					defer wg.Done()
					select {
					case <-recovered[name]:
					case <-ctx.Done():
						return
					}
					if err := watcher.Rescan(ctx, r, ""); err != nil && ctx.Err() == nil {
						slog.Error("scan of a recovered root failed", "root", name, "err", err)
					}
				}()
			}
		}
		// Through the watcher so it holds the scan lock: the initial scan
		// never overlaps an event-driven or periodic scan.
		if err := watcher.ScanAll(ctx); err != nil && ctx.Err() == nil {
			slog.Error("initial scan failed", "err", err)
		}
	}()
	go func() {
		defer wg.Done()
		if err := watcher.Run(ctx); err != nil && ctx.Err() == nil {
			slog.Error("watcher stopped", "err", err)
		}
	}()

	go func() { defer wg.Done(); backupLoop(ctx, database, backupDir, gate) }()

	svc := &services.Store{DB: database, EnvProxy: cfg.MetadataProxy}
	if err := svc.Load(); err != nil {
		return err
	}
	clients := &ai.Clients{S: svc}
	art := &covers.Service{DB: database, Dir: filepath.Join(dataDir, "covers"), Idle: gate, Bus: bus}
	var meta *metadata.Service
	if cfg.Metadata {
		meta = &metadata.Service{DB: database, C: metadata.NewClient(svc.Proxy()), Bus: bus,
			ASMRNames: cfg.ASMRFolders, JAVNames: cfg.JAVFolders, Idle: gate,
			Readers:  []metadata.CoverReader{ai.NVIDIA{Clients: clients}, ai.Gemini{Clients: clients}},
			Pages:    ai.Vision{Clients: clients},
			ReadFile: func(root, rel string) ([]byte, error) { return readIndexed(roots, root, rel) }}
		meta.C.SetMetaTube(cfg.MetaTube, cfg.MetaTubeToken)
		meta.Translate = func(ctx context.Context, titles []string) ([]string, error) {
			if svc.Key(services.NVIDIA) == "" {
				return nil, metadata.ErrNoTranslator
			}
			return ai.NVIDIA{Clients: clients}.Translate(ctx, titles)
		}
		svc.OnChange(func() {
			meta.C.SetProxy(svc.Proxy())
			meta.WakeTitles() // a new key may give what was missing
		})
		art.C, meta.Then = meta.C, art.Pass
		meta.Resting = resting
		meta.Reading = func(name, rel string) func() {
			if root, _, err := roots.Split(name); err == nil {
				return drives.Own(drives.DiskOf(root, rel))
			}
			return func() {}
		}
		wg.Add(1)
		go func() { defer wg.Done(); meta.Run(ctx) }()
		wg.Add(1)
		go func() { defer wg.Done(); meta.RunRankings(ctx) }()
		wg.Add(1)
		go func() { defer wg.Done(); meta.RunTitles(ctx) }()
	}

	whisper := os.Getenv("ME_WHISPER")
	if whisper == "" {
		whisper = "whisper-cli"
	}
	if whisper, err = exec.LookPath(whisper); err != nil {
		slog.Info("subtitles from the sound need whisper-cli or a second computer", "err", err)
		whisper = ""
	}
	speech := &hear.Worker{Busy: q.Urgent, DB: database, Idle: gate, Binary: whisper, Dir: filepath.Join(dataDir, "models"),
		Temp: filepath.Join(dataDir, "cache", "hear"), Proxy: svc.Proxy, Free: helpers.DiskFree}
	google := &colab.Runner{Home: filepath.Join(dataDir, "colab")}
	if google.Program, err = exec.LookPath(cmp.Or(os.Getenv("ME_COLAB_PYTHON"), "/opt/colab/bin/python")); err != nil {
		google.Program = ""
	} else {
		speech.Colab, google.OnReady = google, speech.Wake
	}
	wg.Add(1)
	go func() { defer wg.Done(); google.Run(ctx) }()
	javSubs := &jsubs.Worker{Site: jsubs.NewSite(svc.Proxy), Store: store, Idle: gate, Kept: func(f index.FileRow, name string) {
		log.Add(logbook.Entry{Do: "subs found", On: []string{f.Root + "/" + f.Rel}, With: map[string]any{"name": name}})
	}}
	if meta == nil { // looking things up is turned off
		javSubs = nil
	}
	// And again now and then: scans find new videos. The queue takes no file twice.
	wg.Add(1)
	go func() {
		defer wg.Done()
		// Soon after the first scan, then now and then.
		tick := time.NewTimer(30 * time.Second)
		defer tick.Stop()
		for {
			if err := errors.Join(points.Kick(ctx), copies.Kick(ctx), inside.Kick(ctx), pictures.Kick(ctx)); err != nil && ctx.Err() == nil {
				slog.Warn("could not queue background work", "err", err)
			}
			select {
			case <-tick.C:
				tick.Reset(10 * time.Minute)
			case <-ctx.Done():
				return
			}
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		drives.Run(ctx, func() {
			q.Wake()
			speech.Wake()
			watcher.Woke()
			if meta != nil {
				meta.Wake()
			}
			pictures.Again()
			if err := errors.Join(points.Kick(ctx), copies.Kick(ctx), inside.Kick(ctx), pictures.Kick(ctx)); err != nil && ctx.Err() == nil {
				slog.Warn("could not queue background work", "err", err)
			}
			if err := meter.Kick(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("could not queue measuring the loudness", "err", err)
			}
		})
	}()
	ui, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return fmt.Errorf("ui fs: %w", err)
	}
	streamer, err := pieces.New(ctx, filepath.Join(dataDir, "cache", "pieces"))
	if err != nil {
		return fmt.Errorf("pieces: %w", err)
	}
	wg.Add(1)
	go func() { defer wg.Done(); streamer.Wait() }()
	words := &subs.Translator{DB: database, Idle: gate, Services: []subs.Chat{ai.NVIDIA{Clients: clients}, ai.Gemini{Clients: clients}}}
	svc.OnChange(words.Wake)
	lines := &subsearch.Indexer{DB: database, Idle: gate}
	handler := api.New(api.Deps{
		Lines: lines,
		Subs:  words,
		Hear:  speech,
		Colab: google,
		UI:    ui,
		Auth:  authSvc, Store: store, Roots: roots, Gen: gen, Q: q, Bus: bus, Version: version,
		Libs: libraries.Store{DB: database, Roots: roots, Index: store},
		Vols: monitor, VAAPI: vaapi, TranscodeLimit: cfg.TranscodeLimit, Meta: meta, Idle: gate, Power: drives,
		Covers: art, Rescan: watcher.RescanDir, DataDir: dataDir,
		AdultFolders: append(append([]string{}, cfg.ASMRFolders...), cfg.JAVFolders...),
		Services:     svc, Translator: ai.NVIDIA{Clients: clients}, Checker: clients, Pieces: streamer, Helpers: copies, Ahead: pictures, Log: log, JAVSubs: javSubs,
		Files: files, Dupes: finder,
		Health: func() map[string]any {
			return map[string]any{"ok": true, "version": version, "vaapi": vaapi, "watch": watchState(watcher.Degraded()),
				"volumes": volumeCounts(monitor.List())}
		},
	})
	wg.Add(1) // after api.New, which tells it how to read a track
	go func() { defer wg.Done(); words.Run(ctx) }()
	wg.Add(1)
	go func() { defer wg.Done(); lines.Run(ctx) }()
	wg.Add(1)
	go func() { defer wg.Done(); speech.Run(ctx) }()
	if javSubs != nil {
		wg.Add(1)
		go func() { defer wg.Done(); javSubs.Run(ctx) }()
	}
	// No WriteTimeout: SSE and large file streams must not be cut off.
	// BaseContext ends SSE streams promptly on shutdown. In-flight downloads
	// (ServeContent ignores ctx) continue until the Shutdown deadline, after
	// which srv.Close cuts them.
	srv := &http.Server{Handler: handler, BaseContext: func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	var result error
	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			result = err
		}
	case <-ctx.Done():
	}
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutCancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		slog.Warn("shutdown", "err", err)
		srv.Close()
	}
	handler.Close()
	// Stop background work and wait for it before the db closes (deferred).
	cancel()
	drained := make(chan struct{})
	go func() { files.Stop(); wg.Wait(); close(drained) }()
	select {
	case <-drained:
	case <-shutCtx.Done():
		slog.Warn("background goroutines did not stop in time")
	}
	return result
}

// recoverWait is how long the first scan waits for roots to be put right.
const recoverWait = 3 * time.Second

// scanGate keeps scans off a root until what was cut off there is put right.
type scanGate struct {
	*volumes.Monitor
	files *fileops.Service
}

func (g scanGate) Online(root, name string) bool {
	return g.files.Recovered(root) && g.Monitor.Online(root, name)
}

// registerJobs installs the probe and thumb handlers. A finished probe queues
// the file's thumbnails at the probe's own priority (never below background),
// so a probe run for a visible tile is followed at once by its thumbnail, and
// announces the parent folder on bus so open listings refresh.
func registerJobs(q *jobs.Queue, store index.Store, roots pathsafe.Roots, runner execx.Runner, gen *thumbs.Gen, bus *events.Bus, meter *loudness.Meter) {
	q.Handle("probe", index.ProbeHandler(store, roots, gen.Live, runner, bus, func(f index.FileRow, prio int) {
		if err := thumbs.EnqueueFor(q, f, prio); err != nil {
			slog.Warn("enqueue thumbnails failed", "id", f.ID, "err", err)
		}
	}))
	q.Handle("thumb", thumbs.Handler(gen))
	q.Handle(loudness.Job, meter.Handler())
}

// watchState exposes only "" or "limited" publicly; the reason may contain
// filesystem paths and is logged instead.
func watchState(reason string) string {
	if reason == "" {
		return ""
	}
	return "limited"
}

// volumeCounts is the public health view of drive state: counts only, never
// labels or paths.
func volumeCounts(vs []volumes.Volume) map[string]int {
	c := map[string]int{"online": 0, "offline": 0}
	for _, v := range vs {
		if v.Online {
			c["online"]++
		} else {
			c["offline"]++
		}
	}
	return c
}

// backupLoop snapshots the database about a minute after start, then daily,
// each time as soon as nobody is using the app.
func backupLoop(ctx context.Context, database *sql.DB, dir string, gate *idle.Gate) {
	backup := func() {
		if gate.Wait(ctx) != nil {
			return
		}
		if _, err := db.Backup(database, dir, time.Now(), 7); err != nil && ctx.Err() == nil {
			slog.Error("db backup failed", "err", err)
		}
	}
	first := time.NewTimer(time.Minute)
	defer first.Stop()
	daily := time.NewTicker(24 * time.Hour)
	defer daily.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-first.C:
			backup()
		case <-daily.C:
			backup()
		}
	}
}

// readIndexed reads a picture of the index, up to 20 MB.
func readIndexed(roots pathsafe.Roots, root, rel string) ([]byte, error) {
	for _, r := range roots.List() {
		if r.Name != root {
			continue
		}
		p, err := roots.Abs(r, rel)
		if err != nil {
			return nil, err
		}
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		const most = 20 << 20
		b, err := io.ReadAll(io.LimitReader(f, most+1))
		if err != nil {
			return nil, err
		}
		if len(b) > most {
			return nil, fmt.Errorf("picture over 20 MB")
		}
		return b, nil
	}
	return nil, fmt.Errorf("unknown root %q", root)
}
