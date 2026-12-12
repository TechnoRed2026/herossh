#!/usr/bin/env bash
# HeroSSH one-line installer / updater (Linux, macOS)
#
#   install:  curl -fsSL https://raw.githubusercontent.com/TechnoRed2026/herossh/main/scripts/get.sh | bash
#   update:   herossh update        (or run the same line again)
#
# It keeps a clone of the source in ~/.local/share/herossh/src and builds from it, so it needs
# git and Go. Environment: HEROSSH_REPO (git url), HEROSSH_SRC (source folder).
set -euo pipefail

main() {
  local repo="${HEROSSH_REPO:-https://github.com/TechnoRed2026/herossh.git}"
  local src="${HEROSSH_SRC:-${XDG_DATA_HOME:-$HOME/.local/share}/herossh/src}"
  local p; p() { printf '  \033[38;2;255;78;205m%s\033[0m %s\n' "$1" "$2"; }

  echo; p "██" "HeroSSH"
  command -v git >/dev/null || { p "[x]" "git not found - install git and run this again"; exit 1; }
  command -v go  >/dev/null || { p "[x]" "Go not found - https://go.dev/dl/ (Arch: pacman -S go | Ubuntu: snap install go --classic)"; exit 1; }

  # the scripts ask a yes/no question (font): give them the keyboard, not this pipe
  local in=/dev/null
  { : </dev/tty; } 2>/dev/null && in=/dev/tty

  if [ -f "$src/scripts/update.sh" ]; then
    p "[*]" "found $src - updating"
    export HEROSSH_SRC="$src"
    if command -v herossh >/dev/null; then exec herossh update "$@" <"$in"; fi
    exec bash "$src/scripts/update.sh" "$@" <"$in"
  fi
  p "[*]" "cloning $repo"
  mkdir -p "$(dirname "$src")"
  git clone --depth 1 "$repo" "$src"
  exec bash "$src/scripts/install.sh" "$@" <"$in"
}
main "$@"
