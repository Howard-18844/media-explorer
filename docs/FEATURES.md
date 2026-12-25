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
| 10 | Inside a folder: title with the R code beside it | Done | |
| 11 | Inside a folder: tags and CV colour-coded, R code, DLsite stars | Done | |
| 12 | Folder page like kikoeta: CV, total time, tags, colour-coded tags and CV | Done | Muted colours, one steady colour for each tag and person |
| 13 | Download `folder.jpg`/cover from DLsite for folders without one; a list to pick from when there are several | Partly | From DLsite in the background or picked from a list; only tried with made-up answers, not checked with the real DLsite |
| 14 | PV next to the title: a `PV` video in the folder or a DLsite sample video; a button to choose which video is the PV; a list when there are several | Partly | PV from the folder, choosing and "No PV" work; DLsite sample videos not checked with the real DLsite |
| 15 | Move the backdrop/cover to choose which part shows | Done | "Cover and PV" window, Position |

## Files and folders

| # | Request | Status | Notes |
|---|---------|--------|-------|
| 16 | All files as a list: name, edit time, type, duration | Done | Also with everything in subfolders |
| 17 | Filter what kinds of files the list shows | Done | Filter menu |
| 18 | Delete a folder, move a folder up one level, rename files | Done | With Undo; admins only; not tried on a real network or USB drive yet |
| 19 | Single click instead of double click | Done | Settings, per browser |
| 20 | Find duplicate files across all drives | Done | Clean up → Duplicates; "Same work" compares codes only |
| 21 | A folder of folders shown as a series, Netflix style: episodes on the left, preview on the right (PV, else the video) | Done | |
| 22 | Combine 2 or more folders into a series | Done | Select folders → Make a series |
| 73 | A small picture for every row in Tracks and in All files | Done | |

## Player

| # | Request | Status | Notes |
|---|---------|--------|-------|
| 23 | Volume control | Done | In the Sound panel on phones |
| 24 | Left/right balance (how much louder one side is) | Done | |
| 25 | Choose how far skip back and skip forward jump | Done | 5 to 60 s or your own |
| 26 | Translate subtitles in the background with NVIDIA/Gemini/other keys | Partly | NVIDIA, then Gemini, each line paid for once; only tried with made-up services |

| 56 | Smooth MKV playback and jumps on the phone, better than MX Player; MX stays as backup | Partly | Own player built; speed not compared with MX on the ZX707 yet |
| 57 | Smooth jumps on the website too: video in short pieces | Partly | Jumps about 30 % quicker on this PC and exact; a real iPhone not checked |
| 58 | Before play: wake the drive, read ahead; save jump points when idle | Done | |
| 59 | Helper copies of files the phone can't jump through, with a size limit | Done | 20 GB at most by default; Settings → Sound and subtitles |
| 60 | Equaliser presets and custom, A-B loop | Done | Website and Android player |
| 61 | Full screen: everything fades after 3 s, stays while paused; subtitle size, colour, position | Done | |
| 62 | Hearing test, left/right correction, comfort range, volume matched per work | Partly | Website; the Android player uses the profile; not tried with real earphones |
| 67 | MKVs the phone can't decode (10-bit) play with picture, not only sound | Partly | App 1.1.1 switches to a converted picture; works on an emulator, not checked on the ZX707 yet |
| 68 | Videos start horizontal; only a Rotate button makes them vertical, not turning the phone | Partly | App 1.1.1; works on an emulator, not checked on the ZX707 yet |
| 69 | Button in the player to switch its words between traditional Chinese and English | Partly | Website and app 1.1.1, one shared choice; works on an emulator, not checked on the ZX707 yet |
| 74 | Choose the sound track of a video that has several (Japanese, English, commentary); its language is remembered | Partly | Website: More → Sound track, checked in Chrome. Android: in the Subtitles panel, works on an emulator (sound not heard), not checked on a phone; iPhone not checked |

## Search

| # | Request | Status | Notes |
|---|---------|--------|-------|
| 27 | Search finds traditional/simplified Chinese and Japanese spellings alike | Done | |
| 28 | Search by tag, CV, circle, author, scenario, illustration, music, series, release date | Done | |
| 29 | Phone: filters must not cover the results; results update on each tap; drag the filter panel down to a strip showing only the applied filters | Done | Panel at the bottom, follows the finger |

