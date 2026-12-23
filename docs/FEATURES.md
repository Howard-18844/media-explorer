# Feature tracker

Everything asked for, and where it stands. Update this file whenever a feature is built or a request comes in.

Status: **Done** (built and pushed) · **Partly** (some of it works; what is missing is said) · **Not started**

## Finding works and their details

| # | Request | Status | Notes |
|---|---------|--------|-------|
| 1 | Find details by title or code, with a window of results to pick from | Done | Find details window, DLsite search |
| 2 | Recognise `R123456` inside a longer folder name | Done | Only below an ASMR folder |
| 3 | When nothing is found by name, search with `folder.jpg` | Done | Free DLsite name + cover comparison, then NVIDIA, Gemini, Google Vision; "Search with the picture" button; runs in the background too |
| 4 | Free services only, never charged | Done | Each request counted before sending; limits in Settings; Vision at most 1,000 a month; each picture sent once |
| 5 | Proxy (IP, port, user name, password) set in the app; Google's APIs through it | Done | Settings → Proxy and keys |
| 6 | Test the proxy and each API key, green tick when working | Done | Test buttons in Settings; only the NVIDIA test uses 1 request |
| 7 | Folders named only by an R code show their title | Done | |
| 8 | Title in traditional Chinese first, then simplified, then Japanese | Done | From DLsite's Chinese editions; simplified editions are often not sold outside China, then Japanese shows |
| 9 | 訳 button: translate Japanese titles and file names with NVIDIA, shown over the name, saved so each is paid once | Done | |
| 10 | Inside a folder: title with the R code beside it | Partly | Code and title both shown in the details; not side by side in a header yet |
| 11 | Inside a folder: tags and CV colour-coded, R code, DLsite stars | Partly | Tags, CV, code and stars shown; no colours yet |
| 12 | Folder page like kikoeta: CV, total time, tags, colour-coded tags and CV | Not started | |
| 13 | Download `folder.jpg`/cover from DLsite for folders without one; a list to pick from when there are several | Not started | |
| 14 | PV next to the title: a `PV` video in the folder or a DLsite sample video; a button to choose which video is the PV; a list when there are several | Not started | |
| 15 | Move the backdrop/cover to choose which part shows | Not started | |

## Files and folders

| # | Request | Status | Notes |
|---|---------|--------|-------|
| 16 | All files as a list: name, edit time, type, duration | Partly | Details view has these columns |
| 17 | Filter what kinds of files the list shows | Not started | |
| 18 | Delete a folder, move a folder up one level, rename files | Not started | Drives are writable in Docker already |
| 19 | Single click instead of double click | Not started | |
| 20 | Find duplicate files across all drives | Not started | |
| 21 | A folder of folders shown as a series, Netflix style: episodes on the left, preview on the right (PV, else the video) | Done | |
| 22 | Combine 2 or more folders into a series | Done | |
| 73 | A small picture for every row in Tracks and in All files | Not started | Asked on 2026-12-22; a still picture for now |

## Player

| # | Request | Status | Notes |
|---|---------|--------|-------|
| 23 | Volume control | Partly | Slider and mute on the player bar; on phones only mute shows |
| 24 | Left/right balance (how much louder one side is) | Not started | |
| 25 | Choose how far skip back and skip forward jump | Not started | Fixed at 10 s |
| 26 | Translate subtitles in the background with NVIDIA/Gemini/other keys | Not started | Keys are in Settings now; only names are translated so far |

| 56 | Smooth MKV playback and jumps on the phone, better than MX Player; MX stays as backup | Partly | Own player built (app 1.1.0), works on an emulator; speed not compared with MX on the ZX707 yet |
| 57 | Smooth jumps on the website too: video in short pieces | Not started | Design in `docs/superpowers/specs/2026-12-19-player-home-design.md`, as for 58-66 |
| 58 | Before play: wake the drive, read ahead; save jump points when idle | Partly | Drive and read-ahead done; jump points not yet |
| 59 | Helper copies of files the phone can't jump through, with a size limit | Not started | |
| 60 | Equaliser presets and custom, A-B loop | Not started | |
| 61 | Full screen: everything fades after 3 s, stays while paused; subtitle size, colour, position | Partly | Fading done; looks not yet |
| 62 | Hearing test, left/right correction, comfort range, volume matched per work | Not started | |
| 67 | MKVs the phone can't decode (10-bit) play with picture, not only sound | Partly | App 1.1.1 switches to a converted picture; works on an emulator, not checked on the ZX707 yet |
| 68 | Videos start horizontal; only a Rotate button makes them vertical, not turning the phone | Partly | App 1.1.1; works on an emulator, not checked on the ZX707 yet |
| 69 | Button in the player to switch its words between traditional Chinese and English | Partly | Website and app 1.1.1, one shared choice; works on an emulator, not checked on the ZX707 yet |

