#!/usr/bin/env bash
# HeroSSH installer (Linux). Usage: ./scripts/install.sh [--system]
set -euo pipefail
cd "$(dirname "$0")/.."
p(){ printf '  \033[38;2;255;78;205m%s\033[0m %s\n' "$1" "$2"; }

echo; p "██" "HeroSSH installer"
if ! command -v go >/dev/null; then
  p "[x]" "Go not found → Arch: sudo pacman -S go | Ubuntu: sudo snap install go --classic | https://go.dev/dl/"
  exit 1
fi
p "[*]" "$(go version)"
p "[*]" "resolving modules..."
go mod tidy
p "[*]" "building..."
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o herossh ./cmd/herossh

if [ "${1:-}" = "--system" ]; then
  sudo install -m 755 herossh /usr/local/bin/herossh
  p "[+]" "installed to /usr/local/bin/herossh"
else
  DEST="$HOME/.local/bin"
  mkdir -p "$DEST"
  install -m 755 herossh "$DEST/herossh"
  p "[+]" "installed to $DEST/herossh"
  case ":$PATH:" in
    *":$DEST:"*) p "[=]" "already in PATH" ;;
    *)
      for rc in "$HOME/.bashrc" "$HOME/.zshrc"; do
        if [ -f "$rc" ] && ! grep -q '# HeroSSH PATH' "$rc"; then
          printf '\nexport PATH="$HOME/.local/bin:$PATH" # HeroSSH PATH\n' >> "$rc"
          p "[+]" "PATH added to $rc"
        fi
      done
      if [ -d "$HOME/.config/fish" ] && command -v fish >/dev/null; then
        fish -c "fish_add_path -U $DEST" && p "[+]" "PATH added for fish"
      fi ;;
  esac
fi

echo
read -rp "  [?] install JetBrainsMono Nerd Font? [y/N]: " a || a=n
if [[ "${a:-n}" =~ ^[Yy]$ ]]; then
  FD="$HOME/.local/share/fonts/JetBrainsMonoNerd"
  if ls "$FD"/JetBrainsMonoNerdFont-*.ttf >/dev/null 2>&1; then
    p "[=]" "font already installed"
  else
    mkdir -p "$FD"; tmp="$(mktemp -d)"
    curl -fL# -o "$tmp/f.zip" https://github.com/ryanoasis/nerd-fonts/releases/latest/download/JetBrainsMono.zip
    unzip -oq "$tmp/f.zip" 'JetBrainsMonoNerdFont-*.ttf' -d "$FD"
    rm -rf "$tmp"
    command -v fc-cache >/dev/null && fc-cache -f "$FD" >/dev/null
    p "[+]" "font installed → set \"JetBrainsMono Nerd Font\" in your terminal"
  fi
fi
echo; p "[OK]" "open a new shell and run: herossh"
