package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

type sitem struct{ id, label string }

var (
	cursorStyles = []string{"block", "bar", "underline"}
	setCats      = []string{"Appearance", "Connection", "SSH Keys", "Terminal", "Security", "MCP", "Proxy", "Changelog"}
	setItems     = [][]sitem{
		{{"theme", "Manager theme"}, {"sesstheme", "Session theme"}, {"mgrlayout", "Manager layout"}, {"winlayout", "Window layout"}, {"padding", "Window padding"}, {"font", "Font family"}, {"fontsize", "Font size"}, {"lineheight", "Line height"},
			{"cursor", "Cursor"}, {"blink", "Cursor blink"}, {"icons", "Nerd Font icons"}, {"anim", "Animations"}, {"scrollback", "Scrollback"}},
		{{"user", "Default user"}, {"port", "Default port"}, {"ctimeout", "Connect timeout"}, {"keepalive", "Keep-alive"}, {"idle", "Idle timeout"}, {"hostkey", "Host key policy"}},
		{{"defkey", "Default key"}, {"agent", "Use ssh-agent"}, {"genkey", "Generate new key"}},
		{{"term", "TERM type"}, {"copysel", "Copy on select"}, {"rclick", "Right-click paste"}, {"linkctrl", "Open links with"}},
		{{"encrypt", "Encrypt data"}, {"chpass", "Change password"}},
		{{"mcp", "MCP server"}, {"mcpexec", "Allow run_command"}, {"mcptimeout", "Command timeout"}},
		{{"gptype", "Global proxy"}, {"gphost", "Proxy host"}, {"gpport", "Proxy port"}, {"gpuser", "Proxy user"}, {"gppass", "Proxy pass"}},
		nil, // Change logs: filled in init()
	}
	lineHeights = []string{"1.0", "1.1", "1.2", "1.3", "1.4", "1.5"}
	termTypes   = []string{"xterm-256color", "xterm", "screen-256color", "tmux-256color", "linux", "vt100"}
	winLayouts  = []string{"clean", "statusbar", "header", "full", "framed"}
	mgrLayouts  = []string{"full", "compact", "minimal"}
	gProxyTypes = []string{"off", "socks5", "socks4", "http", "system"}
	hostPolicy  = []string{"ask", "accept-new", "strict"}
)

type release struct {
	ver, date, title string
	notes            []string // prefix: "+" new · "~" improved · "-" removed · "!" fix
}