## Search

| # | Request | Status | Notes |
|---|---------|--------|-------|
| 27 | Search finds traditional/simplified Chinese and Japanese spellings alike | Done | |
| 28 | Search by tag, CV, circle, author, scenario, illustration, music, series, release date | Done | |
| 29 | Phone: filters must not cover the results; results update on each tap; drag the filter panel down to a strip showing only the applied filters | Not started | |

## Home and recommendations

| # | Request | Status | Notes |
|---|---------|--------|-------|
| 30 | Home rows like Netflix from what you watched and favourited: "same CV as …", "a category you like" | Not started | |
| 31 | Recommendations that use the drives themselves as a sign of taste (only wanted works are kept) | Not started | |
| 32 | Trending works on DLsite | Not started | |
| 33 | Question-and-answer recommender: you answer questions, rate the top 3, it learns; feedback saved in a file that can be exported to train a model | Not started | |

| 63 | Tabs Home, Drives, Search, My List; same order on phone and website; swipe between them | Not started | |
| 64 | Folder filter for Home, over several drives | Not started | |
| 65 | Trending: DLsite's ranking among owned works, and its whole list | Not started | |
| 66 | Choose a folder's cover image or looping video, also from other drives or dropped in | Not started | |

## Background work

| # | Request | Status | Notes |
|---|---------|--------|-------|
| 34 | Background work only while nobody uses the app | Done | `IDLE_WAIT` |
| 35 | Choose times of day for background work | Not started | |

## Looks and settings

| # | Request | Status | Notes |
|---|---------|--------|-------|
| 36 | Settings icon is a gear | Done | |
| 37 | Better Settings window | Done | Tabs, switches, service status and usage |
| 38 | Take the look and features of kikoeta and preen | Not started | List below |
| 70 | Website and app look premium | Partly | Graphite and champagne gold, new Home, drawn icons, new app icon; works on desktop, phone size and an emulator, not checked on the ZX707 yet |
| 71 | Animation | Partly | Covers travel from the grid into their page, the player and back; menus, dialogs and buttons move a little; off with reduced motion; not checked on the ZX707 yet |
| 72 | Website feels smooth | Partly | Pages seen before open at once, others start loading on press; lighter scrolling; the picture stays while a converted video jumps; measured on this PC, not checked on the server or the ZX707 yet |

## From kikoeta and preen (asked for: "incorporate the features they have")

| # | Feature | From | Status |
|---|---------|------|--------|
| 39 | Work card: RJ code and age badges on the cover, circle, duration, CV line, tag pills | kikoeta | Not started |
| 40 | Work page: small cover, stars with average, copyable RJ chip, circle/CV chips, track tree, "similar works" | kikoeta | Not started |
| 41 | Player: speed, A-B loop, equaliser, loudness boost, volume cap, sleep timer with fade-out | kikoeta | Partly (speed done) |
| 42 | Lyrics/subtitles: time offset, floating lyrics, online matching | kikoeta | Not started |
| 43 | Offline downloads, ZIP export, text viewer with encoding switch | kikoeta | Partly |
| 44 | Sort by rating, duration, random; SFW mode; tag blocklist | kikoeta | Not started |
| 45 | Filter bar: CV, circle, age, language, rating range, progress, tags any/all | preen | Partly (most filters exist; no age, language, rating range, any/all) |
| 46 | Language editions linked, showing which ones you own | preen | Not started |
| 47 | Safe file actions: deleted files go to a `Delete` folder | preen | Not started |
| 48 | Folder rename templates (`{rj} {title} {circle}`) | preen | Not started |
| 49 | Never wake sleeping hard drives just to scan | preen | Not started |

## Asked earlier (KikoFlu, batch 2)

| # | Feature | Status |
|---|---------|--------|
| 50 | Offline downloads (phone) | Partly |
| 51 | Text and PDF viewer | Partly |
| 52 | Subtitle import and translation | Not started |
| 53 | Floating subtitles | Not started |
| 54 | Extra accounts | Not started |
| 55 | Theme and language choice | Done: System, Dark, Light or Black; English or Traditional Chinese for the website. The Android app's own screens follow once a video has opened in its player |
