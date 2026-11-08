#!/usr/bin/env bash
# Generates testdata/demo: longer sample media for trying the UI locally. Idempotent.
set -euo pipefail
cd "$(dirname "$0")/../testdata"
D=demo
FF=(ffmpeg -nostdin -loglevel error -y)
mk() { local out=$1; shift; [ -e "$out" ] && return 0; mkdir -p "$(dirname "$out")"; "${FF[@]}" "$@" "$out"; }
img() { mk "$1" -f lavfi -i "$2" -frames:v 1 -update 1; }
vid() { # vid <out> <seconds> <hue> [codec args...]
  local out=$1 s=$2 h=$3; shift 3
  mk "$out" -f lavfi -i "testsrc2=size=1280x720:rate=24:duration=$s,hue=h=$h" \
    -f lavfi -i "sine=frequency=330:duration=$s" -g 48 -shortest "$@"
}
mp4=(-c:v libx264 -preset ultrafast -pix_fmt yuv420p -c:a aac)

img "$D/Movies/Demo Movie (2026)/folder.jpg" "gradients=size=600x900:c0=0x1d3557:c1=0xe63946:duration=1"
img "$D/Movies/Demo Movie (2026)/backdrop.jpg" "gradients=size=1920x1080:c0=0x0b132b:c1=0x5bc0be:duration=1"
vid "$D/Movies/Demo Movie (2026)/Demo Movie.mkv" 180 0 "${mp4[@]}"

img "$D/Movies/Second Film/folder.jpg" "gradients=size=600x900:c0=0x283618:c1=0xdda15e:duration=1"
vid "$D/Movies/Second Film/Second Film.mp4" 120 90 "${mp4[@]}"

img "$D/Shows/Demo Show/folder.jpg" "gradients=size=600x900:c0=0x3a0ca3:c1=0xf72585:duration=1"
img "$D/Shows/Demo Show/fanart.jpg" "gradients=size=1920x1080:c0=0x10002b:c1=0x7b2cbf:duration=1"
for e in 1 2 3; do vid "$D/Shows/Demo Show/Demo Show S01E0$e.mp4" 90 $((e * 60)) "${mp4[@]}"; done

img "$D/Music/Demo Album/folder.jpg" "gradients=size=800x800:c0=0xff7b00:c1=0x6a040f:duration=1"
img "$D/Music/Demo Album/backdrop.jpg" "gradients=size=1920x1080:c0=0x370617:c1=0xffba08:duration=1"
for t in 1 2 3 4; do
  mk "$D/Music/Demo Album/0$t - Track $t.mp3" -f lavfi -i "sine=frequency=$((220 * t)):duration=60" -c:a libmp3lame -q:a 6
done

img "$D/Photos/中文 相片/山.jpg" "testsrc2=size=1200x800:duration=1"

# A film with cover.mp4 and no backdrop image (the folder page plays cover.mp4 behind it)
img "$D/Movies/Cover Video Film/folder.jpg" "gradients=size=600x900:c0=0x003049:c1=0xfcbf49:duration=1"
vid "$D/Movies/Cover Video Film/cover.mp4" 8 200 "${mp4[@]}"
vid "$D/Movies/Cover Video Film/Cover Video Film.mp4" 60 250 "${mp4[@]}"

# Needs transcoding: AC-3 audio (audio-only conversion) and MPEG-2 video (full transcode)
vid "$D/Movies/AC3 Audio Film/AC3 Audio Film.mkv" 120 120 -c:v libx264 -preset ultrafast -pix_fmt yuv420p -c:a ac3
img "$D/Movies/AC3 Audio Film/folder.jpg" "gradients=size=600x900:c0=0x22223b:c1=0xc9ada7:duration=1"
vid "$D/Movies/MPEG2 Film/MPEG2 Film.mkv" 120 300 -c:v mpeg2video -q:v 4 -c:a mp2
img "$D/Movies/MPEG2 Film/folder.jpg" "gradients=size=600x900:c0=0x2b2d42:c1=0xef233c:duration=1"

# A long folder for trying scroll memory
for n in $(seq -w 1 80); do mkdir -p "$D/Many/Folder $n"; [ -e "$D/Many/Folder $n/readme.txt" ] || echo "$n" > "$D/Many/Folder $n/readme.txt"; done

# Long keyframe interval at a film-like bitrate (10 s GOP, 15 Mb/s): seeking stress test
vid "$D/Movies/Long GOP Film/Long GOP Film.mkv" 60 30 -c:v libx264 -preset ultrafast -b:v 15M -g 240 -pix_fmt yuv420p -c:a aac
