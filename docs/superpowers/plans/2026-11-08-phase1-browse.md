# Media Explorer — Phase 1 (Browse) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A Docker Compose app on port 8750 that indexes the media folders and shows them in an Explorer-style web UI. It has a folder tree, breadcrumb, a virtualised thumbnail grid and details view, `folder.jpg` tiles, generated image and video thumbnails, hover covers with a sound toggle, a preview pane and a full-screen image viewer. Login is required.

**Architecture:** A pure-Go backend (no cgo) indexes the media roots into SQLite and serves a REST + SSE API. It runs `ffprobe`, `ffmpeg`, `vipsthumbnail` and `exiftool` as subprocesses through a `Runner` interface, so unit tests use a fake and integration tests use the real tools in Docker. A Svelte 5 SPA is built by Vite and embedded in the Go binary with `go:embed`.

**Tech Stack:** Go ≥ 1.25, `modernc.org/sqlite`, `github.com/fsnotify/fsnotify`, `golang.org/x/crypto/bcrypt`, stdlib `net/http` routing. Svelte 5 + Vite + TypeScript, Vitest, Playwright. Runtime image is `debian:trixie-slim` with `ffmpeg`, `libvips-tools`, `libimage-exiftool-perl`, `intel-media-va-driver-non-free`, `vainfo`.

**Spec:** `docs/superpowers/specs/2026-11-08-media-explorer-design.md`. Phase 1 covers §2, §3 (tiles and hover; the player-visual table is Phase 2), §4 (images and media detection), §5.1–5.3, §6 (browse parts only), §7.1, §8, §9 and §11 phase 1.

**Later phases** each get their own plan: 2 Play + auto-fix, 3 Search, 4 Subtitles, 5 Edit, 6 Scripts.

## Global Constraints

- Default port **8750**, set by `ME_PORT`. Never use 8096, 8920, 7359/udp or 1900/udp.
- Env vars (spec §8): `ME_PORT=8750`, `ME_MEDIA_ROOTS=/media`, `ME_THUMB_WORKERS=2`. Phase 1 adds `ME_DATA_DIR=/data`, `ME_RESCAN_INTERVAL=1h` and `ME_SHOW_HIDDEN=false`.
- `ME_MEDIA_ROOTS` is a comma-separated list. An entry is either `Name=/path` or `/path`; for `/path` the name is the last path element.
- Original media is **never modified** in Phase 1. All output goes to `/data`.
- Thumbnails are WebP at **256** and **512** px (long edge), cached under `/data/cache/thumbs`. The key is a hash of (root, rel path, size, mtime). Phase 1 also adds an on-demand **2048** px preview, only for image formats browsers can't display (HEIC, RAW).
- Video thumbnail frame is at **10%** of the duration. The video sprite is **10 frames** for hover-scrub on plain video files.
- Hover delay defaults to **300 ms**. Hover sound is off by default and set per user.
- SQLite runs in WAL mode. Indexer subprocesses run at low priority (`nice -n 10`).
- Sessions use HttpOnly, SameSite=Strict cookies, with a CSRF header on every non-GET request. Passwords use bcrypt.
- Every path from a client is resolved against a configured root. `..` and symlinks escaping the root are rejected.
- Item-folder filenames (`folder.*`, `cover.*`) are matched **case-insensitively**.
- No Claude or AI attribution in commits, code or docs.

## Review Focus

1. **Unicode and URL-hostile names** (`日本 #1/写真 100%.jpg`, `a?b.mp4`, `+` and spaces) must list, thumbnail and open correctly. Pinned in Task 11 (`TestLs_UnicodeAndReservedChars`) and Task 18 (e2e).
2. **A file still being copied in** (a large video arriving over SMB) must not be marked broken forever. Wait until its size is stable, and re-probe when the mtime changes. Pinned in Task 8 (`TestWatcher_WaitsForStableSize`) and Task 7 (`TestScan_ReprobesBrokenWhenMtimeChanges`).
3. **Huge folders** (10,000+ entries) must list quickly, and the grid must stay smooth. Pinned in Task 11 (`TestLs_10kEntriesUnder200ms`) and Task 15 (`visibleRange` tests).
4. **Mixed-case convention files** (`Folder.JPG`, `COVER.MP4`) count as item-folder files. Pinned in Task 4 (`TestDetectItem_CaseInsensitive`).
5. **inotify watch limit reached, or a network mount without events**: the app must keep working through periodic rescans and show a warning in health. Pinned in Task 8 (`TestWatcher_FallsBackWhenAddFails`).

---

## File Structure

```
go.mod
cmd/media-explorer/main.go            wiring: config → db → index → jobs → api → listen
internal/config/config.go             Config struct, Load() from env
internal/db/db.go                     Open(), WAL, migrations
internal/db/schema.sql                schema (embedded)
internal/pathsafe/pathsafe.go         Roots, Resolve
internal/media/kind.go                extension → Kind
internal/media/item.go                item-folder detection, tile/hover precedence
internal/execx/runner.go              Runner interface, OS runner (nice), Fake
internal/probe/probe.go               ffprobe wrapper → Result
internal/jobs/queue.go                persisted priority queue + workers
internal/index/store.go               files table access
internal/index/scan.go                full/partial scan
internal/index/watch.go               fsnotify watcher, debounce, rescan
internal/thumbs/thumbs.go             generators + cache keys
internal/thumbs/hw.go                 VAAPI detection
internal/events/bus.go                pub/sub for SSE
internal/auth/auth.go                 users, sessions, CSRF, middleware
internal/api/server.go                router, middleware
internal/api/browse.go                roots, ls, tree, settings
internal/api/media.go                 file, thumb, preview, sprite, hover, events, health
web/                                  Svelte app (package.json, vite.config.ts, src/…)
web/embed.go                          //go:embed dist
Dockerfile, docker-compose.yml, docker-compose.test.yml, .dockerignore, .gitignore
testdata/gen-fixtures.sh              builds testdata/library with ffmpeg (gitignored output)
e2e/                                  Playwright tests
scripts/hwcheck.sh                    N95 VAAPI smoke test
```

---

### Task 1: Go scaffold and config

**Files:**
- Create: `go.mod` (module `github.com/davidho/media-explorer`), `cmd/media-explorer/main.go`, `internal/config/config.go`, `.gitignore`
- Test: `internal/config/config_test.go`

**Interfaces:**
- Produces:
  ```go
  type Root struct{ Name, Path string }
  type Config struct {
      Port int; DataDir string; Roots []Root; ThumbWorkers int
      RescanInterval time.Duration; ShowHidden bool
  }
  func Load(getenv func(string) string) (Config, error)
  ```

- [ ] **Step 1: Write failing tests**
  - `TestLoad_Defaults`: empty env → `Port==8750`, `DataDir=="/data"`, `Roots==[{media /media}]`, `ThumbWorkers==2`, `RescanInterval==time.Hour`, `ShowHidden==false`.
  - `TestLoad_Roots`: `ME_MEDIA_ROOTS="Movies=/srv/movies,/srv/photos"` → `[{Movies /srv/movies} {photos /srv/photos}]`.
  - `TestLoad_RejectsReservedPorts`: `ME_PORT` of 8096 or 8920 → error containing `"reserved by Jellyfin/Emby"`.
  - `TestLoad_RejectsDuplicateRootNames`: `"a=/x,a=/y"` → error.
- [ ] **Step 2:** Run `go test ./internal/config/` → FAIL (no package).
- [ ] **Step 3:** Implement `Load`. `main.go` calls `config.Load(os.Getenv)` and exits non-zero on error. `.gitignore`: `/data/`, `web/dist/`, `web/node_modules/`, `testdata/library/`, `e2e/node_modules/`.
- [ ] **Step 4:** Run `go test ./internal/config/` → PASS. Run `go build ./...` → ok.
- [ ] **Step 5:** Commit `feat: go scaffold and env config`.