// newest first
var changelog = []release{
	{"1.0.26", "2026-12-25", "copy and paste", []string{
		"+ Ctrl+C copies the selected text and Ctrl+V pastes in the window's terminals",
		"+ Right click copies a selection, or pastes when there is none",
		"+ Programs on the server such as Codex, tmux and vim can copy to your clipboard",
		"+ Shift and drag selects in programs that take the mouse, and copies when you let go",
		"! Long pastes are no longer cut off at 1 MB",
	}},
	{"1.0.25", "2026-12-25", "server monitor", []string{
		"+ Live CPU, memory, disk, network and more under each terminal, for Linux servers",
		"+ Details panel with graphs, every disk and network card, busiest processes and signed-in users",
		"+ Settings > Server monitor: pick what the bar shows, its order and how often it reads",
	}},
	{"1.0.24", "2026-12-24", "drop whole folders", []string{
		"+ Drop folders onto the server side of the file manager, also out of a zip window",
		"+ One drop is one transfer, with one progress bar and one question about replacing",
		"! \"Dropped folders are skipped\" is gone",
	}},
	{"1.0.23", "2026-12-24", "upload from zip files", []string{
		"+ Double-click a zip or other archive in the file manager to open it and upload from inside",
		"! Replacing a large file that is already on the server works",
		"! A dragged file that cannot be read is explained instead of \"Failed to fetch\"",
	}},
	{"1.0.22", "2026-12-23", "tools on providers that refuse them", []string{
		"+ When a custom provider refuses tools for a model, the assistant asks for them in its text instead",
		"! The assistant no longer drops to advice only on such providers",
	}},
	{"1.0.21", "2026-12-23", "tools for newer GPT models on custom providers", []string{
		"! A custom OpenAI-style provider now uses the Responses API when a model needs it for tools",
		"! When a provider refuses tools, its reason is shown",
	}},
	{"1.0.20", "2026-12-23", "the assistant can work in your terminal", []string{
		"+ Ask AI can now use your open terminal tab: check, sendcmd and receive",
		"+ It can read, change and delete files on that server: checkfile, editfile and removefile",
		"+ A permission prompt for its steps, with three modes: Ask, Auto and Full",
		"+ Changes it makes to files can be undone from the chat",
	}},
	{"1.0.19", "2026-12-23", "a roomier window, terminal title bars and updates", []string{
		"~ More space everywhere in the graphical interface",
		"+ A title bar above every terminal with the server, the address and its actions",
		"+ Updates page: check, see what changed, update and restart from the window",
		"! Sharp and correctly sized on Windows with display scaling",
		"! Terminals now follow the size of the window",
	}},
	{"1.0.18", "2026-12-23", "terminals, suggestions and an AI helper in the window", []string{
		"+ Terminal tabs inside the window, with a server list on the side and quick connect",
		"+ Command suggestions while you type, from your own commands and common ones",
		"+ Ask AI panel for Claude, ChatGPT or your own provider, with your API key",
		"+ New app icon for the window, the taskbar and herossh.exe",
	}},
	{"1.0.17", "2026-12-23", "redesigned graphical interface", []string{
		"~ The window has a new layout: a session table with a details panel, a cleaner file manager and settings split into pages",
		"+ Light and dark mode and six accent colors, a live preview of the terminal window, and drawn icons instead of emoji",
	}},
	{"1.0.16", "2026-12-23", "graphical interface", []string{
		"+ herossh gui: a window with your sessions, a dual-pane file manager, import and settings (the terminal interface stays)",
		"! A server cannot write outside the target folder through a file name in a copied folder",
	}},
	{"1.0.15", "2026-12-15", "yes/no questions and idle connections", []string{
		"! y / n questions (overwrite, delete, upload) are answered only by y or n/esc - stray keys such as the space after a dropped path no longer cancel them",
		"! Fixed a data race between the keyboard filter and the screen state (could drop or garble a key press)",
		"! SFTP connections send a keep-alive every 30 s, so a pause before pressing y no longer ends in \"timeout\"",
	}},
	{"1.0.14", "2026-12-12", "smoother animations", []string{
		"~ Start-up: a soft light sweeps over the logo, then the tagline and status chips fade in",
		"~ Selection in the session list glides in instead of snapping (the old row still fades out)",
		"+ Connecting shows a spinner, then \"reachable (123ms)\" - in the terminal and in the session window",
		"~ All of it follows Settings > Animations (off = static)",
	}},
	{"1.0.13", "2026-12-12", "header: version, update status, lock", []string{
		"+ The manager header shows whether an update is available (checked in the background against GitHub)",
		"+ \"Click to lock\" (or ctrl+l): wipes the sessions from memory and asks for the master password again - shown when your data is encrypted",
		"~ Removed the truecolor / proxy / keys tagline from the header",
	}},
	{"1.0.12", "2026-12-12", "session theme picker, more fonts", []string{
		"+ Session theme has its own picker: press ⏎ on it in Settings to browse every theme with a live preview",
		"+ Font list grows to 40+ coding fonts; ones that are not installed are marked and dimmed",
		"+ herossh font can install 8 more Nerd Fonts (0xProto, CommitMono, Inconsolata, IBM Plex Mono, Space Mono, Mononoki ...)",
	}},
	{"1.0.11", "2026-12-12", "clearer changelog", []string{
		"~ Settings > Changelog groups every release into New / Improved / Fixed / Removed with Nerd Font icons",
		"~ Each release shows its date and a count per kind of change at the top",
	}},
	{"1.0.10", "2026-12-12", "console output fix", []string{
		"! herossh update / install / font no longer print each line further to the right (Windows console)",
	}},
	{"1.0.9", "2026-12-12", "updater, installer and font check", []string{
		"+ herossh update is built into the program: clean output, shows what changed, no pause at the end",
		"+ Already on the newest commit? Nothing is rebuilt (use --force to rebuild anyway)",
		"+ herossh font checks for JetBrainsMono Nerd Font and installs it per user; install and update check it too",
		"+ herossh install copies the program, adds it to PATH (registry, no 1024-char limit) and offers the font",
		"! A failed build or a broken new version never replaces the working one",
		"! go.mod/go.sum touched by an old go mod tidy no longer block the update",
	}},
	{"1.0.8", "2026-12-12", "terminal window: smoother, fewer bugs", []string{
		"+ Output is flow-controlled: cat, build logs and ls -R no longer freeze the window, and Ctrl+C reacts at once",
		"+ Keystrokes echo without the old 4 ms delay; bursts of mouse/paste input are merged into fewer calls",
		"+ Copy and paste use the Windows clipboard directly (no permission prompt, right-click paste works)",
		"+ Copy-on-select waits for the drag to finish; the pulsing dot animation is gone (no constant repaint)",
		"+ Last output is no longer cut off when the session ends; the window stays open after an error",
		"+ r + Enter reconnects after a failed or dropped connection",
		"+ Resizing reaches the server immediately; the window is no longer throttled while in the background",
	}},
	{"1.0.7", "2026-12-12", "file manager: drag & drop, archives, navigation", []string{
		"+ Drag rows from one pane to the other with the mouse to copy them (esc cancels)",
		"+ Drop files from Explorer, WinRAR or 7-Zip onto the manager or the file manager to upload them",
		"+ Open .zip .rar .7z .tar.gz ... in the local pane (⏎) and send single files straight to the server",
		"+ \"..\" row, go-to-path (p / click the path), find-as-you-type (/), back/forward history, \"This PC\" drives",
		"+ Transfer bar with total progress, speed and ETA; selection and cursor survive a refresh",
		"+ Every footer button and the CONNECT chip are clickable; form fields and the ? help screen too",
		"+ Smoother animation: screen transitions, eased hover/press, fading cursor trail; Settings > Animations",
		"! Footer buttons in the file manager did nothing (the hit row was 2 lines off) - fixed",
		"! Footer no longer sticks out past narrow windows: labels fold away, keys stay clickable",
		"! Re-uploading into an existing FTP folder no longer fails",
	}},
	{"1.0.6", "2026-12-11", "smoother logo animation", []string{
		"~ Header animation runs at 20 fps instead of 11 and is much cheaper to draw",
		"+ Start-up intro: the HERO SSH letters light up one by one",
		"+ Lightning glint sweeps across the logo and the divider every 4 seconds",
	}},
	{"1.0.5", "2026-12-11", "mouse and clipboard inside apps", []string{
		"! Mouse works in full-screen apps on the server (opencode, vim, htop, tmux ...): click, drag, wheel",
		"! Remote clipboard (OSC 52): copy inside opencode/tmux/vim now fills the Windows clipboard",
		"! Bracketed paste and focus events reach the remote app",
		"~ Hold Shift to select text normally while an app has mouse tracking on",
	}},
	{"1.0.4", "2026-12-11", "mouse hover", []string{
		"+ Hover feedback: session list rows, Settings rows and tabs, theme and font pickers",
		"+ Footer buttons (connect, add, edit, settings ...) are now clickable: hover lights them, press darkens, release fires",
	}},
	{"1.0.3", "2026-12-11", "global proxy", []string{
		"+ Settings → Proxy: one global proxy (socks5, socks4, http or system) with host, port and optional auth",
		"+ Session Proxy now has 'default' (follow global) and 'none' (always direct)",
		"~ Existing sessions with no proxy follow the global proxy; set them to 'none' to stay direct",
	}},
	{"1.0.2", "2026-12-11", "separate session theme", []string{
		"+ Session theme setting: colors of SSH session windows",
		"~ Theme is now Manager theme and no longer changes SSH sessions",
	}},
	{"1.0.1", "2026-12-11", "manager layout, more themes and fonts", []string{
		"+ Manager layout setting: full / compact / minimal (applies live)",
		"+ 29 new themes, 47 in total (tokyo night storm/light, catppuccin macchiato/frappe, rose pine moon/dawn, gruvbox light, kanagawa, nightfox, cyberpunk ...)",
		"+ More fonts in the picker: FiraCode, Cascadia Code, Meslo, Iosevka, Ubuntu Mono, Roboto Mono, Victor Mono, Geist Mono",
		"+ install-font.ps1 installs several Nerd Fonts at once, e.g. FiraCode Meslo",
		"+ Changelog tab in Settings",
	}},
	{"1.0.0", "", "first release", []string{
		"+ TUI session manager: search, clone, import (PuTTY and others)",
		"+ Own session window (WebView2 + xterm.js) with 5 window layouts",
		"+ Themes, Nerd Font picker, cursor, scrollback, line height",
		"+ Proxy support: socks4/5, http, system",
		"+ SSH keys, ppk, ssh-agent, optional encrypted vault",
		"+ Dual-pane file manager and MCP server (--mcp)",
	}},
}

