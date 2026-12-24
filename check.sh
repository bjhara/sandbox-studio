#!/usr/bin/env bash
# Runs every check on this computer. There is no hosted CI, to save minutes.
# Usage: ./check.sh [--build]   --build also writes programs to dist/
set -euo pipefail
cd "$(dirname "$0")"

[ -d web/node_modules ] || (cd web && npm ci)
(cd web && npm run --silent build)

pids=()
(cd web && npm run --silent check) & pids+=($!)
(cd web && npm test --silent) & pids+=($!)
(test -z "$(gofmt -l . | tee /dev/stderr)" && go vet ./... && go test ./...) & pids+=($!)
(GOOS=windows go vet ./...) & pids+=($!)
# Browser tests need Chromium once: cd web && npx playwright install --with-deps chromium-headless-shell
(cd web && npm run --silent e2e -- --reporter=dot) & pids+=($!)
failed=0
for p in "${pids[@]}"; do wait "$p" || failed=1; done
[ $failed -eq 0 ] || { echo "Some checks failed"; exit 1; }

if [ "${1:-}" = --build ]; then
  version=$(git describe --tags --always --dirty)
  build() {
    CGO_ENABLED=0 GOOS=$1 GOARCH=$2 go build -trimpath -ldflags "-s -w -X main.version=$version" -o "dist/$3" .
    echo "dist/$3"
  }
  build windows amd64 sandbox-studio.exe
  build windows arm64 sandbox-studio-arm64.exe
  build linux amd64 sandbox-studio-linux
  build linux arm64 sandbox-studio-linux-arm64 # Raspberry Pi with a 64-bit system
fi
echo "All checks passed"
