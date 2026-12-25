#!/usr/bin/env bash
# Runs every check on this computer. There is no hosted CI, to save minutes.
# Prints one line per check, and the full output of those that fail.
# Usage: ./check.sh [--build]   --build also writes programs to dist/
set -euo pipefail
cd "$(dirname "$0")"

logs=$(mktemp -d)
trap 'rm -rf "$logs"' EXIT
names=() pids=()

# start NAME COMMAND...   runs a check in the background
start() {
  local name=$1 log="$logs/${#names[@]}"
  shift
  names+=("$name")
  ( "$@" ) > "$log" 2>&1 & pids+=($!)
}

# finish   waits for all started checks and stops the script if one failed
finish() {
  local i failed=0
  for i in "${!pids[@]}"; do
    if wait "${pids[$i]}"; then
      echo "ok      ${names[$i]}"
    else
      failed=1
      echo "FAILED  ${names[$i]}"
      sed 's/^/        /' "$logs/$i"
    fi
  done
  names=() pids=()
  [ $failed -eq 0 ] || { echo "Some checks failed"; exit 1; }
}

web() { cd web && "$@"; }
formatted() { local f; f=$(gofmt -l cmd internal web/*.go ./*.go); [ -z "$f" ] || { echo "Run gofmt -w on:"; echo "$f"; return 1; }; }
[ -d web/node_modules ] || { echo "Dependencies are missing. Run ./setup.sh"; exit 1; }

# The program embeds the page, so the page is built before anything else.
start "build page" web npm run --silent build
finish

race=()
command -v gcc > /dev/null && race=(-race) # the race detector needs a C compiler
start "gofmt" formatted
start "go vet" go vet ./...
start "go vet for Windows" env GOOS=windows go vet ./...
start "staticcheck" go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
start "govulncheck" go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
start "go test ${race[*]}" go test "${race[@]}" ./...
start "svelte-check" web npm run --silent check
start "vitest" web npm test --silent
start "browser tests" web npm run --silent e2e -- --reporter=line
finish

if [ "${1:-}" = --build ]; then
  version=$(git describe --tags --always --dirty)
  build() {
    local flags="-s -w -X main.version=$version"
    [ "$1" != windows ] || flags+=" -H windowsgui" # it lives in the system tray, without a terminal
    CGO_ENABLED=0 GOOS=$1 GOARCH=$2 go build -trimpath -ldflags "$flags" -o "dist/$3" .
    echo "dist/$3"
  }
  build windows amd64 sandbox-studio.exe
  build linux amd64 sandbox-studio-linux
  build linux arm64 sandbox-studio-linux-arm64 # Raspberry Pi with a 64-bit system
fi
echo "All checks passed"
