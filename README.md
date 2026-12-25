# media-explorer

Self-hosted, Windows-Explorer-style media browser. Go backend, Docker Compose deployment, VAAPI (Intel Quick Sync) thumbnails.

## Prerequisites

- Docker with the Compose plugin
- An Intel GPU exposed as `/dev/dri` (for hardware thumbnails)

## Setup

```sh
cp .env.example .env                # set MEDIA_DIR and RENDER_GID
getent group render | cut -d: -f3   # value for RENDER_GID
mkdir -p data && sudo chown 1000:1000 data
docker compose up -d --build
```

Open http://<host>:8750 and create the admin account.

To stamp a version (shown in `/api/health` and the startup log; default `dev`):

```sh
docker compose build --build-arg VERSION=1.0.0
docker compose up -d
```

## External drives

Each first-level folder of `/mnt/drives` (override with `DRIVES_DIR`) is one drive, named by its folder; hidden folders (names starting with `.`) are not drives. `/mnt/drives` must exist on the host; compose does not create it:

```sh
sudo mkdir -p /mnt/drives/WD_4TB
```

Mount each drive on its own folder by UUID in `/etc/fstab` (`blkid` lists UUIDs):

```fstab
# exFAT
UUID=<uuid> /mnt/drives/WD_4TB exfat uid=1000,gid=1000,nofail,x-systemd.device-timeout=5s 0 0
# NTFS (kernel ntfs3 driver)
UUID=<uuid> /mnt/drives/WD_4TB ntfs3 uid=1000,gid=1000,nofail,x-systemd.device-timeout=5s 0 0
# ext4 has no uid option; give the mounted drive to uid 1000 once instead
UUID=<uuid> /mnt/drives/WD_4TB ext4 nofail,x-systemd.device-timeout=5s 0 0
```

After editing `/etc/fstab`, reload and mount:

```sh
sudo systemctl daemon-reload && sudo mount -a
```

For ext4 run `sudo chown 1000:1000 /mnt/drives/WD_4TB` once after the first mount.

Alternative: let `udiskie` (or your desktop) auto-mount drives and bind its mount directory, `/media/<user>`, as `DRIVES_DIR` in `.env`.

Watching large drives needs more inotify watches:

```sh
echo 'fs.inotify.max_user_watches=524288' | sudo tee /etc/sysctl.d/90-inotify.conf
sudo sysctl --system   # or: sudo sysctl fs.inotify.max_user_watches=524288
```

Unplugged drives keep their library entries: items show greyed as offline and come back when the drive is reconnected. A missing drive is never treated as deleted files.

## CPU use

After first start the app works through every drive in the background: it reads each video's details and makes a small thumbnail. That uses one CPU core at low priority (nice 10, so Jellyfin and other services win) until it has seen everything; larger thumbnails, hover previews and the seek bar pictures of videos opened lately (and the next one in their folder) follow after that. They take some space in `data/cache`, very roughly 0.1 MB for each file, stop when less than 5 GB is free, rest after each picture for three times as long as it took (longer while other programs are busy), and can be turned off under Settings → About → Make pictures ahead of time. Tune it in `.env`, then `docker compose up -d`:

- `BACKGROUND_WORKERS=1` — background jobs at once (raise to finish the first pass sooner).
- `LOG_DAYS=90` — the log of actions: what was played, changed, deleted, uploaded and set, by whom and when, sign-ins (also failed ones) and problems of the server. Admins read it in the app under **操作記錄 / What happened** (sidebar, or Settings → About). It lies in `data/log`, one file for each day; older days are removed. Passwords, keys and login codes are never written. `0` turns it off.
- `IDLE_WAIT=1m` — background work only goes on once nobody has used the app for this long: full scans, thumbnails made ahead of time, title lookups and backups stop while you browse or play something. What you open, and folders that change, are still handled at once. `0` never waits.
- `THUMB_WORKERS=2` — all jobs at once, including what you are looking at.
- `RESCAN_INTERVAL=6h` — full safety-net rescan of all drives.
- `TRANSCODE_LIMIT=1` — videos converted at once while you watch. Files the browser can't play (HEVC, MPEG-2, DTS/AC-3 audio, …) and the 1080p/720p quality choices are converted on the fly, on the Intel GPU when it's available (`/dev/dri`), otherwise on the CPU. Audio-only conversion is cheap and doesn't count. `0` turns video conversion off.