## Home and recommendations

| # | Request | Status | Notes |
|---|---------|--------|-------|
| 30 | Home rows like Netflix from what you watched and favourited: "same CV as …", "a category you like" | Done | |
| 31 | Recommendations that use the drives themselves as a sign of taste (only wanted works are kept) | Done | |
| 32 | Trending works on DLsite | Partly | Not checked with the real DLsite: when its page looks different the row stays away |
| 33 | Question-and-answer recommender: you answer questions, rate the top 3, it learns; feedback saved in a file that can be exported to train a model | Done | "What should I play?", with up to three works from the library as examples of each voice, tag or mood; feedback can be downloaded in Settings |

| 63 | Tabs Home, Drives, Search, My List; same order on phone and website; swipe between them | Done | |
| 64 | Folder filter for Home, over several drives | Done | |
| 65 | Trending: DLsite's ranking among owned works, and its whole list | Partly | As 32 |
| 66 | Choose a folder's cover image or looping video, also from other drives or dropped in | Done | |

## Background work

| # | Request | Status | Notes |
|---|---------|--------|-------|
| 34 | Background work only while nobody uses the app | Done | `IDLE_WAIT` |
| 35 | Choose times of day for background work | Done | Settings → About |

## Looks and settings

| # | Request | Status | Notes |
|---|---------|--------|-------|
| 36 | Settings icon is a gear | Done | |
| 37 | Better Settings window | Done | Tabs, switches, service status and usage |
| 38 | Take the look and features of kikoeta and preen | Done | See the list below |
| 70 | Website and app look premium | Partly | Graphite and champagne gold, new Home, drawn icons, new app icon; works on desktop, phone size and an emulator, not checked on the ZX707 yet |
| 71 | Animation | Partly | Covers travel from the grid into their page, the player and back; menus, dialogs and buttons move a little; off with reduced motion; not checked on the ZX707 yet |
| 72 | Website feels smooth | Partly | Pages seen before open at once, others start loading on press; lighter scrolling; the picture stays while a converted video jumps; measured on this PC, not checked on the server or the ZX707 yet |

## From kikoeta and preen (asked for: "incorporate the features they have")

| # | Feature | From | Status |
|---|---------|------|--------|
| 39 | Work card: RJ code and age badges on the cover, circle, duration, CV line, tag pills | kikoeta | Done |
| 40 | Work page: small cover, stars with average, copyable RJ chip, circle/CV chips, track tree, "similar works" | kikoeta | Done |
| 41 | Player: speed, A-B loop, equaliser, loudness boost, volume cap, sleep timer with fade-out | kikoeta | Done |
| 42 | Lyrics/subtitles: time offset, floating lyrics, online matching | kikoeta | Done (Offset, floating lyrics, files found in your folders, and lyrics of songs from lrclib.net; it has hardly any voice works) |
| 43 | Offline downloads, ZIP export, text viewer with encoding switch | kikoeta | Done |
| 44 | Sort by rating, duration, random; SFW mode; tag blocklist | kikoeta | Done |
| 45 | Filter bar: CV, circle, age, language, rating range, progress, tags any/all | preen | Done ("Has subtitles" also sees text subtitles inside videos; ones made of pictures do not count) |
| 46 | Language editions linked, showing which ones you own | preen | Partly (Only tried with made-up answers, not the real DLsite) |
| 47 | Safe file actions: deleted files go to a `Delete` folder | preen | Done (Can be put back; emptied only by you) |
| 48 | Folder rename templates (`{rj} {title} {circle}`) | preen | Done |
| 49 | Never wake sleeping hard drives just to scan | preen | Partly (Not checked on the real server) |

## Asked earlier (KikoFlu, batch 2)

| # | Feature | Status |
|---|---------|--------|
| 50 | Offline downloads (phone) | Partly (App 1.3.0; works on an emulator, not checked on the ZX707 yet) |
| 51 | Text and PDF viewer | Done (PDFs show in the app too; on a phone whose Android System WebView is old, another app opens them) |
| 52 | Subtitle import and translation | Partly (As 26) |
| 53 | Floating subtitles | Partly (On the website and over other apps on Android; not checked on the ZX707 yet) |
| 54 | Extra accounts | Done (Accounts, passwords, and which folders each account sees: Settings → Account → Folders) |
| 55 | Theme and language choice | Done (System, dark, light, black; English and traditional Chinese) |