func init() {
	var its []sitem
	for i, r := range changelog {
		its = append(its, sitem{"cl:" + strconv.Itoa(i), "v" + r.ver})
	}
	setItems[len(setItems)-1] = its
}

func orDash(v string) string {
	if v == "" {
		return "-"
	}
	return v
}

func onoff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func (m *model) curItem() sitem { return setItems[m.setCat][m.setSel] }

func (m *model) setValue(id string) string {
	s := m.set
	if strings.HasPrefix(id, "cl:") {
		if r, ok := m.release(id); ok {
			return r.title
		}
		return ""
	}
	switch id {
	case "theme":
		return s.Theme
	case "sesstheme":
		return s.SessTheme
	case "mgrlayout":
		return s.MgrLayout
	case "winlayout":
		return s.WinLayout
	case "padding":
		return strconv.Itoa(s.WinPadding) + " px"
	case "font":
		return s.FontFamily
	case "fontsize":
		return strconv.Itoa(s.FontSize)
	case "lineheight":
		return strconv.FormatFloat(s.LineHeight, 'f', 1, 64)
	case "cursor":
		return s.Cursor
	case "blink":
		return onoff(s.Blink)
	case "icons":
		return map[bool]string{true: "on", false: "off (ASCII)"}[!s.NoIcons]
	case "anim":
		return onoff(!s.NoAnim)
	case "scrollback":
		return strconv.Itoa(s.Scrollback) + " lines"
	case "user":
		if s.DefaultUser == "" {
			return "(ask)"
		}
		return s.DefaultUser
	case "port":
		return strconv.Itoa(s.DefaultPort)
	case "ctimeout":
		return strconv.Itoa(s.ConnectTimeout) + " s"
	case "keepalive":
		if s.KeepAlive == 0 {
			return "off"
		}
		return strconv.Itoa(s.KeepAlive) + " s"
	case "idle":
		if s.IdleTimeout == 0 {
			return "off"
		}
		return strconv.Itoa(s.IdleTimeout) + " min"
	case "hostkey":
		return s.HostKeyPolicy
	case "defkey":
		if s.DefaultKey == "" {
			return "(none)"
		}
		return s.DefaultKey
	case "agent":
		return onoff(s.AgentDefault)
	case "genkey":
		return "⏎ create ed25519"
	case "term":
		return s.TermType
	case "copysel":
		return onoff(s.CopyOnSelect)
	case "linkctrl":
		return map[bool]string{true: "Ctrl+click", false: "click"}[s.LinkCtrl]
	case "rclick":
		return onoff(s.RightClickPaste)
	case "encrypt":
		if m.st.Encrypted() {
			return "on · AES-256-GCM + Argon2id"
		}
		return "off  (⏎ set master password)"
	case "chpass":
		return "⏎"
	case "gptype":
		if s.GProxyType == "" {
			return "off"
		}
		return s.GProxyType
	case "gphost":
		return orDash(s.GProxyHost)
	case "gpport":
		if s.GProxyPort == 0 {
			return "-"
		}
		return strconv.Itoa(s.GProxyPort)
	case "gpuser":
		return orDash(s.GProxyUser)
	case "gppass":
		if s.GProxyPass == "" {
			return "-"
		}
		return "•••••• (set)"
	case "mcp":
		return onoff(s.MCPEnabled)
	case "mcpexec":
		return map[bool]string{true: "on (!)", false: "off (read-only)"}[s.MCPAllowExec]
	case "mcptimeout":
		return strconv.Itoa(s.MCPTimeout) + " s"
	}
	return ""
}