To hard-cap the app's CPU, create `docker-compose.override.yml` next to the compose file (git ignores it):

```yaml
services:
  app:
    cpus: "1.5"
```

## Titles, tags and credits

ASMR works are looked up on DLsite by folder title or RJ code, JAV by code (`SSIS-001`) on r18.dev. Only the title or code is sent. A folder named just `RJ01394299` (or `R01394299`) shows its real title. A work's page shows its circle, release date, author, scenario, illustration, voice actors, music and tags; tapping one finds everything with it, and the search filters have the same lists. A wrong or missing match is corrected with **Find details by title or code** on the folder's page: pick the right work from the results. JAV titles show in Traditional Chinese, translated once each with your NVIDIA key (the title is sent there), else in Japanese, else in English. Tags show in Traditional Chinese, or in the language chosen in Settings; all three are searched, and simplified Chinese, traditional Chinese and Japanese characters find each other in every search. Settings in `.env`, then `docker compose up -d`:

- `METADATA=true` — `false` turns the lookups off.
- `METATUBE_PROXY='http://name:password@host:port'` — a Japanese HTTP proxy for MetaTube (see below); without one FANZA and MGS refuse it, the others answer. Special characters in the name or password must be percent-encoded (`@` is `%40`). `METATUBE_URL=` (empty) does without MetaTube; another address uses a server you run elsewhere, with its `METATUBE_TOKEN`.
- `ASMR_FOLDERS=asmr`, `JAV_FOLDERS=jav` — words (comma separated) in the names of the folders that hold them.
- `METADATA_PROXY=host:port`, `METADATA_PROXY_USER`, `METADATA_PROXY_PASSWORD` — an HTTP proxy. Once set, DLsite is always asked through it and never directly; r18.dev only when it refuses a direct connection. Run `bash scripts/set-proxy.sh` on the server to be asked for them, or write them in by hand with the password in single quotes. `.env` is ignored by git; keep the password nowhere else. A proxy set in the app's Settings replaces this one.

When a work has a traditional or simplified Chinese edition on DLsite, its title shows in traditional Chinese first, then simplified, then Japanese; the Japanese title stays below it. Works found before this are looked up once more in the background for it, a few seconds each.

