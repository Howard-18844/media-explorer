#!/usr/bin/env bash
# N95 VAAPI hardware check.
# From the host:        scripts/hwcheck.sh                    (uses `docker compose exec app`)
# Inside the container: ME_IN_CONTAINER=1 scripts/hwcheck.sh  (also auto-detected via /.dockerenv)
# ME_HW_SAMPLE is the 4K clip path as seen inside the container
# (default /media/4K/hevc10.mkv, i.e. a library containing 4K/hevc10.mkv;
# generate it with testdata/gen-fixtures.sh and point MEDIA_DIR at testdata/library).
set -euo pipefail

DEV=/dev/dri/renderD128
SAMPLE=${ME_HW_SAMPLE:-/media/4K/hevc10.mkv}
if [ "${ME_IN_CONTAINER:-0}" = "1" ] || [ -f /.dockerenv ]; then
  RUN=()
else
  RUN=(docker compose exec -T app)
fi

echo "== vainfo =="
out=$("${RUN[@]}" vainfo --display drm --device "$DEV" 2>&1) || { echo "$out"; echo "FAIL: vainfo error"; exit 1; }
if ! grep -Eq 'VAProfileHEVCMain10[[:space:]]*:[[:space:]]*VAEntrypointVLD' <<<"$out"; then
  echo "$out"
  echo "FAIL: VAProfileHEVCMain10 / VAEntrypointVLD not listed"
  exit 1
fi
echo "VAProfileHEVCMain10 : VAEntrypointVLD present"

echo "== timed 512px thumbnail =="
start=$(date +%s.%N)
"${RUN[@]}" ffmpeg -nostdin -loglevel error -y -hwaccel vaapi -hwaccel_device "$DEV" \
  -ss 1 -i "$SAMPLE" -frames:v 1 -vf "scale=512:-2" -f webp /tmp/hwcheck.webp
end=$(date +%s.%N)
t=$(awk -v s="$start" -v e="$end" 'BEGIN{printf "%.2f", e-s}')
echo "elapsed: ${t}s"
if awk -v t="$t" 'BEGIN{exit !(t<2)}'; then echo PASS; else echo "FAIL (>= 2s)"; exit 1; fi
