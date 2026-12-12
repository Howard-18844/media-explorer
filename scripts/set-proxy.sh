#!/usr/bin/env bash
# Asks for the proxy DLsite is looked up through and writes it to .env, which git ignores.
# Run it on the server: bash scripts/set-proxy.sh
# The rest of .env is kept. An empty address takes the proxy out again.
set -euo pipefail
cd "$(dirname "$0")/.."

if [ ! -f .env ]; then
  cp .env.example .env
  echo "Made .env from .env.example. Set MEDIA_DIR and RENDER_GID in it too (see README)."
fi

read -rp "Proxy address (host:port): " addr
user='' pass=''
if [ -n "$addr" ]; then
  if ! [[ "$addr" =~ ^([a-zA-Z0-9]+://)?[^[:space:]/@\']+:[0-9]+$ ]]; then
    echo "That is not host:port, for example 203.0.113.5:8888. Nothing was changed." >&2
    exit 1
  fi
  read -rp "User name (empty if none): " user
  if [ -n "$user" ]; then
    read -rsp "Password (it stays hidden while you type or paste): " pass
    echo
  fi
fi

# In single quotes everything is taken as it is, except a single quote itself.
quote() { printf "'%s'" "${1//\'/\\\'}"; }

tmp=$(mktemp .env.XXXXXX)
trap 'rm -f "$tmp"' EXIT
chmod 600 "$tmp"
grep -vE '^[[:space:]]*METADATA_PROXY(_USER|_PASSWORD)?=' .env > "$tmp" || true
# A last line without its line end would run into the first new one.
if [ -s "$tmp" ] && [ -n "$(tail -c 1 "$tmp")" ]; then echo >> "$tmp"; fi
if [ -n "$addr" ]; then
  {
    echo "METADATA_PROXY=$(quote "$addr")"
    echo "METADATA_PROXY_USER=$(quote "$user")"
    echo "METADATA_PROXY_PASSWORD=$(quote "$pass")"
  } >> "$tmp"
fi
mv "$tmp" .env
trap - EXIT

if [ -n "$addr" ]; then echo "Saved to .env."; else echo "The proxy was taken out of .env."; fi
echo "Now run: docker compose up -d --build"
