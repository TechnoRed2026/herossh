#!/usr/bin/env bash
# HeroSSH installer (Linux/macOS). Usage: ./scripts/install.sh [--system] [--no-font]
set -euo pipefail
cd "$(dirname "$0")/.."

if ! command -v go >/dev/null; then
  printf '  [x] Go not found -> Arch: sudo pacman -S go | Ubuntu: sudo snap install go --classic | https://go.dev/dl/\n' >&2
  exit 1
fi
printf '\n  [*] %s\n  [*] building (the first build downloads modules, this can take a minute)...\n' "$(go version)"
log="$(mktemp)"; trap 'rm -f "$log"' EXIT
build() { CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o herossh ./cmd/herossh >"$log" 2>&1; }
if ! build; then
  echo "  [*] resolving modules..."
  go mod tidy >"$log" 2>&1 || true
  build || { echo "  [x] build failed:"; cat "$log"; exit 1; }
fi
# copying, PATH and the font check are done by the program itself
exec ./herossh install "$@"
