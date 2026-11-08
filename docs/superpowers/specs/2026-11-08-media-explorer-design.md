# Media Explorer — Design Spec

- **Date:** 2026-11-08
- **Status:** Draft, awaiting user review
- **Working name:** `media-explorer` (rename freely)

## 1. Goal

A self-hosted web app that browses a media library **like Windows Explorer** (real folders, tree, breadcrumbs, multi-select, right-click, drag-and-drop) while giving a **Jellyfin/Emby-like viewing experience**: posters, animated covers, a good player, subtitles, and 4K playback.

The gap it fills: Jellyfin and Emby are library-centric and cannot show many images and videos together as previews in a plain folder view. This app keeps the user's folder structure exactly as it is on disk and makes every folder, image, video and audio file previewable and playable.

### Success criteria

- Opening a folder with thousands of mixed images and videos shows previews and scrolls smoothly.
- Search returns results while typing (target: under 100 ms for 200k files).
- 4K video plays in the browser on an Intel N95: direct play when possible, hardware transcode otherwise.
- Videos that VLC can play but a browser cannot are made playable automatically (see §7.2).
- It runs on Debian via `docker compose up -d` and does not clash with existing Jellyfin or Emby installs.

### Constraints

- **Host:** Debian, Intel N95 (4 cores, Quick Sync iGPU), 16 GB RAM.
- **Deployment:** Docker Compose.
- **Ports:** must avoid Jellyfin/Emby defaults (8096, 8920, 7359/udp, 1900/udp). Default **8750**, configurable.
- **Clients:** modern browsers (desktop, phone, TV browser).
- **Files:** original media is never modified unless the user explicitly asks (edit, rename, delete, replace-on-fix).

### Out of scope (for now)

- Video cutting, trimming or joining.
- Multi-tenant or public sharing features beyond simple logins.
- Native mobile or TV apps.
- DLNA or Chromecast.

## 2. Architecture

```
debian host (N95, 16 GB, /dev/dri passed through)
└─ docker compose
   ├─ app       Go backend + embedded Svelte UI            → host port 8750
   │            ├─ API (REST + SSE for live updates)
   │            ├─ index     folder walk + fsnotify watcher
   │            ├─ jobs      priority queue, bounded workers
   │            ├─ thumbs    libvips (images), ffmpeg+VAAPI (video)
   │            ├─ stream    direct play / remux / HLS transcode
   │            ├─ fix       auto-repair / convert unplayable media
   │            ├─ subs      sidecar, embedded, OpenSubtitles, Whisper client
   │            ├─ fileops   rename/move/copy/delete/upload, trash
   │            ├─ imgedit   crop/rotate/resize/adjust
   │            └─ meta      tags, ratings, titles, descriptions
   ├─ whisper   (optional) whisper.cpp server, OpenVINO backend
   │            internal network only, no host port
   ├─ scripts   (optional) Python sandbox for batch scripts
   │            media read-only, no network, returns plans only
   └─ volumes
      ├─ /media  user media (bind mount, read-write; can be several roots)
      ├─ /drives external USB drives (bind mount with rslave propagation, so
      │          drives plugged in after start appear; see §5.12)
      └─ /data   SQLite DB, thumbnail/preview cache, converted files, models (SSD)
```

### Technology choices

| Concern | Choice | Reason |
|---|---|---|
| Backend | Go | Single static binary, low memory use, good concurrency for workers |
| Database | SQLite (WAL) + FTS5 | No extra server; fast full-text prefix search |
| Video | FFmpeg with VAAPI/QSV (`intel-media-va-driver-non-free`) | N95 hardware decode/encode: H.264, HEVC 8/10-bit, VP9; AV1 decode |
| Images | libvips | Fast and low-memory; handles JPEG, PNG, WebP, HEIC and RAW previews |
| Frontend | Svelte SPA, embedded in the binary | Small and fast; virtualised grid |
| ASS/SSA rendering | JASSUB (libass WASM) | Full styling without re-encoding |
| PGS/VobSub rendering | Canvas renderer (e.g. libpgs-js); burn-in fallback | Image-based subtitles |
| Speech-to-text | whisper.cpp `small` model, OpenVINO | Can use the iGPU; ~1 GB RAM |

### Resource limits (defaults, all configurable)

- Thumbnail workers: 2.
- Concurrent hardware transcodes: 2 (1 when Whisper is running).
- Fix/convert jobs: 1 at a time.
- Whisper: 1 at a time, low priority, optional time window (e.g. 01:00–07:00).
- Indexer runs at `nice` low priority.

## 3. Folder convention ("item folders")

The user's library uses this per-item layout:

```
Some Item/
├─ folder.jpg               poster / grid tile (as in Jellyfin and Emby)
├─ cover.mp4  or cover.jpg  cover (animated or still)
└─ <main>.mp4|mkv|ts|mp3|wav   the content to watch or listen to
```

Rules:

- A folder is an **item folder** if it contains `folder.jpg` (or `folder.png/.webp`) and/or `cover.*`, plus at least one main media file. Main media is any supported audio or video file that is not `cover.*`.
- **Grid tile** = `folder.jpg`. If it is missing: `cover.jpg`, then the first frame of `cover.mp4`, then a generated thumbnail of the main media.
- **Hover** (after a configurable delay, default 300 ms): play `cover.mp4` inside the tile. If there is no cover.mp4, show `cover.jpg`. If neither exists, folder.jpg stays.
- **Hover sound:** a global setting (muted / with sound), a 🔊/🔇 toolbar toggle, and a volume slider. Browser autoplay policy means sound starts working after the first click on the page in a session. The UI shows a one-time hint about this.
- **Double-click / Enter** on an item folder plays the main media. If there are several main files, it opens the folder instead. A modifier (Ctrl+Enter, or right-click → "Open folder") always opens the folder.
- **Audio items, player visual.** The indexer records whether the audio file has embedded cover art (ffprobe `attached_pic` stream, or ID3 `APIC` / RIFF tags in WAV). The visual is chosen like this:

  | Embedded cover art in audio | `cover.mp4` in folder | Shown in player |
  |---|---|---|
  | Yes | No | Embedded cover art |
  | No | Yes | `cover.mp4` as the video |
  | No | No | `cover.jpg` |
  | Yes | Yes | `cover.mp4` as the video |

  In other words, `cover.mp4` always wins. Embedded art is used only when there is no `cover.mp4`. `cover.jpg` is used only when there is neither.
  - "As the video" means `cover.mp4` plays looped and muted behind the player controls, with sound coming from the audio file. If the audio is longer than the cover, the cover loops. Seeking the audio does not seek the cover.
  - Fallback if the chosen source is missing or unreadable: `folder.jpg`, then a generic music icon.
  - Embedded art is extracted once to the thumbnail cache (WebP) and never written back into the folder.
- The **hover preview** on the tile uses the same precedence: `cover.mp4`, then embedded art (audio items only), then `cover.jpg`.
- Folders not following the convention behave like normal Explorer folders. Their tiles show a mosaic of the first few thumbnails.

## 4. Supported formats

### Media

| Format | Strategy |
|---|---|
| `.mp4` | Direct play if the codecs are browser-compatible; otherwise transcode (§7) |
| `.mkv` | On-the-fly remux to fMP4/HLS with codec copy; transcode only if a codec needs it |
| `.ts` | Remux to HLS with codec copy (browsers cannot play MPEG-TS directly) |
| `.mp3`, `.wav` | Native audio playback |
| Images | jpg, jpeg, png, webp, gif, bmp, heic, avif, plus RAW previews (cr2, nef, arw, dng) |

Further containers (`.mov`, `.avi`, `.webm`, `.m4a`, `.flac`) go through the same pipeline at little extra cost and are included.

### Subtitles

- **Text:** `.srt`, `.vtt`, `.ass`, `.ssa`, `.sub` (MicroDVD), `.smi`/`.sami`, `.ttml`/`.dfxp`, `.lrc` (lyrics for audio).
- **Image:** `.sup` (PGS), `.idx` + `.sub` (VobSub).
- **Embedded:** any subtitle stream inside MKV/MP4/TS, found by ffprobe.
- **Conversion:** text formats are converted to WebVTT for the browser, except ASS/SSA, which are served raw to JASSUB. Image formats go to the canvas renderer, or are burned in during transcode when the client cannot render them.
- **Charset:** non-UTF-8 files (e.g. GBK, Big5, Shift-JIS) are detected and converted to UTF-8.

## 5. Components

Each component is a Go package behind an interface, so it can be replaced without touching the others.

### 5.1 `index`
- Walks the configured media roots at startup and watches them with fsnotify (with a periodic rescan as a safety net, since inotify can miss events on network mounts).
- Stores: path, parent, name, size, mtime, kind (dir/image/video/audio/subtitle/other), item-folder flag, and probe data (dimensions, duration, codecs, streams).
- Change detection is by `(size, mtime)`. Unchanged files are never re-probed.
- **A missing drive is never treated as deleted files.** If a volume (§5.12) is offline, its rows are kept and marked offline instead of being removed (details in §5.12).

### 5.2 `jobs`
- In-process priority queue persisted in SQLite (survives restarts).
- Priority order: what is visible on screen → playback-related → thumbnails for the current folder → background thumbnails → fix/convert → Whisper.
- Progress is pushed to the UI via SSE.

### 5.3 `thumbs`
- Images: libvips → WebP at 256 px and 512 px.
- Videos: ffmpeg + VAAPI frame grab at 10% of the duration → WebP. A 10-frame sprite sheet is used for hover-scrub on plain video files (item folders use cover.mp4 instead).
- Cache key: `hash(path, size, mtime)`. Stored under `/data/cache/thumbs`.

### 5.4 `search`
- FTS5 index over name, path segments, tags, title, description and subtitle languages.
- Prefix matching with as-you-type results.
- Filters: kind, date range, size, resolution (e.g. ≥ 4K), duration, has subtitles, tag, rating.
- Scope: whole library or current folder and its subfolders.

### 5.5 `stream`
Decision per file and client (the client reports its supported codecs via `MediaSource.isTypeSupported` / `canPlayType`):
1. **Direct play:** the container and codecs are supported; served with HTTP range requests.
2. **Remux:** the codecs are supported but the container is not (mkv, ts) → `ffmpeg -c copy` to HLS (fMP4 segments).
3. **Audio-only transcode:** the video is fine but the audio is not (e.g. DTS, TrueHD) → copy video, convert audio to AAC.
4. **Full hardware transcode:** VAAPI decode → scale → encode H.264 (or HEVC when the client supports it). Quality options: Original (4K), 1080p, 720p.
- HDR → SDR tone mapping (VAAPI `tonemap_vaapi`) when the client lacks HDR.
- Seeking restarts the transcode at the requested position.
- HLS segments are kept in a temporary cache and cleaned up when the session ends.