### Task 2: Database and schema

**Files:**
- Create: `internal/db/db.go`, `internal/db/schema.sql`
- Test: `internal/db/db_test.go`

**Interfaces:**
- Produces: `func Open(path string) (*sql.DB, error)`. This opens with `_pragma=journal_mode(WAL)`, `busy_timeout(5000)` and `foreign_keys(1)`, then applies `schema.sql` idempotently and tracks `user_version`.
- Produces: `func Backup(db *sql.DB, dir string, now time.Time, keep int) (string, error)`. It runs `VACUUM INTO <dir>/me-YYYYMMDD.db` and deletes all but the newest `keep` backups. `main.go` runs it daily with `keep=7` into `/data/backup` (spec §7.1).
- Schema (exact tables later tasks use):
  ```sql
  CREATE TABLE files(
    id INTEGER PRIMARY KEY, root TEXT NOT NULL, rel TEXT NOT NULL, parent_rel TEXT NOT NULL,
    name TEXT NOT NULL, is_dir INTEGER NOT NULL, kind TEXT NOT NULL,
    size INTEGER NOT NULL DEFAULT 0, mtime INTEGER NOT NULL DEFAULT 0,
    width INTEGER, height INTEGER, duration_ms INTEGER, codecs TEXT,
    has_embedded_art INTEGER NOT NULL DEFAULT 0, broken TEXT, probed_mtime INTEGER,
    UNIQUE(root, rel));
  CREATE INDEX files_parent ON files(root, parent_rel);
  CREATE TABLE item_folders(
    dir_id INTEGER PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
    folder_img_id INTEGER, cover_video_id INTEGER, cover_image_id INTEGER,
    main_ids TEXT NOT NULL);                      -- JSON array of file ids
  CREATE TABLE jobs(
    id INTEGER PRIMARY KEY, kind TEXT NOT NULL, target_id INTEGER NOT NULL,
    arg TEXT NOT NULL DEFAULT '', priority INTEGER NOT NULL, state TEXT NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0, error TEXT, created_at INTEGER NOT NULL);
  CREATE UNIQUE INDEX jobs_pending ON jobs(kind, target_id, arg) WHERE state IN ('queued','running');
  CREATE TABLE users(id INTEGER PRIMARY KEY, username TEXT UNIQUE NOT NULL,
    pass_hash TEXT NOT NULL, is_admin INTEGER NOT NULL, created_at INTEGER NOT NULL);
  CREATE TABLE sessions(token_hash TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    csrf TEXT NOT NULL, expires_at INTEGER NOT NULL);
  CREATE TABLE user_settings(user_id INTEGER NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL,
    PRIMARY KEY(user_id, key));
  ```
  `rel` is the forward-slash path relative to the root. The root directory itself is `""`.

- [ ] **Step 1: Write failing tests**
  - `TestOpen_CreatesSchemaAndWAL`: the `PRAGMA journal_mode` result is `wal`, and all six tables exist.
  - `TestOpen_Idempotent`: opening twice on the same file gives no error.
  - `TestBackup_CreatesAndPrunes`: 9 backups on consecutive days with `keep=7` → 7 files remain, the newest is the one just made, and it opens as a valid DB.
  - `TestJobsPendingUnique`: inserting two queued rows with the same (kind, target_id, arg) fails, but a second row is allowed after the first becomes `done`.
- [ ] **Step 2:** `go test ./internal/db/` → FAIL.
- [ ] **Step 3:** Implement `Open`, embedding `schema.sql` with `//go:embed`.
- [ ] **Step 4:** `go test ./internal/db/` → PASS.
- [ ] **Step 5:** Commit `feat: sqlite schema with WAL`.

### Task 3: Path safety

**Files:**
- Create: `internal/pathsafe/pathsafe.go`
- Test: `internal/pathsafe/pathsafe_test.go`

**Interfaces:**
- Consumes: `config.Root`
- Produces:
  ```go
  type Roots struct{ /* by name */ }
  func New(roots []config.Root) Roots
  // client path form: "<rootName>" or "<rootName>/<rel>" (forward slashes)
  func (r Roots) Split(clientPath string) (root config.Root, rel string, err error)
  func (r Roots) Abs(root config.Root, rel string) (string, error) // resolves symlinks; errors if outside root
  var ErrOutsideRoot, ErrUnknownRoot error
  ```

- [ ] **Step 1: Write failing tests** (using `t.TempDir()`):
  - `TestSplit_Valid`: `"media/a/b.jpg"` → root `media`, rel `"a/b.jpg"`. `"media"` → rel `""`.
  - `TestSplit_RejectsTraversal`: `"media/../etc"`, `"media/a/../../x"`, `"/etc/passwd"` and `"media\\..\\x"` → `ErrOutsideRoot`.
  - `TestSplit_UnknownRoot`: `"nope/x"` → `ErrUnknownRoot`.
  - `TestAbs_SymlinkEscape`: a symlink inside the root pointing outside it → `ErrOutsideRoot`. A symlink to a place inside the root → ok. (Skip on Windows if creating symlinks fails.)
  - `TestSplit_Unicode`: `"media/日本 #1/写真 100%.jpg"` → rel unchanged.
- [ ] **Step 2:** `go test ./internal/pathsafe/` → FAIL.
- [ ] **Step 3:** Implement with `path.Clean` on the rel part (reject if the result starts with `..` or is absolute) and `filepath.EvalSymlinks` with a prefix check against the evaluated root.
- [ ] **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat: path safety for client paths`.

### Task 4: Media kinds and item-folder detection

**Files:**
- Create: `internal/media/kind.go`, `internal/media/item.go`
- Test: `internal/media/kind_test.go`, `internal/media/item_test.go`

**Interfaces:**
- Produces:
  ```go
  type Kind string // "dir","image","video","audio","subtitle","other"
  func KindOf(name string) Kind          // by lowercased extension
  func BrowserImage(name string) bool    // jpg jpeg png webp gif bmp avif
  type Child struct{ ID int64; Name string; Kind Kind; HasEmbeddedArt bool }
  type Item struct {
      FolderImg, CoverVideo, CoverImage int64 // 0 = absent
      Main []int64                            // ordered by name
  }
  func DetectItem(children []Child) (Item, bool)
  type Source struct{ Kind string; FileID int64; Embedded bool } // Kind: "image","video","generated","none"
  func TileSource(it Item, children []Child) Source
  func HoverSource(it Item, children []Child) Source
  ```
- Extension sets (spec §4). Image: jpg jpeg png webp gif bmp heic heif avif cr2 nef arw dng. Video: mp4 mkv ts mov avi webm m4v. Audio: mp3 wav m4a flac. Subtitle: srt vtt ass ssa sub idx smi sami ttml dfxp lrc sup.

- [ ] **Step 1: Write failing tests**
  - `TestKindOf`: `"A.MKV"`→video, `"x.ts"`→video, `"s.ass"`→subtitle, `"p.HEIC"`→image, `"a.wav"`→audio, `"readme"`→other.
  - `TestDetectItem_VideoItem`: `folder.jpg`, `cover.mp4`, `video.mp4` → ok. FolderImg=folder.jpg, CoverVideo=cover.mp4, Main=[video.mp4].
  - `TestDetectItem_CoverJpgOnly`: `cover.jpg` + `audio.mp3` → ok (no folder.jpg needed).
  - `TestDetectItem_CaseInsensitive`: `Folder.JPG`, `COVER.MP4`, `Video.mp4` → detected as above.
  - `TestDetectItem_NoMain`: `folder.jpg` + `cover.mp4` only → not an item (cover.* never counts as main).
  - `TestDetectItem_PlainFolder`: only photos → not an item.
  - `TestDetectItem_FolderPngWebp`: `folder.png` or `folder.webp` is accepted as FolderImg.
  - `TestTileSource_Order`: folder.jpg → `{image, folderID}`; no folder.* but cover.jpg → `{image, coverJpgID}`; only cover.mp4 → `{video, coverMp4ID}` (meaning its first frame); nothing → `{generated, mainID}`.
  - `TestHoverSource_Table` covers the spec §3 precedence for audio items, with one case per table row: (art=yes, mp4=no)→`{image, audioID, Embedded:true}`; (no, yes)→`{video, mp4ID}`; (no, no, cover.jpg present)→`{image, coverJpgID}`; (yes, yes)→`{video, mp4ID}`. For video items, embedded art is never used: (cover.mp4)→video, (cover.jpg only)→image. Nothing available → `{none}`.
- [ ] **Step 2:** `go test ./internal/media/` → FAIL.
- [ ] **Step 3:** Implement. Embedded art counts only when `len(Main)==1` and that main file is audio with `HasEmbeddedArt`.
- [ ] **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat: media kinds and item-folder rules`.

