# ASMR/JAV details, watched state, MX-style player and Android app

Approved in chat on 2026-12-13. Extends `2026-11-08-media-explorer-design.md`.

## Why

One library that can be browsed, filtered and resumed from a phone, with watched state and details
filled in without manual work.

## Order

1. Browsing: watched, favourites, filters, covers, phone path row, trickplay.
2. Automatic details (DLsite, r18.dev) and search on them.
3. Player gestures.
4. Android app with MX Player Pro.
5. What KikoFlu has and this app lacks (list at the end).

## Approaches considered

- **Android app:** (a) native shell around the web UI, (b) full native app, (c) installable web page.
  Picked (a). (c) cannot read back the position from MX Player; (b) doubles every later feature.
- **ASMR matching:** (a) by RJ code, (b) by title. The folders are named by title, so (b), with (a)
  when a code is present. JAV is matched by code (`SSIS-001`).

## Stage 1: browsing

- **Watched** is stored per user and per file, keyed by (root, rel) like progress. A file is marked
  when playback reaches the last 5 % (at least 30 s, at most a quarter of the file). It can also be
  set by hand. Marking a folder marks every audio/video file below it except `cover.*`.
- **Folders** show `watched/total` as soon as one file below is watched, and a tick when all are.
  Replaying never un-marks.
- **Favourites** are per user, on files and folders. Own page in the sidebar.
- **Filters** "Hide watched" and "Offline drives" sit next to the sort box and are remembered.
- **Folder page** lists subfolders and tracks. A "Tracks / All files" switch is on both the folder
  page and the plain listing.
- **Covers.** Audio shows its embedded art, else the nearest `folder.*`/`cover.*` in its folder or up
  to two levels above. Same for `cover.mp4` while playing. Media is never converted or modified.
- **Video thumbnails** sample four points, drop near-black/flat frames and keep the frame closest to
  the average of the rest.
- **Phones:** the path has its own row, scrolls sideways and starts at the current folder.
- Folders named `*.trickplay` are never indexed.

## Stage 2: details and search

- DLsite: search by title with `【…】` and masked characters (`○●〇`) removed, then accept a result
  only when its full name matches the folder name, with masked characters as wildcards. Proven on
  RJ01394299, whose folder name is `【贖罪×凌○】刺青極妻、淫罪奉仕`. No confident match means no
  details, never a guess; the code can be typed in by hand.
- Title lookups run only below folders named like `ASMR` (setting), so music folder names are not
  sent out. JAV codes are looked up from video names anywhere, common camera prefixes excluded.
- Only the title or code is sent. Lookups can be turned off. One request at a time, spaced out.
- Search filters: text, include/exclude tags, voice actor/actress, circle/studio, kind, watched,
  favourite. Online drives only, as today.

## Stage 3: player

Swipe left/right to seek, right half up/down for volume, left half for brightness, double-tap sides
to skip 10 s, pinch to zoom, lock button. In the browser brightness dims the picture and volume is
the player's own; the Android app uses the phone's.

## Stage 4: Android app

- Java, WebView on the server address, native bridge for brightness, volume, background playback
  notification and MX Player.
- MX Player Pro is started by explicit class name with `return_result`, `position`, `title`,
  `headers` (session cookie) and `subs`. `onActivityResult` gives `position`/`duration`, or
  `end_by=playback_completion`, which is sent to `/api/progress`.
- Limit: if Android kills MX Player, no position comes back.

## Stage 5: from KikoFlu

Sleep timer (with "after this track"), shuffle and repeat, subtitle timing, playlists, ratings;
then downloads, text/PDF viewer, subtitle import/translation, floating subtitles, volume boost,
privacy mode, more accounts, theme and language choice, play history. Skipped: audio haptics,
catalogue recommendations and tag voting (they need KikoFlu's shared server).

KikoFlu is GPL-3.0: ideas only, no code.
