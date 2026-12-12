package main

import (
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The ? screen: every key and mouse gesture in one place.

type helpSection struct {
	title string
	rows  [][2]string
}

var helpSections = []helpSection{
	{"Session list", [][2]string{
		{"↑ ↓  j k  wheel", "move  (home / end / pgup / pgdn jump)"},
		{"⏎  or double-click", "connect (opens a window)"},
		{"click CONNECT", "connect the selected session"},
		{"/  ctrl+f", "search; esc clears"},
		{"a  e  c  d", "add · edit · clone · delete"},
		{"f", "files: SFTP / FTP file manager"},
		{"i  s  q", "import · settings · quit"},
		{"drop files here", "opens the file manager and uploads them"},
	}},
	{"File manager", [][2]string{
		{"tab  ← →", "switch between local and remote pane"},
		{"⏎  double-click", "open a folder, \"..\" or an archive (.zip .rar .7z .tar.gz ...)"},
		{"⌫  -  alt+↑", "up one folder (also leaves an archive)"},
		{"alt+← alt+→  [ ]", "back / forward in the folder history"},
		{"p  ctrl+l  click path", "type a path (~ is your home folder)"},
		{"/   n  N", "find as you type · next / previous match"},
		{"space  right-click", "mark a row · a all · A none · * invert"},
		{"c  F5  u  d", "copy to the other pane · upload · download"},
		{"drag a row", "drag it onto the other pane to copy; esc cancels"},
		{"drop from Explorer", "drop files or folders from Explorer, WinRAR, 7-Zip onto the window to upload"},
		{"m  R  del  r", "mkdir · rename · delete · refresh"},
	}},
	{"Archives", [][2]string{
		{"⏎ on a .zip", "browse inside (read-only), mark files, press u or drag them to the server"},
		{"⏎ on .rar .7z ...", "unpacked to a temp folder first (needs 7-Zip, WinRAR or bsdtar)"},
		{"⌫ at the top", "leave the archive; temp files are deleted"},
	}},
	{"Everywhere", [][2]string{
		{"click a footer button", "same as pressing its key (hover shows what it does)"},
		{"esc", "back / cancel"},
		{"?  F1", "this help"},
		{"Settings > Animations", "turn transitions and easing off"},
	}},
}

func (m *model) openHelp() { m.helpBack, m.mode, m.helpOff = m.mode, modeHelp, 0 }

func (m *model) helpLines() []string {
	var out []string
	for _, s := range helpSections {
		out = append(out, "", fg(cPink).Bold(true).Render("  "+s.title))
		for _, r := range s.rows {
			out = append(out, "    "+chip(cViolet, "#ffffff", r[0])+" "+fg(cText).Render(r[1]))
		}
	}
	return out
}

func (m *model) viewHelp(h int) string {
	lines := m.helpLines()
	rows := max(3, h-4)
	maxOff := max(0, len(lines)-rows)
	m.helpOff = max(0, min(m.helpOff, maxOff))
	vis := lines[m.helpOff:min(len(lines), m.helpOff+rows)]
	more := ""
	if maxOff > 0 {
		more = fg(cDim).Render("  ↑↓ scroll · " + itoa(m.helpOff+1) + "-" + itoa(m.helpOff+len(vis)) + "/" + itoa(len(lines)))
	}
	title := gradient(icon("tag")+"  KEYS & MOUSE", m.shift, true, cPink, cViolet, cCyan)
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(cViolet)).Padding(0, 2).
		Render(title + "\n" + strings.Join(vis, "\n") + "\n" + more)
	return lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, box)
}

func itoa(n int) string { return strconv.Itoa(n) }

func (m *model) updateHelp(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		m.helpOff--
	case "down", "j":
		m.helpOff++
	case "pgup":
		m.helpOff -= 8
	case "pgdown":
		m.helpOff += 8
	case "home", "g":
		m.helpOff = 0
	case "end", "G":
		m.helpOff = 1 << 20
	default:
		m.mode = m.helpBack
		if m.mode == modeFiles && m.fm == nil || m.mode == modeHelp {
			m.mode = modeList
		}
	}
	return m, nil
}

func (m *model) mouseHelp(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.Button == tea.MouseButtonWheelUp:
		m.helpOff -= 3
	case msg.Button == tea.MouseButtonWheelDown:
		m.helpOff += 3
	}
	return m, nil
}
