#!/usr/bin/env bash
# Generates testdata/library (and testdata/fixtures). Idempotent.
set -euo pipefail
cd "$(dirname "$0")"
L=library
F=fixtures
FF=(ffmpeg -nostdin -loglevel error -y)

mk() { # mk <out> <ffmpeg args...>; skip if exists
  local out=$1; shift
  [ -e "$out" ] && return 0
  mkdir -p "$(dirname "$out")"
  "${FF[@]}" "$@" "$out"
}
jpg() { mk "$1" -f lavfi -i "testsrc2=size=${2:-640x480}:rate=1:duration=1" -frames:v 1 -update 1; }
vid() {
  mk "$1" -f lavfi -i "testsrc2=size=320x240:rate=15:duration=${2:-3}" \
    -f lavfi -i "sine=frequency=440:duration=${2:-3}" \
    -c:v libx264 -preset ultrafast -pix_fmt yuv420p -c:a aac -shortest
}

# Movies
jpg "$L/Movies/Item A/folder.jpg"
vid "$L/Movies/Item A/cover.mp4" 2
vid "$L/Movies/Item A/video.mp4" 5

# External drive USB1 (e2e): Item A is the same-name case against Movies/Item A
D=drives
jpg "$D/USB1/Films/Item D/folder.jpg"
vid "$D/USB1/Films/Item D/cover.mp4" 2
vid "$D/USB1/Films/Item D/video.mp4" 5
jpg "$D/USB1/Films/Item A/folder.jpg"
vid "$D/USB1/Films/Item A/video.mp4" 5

# Music
jpg "$L/Music/Song B/folder.jpg"
jpg "$L/Music/Song C/cover.jpg"
jpg "$L/Music/Song D/Folder.JPG"
vid "$L/Music/Song D/COVER.MP4" 2
mp3art() {
  [ -e "$1" ] && return 0
  mkdir -p "$(dirname "$1")"
  "${FF[@]}" -f lavfi -i "sine=frequency=330:duration=3" \
    -f lavfi -i "testsrc2=size=300x300:rate=1:duration=1" \
    -map 0 -map 1 -c:a libmp3lame -c:v mjpeg -frames:v 1 \
    -disposition:v attached_pic -id3v2_version 3 "$1"
}
mp3art "$L/Music/Song B/audio.mp3"
mp3art "$L/Music/Song D/audio.mp3"
mk "$L/Music/Song C/audio.wav" -f lavfi -i "sine=frequency=550:duration=2"

# Photos: 6 jpg, 1 png, 1 heic, 1 webp
for i in 1 2 3 4 5 6; do
  jpg "$L/Photos/photo$i.jpg" "$((600 + i * 40))x$((400 + i * 20))"
done
mk "$L/Photos/image.png" -f lavfi -i "testsrc2=size=500x400:rate=1:duration=1" -frames:v 1 -update 1
mk "$L/Photos/image.webp" -f lavfi -i "testsrc2=size=500x400:rate=1:duration=1" -frames:v 1 -update 1 -c:v libwebp
if [ ! -e "$L/Photos/image.heic" ]; then
  vips copy "$L/Photos/photo1.jpg" "$L/Photos/image.heic[compression=hevc]"
fi

# Mixed
jpg "$L/Mixed/a.jpg"
jpg "$L/Mixed/b.jpg" 800x600
vid "$L/Mixed/clip.mkv" 3

# Broken
if [ ! -e "$L/Broken/truncated.mp4" ]; then
  mkdir -p "$L/Broken"
  vid "$L/Broken/full.tmp.mp4" 20
  head -c 20000 "$L/Broken/full.tmp.mp4" > "$L/Broken/truncated.mp4"
  rm -f "$L/Broken/full.tmp.mp4"
fi

# Unicode / special characters
jpg "$L/日本 #1/写真 100%.jpg"

# 4K HEVC main10, 2 s
mk "$L/4K/hevc10.mkv" -f lavfi -i "testsrc2=size=3840x2160:rate=24:duration=2" \
  -c:v libx265 -preset ultrafast -pix_fmt yuv420p10le -x265-params log-level=error

# Fixtures for the integration test
mkdir -p "$F"
[ -e "$F/sample.jpg" ] || cp "$L/Photos/photo1.jpg" "$F/sample.jpg"
[ -e "$F/sample.heic" ] || cp "$L/Photos/image.heic" "$F/sample.heic"
[ -e "$F/sample4k.mp4" ] || ffmpeg -nostdin -loglevel error -y -i "$L/4K/hevc10.mkv" -c copy -tag:v hvc1 "$F/sample4k.mp4"
[ -e "$F/art.mp3" ] || cp "$L/Music/Song B/audio.mp3" "$F/art.mp3"
echo "fixtures ready"
