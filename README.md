<div align="center">

# HeroSSH

**A fast terminal SSH manager with a built-in SFTP / FTP file manager.**
Windows · Linux

**English** · [فارسی](README.fa.md) · [简体中文](README.zh-CN.md) · [Русский](README.ru.md)

</div>

---

## Features

- **Session manager (TUI)** – a keyboard- and mouse-driven list of your SSH, FTP and FTPS sessions, with search, groups, themes and animated transitions.
- **Terminal window** – on Windows a session opens in its own window (WebView2 + xterm.js) with truecolor, search, clipboard and mouse support inside remote apps (vim, tmux, htop, ...).
- **Dual-pane file manager** – local on the left, SFTP / FTP / FTPS on the right.
  - Drag rows from one pane to the other to copy them.
  - Drop files from Explorer, WinRAR or 7-Zip onto the window to upload them.
  - Open `.zip` (and `.rar`, `.7z`, `.tar.gz`, ... via 7-Zip / WinRAR / bsdtar) in the local pane and send single files straight to the server.
  - `..` row, go-to-path, find-as-you-type, back/forward history, Windows drive list.
  - Transfer bar with total progress, speed and ETA.
- **Import** sessions from PuTTY, MobaXterm, OpenSSH config and Bitvise.
- **Authentication** – passwords, private keys (OpenSSH and `.ppk`), ssh-agent.
- **Proxies** – SOCKS4/5, HTTP, system proxy, per session or global.
- **Security** – optional encryption of the session store, host-key policy (`ask` / `accept-new` / `strict`).
- **MCP server** – `herossh --mcp` exposes `list_sessions` (and `run_command` when you allow it in settings) to AI assistants.

## Install

You need [Go](https://go.dev/dl/) (the version in `go.mod`).

```bash
git clone https://github.com/TechnoRed2026/herossh.git
cd herossh

# Linux
./install.sh            # installs to ~/.local/bin   (--system for /usr/local/bin)

# Windows
install.bat
```

Or build by hand:

```bash
go build -trimpath -ldflags "-s -w" -o herossh .
```

For the icons, use a [Nerd Font](https://www.nerdfonts.com/) (`install-font.ps1` helps on Windows), or run with `--no-icons`.

## Usage

```text
herossh                  open the manager
herossh <name|host>      connect directly to a saved session
herossh --no-icons       ASCII icons (no Nerd Font)
herossh --mcp            run as an MCP server (stdio)
herossh --version
```

Press `?` inside the manager for the full list of keys and mouse gestures.

| Where | Keys |
|-------|------|
| Session list | `⏎` connect · `a` add · `e` edit · `c` clone · `d` delete · `f` files · `i` import · `s` settings · `/` search · `q` quit |
| File manager | `tab` switch pane · `⏎` open · `⌫` up · `space` mark · `c` copy · `u` upload · `d` download · `/` find · `p` go to path · `m` mkdir · `R` rename · `del` delete |

Every button in the footer is clickable. Animations can be turned off in **Settings → Animations**.

## Notes on dropping files

Windows terminals deliver dropped files as typed or pasted paths; HeroSSH recognises them. WinRAR and 7-Zip may delete their temporary files right after the drop, so HeroSSH holds the files open while it uploads. If a drop from an archiver ever fails, open the archive in the local pane instead – that always works.

## Environment variables

| Variable | Effect |
|----------|--------|
| `HEROSSH_NO_ICONS` | same as `--no-icons` |
| `HEROSSH_NO_WEBGL` | disable the WebGL renderer in the terminal window |

## Development

```bash
go vet ./...
go test ./...
```

Settings live in `settings.json` and sessions in `sessions.json` inside the HeroSSH config folder.

## License

No license file is included yet. Add one before sharing the code publicly.
