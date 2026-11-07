// Command media-explorer is the self-hosted media browser server.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/davidho/media-explorer/internal/api"
	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/thumbs"
)

// version is overridable via -ldflags "-X main.version=...".
var version = "dev"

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

	roots := pathsafe.New(cfg.Roots)
	authSvc := &auth.Service{DB: database}
	store := index.Store{DB: database}
	bus := events.NewBus()
	runner := execx.OS{Nice: 10}

	vaapi := thumbs.DetectVAAPI(ctx, runner)
	gen := &thumbs.Gen{CacheDir: cacheDir, R: runner, Store: store, Roots: roots, VAAPI: vaapi, Bus: bus}

	q := jobs.New(database, cfg.ThumbWorkers)
	q.Handle("probe", index.ProbeHandler(store, roots, runner, func(f index.FileRow) {
		if err := thumbs.EnqueueFor(q, f); err != nil {
			slog.Warn("enqueue thumbnails failed", "id", f.ID, "err", err)
		}
	}))
	q.Handle("thumb", thumbs.Handler(gen))
	q.Start(ctx)

	scanner := &index.Scanner{Store: store, Roots: roots, Q: q, Bus: bus, ShowHidden: cfg.ShowHidden}
	go func() {
		if err := scanner.ScanAll(ctx); err != nil && ctx.Err() == nil {
			slog.Error("initial scan failed", "err", err)
		}
	}()
	watcher := index.NewWatcher(scanner, 0, 0, cfg.RescanInterval, nil)
	go func() {
		if err := watcher.Run(ctx); err != nil && ctx.Err() == nil {
			slog.Error("watcher stopped", "err", err)
		}
	}()

	go backupLoop(ctx, database, backupDir)

	handler := api.New(api.Deps{
		Auth: authSvc, Store: store, Roots: roots, Gen: gen, Q: q, Bus: bus, Version: version,
		Health: func() map[string]any {
			return map[string]any{"ok": true, "version": version, "vaapi": vaapi, "watch": watcher.Degraded()}
		},
	})
	// No WriteTimeout: SSE and large file streams must not be cut off.
	// BaseContext makes in-flight requests (notably SSE streams) end on
	// shutdown, so Shutdown does not wait on them.
	srv := &http.Server{Handler: handler, BaseContext: func(net.Listener) context.Context { return ctx }, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	select {
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		slog.Warn("shutdown", "err", err)
		srv.Close() // SSE streams may hold connections open
	}
	return nil
}

// backupLoop snapshots the database about a minute after start, then daily.
func backupLoop(ctx context.Context, database *sql.DB, dir string) {
	backup := func() {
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