### 5.6 `subs`
Discovery order, all shown in the picker:
1. Sidecar files next to the media, or in `Subs/`/`subs/` folders, matched by base name. Language and flags are read from names like `Movie.en.srt` or `Movie.zh.forced.ass`. For item folders, any subtitle file in the folder counts.
2. Embedded streams.
3. **OpenSubtitles.com** (needs an API key): search by moviehash first, then by name. Runs automatically for files with no subtitles (if enabled) or via a "Find subtitles" button. Daily quota usage is shown.
4. **Whisper:** runs when nothing else is found (if auto mode is on) or via a "Transcribe" button. Output is saved as `<name>.<lang>.whisper.srt` next to the media.

**Automatic selection when playback starts** (first match wins):
1. The user's remembered choice for this file (including "None").
2. **Subtitle files in the same folder as the media** (sidecars and uploaded files). If there are several, use the language preference list, then the closest name match to the media file, then the newest file.
3. Embedded streams, matched by the language preference list.
4. OpenSubtitles results (if enabled).
5. Whisper output (if enabled).
6. Otherwise none.

Folder subtitles always take priority over embedded, downloaded and Whisper tracks unless the user picks a different one.

**Uploading your own subtitles**
- From the player's subtitle menu ("Upload subtitle…"), from the right-click menu on a video or item folder, or by dragging a subtitle file onto the player or the video's tile.
- Accepts every supported subtitle format (§4), including `.idx` + `.sub` pairs uploaded together.
- The file is saved **into the media's folder** as `<media name>.<lang>.<ext>`, so it becomes a folder subtitle and Jellyfin and Emby can use it too. The language is detected from the content and can be changed before saving. Name conflicts prompt "Replace / Keep both".
- The uploaded track is selected immediately and remembered for that file.
- The charset is converted to UTF-8 if needed. The original encoding is kept in a `.bak` copy only if the user enables that setting.

Picker behaviour:
- **"None" is always the first option** in the list. Automatic selection still follows the order above.
- Tracks are grouped and labelled by source: Folder, Embedded, Downloaded, Whisper.
- The choice is remembered per file (and optionally per folder). A default language preference list (e.g. `zh, en`) is used when nothing is remembered.
- Any downloaded or Whisper track can be deleted from the picker.
- **"Never auto-subtitle this"** can be set on a file or folder to stop automatic download and Whisper from running there again.
- Subtitle offset (±) can be adjusted in the player and saved per file.

### 5.7 `fix` — auto-repair unplayable media
See §7.2.

### 5.8 `fileops`
- Rename, move, copy, delete, upload (chunked and resumable), new folder.
- Delete moves files to `/media/<root>/.trash/` with original-path metadata, so they can be restored. Emptying trash is a separate, confirmed action.
- Moves across filesystems are done as copy, verify size, then delete.
- Conflicts prompt "Replace / Skip / Keep both", with "apply to all".
- Long operations run as jobs with progress and cancel.
- The index is updated immediately after each operation.

### 5.9 `imgedit`
- Crop (free or fixed aspect ratio), rotate 90°/free, flip, resize, brightness/contrast/saturation.
- Live preview in the browser (canvas); the final render is done server-side with libvips at full resolution.
- Save as a new copy (default) or overwrite (original goes to trash). EXIF is preserved.

### 5.10 `meta`
- Tags, rating (0–5), title, description, stored in SQLite.
- Optional write-out to XMP sidecars (`file.ext.xmp`) for portability.
- Bulk-editing tags on a multi-selection.

### 5.11 `scripts` — Python batch operations

For rule-based bulk changes ("delete every jpg under 50 KB", "rename episodes to `S01E##`"). Simple cases still work without code: search → Ctrl+A → action.

**Principle: scripts never change files themselves.** A script reads the library and returns a **plan**, a list of proposed actions. The user reviews the plan visually and confirms all of it or part of it. The app then carries it out through `fileops`/`meta`, so trash, undo, conflict prompts, progress and index updates all work as usual.

**Python API** (`mediaexplorer` package, pre-loaded in the scripts container):
```python
from mediaexplorer import files, plan, params

root = params.get("folder", "/media/Photos")
for f in files(root, recursive=True, ext=["jpg", "jpeg"]):
    if f.size < 50_000 or f.width < 300:
        plan.delete(f, reason="too small")
```
- Read: `files(...)` with filters (ext, kind, size, date, glob), `File` objects (path, name, size, mtime, kind, width/height, duration, codecs, tags, rating, item-folder info, embedded-cover flag), `folders(...)`, `search(query)`. Each file has `open()` for read-only content access (e.g. with Pillow or mutagen).
- Plan actions: `plan.delete`, `plan.move(f, dest)`, `plan.copy(f, dest)`, `plan.rename(f, new_name)`, `plan.mkdir(path)`, `plan.tag(f, add=[], remove=[])`, `plan.set_meta(f, **fields)`, `plan.rate(f, n)`. Each takes an optional `reason=` that is shown in the review screen.
- `params` holds values entered in a form before running (declared at the top of the script, e.g. a folder picker, number or text).
- `print()` goes to the console panel.

