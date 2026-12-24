#!/usr/bin/env bash
# Prepares a fresh clone for development. Safe to run again.
# Needs Go 1.26 and Node.js 24. Installs the browser used by the tests, which
# asks for sudo if system libraries are missing.
set -euo pipefail
cd "$(dirname "$0")"

for tool in go node npm; do
  command -v "$tool" > /dev/null || { echo "$tool is not installed. See 'Build it yourself' in README.md"; exit 1; }
done
go mod download & modules=$!
(cd web && npm ci --no-audit --no-fund)
wait $modules
(cd web && npx playwright install --with-deps chromium-headless-shell)
echo "Ready. Run ./check.sh"