### Task 5: Subprocess runner and ffprobe wrapper

**Files:**
- Create: `internal/execx/runner.go`, `internal/probe/probe.go`, `internal/probe/testdata/*.json` (captured ffprobe outputs)
- Test: `internal/probe/probe_test.go`

**Interfaces:**
- Produces:
  ```go
  // execx
  type Runner interface{ Run(ctx context.Context, name string, args ...string) (stdout []byte, err error) }
  type OS struct{ Nice int }            // prefixes "nice -n N" on linux when Nice>0
  type Fake struct{ Calls [][]string; Respond func(name string, args []string) ([]byte, error) }
  // probe
  type Result struct {
      Width, Height int; DurationMs int64; VideoCodec, AudioCodec string
      HasEmbeddedArt bool; Broken string // "" when ok
  }
  func Probe(ctx context.Context, r execx.Runner, absPath string) Result
  ```
- The ffprobe command is `ffprobe -v error -print_format json -show_format -show_streams <path>`. Images also go through ffprobe for their dimensions (it handles jpg, png, webp and heic). RAW files get dimensions from `exiftool -j -ImageWidth -ImageHeight`.

- [ ] **Step 1: Write failing tests** using the JSON fixtures (hand-written, matching real ffprobe output shape):
  - `TestProbe_Video4KHEVC`: width 3840, height 2160, VideoCodec `hevc`, AudioCodec `aac`, DurationMs 2000.
  - `TestProbe_MP3WithArt`: a stream with `disposition.attached_pic==1` → `HasEmbeddedArt=true`, and VideoCodec stays `""` (attached pictures are not video).
  - `TestProbe_WavNoArt`: `HasEmbeddedArt=false`.
  - `TestProbe_Broken`: the runner returns an error whose stderr contains `moov atom not found` → `Broken=="corrupt or incomplete file (moov atom not found)"`.
  - `TestProbe_NoStreams`: valid JSON with zero streams → `Broken=="no media streams"`.
  - `TestFake_RecordsCalls`: `Fake.Calls[0][0]=="ffprobe"`.
- [ ] **Step 2:** `go test ./internal/probe/ ./internal/execx/` → FAIL.
- [ ] **Step 3:** Implement. `OS.Run` uses `exec.CommandContext`. On a non-zero exit it returns an error that includes the stderr text (wrap it as `*execx.ExitError{Stderr string}`).
- [ ] **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat: subprocess runner and ffprobe wrapper`.

### Task 6: Persisted priority job queue

**Files:**
- Create: `internal/jobs/queue.go`, `internal/events/bus.go`
- Test: `internal/jobs/queue_test.go`, `internal/events/bus_test.go`

**Interfaces:**
- Produces:
  ```go
  // events
  type Event struct{ Type string; Data any }        // Types used in Phase 1: "thumb", "dir", "scan"
  type Bus struct{...}; func NewBus() *Bus
  func (b *Bus) Publish(e Event); func (b *Bus) Subscribe() (<-chan Event, func())
  // jobs
  const (PrioVisible=100; PrioPlayback=80; PrioFolder=50; PrioBackground=10)
  type Handler func(ctx context.Context, j Job) error
  type Job struct{ ID int64; Kind string; TargetID int64; Arg string; Priority int; Attempts int }
  func New(db *sql.DB, workers int) *Queue
  func (q *Queue) Handle(kind string, h Handler)
  func (q *Queue) Enqueue(kind string, target int64, arg string, prio int) error // dedupes; raises prio if pending
  func (q *Queue) Bump(kind string, target int64, arg string, prio int) error    // raise only, never lower
  func (q *Queue) Start(ctx context.Context); func (q *Queue) Wait()             // Wait for tests
  ```
- Behaviour: workers pick the highest-priority job, oldest first. On startup, `running` rows are reset to `queued`. A failed job is retried up to 3 attempts in total, with backoff (1 s, 5 s), then set to `failed` with the error. Completed rows are deleted.

- [ ] **Step 1: Write failing tests**
  - `TestEnqueue_Dedupes`: enqueuing the same job twice leaves one row, with the higher priority kept.
  - `TestOrder_PriorityThenAge`: enqueue jobs at priorities 10, 100, 50 → handled in the order 100, 50, 10 (workers=1).
  - `TestBump_RaisesOnly`: bumping 50→100 changes it; bumping 100→10 leaves it unchanged.
  - `TestRetry_ThenFailed`: a handler that always errors → 3 attempts, `state='failed'`, error stored. (Inject a backoff function so the test runs fast.)
  - `TestRestart_RequeuesRunning`: a row left in `running` → handled after `Start`.
  - `TestWorkers_Bounded`: workers=2 with 10 slow jobs → at most 2 concurrent.
  - `TestBus_FanOut`: two subscribers both receive the event, and unsubscribing closes the channel.
- [ ] **Step 2:** FAIL.
- [ ] **Step 3:** Implement. Claim a job by `UPDATE jobs SET state='running' WHERE id=(SELECT id FROM jobs WHERE state='queued' ORDER BY priority DESC, id ASC LIMIT 1) RETURNING ...`. Idle workers wait on a notify channel.
- [ ] **Step 4:** PASS (`go test -race ./internal/jobs/ ./internal/events/`).
- [ ] **Step 5:** Commit `feat: persisted priority job queue and event bus`.

### Task 7: Indexer scan

**Files:**
- Create: `internal/index/store.go`, `internal/index/scan.go`
- Test: `internal/index/scan_test.go`

**Interfaces:**
- Consumes: `db.Open`, `pathsafe.Roots`, `media.KindOf/DetectItem`, `jobs.Queue.Enqueue`, `events.Bus`
- Produces:
  ```go
  type FileRow struct{ ID int64; Root, Rel, ParentRel, Name string; IsDir bool; Kind media.Kind
      Size, MTime int64; Width, Height int; DurationMs int64; HasEmbeddedArt bool; Broken string }
  type Store struct{ DB *sql.DB }
  func (s Store) Children(root, parentRel string) ([]FileRow, error)
  func (s Store) Get(id int64) (FileRow, error)
  func (s Store) Item(dirID int64) (media.Item, bool, error)
  func (s Store) SetProbe(id int64, p probe.Result, mtime int64) error
  type Scanner struct{ Store Store; Roots pathsafe.Roots; Q *jobs.Queue; Bus *events.Bus; ShowHidden bool }
  func (s *Scanner) ScanAll(ctx context.Context) error
  func (s *Scanner) ScanDir(ctx context.Context, root config.Root, rel string, recursive bool) error
  ```
- Behaviour:
  - Upsert by (root, rel). Unchanged (size, mtime) leaves the row untouched.
  - Deletes rows whose files vanished, including their descendants.
  - Skips dot-names unless `ShowHidden`.
  - Recomputes `item_folders` for each scanned directory.
  - Enqueues `probe` jobs (`PrioBackground`) for new or changed media files, and for files with `broken` set whose mtime is now different from `probed_mtime`.
  - Publishes `Event{Type:"dir", Data:"<root>/<parentRel>"}` once for each changed directory.
  - A `probe` job handler (registered in `main.go`) calls `probe.Probe`, `Store.SetProbe`, and then enqueues `thumb` jobs (Task 9).

- [ ] **Step 1: Write failing tests** (temp dir library, real SQLite, `jobs.Queue` not started; assertions on its rows):
  - `TestScan_IndexesTree`: dirs and files are present, with correct `kind` and `parent_rel`.
  - `TestScan_Unchanged_NoNewJobs`: a second `ScanAll` adds no probe jobs.
  - `TestScan_ChangedFile_Reprobes`: changing the mtime → a probe job is enqueued.
  - `TestScan_RemovesVanished`: deleting a dir → its rows and descendants are gone.
  - `TestScan_ItemFolder`: a dir with `folder.jpg`, `cover.mp4` and `video.mp4` → an `item_folders` row with the right ids.
  - `TestScan_SkipsHidden`: `.trash/x.jpg` is not indexed. With `ShowHidden=true` it is.
  - `TestScan_ReprobesBrokenWhenMtimeChanges`: a row with `broken` set and `probed_mtime=100`, whose file mtime is now 200 → a probe job is enqueued. If the mtime is still 100 → no job.
  - `TestScan_PublishesDirEvent`: a subscriber receives `dir` for the changed folder only.
- [ ] **Step 2:** FAIL.
- [ ] **Step 3:** Implement with `filepath.WalkDir`, batching writes 500 rows per transaction.
- [ ] **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat: indexer scan with item-folder detection`.

