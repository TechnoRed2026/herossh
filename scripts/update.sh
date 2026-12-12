#!/usr/bin/env bash
# HeroSSH updater (Linux). Usage: ./scripts/update.sh [--deps]
set -euo pipefail
cd "$(dirname "$0")/.."
p(){ printf '  \033[38;2;255;78;205m%s\033[0m %s\n' "$1" "$2"; }

echo; p "██" "HeroSSH updater"
command -v go >/dev/null || { p "[x]" "Go not found"; exit 1; }

if [ -d .git ] && command -v git >/dev/null; then
  p "[*]" "git pull..."
  git pull --ff-only
fi
if [ "${1:-}" = "--deps" ]; then
  p "[*]" "upgrading dependencies (go get -u)..."
  go get -u ./...
fi

BIN="$(command -v herossh || true)"
if [ -z "$BIN" ]; then
  for c in "$HOME/.local/bin/herossh" /usr/local/bin/herossh; do
    if [ -x "$c" ]; then BIN="$c"; break; fi
  done
fi
BIN="${BIN:-$HOME/.local/bin/herossh}"
OLD="$("$BIN" --version 2>/dev/null | awk '{print $2, $3}' || true)"

BUILD="$(date +%Y%m%d-%H%M)"
if HASH="$(git rev-parse --short HEAD 2>/dev/null)"; then BUILD="$BUILD-$HASH"; fi

p "[*]" "go mod tidy..."
go mod tidy
p "[*]" "building ($BUILD)..."
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.build=$BUILD" -o herossh ./cmd/herossh

mkdir -p "$(dirname "$BIN")" 2>/dev/null || true
if [ -w "$(dirname "$BIN")" ]; then
  install -m 755 herossh "$BIN"     # atomic replace; running sessions keep the old inode
else
  sudo install -m 755 herossh "$BIN"
fi

NEW="$("$BIN" --version | awk '{print $2, $3}')"
p "[+]" "${OLD:-not installed}  ->  $NEW"
p "[OK]" "updated: $BIN"