**MetaTube.** The compose file also starts [MetaTube](https://github.com/metatube-community), the program behind the MetaTube plugins for Jellyfin and Emby. It looks a JAV code up in some thirty shops and databases. The app adds what it finds (titles r18.dev lacks, stars, more tags and actresses) and gives JAV folders without a picture the front of the box, kept in the app. Works found before are looked up once more. Other plugins can't run here: they are made of Jellyfin's or Emby's own parts.

**What Jellyfin and Emby left beside your files.** Seek bar pictures and hover pictures are taken from Jellyfin's `.trickplay` folders and Emby's `.bif` files when they are there and fit the video, instead of being made again. Those files and `.nfo` files don't show in the app (`SHOW_HIDDEN=true` in `.env` shows the `.nfo` ones, and files whose name starts with a dot).

**ASMR subtitles while your PC is off.** Settings → Sound and subtitles → Google Colab: sign in with one Google account, and a free graphics card of Google's writes the Chinese subtitles whenever the ASMR computer can't be reached. The sound of those files is sent to Google. A session Google ends is started again; when it gives no card, the app waits 15 minutes to 4 hours. Google's rules for free use bar remote control and distributed computing workers, so it may refuse at any time. The sign-in is kept in `data/colab` on the server and is limited to Colab and your email address. Nothing is ever paid.

**Subtitles of JAV videos.** Videos with a JAV code and no subtitles are looked up while nobody uses the app, through your proxy when one is set: first on Xunlei (迅雷), where users put Chinese subtitles that people wrote, then on subtitlecat.com, where most are Google Translate's. Only the code is sent, a few seconds apart. Subtitles are kept in the app when their length fits the video; no file is put into your folders. Those that look translated by machine are kept only until better ones turn up, looked for every 30 days. Xunlei has no official interface for this, so it may stop working; subtitlecat.com is then used alone. Turn it off in Settings → Sound and subtitles.

**Search by picture.** When a folder's name finds nothing, its `folder.jpg` or `cover.jpg` is used, in this order, stopping at the first work whose DLsite cover is the same picture:

1. DLsite searched with the folder's name, each result's cover compared with the picture (free, nothing leaves the server but the name).
2. NVIDIA reads the title off the picture (free key from build.nvidia.com, no card).
3. Gemini does the same (free key from Google AI Studio; use a project with no billing account so it can never charge you).
4. Google Cloud Vision finds pages that show the picture (needs billing turned on; the first 1,000 a month are free and the app never sends more than the limit you set, at most 1,000).

Keys, limits and the proxy are set by an admin in **Settings**, are kept on the server, and are never shown again. Gemini and Google Vision are only asked through the proxy. Each picture is sent to each service at most once; a service that says its limit is reached is left alone until its count starts again. The Find details window shows what the picture search found and has a **Search with the picture** button.

**訳** in the toolbar shows Japanese names of folders and files in traditional Chinese (NVIDIA key needed). Nothing is renamed; each name is translated once and kept, so it costs nothing to show again.

## Subtitles from the sound

The server can write down what is said in a song, a voice work or a video, with [whisper.cpp](https://github.com/ggml-org/whisper.cpp). It is free, runs on your own machine and the sound is sent nowhere else. The Docker image has the program in it (outside Docker: put `whisper-cli` in `PATH`, or set `ME_WHISPER` to it).

1. As an admin, open **Settings → Sound and subtitles**, choose a model and press **Download** (150 to 600 MB from huggingface.co, through your proxy if one is set). Kotoba is the one for Japanese; the others know more languages.
2. While something plays, open the subtitle menu and press **Make subtitles**. For a whole folder, **For the whole work** does the files that have no subtitles, while nobody uses the app.

It is slow on a small CPU: an hour of sound can take hours. It also mishears, above all whispers and sound effects. The work is done in parts of five minutes, so a restart loses little. A file you asked for is done at once; the app waits while a video is being converted.

**A faster second computer** can do the work instead. On it, start whisper.cpp's server with the two model files (the same ones the app downloads, from [ggerganov/whisper.cpp](https://huggingface.co/ggerganov/whisper.cpp) and [ggml-org/whisper-vad](https://huggingface.co/ggml-org/whisper-vad)):

```sh
whisper-server -m ggml-large-v3-turbo-q5_0.bin --host 0.0.0.0 --port 8080 \
  --inference-path /v1/audio/transcriptions \
  --vad -vm ggml-silero-v6.2.0.bin -vt 0.3 -vp 200
```

Then enter `http://<its address>:8080` in the same settings and press **Test**. When it can't be reached, this server does the work if a model is downloaded here, else it waits. The server has no password of its own: run it only on your home network.

**Chinese subtitles for ASMR.** A PC with an NVIDIA card (about 5 GB of its memory) can write Traditional Chinese straight from Japanese voices, also whispered ones, with the [ChickenRice](https://github.com/TransWithAI/Faster-Whisper-TransWithAI-ChickenRice) model:

1. On the PC (Windows, Python 3.12), double-click `tools/asmr/start.bat`. The first time it downloads about 5 GB from pypi.org and huggingface.co. Allow it on private networks when Windows asks, and leave its window open. If **Test** later says it could not be reached, run this once in PowerShell as administrator:

   ```powershell
   New-NetFirewallRule -DisplayName "ASMR subtitles" -Direction Inbound -Protocol TCP -LocalPort 8790 -Action Allow -Profile Private -RemoteAddress LocalSubnet
   ```
2. In the same settings, under **A computer for ASMR**, enter `http://<the PC's address>:8790` and press **Test**.
3. In the subtitle menu choose **Japanese to Chinese, for ASMR** and press **Make subtitles**.

The PC need not stay on. Files wait on the server, which looks for the PC every two minutes, and finished subtitles stay on the server. The card is freed after ten minutes without work. To start it with Windows, put a shortcut to `start.bat` in the folder that `shell:startup` opens. It has no password and only answers the home network.

## Android app

The app in `android/` shows the server's page and adds what a browser can't: MX Player Pro, volume and brightness swipes, and playing with the screen off, with controls on the lock screen. It needs Android 8 or later.

Download `MediaExplorer-<version>.apk` from this repository's [releases](https://github.com/Howard-18844/media-explorer/releases) on the phone, open it, and enter the address you use in the browser. Settings shows the installed version at the bottom.

To publish a new version, describe it in `android/CHANGELOG.md` under its number, then run this on Windows (it needs Android Studio and the GitHub CLI):

```powershell
powershell -ExecutionPolicy Bypass -File scripts/release-app.ps1 -Version 1.0.1
```

It sets the version, tests, builds, pushes and makes the release; `-DryRun` only builds. The app is signed with the PC's debug key (`~/.android/debug.keystore`): release from the same PC, or Android asks to uninstall the old app first. To only build, open the `android` folder in Android Studio and run `.\gradlew.bat assembleRelease` in its terminal; the file lands in `android/app/build/outputs/apk/release`.

Videos get an **MX** button in the player; Settings has "Open videos in MX Player Pro" to always use it. In the Android app videos otherwise open in its own player, which reads the original file; MX is under **More** there. MX starts where you stopped, and the place comes back to the server when you leave it.

## Ports

Only 8750 (TCP) is used. It never uses 8096, 8920, 7359 or 1900.

## Hardware check (N95)

```sh
scripts/hwcheck.sh
```

Runs `docker compose exec app ...` from the host. Inside the container, run it with `ME_IN_CONTAINER=1`. It needs `4K/hevc10.mkv` in the media dir (generate it with `testdata/gen-fixtures.sh`), or set `ME_HW_SAMPLE`.

## Trying it on a Windows PC

You don't need Docker. You need Go, Node.js and ffmpeg (with ffprobe) on your PATH.

1. Make the sample media once, in Git Bash: `bash scripts/gen-demo.sh`. It writes `testdata/demo/` with a movie (mkv), a show, an album and a photo.
2. Start the app in PowerShell: `powershell -ExecutionPolicy Bypass -File scripts/dev.ps1`.
3. Open http://localhost:8750 and create an account. Local data is kept in `.dev/`; delete that folder to start fresh.

Image thumbnails stay blank on Windows because libvips isn't installed there. Video thumbnails and everything else work.

## Tests

```sh
docker compose -f docker-compose.test.yml run --rm test
```

Runs all Go tests, `-race`, and the `integration` tests against real ffmpeg, libvips and exiftool.

### End-to-end (Playwright)

`e2e/` drives the real app in Google Chrome against the fixture library (`testdata/library`, made by `testdata/gen-fixtures.sh`). Each run needs a fresh container, because the first test creates the admin account:

```sh
docker compose -f docker-compose.test.yml down
docker compose -f docker-compose.test.yml up -d --build app-e2e
npm --prefix e2e ci
npx --prefix e2e playwright test --config e2e/playwright.config.ts
docker compose -f docker-compose.test.yml down
```

### Everything

`scripts/test-all.sh` runs `go test ./...`, the web unit tests, the containerised Go tests and the Playwright suite in order.

## Troubleshooting

- `required variable RENDER_GID is missing a value`: copy `.env.example` to `.env` and set `RENDER_GID` to `getent group render | cut -d: -f3`.
- App cannot write to `/data` (permission denied): if `./data` did not exist before the first `docker compose up`, Docker creates it as root. Run `sudo chown 1000:1000 data` and restart.
- Check VAAPI hardware decoding with `scripts/hwcheck.sh`; it prints PASS or FAIL with the reason.