**Plan review screen (GUI)**
```
┌ Review plan: "Delete small jpgs" ─ 312 changes in 9 folders ─ 48.2 MB ┐
│ [☑ Select all]  View: [▦ grid][≡ list]  [☐ show unchanged files]      │
├───────────────────────────────────────────────────────────────────────┤
│ ▼ ☑ 📁 Photos/2025/Japan          delete 41 of 120 files · 6.1 MB      │
│     ☑[img] IMG_001.jpg  12 KB  🗑 Delete — too small                    │
│     ☐[img] IMG_007.jpg  31 KB  🗑 Delete — too small                    │
│     ☑[img] ...                                                         │
│ ▶ ☑ 📁 Photos/2025/Osaka          delete 18 of 64 files · 2.4 MB       │
│ ▶ ☑ 📁 Music/Album A    ⚠ removes folder.jpg                           │
├───────────────────────────────────────────────────────────────────────┤
│ 287 of 312 selected · 44.9 MB          [Cancel]  [Apply 287 changes]   │
└───────────────────────────────────────────────────────────────────────┘
```
- **Grouped by folder.** Each folder header shows its path, its `folder.jpg` thumbnail, and a summary ("delete 41 of 120 files"). Folders expand and collapse.
- **Every affected file** shows its thumbnail, name, size and an action badge: 🗑 Delete (red), ➜ Move/Copy with the destination, ✎ Rename with old → new highlighted, 🏷 Tag +/−.
- **Checkboxes at three levels:** per file, per folder ("confirm this folder"), and "Select all". The default is all selected.
- **Context:** "Show unchanged files" shows the rest of each folder greyed out, so you can see what will remain. Clicking a thumbnail opens the normal image viewer or player.
- **Warnings** are highlighted and sorted first: the action would empty a folder, touch `folder.jpg`/`cover.*`/main media of an item folder, overwrite an existing file, or affect more than a set threshold (default 1,000 files).
- Grid or list view, sortable, plus a filter box within the plan.
- Plans are saved, so the review can be closed and resumed later. A plan is checked again before it runs: files that changed since the dry run are flagged and left unselected.
- **Apply** runs as a normal job with progress and cancel. Deletes go to `.trash`.

**Run history and undo**
- Every applied run is logged: script, parameters, time, and the actions taken.
- "Undo this run" restores deletes from trash and reverses moves, renames and tag changes, where the target still exists.

**Script management**
- Scripts are stored in `/data/scripts/*.py` and edited in the app (CodeMirror editor, syntax highlighting, console output, "Dry run" button). A few example scripts are included.
- "Run script on selection…" in the context menu passes the current selection or folder in as `params`.

**Sandbox**
- Runs in a separate `scripts` container (`python:3.12-slim` + Pillow, mutagen, the `mediaexplorer` package).
- `/media` is mounted **read-only**. No network by default (can be enabled in settings for scripts that need it).
- Limits: CPU (1 core), memory (1 GB), time (10 min). The run is killed if it exceeds them, and no plan is produced.
- The script talks to the app only through an internal API with a one-time run token. That API is read-only plus "submit plan".
- Only admin users can create, edit or run scripts.

**External use:** the same `mediaexplorer` package can be installed on another PC (`pip install`) with an API token. Plans submitted that way appear in the same review screen.

### 5.12 `libraries` — groups of folders (Jellyfin/Emby style)

A **library** is a named group of folders that is shown as one place. The folders can sit anywhere in any media root, including external USB drives. For example, "Movies" can hold `/media/Movies`, `/drives/WD_4TB/Films` and `/drives/Seagate/Movies 2`. Libraries are views: files stay where they are, and the normal Explorer tree is unchanged.

