package main

import (
	"math"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Clickable buttons.
//
// Every frame, whatever draws a button also registers the screen rectangle it was drawn at
// (m.btns). Mouse hit-testing and hover use that registry, so they can never disagree with what is
// on screen - the old code assumed the footer was always on the last terminal row, which was
// wrong in the file manager.

type uiBtn struct {
	x0, x1, y int           // screen cells [x0,x1) on row y
	id        string        // stable name, keys the animation state
	keys      [2]tea.KeyMsg // a click sends keys[0]; with split, the right half sends keys[1]
	split     bool
}

type btnAnim struct{ lit, flash float64 }

func (m *model) addBtn(b uiBtn) { m.btns = append(m.btns, b) }

// btnAt: index of the registered button under (x,y), or -1.
func (m *model) btnAt(x, y int) int {
	for i, b := range m.btns {
		if y == b.y && x >= b.x0 && x < b.x1 {
			return i
		}
	}
	return -1
}

func (m *model) animFor(id string) *btnAnim {
	if m.anims == nil {
		m.anims = map[string]*btnAnim{}
	}
	a := m.anims[id]
	if a == nil {
		a = &btnAnim{}
		m.anims[id] = a
	}
	return a
}

func (m *model) flash(id string) {
	if m.animOn() {
		m.animFor(id).flash = 1
	}
}

// stepButtons eases every button toward its hover state (dt in seconds).
func (m *model) stepButtons(dt float64) {
	if m.hov != "" {
		m.animFor(m.hov)
	}
	for id, a := range m.anims {
		target := 0.0
		if id == m.hov {
			target = 1
		}
		a.lit = approach(a.lit, target, 22, dt)
		a.flash = math.Max(0, a.flash-dt/0.4)
		if id != m.hov && a.lit < 0.01 && a.flash == 0 {
			delete(m.anims, id)
		}
	}
}

// buttonsAnimating: is any button still easing or flashing?
func (m *model) buttonsAnimating() bool {
	for id, a := range m.anims {
		if a.flash > 0 {
			return true
		}
		if t := map[bool]float64{true: 1, false: 0}[id == m.hov]; math.Abs(a.lit-t) > 0.01 {
			return true
		}
	}
	return false
}

// btnColors: background and label style of a button right now (hover glow, pressed, click flash).
func (m *model) btnColors(id string, live bool) (string, lipgloss.Style) {
	if !live { // informational chip: drawn, not clickable
		return mixHex(cViolet, cBG, 0.55), fg(cDim)
	}
	lit, flash := 0.0, 0.0
	if a := m.anims[id]; a != nil && m.animOn() {
		lit, flash = a.lit, a.flash
	} else if m.hov == id {
		lit = 1
	}
	bg := mixHex(cViolet, "#ffffff", 0.30*lit)
	lab := fg(mixHex(cDim, cText, lit))
	if m.press == id && m.hov == id { // pressed: darker, "pushed in"
		bg, lab = mixHex(cViolet, "#000000", 0.40), fg(cText)
	}
	if flash > 0 {
		bg = mixHex(bg, cPink, 0.7*flash)
	}
	return bg, lab
}

func (m *model) fireBtn(b uiBtn, x int) (tea.Model, tea.Cmd) {
	k := b.keys[0]
	if b.split && x >= b.x0+(b.x1-b.x0)/2 {
		k = b.keys[1]
	}
	m.flash(b.id)
	return m.Update(k)
}

// ───────────── footer ─────────────

func runeKey(r rune) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}} }