### Task 8: File watcher

**Files:**
- Create: `internal/index/watch.go`
- Test: `internal/index/watch_test.go`

**Interfaces:**
- Consumes: `Scanner.ScanDir`
- Produces:
  ```go
  type Watcher struct{ S *Scanner; Debounce, StableWait time.Duration; Rescan time.Duration; Warn func(string) }
  func (w *Watcher) Run(ctx context.Context) error
  func (w *Watcher) Degraded() string // "" or reason, shown in /api/health
  ```
- Behaviour:
  - Watches every indexed directory, and adds watches for directories that are created later.
  - Events are coalesced per directory over `Debounce` (default 2 s). Then `ScanDir(dir, recursive=false)` runs, or a recursive scan for a newly created dir.
  - A file whose size changed between two `stat`s `StableWait` (default 2 s) apart is rechecked later and not probed yet.
  - A full rescan runs every `Rescan` (default `ME_RESCAN_INTERVAL`).
  - If `Add` fails (e.g. `ENOSPC`, meaning the inotify limit was hit), `Degraded()` returns `"file watching limited: <err>; relying on periodic rescan"`, `Warn` is called once, and the watcher keeps running.

- [ ] **Step 1: Write failing tests** (with short durations: Debounce 50 ms, StableWait 50 ms):
  - `TestWatcher_NewFileIndexed`: create `a.jpg` → a row appears within 1 s.
  - `TestWatcher_DebouncesBurst`: 50 files created at once → `ScanDir` called ≤ 3 times (count it with a scanner hook).
  - `TestWatcher_WaitsForStableSize`: append to `v.mp4` every 20 ms for 200 ms → no probe job while it's growing; exactly one after it stops.
  - `TestWatcher_NewSubdirWatched`: create `sub/`, then `sub/x.jpg` → indexed.
  - `TestWatcher_FallsBackWhenAddFails`: with an injected `add` func that returns `syscall.ENOSPC` → `Degraded()` is non-empty, `Warn` is called once, and the periodic rescan still indexes a new file.
- [ ] **Step 2:** FAIL.
- [ ] **Step 3:** Implement with fsnotify. The `add` func is a field (default `fsw.Add`) so the test can inject failures.
- [ ] **Step 4:** PASS (`go test -race ./internal/index/`).
- [ ] **Step 5:** Commit `feat: debounced file watcher with rescan fallback`.

### Task 9: Thumbnail generation

**Files:**
- Create: `internal/thumbs/thumbs.go`, `internal/thumbs/hw.go`
- Test: `internal/thumbs/thumbs_test.go`, `internal/thumbs/thumbs_integration_test.go` (`//go:build integration`)

**Interfaces:**
- Consumes: `execx.Runner`, `index.Store`, `jobs.Queue`, `events.Bus`, `media.TileSource/HoverSource`
- Produces:
  ```go
  type Variant string // "256","512","2048","sprite","art256","art512"
  func Key(root, rel string, size, mtime int64) string // hex sha256(root\x00rel\x00size\x00mtime)[:32]
  type Gen struct{ R execx.Runner; Store index.Store; CacheDir string; VAAPI bool; Bus *events.Bus }
  func (g *Gen) Path(f index.FileRow, v Variant) string       // <cache>/<key[:2]>/<key>_<v>.webp
  func (g *Gen) Exists(f index.FileRow, v Variant) bool
  func (g *Gen) Generate(ctx context.Context, f index.FileRow, v Variant) error // writes atomically (tmp + rename)
  func DetectVAAPI(ctx context.Context, r execx.Runner) bool // `vainfo --display drm --device /dev/dri/renderD128` exit 0 and output has "VAEntrypointVLD"
  ```
- Commands (exact flags; output is WebP quality 80):
  - **Image (browser format or HEIC):** `vipsthumbnail <in> --size <N>x<N> --export-profile srgb -o <tmp>.webp[Q=80]`.
  - **RAW:** `exiftool -b -PreviewImage <in>` → write to a temp jpg → vipsthumbnail as above.
  - **Video frame:** `ffmpeg -v error [-hwaccel vaapi -hwaccel_device /dev/dri/renderD128] -ss <dur*0.10 s> -i <in> -frames:v 1 -vf scale=<N>:<N>:force_original_aspect_ratio=decrease -y <tmp>.webp`. If the hwaccel attempt fails, retry once without `-hwaccel`.
  - **cover.mp4 tile:** same as the video frame but with `-ss 0`.
  - **Sprite (plain videos only):** 10 frames at 5%, 15% … 95%. Each frame is scaled to 256 wide, then joined horizontally (`tile=10x1`) into one WebP.
  - **Embedded art:** `ffmpeg -v error -i <in> -map 0:v:0 -frames:v 1 -vf scale=<N>:<N>:force_original_aspect_ratio=decrease -y <tmp>.webp`.
- Job handler `thumb` (target = file id, arg = variant):
  - Generates the variant, then publishes `Event{Type:"thumb", Data:{id, variant}}`.
  - Failures set `files.broken` to `"thumbnail failed: <first stderr line>"`, but only for media kinds where probing also failed. Otherwise the thumb is just marked failed and the tile shows a generic icon.
- After a successful probe (Task 7 handler):
  - Images and videos get `256` and `512` at `PrioBackground`. Plain videos also get `sprite`.
  - Audio with embedded art gets `art256` and `art512`.
  - Item-folder cover.mp4 files get `256` and `512` (first frame).

- [ ] **Step 1: Write failing unit tests** (`execx.Fake`):
  - `TestKey_StableAndSensitive`: same inputs → same key; changing size, mtime or rel → a different key.
  - `TestGenerate_ImageArgs`: a jpg at 512 → the call is `vipsthumbnail` with `--size 512x512`, and the output path ends with `_512.webp`.
  - `TestGenerate_VideoSeeksTenPercent`: DurationMs 60000 → args contain `-ss 6.000`.
  - `TestGenerate_VAAPIFallback`: VAAPI=true and the first ffmpeg call errors → a second call without `-hwaccel`, and success.
  - `TestGenerate_RAWUsesExiftool`: `.cr2` → `exiftool` first, then `vipsthumbnail`.
  - `TestGenerate_EmbeddedArtMap`: `art256` on an mp3 → args contain `-map 0:v:0`.
  - `TestGenerate_Atomic`: a runner that fails mid-way → no file left at `Path()`.