**Creating and editing (admin only, like Jellyfin's "Add media library")**
```
┌ Add library ─────────────────────────────────────────────┐
│ Name   [Movies                 ]                         │
│ Type   [🎬 Movies ▾]  Movies · TV · Music · Photos · Mixed│
│ Folders                                                  │
│   📁 media / Movies                         ● online  [✕]│
│   💾 WD_4TB / Films                         ● online  [✕]│
│   💾 Seagate / Movies 2                     ○ offline [✕]│
│   [＋ Add folder]                                        │
│                                      [Cancel]  [Save]    │
└──────────────────────────────────────────────────────────┘
```
- **Add folder** opens a folder picker that browses the media roots and every connected drive (💾 icon, drive label, free/total space). Several folders can be ticked at once. The picker shows folders only.
- **Type** sets the default view, sort and kinds shown: Movies and TV show videos, Music shows audio, Photos shows images, and Mixed shows everything. The type can be changed at any time.
- A folder can belong to several libraries. Adding a folder that is inside another folder of the same library is refused with a message, because its contents are already included.
- Libraries can be renamed, re-ordered in the sidebar (drag), given an icon, and deleted. Deleting a library never touches files.
- A library's folders can be added or removed later. The view updates immediately, and no re-indexing is needed, because roots are indexed in full anyway (§5.1).
- All logged-in users see all libraries. Per-user library access is left for later.

**Viewing**
- The sidebar has a **Libraries** section above the folder tree. Clicking a library opens it in the same grid/details view as a folder, with the same tiles, `folder.jpg` posters, hover covers, sound toggle, selection, preview pane and context menu.
- Breadcrumb: `Libraries › Movies`. Opening a folder from a library goes into the real folder; Back returns to the library.
- Three views, chosen from the toolbar:
  - **Items** (default): every item folder (§3) found anywhere under the library's folders, plus loose media files of the library's kinds that are not inside an item folder. Merged into one list.
  - **Folders:** the top level of each library folder, merged into one list (like Jellyfin's folder view).
  - **All files:** every media file of the library's kinds, flattened.
- Sort by name (natural order), date added, date modified, size, duration or resolution. The default comes from the type: name for Movies/TV/Music, date for Photos.
- **Same name in two folders:** both are shown. Each tile has a small source badge (the root or drive name), and the details view has a "Location" column.
- **Context menu extras:** "Open file location" jumps to the real folder in the Explorer tree.
- **Search scope** (Phase 3): "this library" is added next to "whole library" and "current folder".
- **Live updates:** changes inside any of a library's folders refresh the open library view, using the same watcher events as folders.
- **Performance target:** a library with 20k items opens in under 300 ms on the N95 and scrolls as smoothly as a large folder.

**External drives**
- Drives are mounted on the host under one parent folder (for example `/mnt/drives/<label>`), and that parent is bind-mounted into the container as `/drives` with `propagation: rslave`. That makes a drive plugged in while the app is running appear without a restart.
- A root can be marked **removable** (`ME_REMOVABLE_ROOTS`). Each first-level folder of a removable root is one **volume**, i.e. one drive, named by its label. A normal root is one volume.
- **Offline detection.** A volume is offline when any of these is true:
  - its folder is gone;
  - its folder is no longer a mount point (the empty mount-point folder is left behind);
  - reading it fails with an I/O error.

  The app checks connected drives cheaply every 15 s and also reacts to watcher events on the parent folder.
- **While offline:**
  - The volume's index rows, thumbnails and (later) tags and metadata are kept.
  - Its tiles stay in libraries but are greyed out with a "Drive offline: WD_4TB" badge. Its folders show "offline" in the tree and library editor.
  - Play, open and file actions are disabled, with a message asking to reconnect the drive.
  - A "Hide offline items" toggle hides them instead.
- **Reconnected:** the volume is marked online and rescanned. Files are matched by path, size and mtime, so unchanged files keep their thumbnails and metadata and nothing is re-probed.
- **Safety guard for every root:** a scan that finds a whole volume empty or unreadable, when the index has files for it, marks the volume offline instead of deleting its rows. Deleting files for real still works, because the folder itself remains readable.
- Filesystems: ext4, exFAT and NTFS (`ntfs3`) drives all work. The README explains mounting with `uid=1000,gid=1000,nofail` (fstab by UUID, recommended) or automatic mounting with `udiskie`, and raising `fs.inotify.max_user_watches` for large drives.
- Trash (Phase 5) is kept per volume (`<volume>/.trash/`), so deleting from a drive never copies files to another disk.

### 5.13 Watching, tags, search and the player view (phases 2a + 3)

Built together because the UI for them is one piece of work.

**Database (migration v4).** Progress and tags are keyed by `(root, rel)`, not file id, so they survive a file being re-indexed.
- `watch_progress(user_id, root, rel, position_ms, duration_ms, updated_at, PRIMARY KEY(user_id, root, rel))`
- `tags(id INTEGER PRIMARY KEY, name TEXT NOT NULL COLLATE NOCASE UNIQUE)` and `file_tags(root, rel, tag_id REFERENCES tags(id) ON DELETE CASCADE, PRIMARY KEY(root, rel, tag_id))`. Tags are shared by all users. Any signed-in user can edit them.
- `files_fts`: an FTS5 table using the **trigram** tokenizer (so Chinese and Japanese names match on any substring), rowid = `files.id`, kept in step by triggers on `files`. Queries shorter than 3 characters fall back to `name LIKE`.

**API** (all signed-in; writes need the CSRF header like every other write):
- `Entry` gains `count` (direct children of a folder, hidden files excluded), `tags: string[]`, and `progress: {positionMs, durationMs}` for audio/video the user has started.
- `GET /api/search?q=&kind=&tag=&in=<path>&limit=200` → `{entries: Entry[], truncated: boolean}`. Each entry's `location` is its parent folder path. `in` limits to that folder and its subfolders. `q` may be empty when `tag` or `kind` is set. Offline drives are excluded.
- `GET /api/tags` → `[{name, count}]`. `PUT /api/tags` with `{path, tags: string[]}` replaces that path's tags; unused tags are deleted.
- `PUT /api/progress` with `{path, positionMs, durationMs}`. A position under 10 s, or within the last 5 % (or 30 s) of the duration, clears the row (not started / finished).
- `GET /api/continue?limit=20` → `[{entry, positionMs, durationMs, updatedAt, folder, folderName}]`, newest first. `folder` is the path of the folder to open. Rows whose file no longer exists are skipped; offline ones come back with `entry.offline`.
- `GET /api/folder?path=` → `{entry, title, backdrop?, backdropVideo?, poster?, tracks: Entry[]}`. `backdropVideo` is the item folder's `cover.*` video, given only when there is no backdrop image; the folder page plays it muted and looping behind the shade (a still poster when the viewer prefers reduced motion). `tracks` are the folder's audio and video files in natural order (an item folder's main files). `backdrop` is the URL of `backdrop.*`, `fanart.*` or `background.*` in the folder (jpg/jpeg/png/webp), and `poster` the folder's tile image.
- `GET /api/play/{id}?hevc=0|1` → `{mode: "direct"|"remux"|"unsupported", url, durationMs, reason?}`. Direct when the browser can play the container and codecs (mp4/m4v/mov/webm with h264/vp9/av1, hevc only when `hevc=1`; audio aac/mp3/opus/vorbis/flac/pcm; and mp3/m4a/aac/flac/wav/ogg/opus audio files). Remux when the codecs are fine but the container is not (mkv, ts, m2ts, avi). Otherwise `unsupported` with a reason (e.g. "DTS audio needs transcoding, coming later").
- `GET /api/remux/{id}?t=<seconds>` streams fragmented MP4 from `ffmpeg -ss t -i … -map 0:v:0? -map 0:a:0? -c copy -movflags frag_keyframe+empty_moov+default_base_moof -f mp4 pipe:1`. No range requests: the client seeks by reloading with a new `t`. At most 2 remuxes run at once (429 beyond that); ffmpeg is killed when the client disconnects.

**UI**
- **Layout never jumps:** the sidebar (libraries and drives) and the right panel keep their width at all times. The right panel shows a quiet placeholder when nothing is selected. The **player bar** is always at the bottom (idle state "Nothing playing").
- **Home** (top of the sidebar, and the start page): "Continue watching" cards with the thumbnail, a progress bar and the exact time (`12:34 / 1:45:02`). Clicking a card opens that video's folder with the video highlighted and a "Resume from 12:34" button.
- **Folder page** (item folders, i.e. movie/album/show folders): the backdrop fills the main area behind a dark gradient, with poster, title, Play/Resume button and the track list (name, duration, progress). An item folder with exactly one video starts playing straight away in the player view. Ordinary folders still open in the normal grid.
- **Player view:** fills the main area; the sidebar is untouched. Back button top-left, the video (or cover art for audio) in the middle, the folder's tracks as a playlist in the right panel, and the controls in the bottom bar: previous, play/pause, next, seek bar with exact times, volume, speed, fullscreen. Space plays/pauses, ←/→ seek 10 s. Audio keeps playing when you leave the player view; video pauses. Progress is saved every 10 s and on pause, track change and leaving.
- **Sort menu:** name, date added, item count, tags (by first tag A→Z, untagged last), plus the existing size/date/type/duration/resolution.
- **Tags:** chips with an add box (suggestions from `/api/tags`) in the right panel, and "Tags…" in the right-click menu. Tiles show up to two tag chips.
- **Search:** the toolbar box searches as you type (200 ms debounce) and shows results in the main area, with kind and tag filters and a "this folder only" switch. Esc clears.

### 5.14 Transcoding (phase 2b)

Same delivery as remux: progressive fragmented MP4 over plain HTTP, seeking by reloading with `t`. No HLS: one code path, no segment cache to clean up, and Cloudflare passes it through.

**`GET /api/play/{id}?hevc=0|1&q=original|1080|720&force=0|1`** → `{mode, url, durationMs, reason?, videoCopy?: boolean, qualities?: string[]}`. Modes are now `direct`, `remux`, `transcode`, `unsupported`.
- `transcode` when the audio can't play (AC-3, E-AC-3, DTS, TrueHD, …): `videoCopy: true`, the video is copied and only the audio is converted (cheap).
- `transcode` with `videoCopy: false` when the video can't play (HEVC without client support, MPEG-2, VC-1, MPEG-4 ASP/XviD, WMV, H.264 10-bit, …), when `q` is below the source height (a lower quality picked by the user, e.g. watching over the internet), or when `force=1` (the browser failed on a direct/remux stream: the player retries once with `force=1`, step 3 of the §7.2 ladder done live).
- `unsupported` is left only for things ffmpeg can't decode at all, or the server's transcode limit being configured to 0.
- `qualities` lists the choices for the picker: `original` plus the heights below the source among 1080 and 720.

**`GET /api/transcode/{id}?t=&q=&vcopy=0|1`** streams fMP4:
- Audio is always AAC stereo 192 kb/s (`-ac 2`).
- `vcopy=1`: `-c:v copy`. The client snaps `t` to a keyframe with `/api/keyframe` as for remux.
- Video re-encode with VAAPI when available (`-hwaccel vaapi -hwaccel_output_format vaapi`, `scale_vaapi=w=-2:h=<q>:format=nv12`, `h264_vaapi`, `-rc_mode CQP -qp 23` for original, a bitrate cap of 8 Mb/s at 1080 and 4 Mb/s at 720). HDR sources (transfer `smpte2084` or `arib-std-b67`, read with ffprobe at play time) go through `tonemap_vaapi=format=nv12:t=bt709:m=bt709:p=bt709`. If the hardware path fails to start, or VAAPI isn't available, it uses `libx264 -preset veryfast -crf 23`, `-pix_fmt yuv420p`, and scales in software.
- Re-encoding starts exactly at `t`, so no keyframe snap is needed. `-g` is set to 2 s of frames so later seeks start quickly.
- At most `ME_TRANSCODE_LIMIT` (default 1, the N95's GPU) video re-encodes run at once; audio-only conversions share the remux limit. Over the limit → 429, which the player shows as "Another video is being converted; try again when it finishes".
- ffmpeg runs at `nice` 0 (playback beats background thumbnails) and is killed when the client disconnects.

**Player:** a quality menu in the bottom bar (Original / 1080p / 720p, only the ones offered). The choice is remembered per browser. Changing it reloads the stream at the current time. A small badge shows "Direct", "Remux", "Converting audio" or "Transcoding 720p" so you can see what the server is doing.

**Deferred** (still §7.2): background fix jobs that save a converted copy to the cache or next to the original, and the fix-mode setting.

## 6. UI

```
┌──────────────────────────────────────────────────────────────┐
│ ← → ↑  Media > Photos > 2025 > Japan    🔊 [🔍 search…    ]  │
├────────────┬─────────────────────────────────────┬───────────┤
│ 📚 Libraries│ [▦ thumbs][≡ details]  size ━━●━━━   │ Preview   │
│  🎬 Movies │ ┌────┐┌────┐┌────┐┌────┐┌────┐       │ ┌───────┐ │
│  🎵 Music  │ │ 🖼 ││ ▶  ││ 🖼 ││ ▶  ││ 🖼 │       │ │       │ │
│ 📁 Media   │ └────┘└────┘└────┘└────┘└────┘       │ └───────┘ │
│  📁 Photos │                                      │ name, res │
│ 💾 WD_4TB  │                                      │ tags, subs│
│ ⭐ Tagged  │                                      │           │
│ 🗑 Trash   │                                      │           │
└────────────┴─────────────────────────────────────┴───────────┘
```

- **Sidebar:** Libraries (§5.12) first, then the media roots and connected drives as a normal folder tree.

- **Navigation:** folder tree, breadcrumb (click to jump, or type a path), back/forward/up, keyboard shortcuts.
- **Views:** a thumbnail grid with a size slider (small → extra large, like Windows), and a details list (name, type, size, date, resolution, duration). Sort by any column.
- **Virtualised rendering** so folders with 10k+ items stay smooth.
- **Selection:** click, Ctrl+click, Shift+click, rubber-band drag, Ctrl+A.
- **Context menu:** Open, Play, Open folder, Rename (F2), Copy/Cut/Paste, Delete (Del), Edit image, Tags, Upload subtitle, Find subtitles, Transcribe, Make browser-compatible, Properties.
- **Drag-and-drop** to move (Ctrl to copy). Drag files in from the desktop to upload.
- **Image viewer:** full screen, arrow keys for previous/next, zoom/pan, slideshow.
- **Player:** custom controls, quality picker, audio-track picker, subtitle picker (None first), subtitle offset, playback speed, picture-in-picture, keyboard shortcuts, resume position remembered per file.
- **Settings page:** libraries (§5.12), media roots and drives, hover sound/delay, transcode limits, OpenSubtitles key, Whisper mode and time window, auto-fix mode, users, and a hardware health check (shows VAAPI status).
- Responsive layout: on phones the tree and preview collapse into drawers, and long-press opens the context menu.

## 7. Error handling

### 7.1 General
- **Unreadable or corrupt files:** shown with a ⚠ tile and the reason. Indexing and other jobs continue.
- **Hardware unavailable or failing:** falls back to software encoding at reduced resolution. The health check shows the problem (e.g. `/dev/dri` not passed through, wrong driver).
- **External services (OpenSubtitles, Whisper):** missing key, rate-limit or downtime disables that feature with a visible reason. Playback never depends on them.
- **Changes made while the app was off:** reconciled at startup by comparing size and mtime.
- **Database:** SQLite in WAL mode with periodic backup to `/data/backup/`. If the DB is lost, everything except tags and metadata can be rebuilt by re-indexing; XMP sidecars restore metadata when enabled.

### 7.2 Auto-fix for media browsers can't play
Some files play in VLC but not in a browser: odd codecs (MPEG-2, VC-1, MPEG-4 ASP/XviD, WMV, AV1 on older devices, 10-bit H.264), broken timestamps, a missing index, or variable frame rate problems.

**Detection**
- At index time, ffprobe classifies each video as **compatible**, **remux-fixable** or **needs re-encode**, using a codec/container compatibility table.
- At play time, if the browser player raises a decode or media error, or playback stalls, the server is told, retries automatically with the next strategy, and marks the file for fixing.

**Fix ladder** (each step is tried only if the previous one fails)
1. **Remux repair** (seconds, lossless): `-c copy` with `-fflags +genpts`, `-avoid_negative_ts make_zero` and `-movflags +faststart`. Fixes broken timestamps and indexes.
2. **Audio fix:** copy the video, convert the audio to AAC stereo (plus keep a 5.1 AAC track if the source is multichannel).
3. **Full re-encode** to the most reliable browser format: **MP4, H.264 High profile, 8-bit yuv420p, AAC**, with faststart. Hardware encoded with VAAPI on the N95, using a constant-quality setting. Resolution is kept (4K stays 4K). HDR is tone-mapped to SDR. Subtitles are copied out as sidecar files.
4. **Software fallback** (libx264, `veryfast`) if hardware decode of the source codec is not supported.

**Modes** (setting): `off` / `on demand` (default: right-click → "Make browser-compatible", or a prompt when playback fails) / `automatic` (queue a fix for every file classified as needing one).

**Where results go** (setting):
- **Cache (default):** `/data/converted/<hash>.mp4`. The original is untouched, and the converted copy is used transparently for playback.
- **Next to original:** `<name>.browser.mp4` in the same folder. Visible to Jellyfin/Emby too.
- **Replace original:** the converted file takes the original name (with `.mp4`), and the original goes to `.trash`.

Until a fix finishes, playback uses live HLS transcoding (§5.5 step 4) so the file can still be watched immediately. Fix jobs are verified (ffprobe plus a short decode test) before being used. A failed fix keeps the original and reports the ffmpeg error.

## 8. Configuration

All settings come from `docker-compose.yml` environment variables or the settings page (the settings page overrides env and is stored in the DB).

```yaml
services:
  app:
    build: .                       # built locally from this repo
    ports: ["8750:8750"]
    devices: ["/dev/dri:/dev/dri"]
    group_add: ["render"]          # or the numeric render group id
    volumes:
      - /srv/media:/media
      - type: bind                 # external drives, mounted on the host under /mnt/drives/<label>
        source: /mnt/drives
        target: /drives
        bind: { propagation: rslave }
      - ./data:/data
    environment:
      ME_PORT: 8750
      ME_MEDIA_ROOTS: media=/media,drives=/drives
      ME_REMOVABLE_ROOTS: drives   # each first-level folder is one drive (§5.12)
      ME_THUMB_WORKERS: 2
      ME_MAX_TRANSCODES: 2
      ME_FIX_MODE: on-demand       # off | on-demand | automatic
      ME_FIX_OUTPUT: cache         # cache | beside | replace
      ME_OPENSUBTITLES_API_KEY: ""
      ME_WHISPER_URL: http://whisper:8080
      ME_WHISPER_MODE: manual      # off | manual | auto
      ME_WHISPER_WINDOW: "01:00-07:00"
  whisper:                          # optional: remove this block to disable
    build: ./whisper               # whisper.cpp + OpenVINO, built locally
    devices: ["/dev/dri:/dev/dri"]
    volumes: ["./data/models:/models"]
  scripts:                          # optional: remove this block to disable Python scripts
    build: ./scripts               # python:3.12-slim + Pillow, mutagen, mediaexplorer
    network_mode: none             # app talks to it over a shared unix socket in /data/run
    read_only: true
    volumes:
      - /srv/media:/media:ro
      - ./data/scripts:/scripts:ro
      - ./data/run:/run/me
    deploy:
      resources:
        limits: { cpus: "1.0", memory: 1g }
```

## 9. Security

- Login required (users stored in SQLite, bcrypt passwords). The first run asks for an admin account to be created.
- Python scripts run in a sandboxed container with read-only media, no network by default, resource limits, and no direct write access. All changes go through the plan review (§5.11).
- All file paths are resolved and checked against the configured media roots (no `..` traversal, no following symlinks outside the roots).
- Session cookies are HttpOnly, SameSite=Strict, with CSRF protection on mutating requests.
- The app is designed for a LAN. For remote access, put it behind the user's reverse proxy with HTTPS.

## 10. Testing

- **Unit (Go):** subtitle parsers and converters, item-folder detection, audio cover precedence (all four table rows, plus fallbacks), compatibility classification, fix-ladder selection, path safety, search query building, conflict handling.
- **Integration:** a fixture library (small mp4, mkv, ts, mp3, wav, deliberately broken or odd-codec files, and srt/ass/vtt/sup/idx subtitles) run through index → thumbs → stream → fix.
- **Libraries:** a library spanning two roots shows both folders' items merged; same-name items both appear with source badges; a nested folder is refused; unmounting a volume (simulated by a fake mount checker in unit tests and by removing a fixture folder in integration tests) marks it offline and keeps every row and thumbnail; remounting restores it without re-probing; a whole-root-empty scan never deletes rows.
- **UI (Playwright):** create a library from two folders with the picker, items view, folders view, offline greying, "Open file location", browse, multi-select, drag-and-drop, hover cover with sound toggle, player subtitle picker including None, folder subtitle auto-selected over embedded, subtitle upload, image edit save, script dry run → plan review (untick a file, untick a folder, select all) → apply → undo.
- **Scripts sandbox:** a script that tries to write to `/media`, open a network connection or exceed its limits fails safely and produces no plan. Plan revalidation skips files changed since the dry run.
- **Hardware smoke test** (run on the N95): VAAPI decode and encode of a 4K HEVC 10-bit clip, tone mapping, and measured transcode speed (target ≥ 1× real time for a 4K → 4K H.264 transcode).

## 11. Build phases

Each phase ends with something usable.

1. **Browse:** Compose setup, indexer and watcher, Explorer UI (tree, breadcrumb, grid, details view), folder.jpg tiles, generated thumbnails, cover hover with the sound toggle, image viewer.
1.5. **Libraries:** external drives (removable roots, volumes, offline handling, compose propagation), libraries with the folder picker, Items/Folders/All files views, source badges, sidebar section (§5.12).
2. **Play:** player (2a: direct play, remux, resume, player view, built with phase 3 — see §5.13; 2b: VAAPI transcode and auto-fix); direct play, remux and VAAPI transcode; mp4, mkv, ts, mp3 and wav; resume position; auto-fix (§7.2).
3. **Search:** FTS5 search and filters.
4. **Subtitles:** folder and embedded subtitles in all formats, folder-first auto-selection, picker with None, subtitle upload, then OpenSubtitles, then Whisper.
5. **Edit:** file operations with trash, image edits, tags and metadata.
6. **Scripts:** `mediaexplorer` Python package, sandbox container, script editor, plan review screen, run history and undo.

## 12. Open questions

- None blocking. The app name, the default subtitle language list and the default fix mode can be changed at any time in settings.