// editable-as-text items: raw value shown in the input
func (m *model) rawValue(id string) string {
	s := m.set
	switch id {
	case "fontsize":
		return strconv.Itoa(s.FontSize)
	case "scrollback":
		return strconv.Itoa(s.Scrollback)
	case "user":
		return s.DefaultUser
	case "port":
		return strconv.Itoa(s.DefaultPort)
	case "ctimeout":
		return strconv.Itoa(s.ConnectTimeout)
	case "keepalive":
		return strconv.Itoa(s.KeepAlive)
	case "idle":
		return strconv.Itoa(s.IdleTimeout)
	case "mcptimeout":
		return strconv.Itoa(s.MCPTimeout)
	case "font":
		return s.FontFamily
	case "gphost":
		return s.GProxyHost
	case "gpport":
		if s.GProxyPort == 0 {
			return ""
		}
		return strconv.Itoa(s.GProxyPort)
	case "gpuser":
		return s.GProxyUser
	}
	return ""
}

func isTextItem(id string) bool {
	switch id {
	case "fontsize", "scrollback", "user", "port", "ctimeout", "keepalive", "idle", "mcptimeout", "gphost", "gpport", "gpuser":
		return true
	}
	return false
}

func (m *model) commitEdit(id, v string) {
	v = strings.TrimSpace(v)
	n, err := strconv.Atoi(v)
	switch id {
	case "font":
		if v != "" {
			m.set.FontFamily = v
		}
	case "gphost":
		m.set.GProxyHost = v
	case "gpuser":
		m.set.GProxyUser = v
	case "gppass":
		if v == "-" {
			m.set.GProxyPass = "" // type a single - to clear
		} else if v != "" {
			m.set.GProxyPass = encryptSecret(v)
		}
	case "gpport":
		if err == nil && n >= 1 && n <= 65535 {
			m.set.GProxyPort = n
		} else if v == "" {
			m.set.GProxyPort = 0
		}
	case "user":
		m.set.DefaultUser = v
	case "fontsize":
		if err == nil && n >= 6 && n <= 72 {
			m.set.FontSize = n
		}
	case "scrollback":
		if err == nil && n >= 100 && n <= 1000000 {
			m.set.Scrollback = n
		}
	case "port":
		if err == nil && n >= 1 && n <= 65535 {
			m.set.DefaultPort = n
		}
	case "ctimeout":
		if err == nil && n >= 3 && n <= 600 {
			m.set.ConnectTimeout = n
		}
	case "keepalive":
		if err == nil && n >= 0 && n <= 3600 {
			m.set.KeepAlive = n
		}
	case "idle":
		if err == nil && n >= 0 && n <= 10080 {
			m.set.IdleTimeout = n
		}
	case "mcptimeout":
		if err == nil && n >= 1 && n <= 3600 {
			m.set.MCPTimeout = n
		}
	}
}

func cycle(list []string, cur string, d int) string {
	idx := 0
	for i, v := range list {
		if strings.EqualFold(v, cur) {
			idx = i
		}
	}
	return list[(idx+d+len(list))%len(list)]
}