- [ ] **Step 2:** `go test ./internal/thumbs/` → FAIL.
- [ ] **Step 3:** Implement `Gen` and `DetectVAAPI`, and register the `thumb` handler in `main.go`.
- [ ] **Step 4:** Unit tests PASS.
- [ ] **Step 5: Integration test** (runs in the Docker test image from Task 13): `TestIntegration_RealThumbs` generates `256` for the fixture jpg, heic, 4K hevc mp4, mp3-with-art (`art256`) and a sprite. Each output decodes with `vipsheader`, and its long edge is ≤ 256 (sprite: width 2560).
- [ ] **Step 6:** Commit `feat: thumbnail and sprite generation with VAAPI fallback`.

### Task 10: Auth

**Files:**
- Create: `internal/auth/auth.go`
- Test: `internal/auth/auth_test.go`

**Interfaces:**
- Produces:
  ```go
  type User struct{ ID int64; Username string; IsAdmin bool }
  type Service struct{ DB *sql.DB; Now func() time.Time }
  func (s *Service) NeedsSetup() (bool, error)
  func (s *Service) CreateFirstAdmin(username, password string) (User, error) // ErrSetupDone if any user exists
  func (s *Service) Login(username, password string) (token, csrf string, u User, err error)
  func (s *Service) Logout(token string) error
  func (s *Service) Middleware(next http.Handler) http.Handler // sets user in ctx; 401 JSON if missing; 403 if non-GET without matching X-CSRF-Token
  func UserFrom(ctx context.Context) (User, bool)
  func (s *Service) CSRF(token string) (string, error)
  ```
- Rules:
  - Password at least 8 characters. bcrypt cost 12.
  - The token is 32 random bytes in base64url, and only `sha256(token)` is stored.
  - Cookie `me_session`: HttpOnly, SameSite=Strict, Path=/. `Secure` is set when `r.TLS != nil` or `X-Forwarded-Proto: https`. It expires after 30 days.
  - Login throttling: 5 failures per username or IP in 1 minute → `ErrThrottled` (HTTP 429).

- [ ] **Step 1: Write failing tests**
  - `TestSetup_OnlyOnce`: the first call ok, the second → `ErrSetupDone`.
  - `TestSetup_ShortPassword`: `"short"` → error.
  - `TestLogin_WrongPassword`: → `ErrBadCredentials`.
  - `TestLogin_Throttle`: 5 bad attempts, then a correct one → `ErrThrottled`. After 61 s (fake `Now`) → ok.
  - `TestMiddleware_RequiresSession`: no cookie → 401.
  - `TestMiddleware_CSRF`: a POST with a valid cookie but no header → 403. With the header → 200. A GET without the header → 200.
  - `TestSession_Expired`: a session past `expires_at` → 401.
  - `TestTokenNotStoredPlain`: the `sessions.token_hash` value differs from the token.
- [ ] **Step 2:** FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat: single-admin setup, sessions and CSRF`.

### Task 11: Browse API

**Files:**
- Create: `internal/api/server.go`, `internal/api/browse.go`
- Test: `internal/api/browse_test.go`

**Interfaces:**
- Consumes: `auth.Service`, `index.Store`, `pathsafe.Roots`, `media.TileSource/HoverSource`, `thumbs.Gen.Exists`, `jobs.Queue.Bump`
- Produces (JSON; all routes need auth except setup, login and health):
  ```
  GET  /api/setup            → {"needsSetup":bool}
  POST /api/setup            {username,password} → 200 + session cookie + {"csrf":...}
  POST /api/login            {username,password} → same as setup
  POST /api/logout
  GET  /api/me               → {"username","isAdmin","csrf"}
  GET  /api/roots            → [{"name":"media"}]
  GET  /api/tree?path=P      → [{"name","path","hasChildren"}]   (directories only, sorted by name, natural order)
  GET  /api/ls?path=P&sort=name|size|mtime|kind&order=asc|desc → {"path":P,"entries":[Entry]}
  GET  /api/settings         → UserSettings ; PUT /api/settings (partial merge)
  ```
  ```go
  type Entry struct {
      ID int64 `json:"id"`; Name string `json:"name"`; Path string `json:"path"`; Kind string `json:"kind"`
      Size int64 `json:"size"`; MTime int64 `json:"mtime"`; Width int `json:"width,omitempty"`; Height int `json:"height,omitempty"`
      DurationMs int64 `json:"durationMs,omitempty"`; Broken string `json:"broken,omitempty"`
      Thumb string `json:"thumb,omitempty"`   // URL e.g. "/api/thumb/123" or "" if none applicable
      Mosaic []int64 `json:"mosaic,omitempty"` // plain dirs: up to 4 image/video file ids for a 2x2 tile
      Item *ItemInfo `json:"item,omitempty"`
  }
  type ItemInfo struct {
      Tile string `json:"tile"`                 // thumb URL from TileSource
      Hover *HoverInfo `json:"hover,omitempty"` // from HoverSource; nil when "none"
      Main []int64 `json:"main"`
  }
  type HoverInfo struct{ Kind string `json:"kind"`; URL string `json:"url"` } // "video" → /api/file/{id}; "image" → /api/thumb/{id}?v=512 or /api/art/{id}?v=512
  type UserSettings struct{ HoverSound bool `json:"hoverSound"`; HoverDelayMs int `json:"hoverDelayMs"`
      HoverVolume float64 `json:"hoverVolume"`; TileSize int `json:"tileSize"`; View string `json:"view"` }
  // defaults: false, 300, 0.6, 160, "grid"; validation: delay 0..2000, volume 0..1, tileSize 96..384, view grid|details
  ```
- Behaviour:
  - Directories are listed first, then files. Name sort is natural and case-insensitive (`ep2` before `ep10`).
  - `ls` bumps missing `256` thumbs for the first 200 entries to `PrioVisible`.
  - Errors are JSON `{"error":msg}`: 400 bad path, 404 not found, 401, 403.

- [ ] **Step 1: Write failing tests** (`httptest`, seeded DB, a logged-in client helper):
  - `TestLs_DirsFirstNaturalSort`: entries `[sub, ep2.mp4, ep10.mp4]`.
  - `TestLs_ItemFolderEntry`: a folder entry with `item.tile` pointing at its folder.jpg thumb, `item.hover.kind=="video"`, and `item.main` of length 1.
  - `TestLs_AudioItemHoverEmbeddedArt`: audio with art and no cover.mp4 → `hover.url` starts with `/api/art/`.
  - `TestLs_PlainDirMosaic`: a folder of 6 jpgs → `mosaic` has 4 ids.
  - `TestLs_BrokenShown`: a broken file → `broken` is non-empty and the entry is still listed.
  - `TestLs_RejectsTraversal`: `path=media/../..` → 400.
  - `TestLs_UnicodeAndReservedChars`: `path=` the URL-encoded `media/日本 #1` → 200, and an entry named `写真 100%.jpg` whose `path` round-trips.
  - `TestLs_10kEntriesUnder200ms`: seed 10,000 rows in one dir → the response arrives in under 200 ms (skip with `-short`).
  - `TestLs_BumpsVisibleThumbs`: a missing thumb gets a job at priority 100.
  - `TestSettings_DefaultsAndValidation`: a GET returns the defaults. A PUT of `{"hoverDelayMs":5000}` → 400. A PUT of `{"hoverSound":true}` → persisted, other fields unchanged.
  - `TestAuth_RoutesProtected`: `/api/ls` without a session → 401. `/api/setup` GET → 200.
  - `TestTree_DirsOnly`: returns directories only, with `hasChildren` correct.
