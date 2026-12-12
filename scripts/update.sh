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

# ---- everything below is run from the freshly pulled copy ----
# The updater itself lives in the program now (herossh update).
exec go run ./cmd/herossh update --no-pull "$@"
