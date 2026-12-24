<div align="center">

# HeroSSH

**A fast SSH manager for the terminal or a window, with a built-in SFTP / FTP file manager.**
Windows · Linux

**English** · [فارسی](docs/README.fa.md) · [简体中文](docs/README.zh-CN.md) · [Русский](docs/README.ru.md)

</div>

---

## Features

- **Session manager (TUI)** – a keyboard- and mouse-driven list of your SSH, FTP and FTPS sessions, with search, groups, themes and animated transitions.
- **Graphical interface** – `herossh gui` opens the same sessions, a file manager and the settings in a window.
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

### One-line install

Needs `git` and [Go](https://go.dev/dl/) (the version in `go.mod`). The script keeps a clone of the source in `~/.local/share/herossh/src` (Windows: `%LOCALAPPDATA%\HeroSSH\src`), builds it and puts `herossh` on your `PATH`.

```bash
# Linux / macOS
curl -fsSL https://raw.githubusercontent.com/TechnoRed2026/herossh/main/scripts/get.sh | bash
```

```powershell
# Windows (PowerShell)
irm https://raw.githubusercontent.com/TechnoRed2026/herossh/main/scripts/get.ps1 | iex
```

### From a clone

```bash
git clone https://github.com/TechnoRed2026/herossh.git
cd herossh

# Linux
./scripts/install.sh            # installs to ~/.local/bin   (--system for /usr/local/bin)

# Windows
scripts\install.bat
```

Or build by hand:

```bash
go build -trimpath -ldflags "-s -w" -o herossh ./cmd/herossh
```

For the icons, use a [Nerd Font](https://www.nerdfonts.com/). `herossh font` checks whether JetBrainsMono Nerd Font is installed and installs it for you (no admin rights); the installer does the same check. Or run with `--no-icons`.

## Update

```bash
herossh update            # git pull + rebuild + replace the installed binary
herossh update --deps     # also upgrade Go dependencies
herossh update --force    # rebuild even if you are already on the newest commit
herossh font              # check / install the JetBrainsMono Nerd Font
```

Running the one-line install command again does the same thing. Set `HEROSSH_SRC` if your source lives somewhere else.

## Usage

```text
herossh                  open the manager
herossh gui              open the graphical interface
herossh <name|host>      connect directly to a saved session
herossh update           pull the latest source, rebuild and replace this binary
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

## Graphical interface

```bash
herossh gui
```

An SSH manager in a window: your servers in a sidebar, terminals in tabs, quick connect, a two-pane file manager, import and settings (light and dark mode, terminal themes, master password). A new server key is shown to you before it is saved.

- **Command suggestions** appear while you type at a shell prompt, from commands you ran before and common ones; the right arrow takes the top one, and `Ctrl+Shift+Space` opens the full list. Typed commands are kept encrypted on your computer; lines that look like they hold a password or key are skipped, and you can turn this off in Settings.
- **Drop files and folders** from Explorer (or any file manager) onto the server side to upload them, folders with everything inside.
- **Archives** open like folders on the computer side of the file manager: double-click a `.zip`, `.tar.gz`, `.7z` or `.rar` and upload from inside it (7z and rar need 7-Zip or WinRAR installed). Dragging a file out of another program's zip window may not work, because it only lends a temporary copy.
- **Copy and paste**: `Ctrl+C` copies selected text (and still stops a program when nothing is selected), `Ctrl+V` pastes, right click copies or pastes. In programs that take the mouse (Codex, tmux, opencode), hold `Shift` and drag; the text is copied when you let go. Change this in Settings > Terminal window.
- **Server monitor** under each terminal: CPU, memory, disks, network speed, uptime, users and more, with a details panel (graphs, processes, interfaces). Choose what it shows, its order and how often it reads in Settings > Server monitor. Linux servers only; nothing is installed on them.
- **Ask AI** is a side panel for Claude, ChatGPT or any provider with an OpenAI-style or Claude-style API (OpenRouter, DeepSeek, Ollama and so on). Add your API key and pick a model there. The key is stored encrypted and sent only to that provider.
- **The assistant can work in your terminal**. Its tools are `check`, `sendcmd` and `receive` for the open terminal tab, and `checkfile`, `editfile` and `removefile` for files on that server over SFTP. What it reads there is sent to your provider. Pick how much it may do on its own:

  | Mode | What runs without asking |
  |---|---|
  | **Ask** (default) | Nothing. Every step shows a permission prompt. |
  | **Auto** | Reading files that are not passwords or keys, and commands on a read-only list. Changes ask first. |
  | **Full** | Everything. Use it only on servers where a mistake is easy to repair. |

  It does not run a command while a password is being asked for, or while you have typed something you have not run. File changes can be undone from the chat until HeroSSH closes.
- **Updates** are under Settings: check for a newer version, see what changed, install it and restart without leaving the window.

On Windows it is its own window (WebView2). Closing it stops running transfers. On Linux it opens in your web browser; keep the `herossh gui` command running, and stop it with Ctrl+C or **Quit**. It only listens on your own computer, and the address carries a random key.

## Notes on dropping files

Windows terminals deliver dropped files as typed or pasted paths; HeroSSH recognises them. WinRAR and 7-Zip may delete their temporary files right after the drop, so HeroSSH holds the files open while it uploads. If a drop from an archiver ever fails, open the archive in the local pane instead – that always works.

## Environment variables

| Variable | Effect |
|----------|--------|
| `HEROSSH_NO_ICONS` | same as `--no-icons` |
| `HEROSSH_NO_WEBGL` | disable the WebGL renderer in the terminal window |

## Project layout

```text
cmd/herossh/   Go source (package main) and web/ assets for the terminal window
scripts/       install, update and one-line get scripts
docs/          translated READMEs
```

## Development

```bash
go vet ./...
go test ./...
```

Settings live in `settings.json` and sessions in `sessions.json` inside the HeroSSH config folder.

## Contributors

- [@TechnoRed2026](https://github.com/TechnoRed2026) – author and maintainer
- [Claude](https://claude.ai) (Anthropic) – AI pair-programmer: file-manager drag & drop, archive browsing, navigation and animation work, install/update scripts, documentation, graphical interface

## License

[MIT](LICENSE) © 2026 TechnoRed2026. The bundled xterm.js and its addons in `cmd/herossh/web/` are third-party code under their own (MIT) licenses.