func (m *model) step(id string, d int) {
	s := &m.set
	switch id {
	case "theme":
		var names []string
		for _, t := range themes {
			names = append(names, t.Name)
		}
		s.Theme = cycle(names, s.Theme, d)
		m.recolor()
	case "sesstheme":
		var names []string
		for _, t := range themes {
			names = append(names, t.Name)
		}
		s.SessTheme = cycle(names, s.SessTheme, d)
	case "mgrlayout":
		s.MgrLayout = cycle(mgrLayouts, s.MgrLayout, d)
	case "gptype":
		cur := s.GProxyType
		if cur == "" {
			cur = "off"
		}
		cur = cycle(gProxyTypes, cur, d)
		if cur == "off" {
			cur = ""
		}
		s.GProxyType = cur
		if (cur == "socks5" || cur == "socks4") && s.GProxyPort == 0 {
			s.GProxyPort = 1080
		} else if cur == "http" && s.GProxyPort == 0 {
			s.GProxyPort = 8080
		}
	case "winlayout":
		s.WinLayout = cycle(winLayouts, s.WinLayout, d)
	case "padding":
		s.WinPadding = max(0, min(40, s.WinPadding+d*2))
	case "linkctrl":
		s.LinkCtrl = !s.LinkCtrl
	case "font":
		l := m.fontChoices()
		s.FontFamily = cycle(l, s.FontFamily, d)
	case "fontsize":
		s.FontSize = max(6, min(72, s.FontSize+d))
	case "lineheight":
		v, _ := strconv.ParseFloat(cycle(lineHeights, strconv.FormatFloat(s.LineHeight, 'f', 1, 64), d), 64)
		s.LineHeight = v
	case "cursor":
		s.Cursor = cycle(cursorStyles, s.Cursor, d)
	case "blink":
		s.Blink = !s.Blink
	case "icons":
		s.NoIcons = !s.NoIcons
		useIcons = !s.NoIcons && !flagNoIcons
	case "anim":
		s.NoAnim = !s.NoAnim
	case "scrollback":
		s.Scrollback = max(100, s.Scrollback+d*1000)
	case "port":
		s.DefaultPort = max(1, min(65535, s.DefaultPort+d))
	case "ctimeout":
		s.ConnectTimeout = max(3, min(600, s.ConnectTimeout+d*5))
	case "keepalive":
		s.KeepAlive = max(0, min(3600, s.KeepAlive+d*10))
	case "idle":
		s.IdleTimeout = max(0, min(10080, s.IdleTimeout+d*5))
	case "hostkey":
		s.HostKeyPolicy = cycle(hostPolicy, s.HostKeyPolicy, d)
	case "defkey":
		l := append([]string{"(none)"}, listKeys()...)
		cur := s.DefaultKey
		if cur == "" {
			cur = "(none)"
		}
		v := cycle(l, cur, d)
		if v == "(none)" {
			v = ""
		}
		s.DefaultKey = v
	case "agent":
		s.AgentDefault = !s.AgentDefault
	case "term":
		s.TermType = cycle(termTypes, s.TermType, d)
	case "copysel":
		s.CopyOnSelect = !s.CopyOnSelect
	case "rclick":
		s.RightClickPaste = !s.RightClickPaste
	case "mcp":
		s.MCPEnabled = !s.MCPEnabled
	case "mcpexec":
		s.MCPAllowExec = !s.MCPAllowExec
	case "mcptimeout":
		s.MCPTimeout = max(1, min(3600, s.MCPTimeout+d*5))
	}
}

// fontCatalog: well-known coding fonts; the Nerd Font versions carry the icons. Fonts that are not
// installed stay selectable (the window falls back to the next family) but are shown dimmed.
var fontCatalog = []string{defaultFont, "JetBrains Mono", "CaskaydiaCove Nerd Font", "Cascadia Code", "Cascadia Mono",
	"FiraCode Nerd Font", "Fira Code", "Fira Mono", "Hack Nerd Font", "Hack", "MesloLGS NF", "Meslo LG M Nerd Font",
	"IosevkaTerm Nerd Font", "Iosevka", "SauceCodePro Nerd Font", "Source Code Pro", "UbuntuMono Nerd Font", "Ubuntu Mono",
	"DejaVuSansM Nerd Font", "DejaVu Sans Mono", "RobotoMono Nerd Font", "Roboto Mono", "VictorMono Nerd Font", "Victor Mono",
	"GeistMono Nerd Font", "Geist Mono", "0xProto Nerd Font", "CommitMono Nerd Font", "Inconsolata Nerd Font", "Inconsolata",
	"BlexMono Nerd Font", "IBM Plex Mono", "SpaceMono Nerd Font", "Space Mono", "Mononoki Nerd Font", "FantasqueSansM Nerd Font",
	"Monaspace Neon", "Monaspace Argon", "Maple Mono NF", "Noto Sans Mono", "Anonymous Pro", "Droid Sans Mono", "Overpass Mono",
	"Consolas", "Lucida Console", "Courier New"}

func (m *model) fontChoices() []string {
	if m.fonts == nil {
		seen := map[string]bool{}
		for _, f := range append(fontCatalog, installedFonts()...) {
			if !seen[strings.ToLower(f)] {
				seen[strings.ToLower(f)] = true
				m.fonts = append(m.fonts, f)
			}
		}
		sort.Slice(m.fonts, func(i, j int) bool { return strings.ToLower(m.fonts[i]) < strings.ToLower(m.fonts[j]) })
	}
	return m.fonts
}

func (m *model) applySettings() {
	useIcons = !m.set.NoIcons && !flagNoIcons
	if err := m.set.Save(); err != nil {
		m.setStatus(false, "settings save failed: "+err.Error())
		return
	}
	m.setStatus(true, "settings saved · applies to new session windows")
}

func (m *model) startEdit(id, val string) tea.Cmd {
	m.setEdit = true
	m.setIn.SetValue(val)
	m.setIn.CursorEnd()
	return m.setIn.Focus()
}