- [ ] **Step 2:** FAIL.
- [ ] **Step 3:** Implement with Go 1.22+ `http.ServeMux` patterns.
- [ ] **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat: browse API (roots, tree, ls, settings)`.

### Task 12: Media, thumbnail and event endpoints

**Files:**
- Create: `internal/api/media.go`
- Test: `internal/api/media_test.go`

**Interfaces:**
- Consumes: `thumbs.Gen`, `jobs.Queue`, `events.Bus`, `index.Store`, `pathsafe.Roots`, `index.Watcher.Degraded`
- Produces:
  ```
  GET /api/file/{id}           raw file via http.ServeContent (Range, If-Modified-Since); Content-Type by extension
  GET /api/thumb/{id}?v=256|512 webp; if missing: Bump to PrioVisible and return 202 {"pending":true}
  GET /api/art/{id}?v=256|512   embedded audio art (variants art256/art512), same 202 behaviour
  GET /api/sprite/{id}          sprite webp or 202
  GET /api/preview/{id}         2048 webp for heic/raw (generated on demand, PrioVisible); 400 for browser-native images
  GET /api/events               SSE: "event: thumb\ndata: {\"id\":..,\"v\":\"256\"}" and "event: dir\ndata: \"media/a\"", heartbeat comment every 25 s
  GET /api/health               {"ok":true,"version":"…","vaapi":bool,"watch":"" | reason}  (no auth)
  ```
  Cached images are sent with `Cache-Control: private, max-age=31536000, immutable` and an `ETag` set to the key. The URL changes with the key when the file changes, because `Entry.Thumb` contains `?k=<key[:8]>`.

- [ ] **Step 1: Write failing tests**
  - `TestFile_RangeRequest`: `Range: bytes=0-9` → 206 with 10 bytes.
  - `TestFile_IDOutsideRoots`: a row whose resolved path is outside the root (planted symlink) → 403.
  - `TestThumb_PendingThenReady`: missing → 202 and a job at prio 100. After the file is written → 200 `image/webp` with the immutable cache header.
  - `TestPreview_RejectsNativeImage`: jpg → 400. HEIC → 202.
  - `TestEvents_StreamsThumbEvent`: connect, publish a `thumb` event → the client reads `event: thumb`.
  - `TestHealth_NoAuth`: 200 without a session, and the `vaapi` field is present.
- [ ] **Step 2:** FAIL.
- [ ] **Step 3:** Implement. Wire everything in `cmd/media-explorer/main.go`: config, `db.Open(DataDir/me.db)`, roots, queue (`ThumbWorkers`), probe + thumb handlers, `ScanAll` in the background, watcher, API, listening on `:Port`, and graceful shutdown on SIGTERM.
- [ ] **Step 4:** PASS (`go test -race ./...`).
- [ ] **Step 5:** Commit `feat: file, thumbnail, SSE and health endpoints`.

### Task 13: Docker image, compose and fixtures

**Files:**
- Create: `Dockerfile`, `docker-compose.yml`, `docker-compose.test.yml`, `.dockerignore`, `testdata/gen-fixtures.sh`, `scripts/hwcheck.sh`, `README.md` (setup steps only)

**Interfaces:**
- Produces:
  - The image `media-explorer` exposing 8750.
  - Test service `test`, which runs `go test -tags integration ./...` in the runtime image after `gen-fixtures.sh`.
  - The fixture library at `testdata/library/` with:
    - `Movies/Item A/{folder.jpg,cover.mp4,video.mp4}`.
    - `Music/Song B/{folder.jpg,audio.mp3}`, where the mp3 has embedded art.
    - `Music/Song C/{cover.jpg,audio.wav}`, where the wav has no art.
    - `Music/Song D/{Folder.JPG,COVER.MP4,audio.mp3}`, where the mp3 has art.
    - `Photos/` with 6 jpgs, 1 png, 1 heic and 1 webp.
    - `Mixed/` with jpgs and a plain `clip.mkv`.
    - `Broken/truncated.mp4`.
    - `日本 #1/写真 100%.jpg`.
    - `4K/hevc10.mkv`: 2 s, 3840×2160, HEVC main10.
- Dockerfile stages:
  1. `node:22-bookworm-slim` runs `npm ci && npm run build` in `web/`.
  2. `golang:1.25-trixie` runs `CGO_ENABLED=0 go build -o /out/media-explorer ./cmd/media-explorer`, copying `web/dist` first.
  3. `debian:trixie-slim` enables `non-free non-free-firmware` components, then `apt-get install --no-install-recommends ffmpeg libvips-tools libimage-exiftool-perl intel-media-va-driver-non-free vainfo ca-certificates tini`. It adds a non-root user `me` (uid 1000) and sets `ENTRYPOINT ["tini","--","/usr/local/bin/media-explorer"]`, with `EXPOSE 8750` and a `HEALTHCHECK` that curls `/api/health` (install `curl`).
- `docker-compose.yml`: exactly the spec §8 `app` block (`build: .`, ports `8750:8750`, `/dev/dri`, `group_add`, volumes, env). The `whisper` and `scripts` blocks are left as commented-out placeholders for Phases 4 and 6.

- [ ] **Step 1:** Write `gen-fixtures.sh` (ffmpeg `testsrc2` and `sine` sources; `-disposition:v attached_pic` for the mp3 art; truncate an mp4 with `head -c 20000`).
- [ ] **Step 2:** Write the Dockerfile and both compose files.
- [ ] **Step 3:** Run `docker compose -f docker-compose.test.yml run --rm test` → all Go unit and integration tests PASS, including `TestIntegration_RealThumbs`.
- [ ] **Step 4:** Run `docker compose up -d --build`, then `curl -s localhost:8750/api/health` → `{"ok":true,...}`.
- [ ] **Step 5:** `scripts/hwcheck.sh` (run on the N95) checks that `vainfo` lists `VAProfileHEVCMain10 : VAEntrypointVLD`, then times a 512 px thumbnail of `4K/hevc10.mkv` with `-hwaccel vaapi`. It prints `PASS` when it completes in under 2 s.
- [ ] **Step 6:** Commit `build: docker image, compose and test fixtures`.

### Task 14: Web app shell — setup, login, layout, navigation

**Files:**
- Create: `web/package.json`, `web/vite.config.ts`, `web/tsconfig.json`, `web/index.html`, `web/src/main.ts`, `web/src/App.svelte`, `web/src/lib/api.ts`, `web/src/lib/nav.ts`, `web/src/components/{Setup,Login,Layout,Tree,Breadcrumb,Toolbar}.svelte`, `web/embed.go`
- Test: `web/src/lib/nav.test.ts`, `web/src/lib/api.test.ts`

**Interfaces:**
- Consumes: the Task 11/12 endpoints.
- Produces:
  ```ts
  // api.ts — all calls send credentials and X-CSRF-Token on non-GET; 401 → emits 'unauthorized'
  export type Entry = { id:number; name:string; path:string; kind:'dir'|'image'|'video'|'audio'|'subtitle'|'other';
    size:number; mtime:number; width?:number; height?:number; durationMs?:number; broken?:string;
    thumb?:string; mosaic?:number[]; item?:{ tile:string; hover?:{kind:'video'|'image'; url:string}; main:number[] } }
  export type UserSettings = { hoverSound:boolean; hoverDelayMs:number; hoverVolume:number; tileSize:number; view:'grid'|'details' }
  export const api: { ls(path:string, sort?:string, order?:string):Promise<{path:string; entries:Entry[]}>;
    tree(path:string):Promise<{name:string;path:string;hasChildren:boolean}[]>; roots():Promise<{name:string}[]>;
    me():Promise<{username:string;isAdmin:boolean;csrf:string}>; settings():Promise<UserSettings>;
    saveSettings(p:Partial<UserSettings>):Promise<UserSettings>; setup(u:string,p:string):Promise<void>;
    login(u:string,p:string):Promise<void>; logout():Promise<void>; events(on:(type:string,data:any)=>void):()=>void }
  // nav.ts — history like Explorer
  export function createNav(start:string): { current:string; back():string|null; forward():string|null;
    up():string|null; go(path:string):void; canBack:boolean; canForward:boolean }
  export function toHash(path:string):string; export function fromHash(hash:string):string // "#/b/<encoded path>"
  ```
