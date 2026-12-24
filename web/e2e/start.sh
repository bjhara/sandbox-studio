#!/usr/bin/env bash
# Starts the app against the simulated sbx and gh, with a fresh account.
# Usage: start.sh PORT    Also handy for trying the app without an account.
set -euo pipefail
cd "$(dirname "$0")/../.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go build -o "$tmp/bin/sbx" ./cmd/fakesbx
cp "$tmp/bin/sbx" "$tmp/bin/gh"
go build -o "$tmp/studio" .
mkdir -p "$tmp/data" && printf %s "${STUDIO_TOKEN:-demo}" > "$tmp/data/token"
export STUDIO_WATCH_EVERY="${STUDIO_WATCH_EVERY:-500ms}" FAKE_STATE="$tmp/state.json" FAKE_DELAY="${FAKE_DELAY:-150ms}" PATH="$tmp/bin:$PATH" GIT_CONFIG_GLOBAL=/dev/null
sbx init
"$tmp/studio" --no-browser --port "$1" --data "$tmp/data" &
trap 'kill %1; rm -rf "$tmp"' EXIT INT TERM
wait