// footKeys turns a footer label ("⏎/2×click", "tab/↑↓", "ctrl+s", "a"...) into the key(s) it stands for.
func footKeys(k string) (keys [2]tea.KeyMsg, split, ok bool) {
	one := func(m tea.KeyMsg) ([2]tea.KeyMsg, bool, bool) { return [2]tea.KeyMsg{m, m}, false, true }
	switch {
	case strings.HasPrefix(k, "⏎"):
		return one(tea.KeyMsg{Type: tea.KeyEnter})
	case k == "esc" || k == "any": // "any" = any key cancels: Esc does
		return one(tea.KeyMsg{Type: tea.KeyEsc})
	case strings.HasPrefix(k, "tab"):
		return one(tea.KeyMsg{Type: tea.KeyTab})
	case k == "↑↓": // left half = up, right half = down
		return [2]tea.KeyMsg{{Type: tea.KeyUp}, {Type: tea.KeyDown}}, true, true
	case k == "←→":
		return [2]tea.KeyMsg{{Type: tea.KeyLeft}, {Type: tea.KeyRight}}, true, true
	case k == "space":
		return one(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
	case k == "⌫":
		return one(tea.KeyMsg{Type: tea.KeyBackspace})
	case k == "del":
		return one(tea.KeyMsg{Type: tea.KeyDelete})
	case k == "ctrl+s":
		return one(tea.KeyMsg{Type: tea.KeyCtrlS})
	case k == "c/F5":
		return one(runeKey('c'))
	}
	if r := []rune(k); len(r) == 1 {
		return one(runeKey(r[0]))
	}
	return keys, false, false // "type" ...: just information
}

type footItem struct {
	key, desc string
	keys      [2]tea.KeyMsg
	split     bool
	live      bool
	label     bool // show the description next to the key
	chipW     int
	labW      int
}

func (it footItem) width() int {
	w := it.chipW + 2
	if it.label {
		w += it.labW
	}
	return w
}

// footItems lays the footer buttons out for the current width: when they do not fit, descriptions
// disappear from the right (the key chips stay clickable, hover shows what they do), then the
// last buttons are dropped.
func (m *model) footItems(keys [][2]string) []footItem {
	items := make([]footItem, 0, len(keys))
	for _, k := range keys {
		ks, split, ok := footKeys(k[0])
		items = append(items, footItem{key: k[0], desc: k[1], keys: ks, split: split, live: ok, label: true,
			chipW: lipgloss.Width(chip(cViolet, "#ffffff", k[0])), labW: 1 + lipgloss.Width(k[1])})
	}
	avail := m.w - 2
	total := func() int {
		t := 0
		for _, it := range items {
			t += it.width()
		}
		return t
	}
	for i := len(items) - 1; i >= 0 && total() > avail; i-- {
		items[i].label = false
	}
	for len(items) > 1 && total() > avail {
		items = items[:len(items)-1]
	}
	return items
}

// viewFooter draws the status line and the key buttons, and registers the buttons.
func (m *model) viewFooter() string {
	items := m.footItems(m.footerKeys())
	var kb strings.Builder
	x := 1
	hint := ""
	for _, it := range items {
		id := "foot:" + it.key
		bg, lab := m.btnColors(id, it.live)
		c := chip(bg, "#ffffff", it.key)
		l := ""
		if it.label {
			l = lab.Render(" " + it.desc)
		}
		w := lipgloss.Width(c) + lipgloss.Width(l)
		if it.live {
			// the hit box is one cell wider on each side: it fills the 2-cell gap between buttons
			m.addBtn(uiBtn{x0: x - 1, x1: x + w + 1, y: m.footY, id: id, keys: it.keys, split: it.split})
			if id == m.hov && !it.label {
				hint = it.desc
			}
		}
		kb.WriteString(c + l + "  ")
		x += w + 2
	}

	var line string
	if hint != "" {
		line = fg(cCyan).Render("▸ ") + fg(cText).Render(hint)
	} else if m.mode == modeFiles && m.fm != nil {
		line = fg(cCyan).Render("✦ ") + fg(cDim).Render(m.fm.tip(m.frame))
	} else {
		st := fg(cGreen).Render(icon("check") + " ")
		if !m.statusOK {
			st = fg(cRed).Render(icon("cross") + " ")
		}
		line = st + m.statusStyle().Render(m.status)
	}
	clip := lipgloss.NewStyle().MaxWidth(max(1, m.w))
	return lipgloss.JoinVertical(lipgloss.Left, clip.Render(" "+line), clip.Render(" "+kb.String()))
}

// statusStyle: a new message flashes bright and settles to the normal colour.
func (m *model) statusStyle() lipgloss.Style {
	if !m.animOn() {
		return fg(cText)
	}
	age := float64(m.frame-m.statusAt) / 30
	return fg(mixHex("#ffffff", cText, easeOut(age)))
}