- UI:
  - The Setup screen appears when `needsSetup`, otherwise Login.
  - Layout has three panes: the tree (lazy-expanding via `/api/tree`), the main area, and the preview pane (Task 17). The tree and preview collapse into drawers below 768 px.
  - Breadcrumb segments can be clicked. Clicking empty breadcrumb space turns it into a text input where you can type a path and press Enter to go there.
  - Toolbar: back, forward, up, a view toggle, the size slider and the sound toggle (both wired in Tasks 15–16).
  - Keyboard shortcuts: Alt+←/→ for back/forward, Alt+↑ or Backspace for up.
  - The URL hash reflects the current path, so refreshing the page keeps your place.

- [ ] **Step 1: Write failing Vitest tests**
  - `nav: back/forward/up`: `go(a/b)`, `go(a/b/c)`, `back()`→`a/b`, `forward()`→`a/b/c`, `up()`→`a/b`. After `go(x)`, forward history is cleared. `up()` at a root → null.
  - `nav: hash round-trip`: `fromHash(toHash("media/日本 #1"))==="media/日本 #1"`.
  - `api: csrf header on PUT`: a mocked fetch receives an `X-CSRF-Token` equal to the value from `me()`.
  - `api: 401 emits unauthorized`.
- [ ] **Step 2:** `npm --prefix web test` → FAIL.
- [ ] **Step 3:** Implement. Vite builds to `web/dist`. `web/embed.go` (`package web`, `//go:embed all:dist`) is served at `/` by `api/server.go`, with SPA fallback to `index.html`. Dev proxy: `/api` → `localhost:8750`.
- [ ] **Step 4:** `npm --prefix web test` PASS. `npm --prefix web run build` ok. `go build ./...` ok.
- [ ] **Step 5:** Commit `feat(web): app shell with setup, login, tree and navigation`.

### Task 15: Grid and details views, virtualisation, selection

**Files:**
- Create: `web/src/lib/virtual.ts`, `web/src/lib/selection.ts`, `web/src/lib/sort.ts`, `web/src/components/{Grid,Details,Browser}.svelte`
- Test: `web/src/lib/virtual.test.ts`, `web/src/lib/selection.test.ts`, `web/src/lib/sort.test.ts`

**Interfaces:**
- Produces:
  ```ts
  // virtual.ts
  export type Layout = { cols:number; tile:number; gap:number; rowH:number; rows:number; totalH:number }
  export function computeLayout(count:number, width:number, tile:number, gap?:number /*8*/, labelH?:number /*36*/):Layout
  export function visibleRange(l:Layout, scrollTop:number, viewportH:number, overscanRows?:number /*2*/):[number,number]
  export function indexAt(l:Layout, x:number, y:number):number|null
  export function indicesInRect(l:Layout, r:{x:number;y:number;w:number;h:number}):number[]
  // selection.ts — Explorer semantics
  export type Sel = { selected:Set<number>; anchor:number|null; focus:number|null }
  export function click(s:Sel, i:number, mods:{ctrl:boolean; shift:boolean}):Sel
  export function selectAll(s:Sel, count:number):Sel; export function clear():Sel
  export function moveFocus(s:Sel, key:'ArrowLeft'|'ArrowRight'|'ArrowUp'|'ArrowDown'|'Home'|'End', cols:number, count:number, shift:boolean):Sel
  export function rubberBand(s:Sel, hits:number[], ctrl:boolean):Sel
  // sort.ts
  export function sortEntries(e:Entry[], by:'name'|'size'|'mtime'|'kind', order:'asc'|'desc'):Entry[] // dirs first, natural name
  ```
- UI:
  - **Grid:** absolutely positioned tiles and only the visible range is rendered. The tile size comes from the slider (96–384, saved to `settings.tileSize`). Tiles use the 256 thumb when the tile is ≤ 200 px, otherwise 512.
  - **Details:** a virtualised table with columns Name, Type, Size, Date modified, Resolution and Duration. Clicking a column header sorts (saved for the session).
  - **Mouse:** click, Ctrl/Shift click, rubber-band drag on empty space, Ctrl+A, Esc. Double-click or Enter opens: a dir navigates; an item folder with exactly one main file opens the preview pane in play mode (Task 17), and with several it opens the folder; an image opens the viewer; other files open the preview pane. Ctrl+Enter, or right-click → Open folder, always opens the folder.
  - **Context menu (Phase 1 items only):** Open, Open folder, Open in new tab (`/api/file/{id}`), Properties (the preview pane). Later phases add their items here.

- [ ] **Step 1: Write failing tests**
  - `computeLayout(1000, 1000, 160)` → `cols==5` (160+8 per column fits 5 in 1000), and `rows==200`.
  - `visibleRange(l, scrollTop=rowH*50, viewportH=rowH*4)` → `[ (50-2)*5, (54+2)*5 ]`, clamped to the count.
  - `visibleRange` on 10,000 items returns at most `(visibleRows+4)*cols` items.
  - `indicesInRect` covering 2×2 tiles from the origin → `[0,1,5,6]` for cols=5.
  - selection: click 3 → {3}. Ctrl-click 5 → {3,5}. Shift-click 8 with anchor 5 → {5..8}. Ctrl+Shift-click 1 → {1..5} ∪ previous. Ctrl-click a selected item removes it.
  - `moveFocus` ArrowDown with cols=5 from 2 → focus 7, clamped at the last index. Shift extends the selection from the anchor.
  - `sortEntries` by size desc keeps dirs first. The natural name sort orders `ep2` before `ep10`, and is case-insensitive.
- [ ] **Step 2:** FAIL.
- [ ] **Step 3:** Implement the libs and components.
- [ ] **Step 4:** Tests PASS. Manual check: the Mixed fixture folder renders in both views.
- [ ] **Step 5:** Commit `feat(web): virtualised grid/details views with Explorer selection`.

### Task 16: Tiles, hover covers, sound toggle, live thumbnail updates

**Files:**
- Create: `web/src/lib/hover.ts`, `web/src/lib/sound.ts`, `web/src/lib/thumbs.ts`, `web/src/components/{Tile,HoverMedia,SoundToggle,Toast,SettingsDialog}.svelte`
- Test: `web/src/lib/hover.test.ts`, `web/src/lib/sound.test.ts`, `web/src/lib/thumbs.test.ts`

**Interfaces:**
- Consumes: `Entry.item.hover`, `Entry.thumb`, `Entry.mosaic`, `UserSettings`, `api.events`
- Produces:
  ```ts
  // hover.ts — one active hover at a time
  export function createHover(opts:{ delayMs:number; start:(id:number)=>void; stop:(id:number)=>void; now?:()=>number; setTimer?:typeof setTimeout; clearTimer?:typeof clearTimeout }):
    { enter(id:number):void; leave(id:number):void; setDelay(ms:number):void }
  // sound.ts
  export function createSound(opts:{ hasBeenActive:()=>boolean }):{
    shouldUnmute(settings:{hoverSound:boolean}):boolean;   // hoverSound && hasBeenActive()
    needsHint(settings:{hoverSound:boolean}):boolean;      // hoverSound && !hasBeenActive() && hint not shown yet
    markHintShown():void }
  // thumbs.ts — retry 202 responses on SSE "thumb" events
  export function createThumbTracker(): { want(id:number, v:string, onReady:()=>void):void; ready(id:number, v:string):void; drop(id:number):void }
  ```