## Asked on 25 December 2026

| # | Feature | Status |
|---|---------|--------|
| 75 | Make subtitles from the audio | Partly (Works in the Docker image with a computer voice, also whispered; not tried on real ASMR or the N95) |
| 76 | Pictures while dragging the seek bar | Done (Website, checked with the server's own picture tool; the Android player shows the real picture) |
| 77 | Upload files from the phone or a computer | Partly (Admins; goes on after a lost connection. Not tried on the ZX707 or a real network or USB drive) |
| 78 | "Surprise me", from everything or from one folder | Done |
| 79 | Bookmarks with notes | Partly (Website and Android player; works on an emulator, not checked on the ZX707) |
| 80 | New works from voices and circles you follow | Partly (Only tried with made-up pages, not the real DLsite) |
| 81 | Search inside subtitles and jump to the line | Done |
| 82 | Listening statistics | Done (Hours are counted from the day this was installed) |
| 83 | Smart playlists that fill themselves | Done |
| 84 | Skip long silences | Done (Songs and voice works; not videos or offline files) |
| 85 | Home screen widget with Resume and Surprise me | Partly (Works on an emulator; not checked on the ZX707) |
| 86 | Two-step login with an authenticator app | Partly (Not tried with a real authenticator app) |
| 87 | Chinese subtitles for ASMR, straight from Japanese voices (ChickenRice), made by the PC; files wait while it is off | Partly (Works on the RTX 3080 with a computer voice, also whispered; not tried on real ASMR) |
| 88 | Sharp previews, hover pictures and seek bar pictures made ahead of time, while nobody uses the app | Done (Website; the speed on the N95 is not measured) |
| 89 | The real path of a file or folder on the server, with a copy button (admins) | Done |
| 90 | Find works that may be one series, anywhere in the library, to confirm or refuse | Done (By the shop's series, numbers and subtitles in names; titles that share no words are not found) |
| 91 | Tags of works in the grid (two rows) and in lists, the most telling first, with a row kept for the CV | Done (Order: rare in your library and common among your favourites first; words about the file last) |
| 92 | A log of every action, with a page in the app that is easy to read | Done (操作記錄 in the sidebar and in Settings → About, for admins: by day, kind, person, text and problems only; 90 days; download. Not kept: passwords, keys, codes, what is only looked at) |
| 93 | `folder.jpg` from a video, for folders with only videos: picked automatically, or a frame chosen with a slider | Done (Cover and PV → From the video; never replaces a file) |
| 94 | Tags always in Traditional Chinese, switchable to English or Japanese in Settings | Done (For each account; Chinese names asked of DLsite once for each tag, a built-in list and the NVIDIA translator fill the gaps; not checked with the real DLsite) |
| 95 | A mode where only a small player shows, with its switch in the player bar | Done (Website and Android app) |
| 96 | Subtitles of JAV videos looked for automatically | Done (Xunlei, then subtitlecat.com, by code, in the background; also a button in the subtitles panel; kept only when the length fits) |
| 97 | The whole title shows in the player, also in the Android app | Done (Its own player needs the next app version) |
| 98 | The phone's own Home and Back buttons show together with the player's controls | Done (Checked on an Android 17 emulator, not on the ZX707; needs the next app version) |
| 100 | ChickenRice subtitles on Google Colab's free graphics card while the PC is off, started again by itself when Google ends it | Partly (Built with one Google account; the model and the sign-in page were tried, a real Colab session was not yet) |
| 99 | JAV titles in Chinese, else Japanese, else English | Done (Translated with NVIDIA in the background, each title once; without a key the Japanese one shows) |
| 101 | A better subtitle site than subtitlecat.com for JAV | Done (Xunlei first; machine-made ones are told apart and replaced when better ones turn up, also those found before) |
| 102 | Use the trickplay pictures Jellyfin and Emby already made | Done (Tried on 29 real videos: 28 used them; Emby's `.bif` only with made-up files) |
| 103 | `.nfo` files hidden by default | Done |
| 104 | JAV information from MetaTube | Done (Tried with the real server; FANZA and MGS need a Japanese proxy) |
| 105 | Plugins for Emby and Jellyfin usable in this app | Partly (MetaTube directly; other plugins are built on Jellyfin's own program and can't run here) |