func (m *model) updateSettings(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	it := m.curItem()
	if m.pwStage == 3 {
		m.pwStage = 0
		if msg.String() == "enter" {
			if err := m.st.SetPassword(""); err != nil {
				m.setStatus(false, "failed: "+err.Error())
			} else {
				m.setStatus(true, "encryption disabled")
			}
		} else {
			m.setStatus(true, "cancelled")
		}
		return m, nil
	}
	if m.setEdit && m.pwStage > 0 {
		switch msg.String() {
		case "esc":
			m.pwStage = 0
			m.setEdit = false
			m.setIn.Blur()
			m.setIn.EchoMode = textinput.EchoNormal
			m.setStatus(true, "cancelled")
		case "enter":
			v := m.setIn.Value()
			if m.pwStage == 1 {
				if len([]rune(v)) < 8 {
					m.setStatus(false, "password must be at least 8 characters")
					return m, nil
				}
				m.pwFirst, m.pwStage = v, 2
				m.setIn.SetValue("")
				m.setStatus(true, "type it again to confirm")
				return m, nil
			}
			m.pwStage = 0
			m.setEdit = false
			m.setIn.Blur()
			m.setIn.EchoMode = textinput.EchoNormal
			m.setIn.SetValue("")
			if v != m.pwFirst {
				m.setStatus(false, "passwords differ - nothing changed")
			} else if err := m.st.SetPassword(v); err != nil {
				m.setStatus(false, "failed: "+err.Error())
			} else {
				m.setStatus(true, "data encrypted. keep the password: there is NO recovery")
			}
			m.pwFirst = ""
		default:
			var cmd tea.Cmd
			m.setIn, cmd = m.setIn.Update(msg)
			return m, cmd
		}
		return m, nil
	}
	if m.setEdit {
		switch msg.String() {
		case "esc":
			m.setEdit = false
			m.setIn.Blur()
			m.setIn.EchoMode = textinput.EchoNormal
		case "enter":
			m.commitEdit(it.id, m.setIn.Value())
			m.setEdit = false
			m.setIn.Blur()
			m.setIn.EchoMode = textinput.EchoNormal
		default:
			var cmd tea.Cmd
			m.setIn, cmd = m.setIn.Update(msg)
			return m, cmd
		}
		return m, nil
	}
	nItems := len(setItems[m.setCat])
	switch msg.String() {
	case "esc", "q":
		m.mode = modeList
		m.applySettings()
		return m, nil
	case "up", "k":
		m.setSel = (m.setSel + nItems - 1) % nItems
	case "down", "j":
		m.setSel = (m.setSel + 1) % nItems
	case "tab", "]", "pgdown":
		m.setCat, m.setSel = (m.setCat+1)%len(setCats), 0
	case "shift+tab", "[", "pgup":
		m.setCat, m.setSel = (m.setCat+len(setCats)-1)%len(setCats), 0
	case "1", "2", "3", "4", "5", "6", "7", "8":
		m.setCat, m.setSel = int(msg.String()[0]-'1'), 0
	case "left", "h":
		m.step(it.id, -1)
	case "right", "l", " ":
		m.step(it.id, 1)
	case "enter":
		switch {
		case it.id == "theme" || it.id == "sesstheme":
			m.openThemePicker(it.id == "sesstheme")
		case it.id == "font":
			m.openFontPicker()
		case it.id == "encrypt" || it.id == "chpass":
			if it.id == "chpass" && !m.st.Encrypted() {
				m.setStatus(false, "turn encryption on first")
				break
			}
			if it.id == "encrypt" && m.st.Encrypted() {
				m.pwStage = 3 // confirm disable
				m.setStatus(true, "press ⏎ again to DISABLE encryption (data becomes plain), any other key cancels")
				return m, nil
			}
			m.pwStage, m.pwFirst = 1, ""
			m.setIn.EchoMode = textinput.EchoPassword
			return m, m.startEdit("pw", "")
		case it.id == "genkey":
			p, err := genKey()
			if err != nil {
				m.setStatus(false, "keygen failed: "+err.Error())
			} else {
				m.set.DefaultKey = p
				m.setStatus(true, "created "+p+" (+ .pub) · set as default key")
			}
		case isTextItem(it.id):
			return m, m.startEdit(it.id, m.rawValue(it.id))
		default:
			m.step(it.id, 1)
		}
	case "e":
		if it.id == "font" {
			return m, m.startEdit(it.id, m.set.FontFamily)
		}
	}
	return m, nil
}

func (m *model) release(id string) (release, bool) {
	i, err := strconv.Atoi(strings.TrimPrefix(id, "cl:"))
	if err != nil || i < 0 || i >= len(changelog) {
		return release{}, false
	}
	return changelog[i], true
}

