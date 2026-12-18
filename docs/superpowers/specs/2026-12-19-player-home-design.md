# Smooth player, hearing correction and recommending Home

Agreed in chat on 2026-12-19. Extends `2026-12-13-asmr-jav-android-design.md`.

## Why

Playing and jumping in MKV files from the phone should be at least as good as MX Player, ASMR should
sound right for uneven hearing, and Home should suggest something worth playing. The website and
the phone share one layout.

## Order

1. Smooth MKV playback.
2. Equaliser, left/right balance, A-B loop, full screen behaviour.
3. Hearing test, comfort range, loudness matching.
4. Navigation, Home, covers.
5. Downloads to the phone. Work cards and work pages come after.

Already there, not to be built again: sleep timer with fade, speed, boost to 300 %, shuffle, repeat,
queue, libraries that join folders of several drives.

## Stage 1: smooth MKV playback

**Cause of the slow jumps.** `seek()` on a remux or transcode asks `/api/keyframe` (an ffprobe run),
then loads a new `/api/remux?t=` or `/api/transcode?t=` (a new ffmpeg run) and buffers from nothing.
Which part takes the time is measured before anything is built.

- **Server:** keyframes of a file are kept after they are first read; a jump frees the stream it
  replaces at once.
- **Phone:** a Media3 (ExoPlayer) video screen plays the original file over range requests with the
  hardware decoder. It is started and reports its place the way MX Player does. It has everything the
  page's player has: gestures, lock, subtitles, notification, resume. MX Player stays as "Open in MX".
  Audio stays in the page for this stage.
- **Website:** video the browser can't open directly arrives in short pieces, so a jump loads only
  the piece it needs.
- **While playing:** keep the last minute in memory, read further ahead, show the preview pictures
  while dragging, jump to the nearest keyframe while dragging and to the exact spot on release, make
  the next file ready before this one ends.
- **Before playing:** opening a work wakes its drive, reads the file's header and the place it will
  start from, and gets the subtitles. Never done for scanning. While nobody uses the app, formats and
  jump points are saved per file.
- **Helper copies:** for files the phone can't jump through or whose sound it can't decode, a copy
  with the video unchanged is kept in the app's own storage. On, with a size limit in Settings;
  originals are never changed. (On by default follows from "do whatever it takes to make it
  smoother"; it was not asked as its own question.)
- **Pass mark:** on the ZX707 the same MKV jumps at least as fast as in MX Player, aiming for under
  1 s on home Wi-Fi. Only a measurement on the phone counts.

## Stage 2: sound and full screen

- Equaliser with presets and a custom setting, left/right balance, A-B loop. Remembered.
- The extra boost is not remembered, so nothing starts too loud.
- In full screen everything disappears after 3 s of playing. While paused the controls stay.
- Subtitles and lyrics always stay, with size, colour, position and background to choose.

## Stage 3: hearing

- One correction layer under every preset, one profile per pair of earphones, on/off for comparing
  at the same loudness, strength 0-100 %.
- Test: quiet pulsed tones per ear (down 10, up 5 dB, random gaps, some silent rounds) shape the
  equaliser only. A "centre the sound" match at listening level sets the balance, because threshold
  differences do not predict it. Quick mode: centring only.
- Mainly the stronger ear is lowered, 6 dB by default and 10 dB at most by hand. No compression per
  ear. Nothing goes above the original level.
- Comfort range: the quietest level heard clearly and the loudest still comfortable. Works are matched
  to it per work, not per file, so quiet tracks stay quieter than the rest of their work. Adjustable.
- It is not a medical test. The app says so and suggests a hearing check.

## Stage 4: navigation, Home, covers

- Tabs Home, Drives, Search, My List (favourites, playlists, history): at the bottom on the phone, in
  the same order on the left on the website. The player is a bar above them, not a tab; a tap opens
  it, swiping it does nothing. Settings is the gear at the top.
- Swiping changes tab, except on a row (scrolls it) and in the full player (off).
- Rows: For You, Trending, New, Same CV, Because you liked. They suggest whole works. Favourites and
  own stars count most, replays some, one finished play little; tags and CV more than the DLsite
  rating, release date least. Works with 1-2 stars push similar ones down.
- Folder filter: several folders or libraries, search with "top-level folders only". One default for
  Home that any row can override.
- Trending: ranked on DLsite and owned, filled from week, then month, then longer periods. A button
  opens DLsite's whole list with its filters and an "Owned" badge. Read once a day.
- Drives: list or grid.
- Cover per folder: an image stands still, a video loops, for that folder's audio. With subfolders the
  app asks whether they get it too. Home cards show a still. Dropped-in files are saved next to the
  audio, numbered when the name is taken, never overwriting. Files elsewhere are linked; when missing,
  the normal cover returns.

## Stage 5: downloads

Works can be kept on the phone, because the ZX707 has no mobile data.