- Tile rendering:
  - Item folder → `item.tile`.
  - Plain dir → a 2×2 mosaic of `/api/thumb/{id}?v=256`, or a folder icon when there are none.
  - Image/video → `thumb`.
  - Audio without an item → a music icon.
  - Broken → a ⚠ tile with `broken` as its tooltip.
  - A 202 response shows a shimmer placeholder until the SSE `thumb` event arrives.
- Hover:
  - Plain video files: the sprite is scrubbed by mouse X position (10 frames).
  - Item folders with `hover.kind=="video"`: a `<video>` element with `loop playsinline preload="none"`, created on start and removed on stop. `muted` is set to `!sound.shouldUnmute(settings)`, and `volume` to `settings.hoverVolume`.
  - `hover.kind=="image"`: crossfade to that image.
  - Touch devices: long-press 500 ms starts the hover preview, and lifting the finger stops it.
- Sound toggle: a 🔊/🔇 toolbar button that flips `hoverSound` and saves it with `api.saveSettings`. The first time sound is on but the page hasn't been clicked yet, a toast says "Click anywhere once to allow hover sound". `hasBeenActive` uses `navigator.userActivation?.hasBeenActive`, falling back to a flag set on the first `pointerdown` or `keydown`.
- Settings dialog (⚙ in the toolbar), the Phase 1 part of the spec §6 settings page:
  - Hover sound on/off, hover delay (0–2000 ms), and hover volume, all saved with `api.saveSettings`.
  - A read-only **Health** section from `/api/health`: VAAPI ✓/✗, and the watcher degraded reason if there is one.
  - Later phases add their settings here.

- [ ] **Step 1: Write failing tests** (fake timers):
  - `hover: starts after delay`: enter(1), advance 299 ms → not started; at 300 ms → `start(1)`.
  - `hover: leave before delay cancels`: enter(1), leave(1) at 200 ms → start never called.
  - `hover: switching tiles stops previous`: start(1) then enter(2) → `stop(1)` is called immediately, and `start(2)` after the delay.
  - `sound: unmute only when enabled and activated`: (true, false) → false; (true, true) → true; (false, true) → false.
  - `sound: hint once`: `needsHint` is true, then after `markHintShown` it is false.
  - `thumbs: ready triggers callback once`, and a dropped id never fires.
- [ ] **Step 2:** FAIL.
- [ ] **Step 3:** Implement the libs and components.
- [ ] **Step 4:** Tests PASS. Manual check on the fixtures: Item A plays cover.mp4 on hover; Song B shows its embedded art; Song C shows cover.jpg; Song D (upper-case names) plays COVER.MP4.
- [ ] **Step 5:** Commit `feat(web): tiles, hover covers with sound toggle, live thumbs`.

### Task 17: Preview pane and image viewer

**Files:**
- Create: `web/src/lib/viewer.ts`, `web/src/components/{PreviewPane,ImageViewer}.svelte`
- Test: `web/src/lib/viewer.test.ts`

**Interfaces:**
- Consumes: `Entry`, `/api/file/{id}`, `/api/preview/{id}`, `/api/thumb/{id}?v=512`
- Produces:
  ```ts
  export function imageSrc(e:Entry):string // browser-native ext → /api/file/{id}; heic/heif/raw → /api/preview/{id}
  export function createViewer(images:Entry[], startId:number):{ index:number; current:Entry; next():Entry; prev():Entry; // wraps around
    zoom:number; zoomAt(delta:number, cx:number, cy:number):void; pan(dx:number, dy:number):void; reset():void;
    slideshow:{ running:boolean; toggle():void; intervalMs:number /*5000*/ } }
  ```
- Preview pane:
  - Shows the selection's thumbnail (or the item tile) plus Name, Type, Size, Date modified, Resolution, Duration, Path, and the broken reason if there is one.
  - Item folders also list their main files.
  - For a single video, audio or item main file, it shows a **basic native `<video>`/`<audio>` element on `/api/file/{id}`** (direct play only). The Phase 2 player replaces this. For audio items it shows `item.hover` as the visual.
- Image viewer:
  - Full-screen overlay. ←/→ for prev/next among images in the current folder (wrapping around).
  - Mouse wheel or pinch zooms around the cursor (1×–8×). Drag pans when zoomed in. `0` resets.
  - Space toggles a 5 s slideshow. Esc closes.
  - The next image is preloaded.
  - A 202 response from `/api/preview` shows the 512 thumb until the preview is ready.

- [ ] **Step 1: Write failing tests**
  - `imageSrc`: `.jpg` → `/api/file/…`, `.HEIC` → `/api/preview/…`, `.cr2` → `/api/preview/…`.
  - `viewer: wraps`: on the last item, `next()` → the first; on the first, `prev()` → the last.
  - `viewer: zoom clamps 1..8` and `reset()` returns to zoom 1 and pan 0,0.
  - `viewer: zoomAt keeps point under cursor`: after zooming in at (cx, cy), the image coordinate under (cx, cy) is unchanged (within 0.5 px).
- [ ] **Step 2:** FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Tests PASS. Manual check: the Photos fixture with the HEIC file opens in the viewer.
- [ ] **Step 5:** Commit `feat(web): preview pane and image viewer`.

### Task 18: End-to-end tests and release check

**Files:**
- Create: `e2e/package.json`, `e2e/playwright.config.ts`, `e2e/browse.spec.ts`
- Modify: `docker-compose.test.yml` (add `app-e2e`, serving `testdata/library` on port 8750)

**Interfaces:**
- Consumes: the whole app running against the fixture library.

- [ ] **Step 1: Write failing Playwright tests** (`browse.spec.ts`):
  - `setup then login`: the first visit shows Setup; create an admin, then log out and log in again.
  - `browse tree and breadcrumb`: click `Movies` in the tree → the breadcrumb reads `media › Movies`. Alt+← goes back.
  - `item folder tile uses folder.jpg`: the `Item A` tile's `img.src` contains its folder.jpg thumb URL.
  - `hover plays cover muted by default`: hover `Item A` for 400 ms → a `<video>` exists with `muted === true` and `paused === false`.
  - `sound toggle unmutes after a click`: click the page, toggle 🔊, hover again → `muted === false`.
  - `audio item embedded art on hover`: hovering `Song B` shows an image whose URL starts with `/api/art/`.
  - `unicode folder`: navigate to `日本 #1` → the tile `写真 100%.jpg` is visible, and double-click opens the viewer.
  - `broken file shows warning tile`: `Broken/truncated.mp4` shows the ⚠ tile with a tooltip.
  - `multi-select`: Ctrl+A in `Photos` → status shows `9 selected`. Shift-click range → the correct count.
  - `details view sort`: switch to details, sort by Size desc → the first file row is the largest.
  - `refresh keeps location`: reload on `#/b/media/Photos` → still in Photos.
  - `port`: the app answers on 8750, and `/api/health` is ok.
- [ ] **Step 2:** `docker compose -f docker-compose.test.yml up -d app-e2e`, then `npx --prefix e2e playwright test` → FAIL where any feature is missing, then PASS once Tasks 1–17 are complete.
- [ ] **Step 3:** Fix any failures in the owning task's files.
- [ ] **Step 4:** Run the full suite: `go test -race ./...`, `npm --prefix web test`, `docker compose -f docker-compose.test.yml run --rm test`, and Playwright → all PASS.
- [ ] **Step 5:** On the N95, run `docker compose up -d --build` and `scripts/hwcheck.sh` → `PASS`. Then open `http://<n95-ip>:8750` and check that Jellyfin and Emby on 8096 and 8920 still answer.
- [ ] **Step 6:** Commit `test: end-to-end browse suite`, and tag `v0.1.0-browse`.