func (m *model) infoLines() []string {
	d := func(s string) string { return fg(cDim).Render("  " + s) }
	if r, ok := m.release(m.curItem().id); ok {
		// header: version + title, then date and a count per kind of change
		out := []string{fg(cCyan).Bold(true).Render("  " + icon("rocket") + "  v" + r.ver + "  ·  " + r.title)}
		type kind struct {
			mark, icon, name string
			col              string
		}
		kinds := []kind{{"+", "plus", "New", cGreen}, {"~", "up", "Improved", cCyan}, {"!", "bug", "Fixed", cYellow}, {"-", "trash", "Removed", cRed}}
		by := map[string][]string{}
		for _, n := range r.notes {
			if n != "" {
				by[n[:1]] = append(by[n[:1]], strings.TrimSpace(n[1:]))
			}
		}
		var sum []string
		for _, k := range kinds {
			if c := len(by[k.mark]); c > 0 {
				sum = append(sum, fg(k.col).Render(fmt.Sprintf("%d %s", c, strings.ToLower(k.name))))
			}
		}
		meta := strings.Join(sum, fg(cDim).Render("  ·  "))
		if r.date != "" {
			meta = fg(cDim).Render(icon("cal")+" "+r.date+"   ") + meta
		}
		out = append(out, "  "+meta, "")
		w := max(20, min(m.w-2, 96)-6-6)
		for _, k := range kinds {
			items := by[k.mark]
			if len(items) == 0 {
				continue
			}
			out = append(out, "  "+fg(k.col).Bold(true).Render(icon(k.icon)+"  "+k.name))
			for _, it := range items {
				for i, ln := range strings.Split(runewidth.Wrap(it, w), "\n") {
					if i == 0 {
						out = append(out, "    "+fg(k.col).Render("•")+" "+fg(cText).Render(ln))
					} else {
						out = append(out, "      "+fg(cText).Render(ln))
					}
				}
			}
			out = append(out, "")
		}
		return out
	}
	switch m.curItem().id {
	case "anim":
		return []string{d("screen transitions, button hover/press easing, the fading cursor trail, the drifting"), d("gradient and the transfer bar shine · off = a calm, static manager (also lighter on slow terminals)")}
	case "mgrlayout":
		return []string{d("full = big logo · compact = one-line title · minimal = just a thin divider"), d("applies live to this manager")}
	case "winlayout":
		top := fg(cPanel).Render("  ┌──────────────────┐")
		bar := func(on bool, s string) string {
			if on {
				return fg(cDim).Render("  │") + chip(cViolet, "#fff", runewidth.FillRight(" "+s, 18)) + fg(cDim).Render("│")
			}
			return ""
		}
		w := m.set.WinLayout
		out := []string{top}
		if w == "header" || w == "full" || w == "framed" {
			out = append(out, bar(true, "header"))
		}
		out = append(out, fg(cDim).Render("  │")+fg(cText).Render(runewidth.FillRight("  $ terminal", 18))+fg(cDim).Render("│"))
		if w == "statusbar" || w == "full" {
			out = append(out, bar(true, "statusbar"))
		}
		out = append(out, fg(cPanel).Render("  └──────────────────┘"))
		return append(out, d("applies to NEW session windows"))
	case "font":
		return []string{d("⏎ pick installed font · e type any name · font must be installed in Windows")}
	case "sesstheme":
		th := themeByName(m.set.SessTheme)
		sw := func(c string) string { return lipgloss.NewStyle().Background(lipgloss.Color(c)).Render("   ") }
		return []string{fg(cDim).Render("  ") + sw(th.BG) + sw(th.FG) + sw(th.Cursor) + sw(th.Selection),
			d("colors of SSH session windows · ←→ quick change · ⏎ opens the picker"), d("independent from the manager theme")}
	case "theme":
		th := themeByName(m.set.Theme)
		sw := func(c string) string { return lipgloss.NewStyle().Background(lipgloss.Color(c)).Render("   ") }
		return []string{fg(cDim).Render("  ") + sw(th.BG) + sw(th.FG) + sw(th.Cursor) + sw(th.Selection) + fg(cDim).Render("  ⏎ opens theme picker")}
	case "gptype", "gphost", "gpport", "gpuser", "gppass":
		g := globalProxy(m.set)
		cur := "direct (off)"
		if g.Type != "" {
			cur = g.String()
		} else if m.set.GProxyType == "system" {
			cur = "system (none configured)"
		}
		return []string{d("now: " + cur), d("used by every session whose Proxy is 'default'"),
			d("a session can opt out with Proxy = none, or use its own proxy"), d("applies to ssh, sftp, ftp and the MCP server")}
	case "hostkey":
		return []string{d("ask = prompt · accept-new = trust first time · strict = refuse unknown hosts")}
	case "defkey":
		out := []string{d("used when a session has no key of its own (files in ~/.ssh)")}
		if p := pubKeyOf(m.set.DefaultKey); p != "" {
			if len(p) > 70 {
				p = p[:34] + "…" + p[len(p)-30:]
			}
			out = append(out, d(p))
		}
		return out
	case "encrypt", "chpass":
		return []string{d("sessions.json is encrypted (hosts, users, saved passwords) - a stolen file is useless"),
			d("asked once when the manager starts · NO password recovery"),
			d("scripts/MCP: set HEROSSH_PASSWORD env var")}
	case "genkey":
		return []string{d("writes ~/.ssh/herossh_ed25519 + .pub (never overwrites)")}
	case "idle":
		return []string{d("auto-disconnect after N minutes without keyboard input · 0 = off (default)")}
	case "keepalive":
		return []string{d("0 = off · seconds between keepalive packets")}
	case "mcp", "mcpexec", "mcptimeout":
		exe, _ := os.Executable()
		return []string{d("run: " + exe + " --mcp"),
			d(`client config: {"mcpServers":{"herossh":{"command":"` + strings.ReplaceAll(exe, `\`, `/`) + `","args":["--mcp"]}}}`),
			d("tools: list_sessions · run_command (host keys must already be trusted)")}
	case "rclick", "copysel":
		return []string{d("applies to session windows")}
	}
	return nil
}

func (m *model) viewSettings(h int) string {
	lines := []string{gradient(icon("tag")+"  SETTINGS  (global)", m.shift, true, cPink, cViolet, cCyan), ""}
	// tabs
	var tabs []string
	m.tabX = m.tabX[:0]
	x := 0
	for i, c := range setCats {
		lab := " " + c + " "
		w := runewidth.StringWidth(lab)
		if i == m.setCat {
			tabs = append(tabs, chip(cPink, cInk, c))
		} else if m.my == m.tabY && m.mx >= m.tabOX+x && m.mx < m.tabOX+x+w {
			tabs = append(tabs, fg(cText).Underline(true).Render(lab))
		} else {
			tabs = append(tabs, fg(cDim).Render(lab))
		}
		m.tabX = append(m.tabX, [2]int{x, x + w})
		x += w + 1
	}
	lines = append(lines, strings.Join(tabs, " "), "")
	for i, l := range setItems[m.setCat] {
		marker, lab := "  ", fg(cDim)
		hov := !m.setEdit && i != m.setSel && i == m.hit.row(m.mx, m.my)
		if i == m.setSel {
			marker, lab = fg(cPink).Render("❯ "), fg(cPink)
		} else if hov {
			marker, lab = fg(cCyan).Render("› "), fg(cText)
		}
		val := m.setValue(l.id)
		if len(val) > 44 {
			val = val[:43] + "…"
		}
		v := fg(cText).Render(" " + val + " ")
		if hov {
			v = chip(mixHex(cBG, cViolet, 0.55), "#ffffff", val)
		}
		if i == m.setSel {
			v = chip(cPink, cInk, val)
		}
		if m.setEdit && i == m.setSel {
			m.setIn.Width = 36
			v = m.setIn.View()
		}
		lines = append(lines, marker+lab.Render(runewidth.FillRight(l.label, 20))+v)
	}
	lines = append(lines, "")
	info := m.infoLines()
	const infoH = 9 // fixed on every tab so the box never moves/resizes (mouse hit areas stay valid)
	for len(info) < infoH {
		info = append(info, "")
	}
	if len(info) > infoH {
		info = append(info[:infoH-1], fg(cDim).Render("  …"))
	}
	lines = append(lines, info...)
	lines = append(lines, fg(cDim).Render("  file: "+settingsPath()))
	for len(lines) < 4+13+1+infoH+1 {
		lines = append(lines, "") // same height on every category
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(cViolet)).
		Padding(1, 3).Width(min(m.w-2, 96)).Render(strings.Join(lines, "\n"))
	ox, oy := m.placeOrigin(box, h)
	m.tabOX, m.tabY = ox+4, oy+4
	m.hit = hitBox{x0: ox + 1, x1: ox + lipgloss.Width(box) - 1, y0: oy + 6, first: 0, n: len(setItems[m.setCat])}
	return lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, box)
}

// ───────────── font picker ─────────────

var (
	haveFontsOnce sync.Once
	haveFonts     map[string]bool
)

// fontInstalled: is this family installed? Unknown (true) where the OS gives no list.
func fontInstalled(name string) bool {
	haveFontsOnce.Do(func() {
		haveFonts = map[string]bool{}
		for _, n := range installedFontNames() {
			haveFonts[normFont(n)] = true
		}
	})
	if len(haveFonts) == 0 {
		return true
	}
	n := normFont(name)
	alt := strings.Replace(n, "nerdfont", "nf", 1) // Windows lists some as "... NF Regular"
	for k := range haveFonts {
		if strings.Contains(k, n) || strings.Contains(k, alt) {
			return true
		}
	}
	return false
}

func (m *model) openFontPicker() {
	m.fontOld = m.set.FontFamily
	m.fontCur = 0
	for i, f := range m.fontChoices() {
		if strings.EqualFold(f, m.set.FontFamily) {
			m.fontCur = i
		}
	}
	m.mode = modeFont
}

func (m *model) updateFont(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	l := m.fontChoices()
	n := len(l) + 1 // last = custom
	switch msg.String() {
	case "up", "k":
		m.fontCur = (m.fontCur + n - 1) % n
	case "down", "j":
		m.fontCur = (m.fontCur + 1) % n
	case "pgup":
		m.fontCur = max(0, m.fontCur-8)
	case "pgdown":
		m.fontCur = min(n-1, m.fontCur+8)
	case "home", "g":
		m.fontCur = 0
	case "end", "G":
		m.fontCur = n - 1
	case "enter":
		m.mode = modeSettings
		if m.fontCur == len(l) {
			return m, m.startEdit("font", m.set.FontFamily)
		}
		m.set.FontFamily = l[m.fontCur]
	case "esc", "q":
		m.mode = modeSettings
	}
	return m, nil
}

func (m *model) viewFont(h int) string {
	l := m.fontChoices()
	n := len(l) + 1
	rows := max(5, min(n, h-9))
	start := max(0, min(m.fontCur-rows/2, n-rows))
	lines := []string{gradient(icon("tag")+"  FONTS", m.shift, true, cPink, cViolet, cCyan), ""}
	for i := start; i < start+rows && i < n; i++ {
		name := "✎ custom name…"
		if i < len(l) {
			name = l[i]
		}
		tick := "  "
		if i < len(l) && strings.EqualFold(l[i], m.set.FontFamily) {
			tick = fg(cGreen).Render("✓ ")
		}
		if i < len(l) && !fontInstalled(l[i]) {
			name += "  (not installed)"
		}
		if i == m.fontCur {
			lines = append(lines, fg(cPink).Render("❯ ")+tick+fg(cText).Bold(true).Render(name))
		} else if i == m.hit.row(m.mx, m.my) {
			lines = append(lines, fg(cCyan).Render("› ")+tick+fg(cText).Render(name))
		} else {
			lines = append(lines, "  "+tick+fg(cDim).Render(name))
		}
	}
	lines = append(lines, "", fg(cDim).Render(fmt.Sprintf("  %d/%d · Nerd Fonts show icons best", m.fontCur+1, n)))
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(cViolet)).
		Padding(1, 3).Render(strings.Join(lines, "\n"))
	ox, oy := m.placeOrigin(box, h)
	m.hit = hitBox{x0: ox + 1, x1: ox + lipgloss.Width(box) - 1, y0: oy + 4, first: start, n: min(rows, n-start)}
	return lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, box)
}
