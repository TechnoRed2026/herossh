package main

import (
	"encoding/hex"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

var (
	cPink, cViolet, cCyan, cGreen, cYellow, cRed string
	cText, cDim, cPanel, cSelBg, cInk, cBG       string
)

func init() { applyTheme(themes[0]) }

func mixHex(a, b string, t float64) string {
	x, y := hexRGB(a), hexRGB(b)
	return fmt.Sprintf("#%02x%02x%02x", int(x[0]+(y[0]-x[0])*t), int(x[1]+(y[1]-x[1])*t), int(x[2]+(y[2]-x[2])*t))
}

// applyTheme recolors the whole manager UI.
func applyTheme(th Theme) {
	cPink, cViolet, cCyan = th.A1, th.A2, th.A3
	cGreen, cYellow, cRed = th.Green, th.Yellow, th.Red
	cText, cBG, cInk = th.FG, th.BG, th.BG
	cDim = mixHex(th.FG, th.BG, 0.5)
	cPanel = mixHex(th.A2, th.BG, 0.6)
	cSelBg = th.Selection
}

func styleInput(ti *textinput.Model) {
	ti.PlaceholderStyle = fg(cDim)
	ti.TextStyle = fg(cText)
	ti.Cursor.Style = fg(cPink)
}

// setTermBG recolors the console background where supported (OSC 11); "" resets.
func setTermBG(c string) {
	if c == "" {
		os.Stdout.WriteString("\x1b]111\x07")
		return
	}
	os.Stdout.WriteString("\x1b]11;" + c + "\x07")
}

var logo = []string{
	"█ █ █▀▀ █▀█ █▀█  █▀ █▀ █ █",
	"█▀█ ██▄ █▀▄ █▄█  ▄█ ▄█ █▀█",
}

func fg(c string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(c)) }

func chip(bg, fgc, s string) string {
	return lipgloss.NewStyle().Background(lipgloss.Color(bg)).Foreground(lipgloss.Color(fgc)).Bold(true).Padding(0, 1).Render(s)
}

func hexRGB(c string) [3]float64 {
	var r, g, b int
	fmt.Sscanf(c, "#%02x%02x%02x", &r, &g, &b)
	return [3]float64{float64(r), float64(g), float64(b)}
}

// gradient paints each rune along a cyclic truecolor gradient (shift animates it).
func gradient(s string, shift float64, bold bool, stops ...string) string {
	return gradientFx(s, shift, bold, -100, 1<<30, stops...)
}

// gradientFx: moving gradient + optional "lightning" glint (centre at glint, in runes) and an intro
// reveal (runes after `reveal` are still dark). Writes raw truecolor escapes: much cheaper than a
// lipgloss style per character, so the animation can run at 20 fps.
func gradientFx(s string, shift float64, bold bool, glint float64, reveal int, stops ...string) string {
	var lit func(int) float64
	if glint > -50 {
		lit = func(i int) float64 {
			if d := math.Abs(float64(i) - glint); d < 3.5 {
				l := 1 - d/3.5
				return l * l * 0.95
			}
			return 0
		}
	}
	return gradientLit(s, shift, bold, lit, reveal, stops...)
}

// gradientLit: like gradientFx but `lit(i)` (0..1, may be nil) says how white rune i is right now.
func gradientLit(s string, shift float64, bold bool, lit func(int) float64, reveal int, stops ...string) string {
	cols := make([][3]float64, len(stops))
	for i, c := range stops {
		cols[i] = hexRGB(c)
	}
	bg, white := hexRGB(cBG), [3]float64{255, 255, 255}
	mix := func(a, b [3]float64, t float64) [3]float64 {
		return [3]float64{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
	}
	runes := []rune(s)
	n := float64(max(len(runes), 1))
	var sb strings.Builder
	sb.Grow(len(runes) * 22)
	if bold {
		sb.WriteString("\x1b[1m")
	}
	for i, r := range runes {
		if r == ' ' {
			sb.WriteRune(' ')
			continue
		}
		t := float64(i)/n + shift
		t -= math.Floor(t)
		pos := t * float64(len(cols))
		k := int(pos) % len(cols)
		c := mix(cols[k], cols[(k+1)%len(cols)], pos-math.Floor(pos))
		switch {
		case i > reveal: // not lit yet
			c = mix(c, bg, 0.82)
		case i == reveal: // leading spark of the intro
			c = mix(c, white, 0.9)
		}
		if lit != nil {
			if l := lit(i); l > 0.01 {
				c = mix(c, white, min(l, 1))
			}
		}
		sb.WriteString("\x1b[38;2;")
		sb.WriteString(strconv.Itoa(int(c[0])))
		sb.WriteByte(';')
		sb.WriteString(strconv.Itoa(int(c[1])))
		sb.WriteByte(';')
		sb.WriteString(strconv.Itoa(int(c[2])))
		sb.WriteByte('m')
		sb.WriteRune(r)
	}
	sb.WriteString("\x1b[0m")
	return sb.String()
}

const (
	animMs     = 16  // ~60 fps while something moves
	idleMs     = 40  // 25 fps when only the slow gradient drifts (much lighter on the console)
	trFrames   = 12  // screen transition length (~0.2 s)
	animPeriod = 420 // a random effect every 7 s
	animDelay  = 90  // idle frames at the start of each period
	animDur    = 150 // length of an effect (~2.5 s); stars run +60
	animIntro  = 90  // frames of the start-up reveal
	fxCount    = 6
	fxClick    = 6
)

func hash3(a, b, c uint32) uint32 {
	h := a*0x9E3779B1 ^ b*0x85EBCA77 ^ c*0xC2B2AE3D
	h ^= h >> 15
	h *= 0x2C1B3C6D
	h ^= h >> 12
	return h
}

// fxFrame: frame inside the current effect, or -1 when idle.
func (m *model) fxFrame() int {
	f := m.frame%animPeriod - animDelay
	if f < 0 || f >= animDur+60 {
		return -1
	}
	return f
}

// fxActive: true while the bolt should glow (any effect running).
func (m *model) fxActive() bool { return m.fxFrame() >= 0 }

func smooth(t float64) float64 { // smoothstep ease in/out
	t = math.Min(math.Max(t, 0), 1)
	return t * t * (3 - 2*t)
}

// bell: soft cosine bump, 1 at d=0, 0 at |d|>=r.
func bell(d, r float64) float64 {
	d = math.Abs(d)
	if d >= r {
		return 0
	}
	return 0.5 + 0.5*math.Cos(math.Pi*d/r)
}

// litFn: whiteness function for a line of `width` runes on `row` for the current effect.
func (m *model) litFn(width, row int) func(int) float64 {
	f := m.fxFrame()
	if f < 0 {
		return nil
	}
	w := float64(max(width, 1))
	t := float64(f) / animDur
	seed := m.fxSeed
	const peak = 0.6
	glint := func(c, r float64) func(int) float64 {
		return func(i int) float64 { return bell(float64(i)-c, r) * peak }
	}
	switch m.fx {
	case 0: // soft sweep left → right
		if f > animDur {
			return nil
		}
		return glint(-8+smooth(t)*(w+16)-float64(row)*3, 8)
	case 1: // soft sweep right → left
		if f > animDur {
			return nil
		}
		return glint(w+8-smooth(t)*(w+16)+float64(row)*3, 8)
	case 2: // two glints converge to the centre and bloom
		if f > animDur {
			return nil
		}
		e := smooth(t * 1.25)
		a, b := -8+e*(w/2+8), w+8-e*(w/2+8)
		bloom := bell(t-0.85, 0.15) * 0.4
		return func(i int) float64 {
			return math.Max(bell(float64(i)-a, 8), bell(float64(i)-b, 8))*peak + bloom
		}
	case 3: // stars: slow gentle twinkles
		return func(i int) float64 {
			h := hash3(uint32(i), uint32(row), seed)
			if h%7 != 0 {
				return 0
			}
			p := (float64(f) - float64(h>>8%100)) / 55
			if p <= 0 || p >= 1 {
				return 0
			}
			return math.Sin(p*math.Pi) * 0.7
		}
	case 4: // shimmer: slow soft wave
		if f > animDur {
			return nil
		}
		env := math.Sin(t * math.Pi)
		return func(i int) float64 {
			v := 0.5 + 0.5*math.Sin(2*math.Pi*(float64(i)/w*1.2-t*1.1)+float64(row)*0.8)
			return v * v * 0.5 * env
		}
	case fxClick: // click: soft ripple spreading from the click point
		if f > animDur {
			return nil
		}
		fade := 1 - smooth(t)
		r := smooth(t*1.1) * (w + 20)
		cx := float64(m.clickX - 2)
		return func(i int) float64 {
			ring := bell(math.Abs(float64(i)-cx)-r, 7) * 0.7
			glow := bell(float64(i)-cx, 6+r*0.5) * 0.25
			return (ring + glow) * fade
		}
	default: // breathe: the whole logo glows slowly
		if f > animDur {
			return nil
		}
		return func(int) float64 { return math.Sin(t*math.Pi) * 0.35 }
	}
}

// logoLit: the idle effects, plus one soft light sweep across the logo right after it has been drawn.
func (m *model) logoLit(width, row int) func(int) float64 {
	if m.animOn() && m.frame >= 30 && m.frame < animIntro-4 {
		t := float64(m.frame-30) / float64(animIntro-34)
		c := -8 + smooth(t)*(float64(width)+16) - float64(row)*3
		env := math.Sin(math.Min(1, t) * math.Pi) // fades in and out with the sweep
		return func(i int) float64 { return bell(float64(i)-c, 7) * 0.65 * math.Max(env, 0.35) }
	}
	return m.litFn(width, row)
}

func newInput(ph string) textinput.Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = ph
	styleInput(&ti)
	ti.Cursor.SetMode(cursor.CursorStatic)
	ti.CharLimit = 512
	return ti
}

func ago(ts int64) string {
	if ts == 0 {
		return "never"
	}
	d := time.Since(time.Unix(ts, 0))
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

// ───────────── model ─────────────

type mode int

const (
	modeList mode = iota
	modeSearch
	modeForm
	modeImport
	modeConfirm
	modeSettings
	modeTheme
	modeFont
	modeFiles
	modeHelp
)

type tickMsg time.Time
type sessionDoneMsg struct {
	name string
	err  error
}

type model struct {
	st                    *Store
	w, h                  int
	mode                  mode
	cursor                int
	offset                int
	view                  []int
	search                textinput.Model
	form                  *form
	imp                   *importer
	status                string
	statusOK              bool
	shift                 float64
	sysProxy              proxySpec
	set                   Settings
	setSel                int
	setCat                int
	fm                    *fileMgr
	pwStage               int
	pwFirst               string
	tabX                  [][2]int
	tabOX                 int
	tabY                  int
	fonts                 []string
	fontCur               int
	fontOld               string
	themeCur              int
	themeOld              string
	armed                 atomic.Int32 // 1/2 = drop detection on/off, published for the input goroutine (0 = not tracked)
	updState              int          // updChecking / updCurrent / updAvailable / updUnknown
	locked                bool
	lockIn                textinput.Model
	lockErr               string
	lockX0, lockX1, lockY int  // where the header's Lock chip was drawn
	themeSess             bool // the theme picker edits the SESSION theme (windows), not the manager's
	hit                   hitBox
	setEdit               bool
	setIn                 textinput.Model
	lastClk               time.Time
	lastIdx               int

	frame  int // animation frame counter
	fx     int // current random effect
	fxSeed uint32
	clickX int

	hdr    string // header cache (one render per frame)
	hdrKey string
	hdrH   int

	// pointer, buttons and animation (buttons.go, anim.go)
	mx, my   int
	btns     []uiBtn // clickable regions drawn by the last View
	anims    map[string]*btnAnim
	hov      string // id of the button under the pointer
	press    string // id of the button being held down
	pressAt  time.Time
	footY    int // screen row of the footer key buttons
	lastTick time.Time
	trl      trail // fading highlight behind the session cursor
	lastMode mode
	trAge    int // frames since the last screen change (transition runs while < trFrames)
	statusAt int // frame of the last status message (it flashes while new)
	helpOff  int
	helpBack mode
}

func newModel(st *Store) *model {
	cfg := LoadSettings()
	applyTheme(themeByName(cfg.Theme))
	setTermBG(cBG)
	si := newInput("filter by name / host / user / group")
	m := &model{st: st, search: si, w: 100, h: 30, sysProxy: systemProxy(), set: cfg, setIn: newInput(""), anims: map[string]*btnAnim{}}
	m.refilter()
	m.setStatus(true, fmt.Sprintf("%d sessions loaded · data in %s", len(st.Sessions), dataDir()))
	return m
}

func (m *model) setStatus(ok bool, s string) { m.status, m.statusOK, m.statusAt = s, ok, m.frame }

// animOn: animations are enabled in Settings (off = static gradient, no transitions or easing).
func (m *model) animOn() bool { return !m.set.NoAnim }

// nextTick: 60 fps while something is moving, 25 fps while only the slow gradient drifts.
func (m *model) nextTick() tea.Cmd {
	d := time.Duration(idleMs) * time.Millisecond
	switch {
	case !m.animOn():
		d = 100 * time.Millisecond // still needed to follow the pointer
	case m.frame < animIntro, m.fxActive(), m.trAge < trFrames, m.buttonsAnimating(), m.trl.active(),
		m.fm != nil && m.fm.animating():
		d = animMs * time.Millisecond
	}
	return tea.Tick(d, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(m.nextTick(), func() tea.Msg { return updateInfoMsg(checkForUpdate(build)) })
}

type updateInfoMsg int

func (m *model) refilter() {
	q := strings.ToLower(strings.TrimSpace(m.search.Value()))
	m.view = m.view[:0]
	for i, s := range m.st.Sessions {
		if q == "" || strings.Contains(strings.ToLower(s.Name+" "+s.Host+" "+s.User+" "+s.Group), q) {
			m.view = append(m.view, i)
		}
	}
	if m.cursor >= len(m.view) {
		m.cursor = max(0, len(m.view)-1)
	}
}

func (m *model) selected() *Session {
	if len(m.view) == 0 {
		return nil
	}
	return &m.st.Sessions[m.view[m.cursor]]
}

func (m *model) selectID(id string) {
	for i, idx := range m.view {
		if m.st.Sessions[idx].ID == id {
			m.cursor = i
			return
		}
	}
}

func (m *model) persist(okMsg string) {
	m.st.Sort()
	if err := m.st.Save(); err != nil {
		m.setStatus(false, "save failed: "+err.Error())
		return
	}
	m.refilter()
	if okMsg != "" {
		m.setStatus(true, okMsg)
	}
}

// screenOf: screens that look like one another share a transition (list and its search box).
func screenOf(md mode) mode {
	if md == modeSearch {
		return modeList
	}
	return md
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	mdl, cmd := m.update(msg)
	if screenOf(m.mode) != screenOf(m.lastMode) {
		m.lastMode, m.trAge = m.mode, 0 // new screen: play the transition
	}
	m.lastMode = m.mode
	if m.dropArmed() { // the input filter runs on another goroutine and must not read model fields
		m.armed.Store(1)
	} else {
		m.armed.Store(2)
	}
	return mdl, cmd
}

func (m *model) onTick(now time.Time) (tea.Model, tea.Cmd) {
	dt := now.Sub(m.lastTick)
	if m.lastTick.IsZero() || dt <= 0 || dt > 300*time.Millisecond {
		dt = animMs * time.Millisecond
	}
	m.lastTick = now
	adv := max(1, int(dt/(animMs*time.Millisecond))) // frames elapsed at the nominal 60 fps
	sec := dt.Seconds()
	if v := hoverPos.Load(); v != 0 {
		m.mx, m.my = int(v>>32), int(uint32(v))
	}
	// the pointer moved with no button held: a press/drag whose release we never saw is over
	if fm := freeMotion.Load(); fm != 0 && fm > m.pressAt.UnixNano() {
		m.press = ""
		if m.fm != nil {
			m.fm.drag = nil
		}
	}
	old := m.frame
	m.frame += adv
	if m.animOn() {
		if m.frame/animPeriod != old/animPeriod {
			m.fx = rand.IntN(fxCount)
			m.fxSeed = rand.Uint32()
		}
		if m.shift += 0.0024 * float64(adv); m.shift > 1 {
			m.shift--
		}
	}
	m.hov = ""
	if i := m.btnAt(m.mx, m.my); i >= 0 {
		m.hov = m.btns[i].id
	}
	m.stepButtons(sec)
	if m.mode == modeList || m.mode == modeSearch {
		m.trl.note(m.cursor)
	}
	m.trl.decay(sec)
	if m.trAge < trFrames {
		m.trAge += adv
	}
	if m.fm != nil {
		m.fm.tick(m, sec)
	}
	return m, m.nextTick()
}

func (m *model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m, nil
	case updateInfoMsg:
		m.updState = int(msg)
		return m, nil
	case tickMsg:
		return m.onTick(time.Time(msg))
	case keysMsg: // keys the input filter held back (see dnd.go): replay in order
		var cmds []tea.Cmd
		for _, k := range msg {
			_, c := m.Update(k)
			cmds = append(cmds, c)
		}
		return m, tea.Batch(cmds...)
	case dropMsg:
		return m.handleDrop(msg.paths)
	case sessionDoneMsg:
		if msg.err != nil {
			m.setStatus(false, msg.name+": "+msg.err.Error())
		} else {
			m.setStatus(true, "disconnected from "+msg.name)
		}
		m.sysProxy = systemProxy()
		return m, nil
	case fmListMsg:
		return m.onFmList(msg)
	case fmOpenMsg:
		return m.onFmOpen(msg)
	case fmDoneMsg:
		return m.onFmDone(msg)
	case fmArchiveMsg:
		return m.onFmArchive(msg)
	case tea.MouseMsg:
		return m.updateMouse(msg)
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		if m.locked {
			return m.updateLocked(msg)
		}
		if msg.String() == "ctrl+l" && m.mode == modeList {
			m.lock()
			return m, nil
		}
		if msg.Paste && (m.mode == modeList || m.mode == modeFiles && m.fm != nil && m.fm.prompt == "") {
			// files dropped onto the window arrive as pasted paths (see dnd.go)
			if paths := parseDropped(string(msg.Runes)); len(paths) > 0 {
				return m.handleDrop(paths)
			}
			m.setStatus(false, "that is not a file path - drop files here to upload them")
			return m, nil
		}
		switch m.mode {
		case modeSearch:
			return m.updateSearch(msg)
		case modeForm:
			return m.updateForm(msg)
		case modeImport:
			return m.updateImport(msg)
		case modeConfirm:
			return m.updateConfirm(msg)
		case modeSettings:
			return m.updateSettings(msg)
		case modeTheme:
			return m.updateTheme(msg)
		case modeFont:
			return m.updateFont(msg)
		case modeFiles:
			return m.updateFiles(msg)
		case modeHelp:
			return m.updateHelp(msg)
		default:
			return m.updateList(msg)
		}
	}
	return m, nil
}

func (m *model) updateList(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	n := len(m.view)
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "esc":
		if m.search.Value() != "" {
			m.search.SetValue("")
			m.refilter()
		}
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < n-1 {
			m.cursor++
		}
	case "pgup":
		m.cursor = max(0, m.cursor-10)
	case "pgdown":
		m.cursor = max(0, min(n-1, m.cursor+10))
	case "home", "g":
		m.cursor = 0
	case "end", "G":
		m.cursor = max(0, n-1)
	case "/", "ctrl+f":
		m.mode = modeSearch
		return m, m.search.Focus()
	case "?", "f1":
		m.openHelp()
	case "f":
		return m.openFiles()
	case "a", "n":
		m.form = newForm(nil)
		m.mode = modeForm
	case "e":
		if s := m.selected(); s != nil {
			m.form = newForm(s)
			m.mode = modeForm
		}
	case "c":
		if s := m.selected(); s != nil {
			cp := *s
			cp.ID, cp.Name, cp.LastUsed = newID(), s.Name+" (copy)", 0
			m.st.Sessions = append(m.st.Sessions, cp)
			m.persist("cloned → " + cp.Name)
			m.selectID(cp.ID)
		}
	case "d", "delete":
		if m.selected() != nil {
			m.mode = modeConfirm
		}
	case "s":
		m.mode, m.setSel, m.setEdit = modeSettings, 0, false
	case "i":
		m.imp = newImporter()
		m.mode = modeImport
	case "enter":
		return m.connect()
	}
	return m, nil
}

func (m *model) connect() (tea.Model, tea.Cmd) {
	s := m.selected()
	if s == nil {
		return m, nil
	}
	s.LastUsed = time.Now().Unix()
	cp := *s
	_ = m.st.Save()
	if err := openWindow(cp.Name); err == nil {
		return m, nil // session lives in its own window; manager stays open
	}
	return m, tea.Exec(&sshExec{s: cp}, func(err error) tea.Msg { return sessionDoneMsg{name: cp.Name, err: err} })
}

func (m *model) updateSearch(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.search.SetValue("")
		m.search.Blur()
		m.mode = modeList
		m.refilter()
		return m, nil
	case "enter":
		m.search.Blur()
		m.mode = modeList
		return m, nil
	case "up", "down":
		m.search.Blur()
		m.mode = modeList
		return m.updateList(msg)
	}
	var cmd tea.Cmd
	m.search, cmd = m.search.Update(msg)
	m.cursor, m.offset = 0, 0
	m.refilter()
	return m, cmd
}

func (m *model) updateConfirm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k := msg.String(); k {
	case "y", "Y", "n", "N", "esc", "q":
	default:
		return m, nil // stray keys (key repeat, another layout) must not cancel the question
	}
	m.mode = modeList
	if s := m.selected(); s != nil && (msg.String() == "y" || msg.String() == "Y") {
		name := s.Name
		m.st.Delete(s.ID)
		m.persist("deleted " + name)
	}
	return m, nil
}

// ───────────── form ─────────────

type fkind int

const (
	fText fkind = iota
	fSecret
	fSelect
	fToggle
)

type field struct {
	key, label string
	kind       fkind
	in         textinput.Model
	opts       []string
	sel        int
	on         bool
}

type formRow struct {
	y, x0, x1 int      // screen row and column span of the clickable area
	opts      [][2]int // select options: x span of each choice
}

type form struct {
	rows   []formRow // where each field was drawn last frame (for clicks)
	fields []*field
	focus  int
	orig   Session
	isNew  bool
	err    string
}

var protoTypes = []string{"ssh", "ftp", "ftps"}

var proxyTypes = []string{"default", "none", "socks5", "socks4", "http", "system"}

func newForm(s *Session) *form {
	f := &form{isNew: s == nil}
	if s != nil {
		f.orig = *s
	}
	o := f.orig
	itoa := func(n int) string {
		if n == 0 {
			return ""
		}
		return strconv.Itoa(n)
	}
	secretPH := func(enc string) string {
		if enc != "" {
			return "•••••• saved (empty = keep)"
		}
		return "optional"
	}
	add := func(key, label string, kind fkind, val, ph string) *field {
		fl := &field{key: key, label: label, kind: kind, in: newInput(ph)}
		fl.in.SetValue(val)
		if kind == fSecret {
			fl.in.EchoMode = textinput.EchoPassword
			fl.in.EchoCharacter = '•'
		}
		f.fields = append(f.fields, fl)
		return fl
	}
	pr := add("proto", "Protocol", fSelect, "", "")
	pr.opts = protoTypes
	for i, p := range protoTypes {
		if p == o.Proto || (o.Proto == "sftp" && p == "ssh") {
			pr.sel = i
		}
	}
	add("name", "Name", fText, o.Name, "my-server")
	add("group", "Group", fText, o.Group, "production")
	add("host", "Host", fText, o.Host, "1.2.3.4 / example.com / user@host")
	add("port", "Port", fText, itoa(o.Port), "22")
	add("user", "User", fText, o.User, "root (empty = ask)")
	add("password", "Password", fSecret, "", secretPH(o.Password))
	add("keyfile", "Private Key", fText, o.KeyFile, `~\.ssh\id_ed25519 or key.ppk`)
	add("keypass", "Key Passphrase", fSecret, "", secretPH(o.KeyPass))
	add("agent", "SSH Agent", fToggle, "", "").on = o.UseAgent
	pt := add("ptype", "Proxy", fSelect, "", "")
	pt.opts = proxyTypes
	for i, p := range proxyTypes {
		if p == o.ProxyType || (o.ProxyType == "" && p == "default") {
			pt.sel = i
		}
	}
	add("phost", "Proxy Host", fText, o.ProxyHost, "127.0.0.1")
	add("pport", "Proxy Port", fText, itoa(o.ProxyPort), "1080")
	add("puser", "Proxy User", fText, o.ProxyUser, "optional")
	add("ppass", "Proxy Pass", fSecret, "", secretPH(o.ProxyPass))
	f.fields[0].in.Focus()
	return f
}

func (f *form) get(key string) *field {
	for _, fl := range f.fields {
		if fl.key == key {
			return fl
		}
	}
	return nil
}

func (f *form) val(key string) string { return strings.TrimSpace(f.get(key).in.Value()) }

func (f *form) move(d int) {
	f.fields[f.focus].in.Blur()
	f.focus = (f.focus + d + len(f.fields)) % len(f.fields)
	f.fields[f.focus].in.Focus()
}

func (f *form) apply() (Session, error) {
	s := f.orig
	if s.ID == "" {
		s.ID, s.Source = newID(), "manual"
	}
	s.Proto = protoTypes[f.get("proto").sel]
	if s.Proto == "ssh" {
		s.Proto = ""
	}
	s.Name, s.Group, s.Host, s.User = f.val("name"), f.val("group"), f.val("host"), f.val("user")
	s.Port = 0
	if v := f.val("port"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil || p < 1 || p > 65535 {
			return s, fmt.Errorf("invalid port")
		}
		s.Port = p
	}
	if v := f.get("password").in.Value(); v != "" {
		s.Password = encryptSecret(v)
	}
	s.KeyFile = strings.Trim(f.val("keyfile"), `"`)
	if v := f.get("keypass").in.Value(); v != "" {
		s.KeyPass = encryptSecret(v)
	}
	s.UseAgent = f.get("agent").on
	s.ProxyType = proxyTypes[f.get("ptype").sel]
	if s.ProxyType == "default" {
		s.ProxyType = "" // follow Settings → Proxy
	}
	s.ProxyHost, s.ProxyUser = f.val("phost"), f.val("puser")
	s.ProxyPort, _ = strconv.Atoi(f.val("pport"))
	if v := f.get("ppass").in.Value(); v != "" {
		s.ProxyPass = encryptSecret(v)
	}
	return s, finishSession(&s)
}

// finishSession fills the defaults and checks a session; the TUI form and the GUI share it.
func finishSession(s *Session) error {
	if i := strings.LastIndex(s.Host, "@"); i >= 0 {
		if s.User == "" {
			s.User = s.Host[:i]
		}
		s.Host = s.Host[i+1:]
	}
	if s.Host == "" {
		return fmt.Errorf("host is required")
	}
	if s.Port < 0 || s.Port > 65535 {
		return fmt.Errorf("invalid port")
	}
	if s.Port == 0 {
		s.Port = 22
		if s.Proto == "ftp" || s.Proto == "ftps" {
			s.Port = 21
		}
	}
	if (s.ProxyType == "socks4" || s.ProxyType == "socks5" || s.ProxyType == "http") && (s.ProxyHost == "" || s.ProxyPort == 0) {
		return fmt.Errorf("proxy host and port are required for %s", s.ProxyType)
	}
	if s.Name == "" {
		s.Name = s.Host
	}
	return nil
}

func (m *model) saveForm() (tea.Model, tea.Cmd) {
	s, err := m.form.apply()
	if err != nil {
		m.form.err = err.Error()
		return m, nil
	}
	m.st.Upsert(s)
	m.mode, m.form = modeList, nil
	m.persist("saved " + s.Name)
	m.selectID(s.ID)
	return m, nil
}

func (m *model) updateForm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	f := m.form
	switch msg.String() {
	case "esc":
		m.mode, m.form = modeList, nil
		return m, nil
	case "ctrl+s":
		return m.saveForm()
	case "tab", "down":
		f.move(1)
		return m, nil
	case "shift+tab", "up":
		f.move(-1)
		return m, nil
	case "enter":
		if f.focus == len(f.fields)-1 {
			return m.saveForm()
		}
		f.move(1)
		return m, nil
	}
	cur := f.fields[f.focus]
	switch cur.kind {
	case fSelect:
		switch msg.String() {
		case "left", "h":
			cur.sel = (cur.sel - 1 + len(cur.opts)) % len(cur.opts)
		case "right", "l", " ":
			cur.sel = (cur.sel + 1) % len(cur.opts)
		}
	case fToggle:
		switch msg.String() {
		case " ", "left", "right", "h", "l":
			cur.on = !cur.on
		}
	default:
		var cmd tea.Cmd
		cur.in, cmd = cur.in.Update(msg)
		f.err = ""
		return m, cmd
	}
	return m, nil
}

// ───────────── importer ─────────────

type importer struct {
	cur       int
	path      textinput.Model
	pathFocus bool
}

func newImporter() *importer {
	return &importer{path: newInput(`optional: custom file or folder path`)}
}

func (m *model) updateImport(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	im := m.imp
	if im.pathFocus {
		switch msg.String() {
		case "esc", "tab", "shift+tab":
			im.pathFocus = false
			im.path.Blur()
			return m, nil
		case "enter":
			return m.runImport()
		}
		var cmd tea.Cmd
		im.path, cmd = im.path.Update(msg)
		return m, cmd
	}
	switch msg.String() {
	case "esc", "q":
		m.mode = modeList
	case "up", "k":
		im.cur = (im.cur - 1 + len(importSources)) % len(importSources)
	case "down", "j":
		im.cur = (im.cur + 1) % len(importSources)
	case "tab", "p":
		im.pathFocus = true
		return m, im.path.Focus()
	case "enter":
		return m.runImport()
	}
	return m, nil
}

func (m *model) runImport() (tea.Model, tea.Cmd) {
	src := importSources[m.imp.cur]
	list, err := src.Run(strings.Trim(strings.TrimSpace(m.imp.path.Value()), `"`))
	m.mode = modeList
	if err != nil {
		m.setStatus(false, src.Name+": "+err.Error())
		return m, nil
	}
	added := m.st.Merge(list)
	m.persist(fmt.Sprintf("%s: found %d · imported %d new", src.Name, len(list), added))
	return m, nil
}

// ───────────── views ─────────────

func (m *model) View() string {
	m.btns = m.btns[:0]
	if m.locked {
		return m.viewLocked()
	}
	header := m.viewHeader()
	bodyH := max(6, m.h-m.hdrH-2) // the footer is always the last two rows
	var body string
	switch m.mode {
	case modeForm:
		body = m.viewForm(bodyH)
	case modeImport:
		body = m.viewImport(bodyH)
	case modeConfirm:
		body = m.viewConfirm(bodyH)
	case modeSettings:
		body = m.viewSettings(bodyH)
	case modeTheme:
		body = m.viewTheme(bodyH)
	case modeFont:
		body = m.viewFont(bodyH)
	case modeFiles:
		body = m.viewFiles(bodyH)
	case modeHelp:
		body = m.viewHelp(bodyH)
	default:
		body = m.viewMain(bodyH)
	}
	body = fitHeight(body, bodyH) // whatever a screen returns, the footer stays put
	if m.animOn() {
		body = cascade(body, m.trAge, trFrames, cBG, cDim)
	}
	m.footY = m.hdrH + bodyH + 1 // row of the key buttons
	footer := m.viewFooter()
	return lipgloss.NewStyle().MaxWidth(m.w).MaxHeight(m.h).
		Render(lipgloss.JoinVertical(lipgloss.Left, header, body, footer))
}

// viewHeader renders at most once per frame (View, hit-testing and layout all call it).
func (m *model) viewHeader() string {
	key := fmt.Sprintf("%d|%d|%s|%s|%s", m.frame, m.w, m.set.MgrLayout, cViolet, cPink)
	if m.hdrKey == key && m.hdr != "" {
		return m.hdr
	}
	m.hdr = m.renderHeader()
	m.hdrKey = key
	m.hdrH = lipgloss.Height(m.hdr)
	return m.hdr
}

func (m *model) renderHeader() string {
	reveal := func(row int) int {
		if m.frame >= animIntro {
			return 1 << 30
		}
		return m.frame*2/3 - row*2
	}
	div := gradientLit(strings.Repeat("━", max(1, m.w)), -m.shift, false, m.litFn(m.w, 0), 1<<30, cViolet, cPink, cCyan, cViolet)
	chips, lockOff := m.headerChips()
	// start-up: the tagline and the status chips fade in after the logo has been drawn
	fade := func(f float64, s string) string {
		if f >= 1 || !m.animOn() {
			return s
		}
		return lipgloss.NewStyle().Foreground(lipgloss.Color(mixHex(cBG, cDim, f))).Render(stripANSI(s))
	}
	introIn := func(from, to int) float64 { return smooth(float64(m.frame-from) / float64(to-from)) }
	switch m.set.MgrLayout {
	case "minimal":
		return div
	case "compact":
		pre := " " + "HeroSSH" + "  v" + version + "  ·  " + icon(osIcon) + " " + runtime.GOOS + "  ·  "
		t := " " + gradientLit("HeroSSH", m.shift, true, m.litFn(7, 0), reveal(0), cPink, cViolet, cCyan) +
			fg(cDim).Render("  v"+version+"  ·  "+icon(osIcon)+" "+runtime.GOOS+"  ·  ") + chips
		m.lockY, m.lockX0 = 0, runewidth.StringWidth(pre)+lockOff
		m.lockX1 = m.lockX0 + lipgloss.Width(m.lockChip())
		return lipgloss.JoinVertical(lipgloss.Left, lipgloss.NewStyle().MaxWidth(max(1, m.w)).Render(t), div)
	}
	var ls []string
	for i, l := range logo {
		ls = append(ls, gradientLit(l, m.shift+float64(i)*0.06, true, m.logoLit(runewidth.StringWidth(l), i), reveal(i), cPink, cViolet, cCyan))
	}
	bolt := fg(cDim).Render(icon("bolt"))
	if m.fxActive() { // the bolt flashes while an effect runs
		bolt = fg("#ffffff").Bold(true).Render(icon("bolt"))
	}
	tag := lipgloss.JoinVertical(lipgloss.Left,
		fade(introIn(34, 58), fg(cText).Bold(true).Render("SSH Manager")+fg(cDim).Render("  v"+version+"  ·  "+icon(osIcon)+" "+runtime.GOOS)),
		fade(introIn(52, 80), bolt+" "+chips))
	m.lockY = 2 // blank row, then the logo's second row
	m.lockX0 = 2 + runewidth.StringWidth(logo[0]) + 4 + 2 + lockOff
	m.lockX1 = m.lockX0 + lipgloss.Width(m.lockChip())
	top := lipgloss.NewStyle().PaddingLeft(2).Render(
		lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.JoinVertical(lipgloss.Left, ls...), "    ", tag))
	return lipgloss.JoinVertical(lipgloss.Left, "", top, div)
}

// updateChip: "up to date" / "update available" from the background GitHub check.
func (m *model) updateChip() string {
	switch m.updState {
	case updCurrent:
		return fg(cGreen).Render(icon("check") + " up to date")
	case updAvailable:
		return fg(cYellow).Bold(true).Render(icon("import")+" update available") + fg(cDim).Render(" · run: herossh update")
	case updUnknown:
		return fg(cDim).Render(icon("cross") + " update check unavailable")
	}
	return fg(cDim).Render(icon("clock") + " checking for updates…")
}

// lockChip: clickable when the data is encrypted.
func (m *model) lockChip() string {
	if m.st != nil && m.st.Encrypted() {
		return fg(cCyan).Bold(true).Render(icon("lock") + " Click to lock")
	}
	return fg(cDim).Render(icon("unlock") + " not encrypted")
}

// headerChips: the status line next to the logo and the x offset of the lock chip inside it.
func (m *model) headerChips() (string, int) {
	u := m.updateChip()
	return u + fg(cDim).Render("   ·   ") + m.lockChip(), lipgloss.Width(u) + 7
}

// ───────────── lock screen ─────────────

// lock wipes the sessions from memory and asks for the master password again.
func (m *model) lock() {
	if !m.st.Encrypted() {
		return
	}
	m.st.Sessions, m.st.key, m.st.salt = nil, nil, nil
	_ = os.Unsetenv(vaultEnv) // child windows must not inherit the key either
	m.view, m.cursor = nil, 0
	m.search.SetValue("")
	m.lockIn = textinput.New()
	m.lockIn.Prompt = ""
	m.lockIn.EchoMode, m.lockIn.EchoCharacter = textinput.EchoPassword, '•'
	m.lockIn.CharLimit = 256
	m.lockIn.Focus()
	m.lockErr, m.locked = "", true
}

func (m *model) updateLocked(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "enter" {
		pass := m.lockIn.Value()
		data, err := os.ReadFile(m.st.path)
		if err != nil || !isVault(data) {
			m.lockErr = "cannot read the data file"
			return m, nil
		}
		k := deriveKey(pass, vaultSalt(data))
		if _, err := vaultOpen(k, data); err != nil {
			m.lockIn.SetValue("")
			m.lockErr = errWrongPass.Error()
			return m, nil
		}
		_ = os.Setenv(vaultEnv, hex.EncodeToString(k))
		st, err := LoadStore()
		if err != nil {
			m.lockErr = err.Error()
			return m, nil
		}
		*m.st = *st
		m.locked, m.lockErr = false, ""
		m.lockIn.SetValue("")
		m.refilter()
		m.setStatus(true, "unlocked")
		return m, nil
	}
	var cmd tea.Cmd
	m.lockIn, cmd = m.lockIn.Update(msg)
	return m, cmd
}

func (m *model) viewLocked() string {
	in := lipgloss.NewStyle().Width(30).Render(m.lockIn.View())
	lines := []string{
		gradient(icon("lock")+"  HeroSSH is locked", m.shift, true, cPink, cViolet, cCyan), "",
		fg(cDim).Render("master password"), fg(cText).Render("› ") + in,
	}
	if m.lockErr != "" {
		lines = append(lines, "", fg(cRed).Render(icon("cross")+" "+m.lockErr))
	}
	lines = append(lines, "", fg(cDim).Render("⏎ unlock  ·  ctrl+c quit"))
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(cViolet)).
		Padding(1, 4).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, box)
}

func panel(w, h int, border string) lipgloss.Style {
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(border)).
		Padding(0, 1).Width(max(1, w-2)).Height(max(1, h-2))
}

func (m *model) viewMain(h int) string {
	leftW := max(36, m.w*47/100)
	rightW := m.w - leftW
	if rightW < 30 {
		return m.viewList(m.w, h)
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, m.viewList(leftW, h), m.viewDetail(rightW, h))
}

func (m *model) viewList(w, h int) string {
	inner := w - 4
	lines := []string{
		fg(cPink).Bold(true).Render(icon("server")+"  SESSIONS") +
			fg(cDim).Render(fmt.Sprintf("   %d/%d", len(m.view), len(m.st.Sessions))),
	}
	if m.mode == modeSearch || m.search.Value() != "" {
		m.search.Width = max(5, inner-3)
		lines = append(lines, fg(cCyan).Render(icon("search")+" ")+m.search.View())
	} else {
		lines = append(lines, fg(cDim).Render(icon("search")+" press / to filter"))
	}
	lines = append(lines, fg(cPanel).Render(strings.Repeat("─", max(1, inner))))

	rows := max(1, h-2-len(lines))
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+rows {
		m.offset = m.cursor - rows + 1
	}
	if len(m.view) == 0 {
		lines = append(lines, "", fg(cDim).Render("  nothing here yet"),
			fg(cDim).Render("  ")+chip(cViolet, "#fff", "a")+fg(cDim).Render(" add   ")+chip(cViolet, "#fff", "i")+fg(cDim).Render(" import"))
	}
	for i := m.offset; i < len(m.view) && i < m.offset+rows; i++ {
		hov := (m.mode == modeList || m.mode == modeSearch) && m.mx < w && m.my == lipgloss.Height(m.viewHeader())+4+i-m.offset
		lines = append(lines, m.renderRow(m.st.Sessions[m.view[i]], i == m.cursor, hov, m.trl.val(i), inner))
	}
	border := cPanel
	if m.mode == modeList || m.mode == modeSearch {
		border = cViolet
	}
	return panel(w, h, border).Render(strings.Join(lines, "\n"))
}

func (m *model) renderRow(s Session, sel, hov bool, fade float64, w int) string {
	st := func(c string) lipgloss.Style {
		x := fg(c)
		if sel {
			x = x.Background(lipgloss.Color(mixHex(cBG, cSelBg, m.trl.grown()))).Bold(true)
		} else if hov {
			x = x.Background(lipgloss.Color(mixHex(cBG, cSelBg, 0.6)))
		} else if fade > 0.02 { // the highlight is still fading out of this row
			x = x.Background(lipgloss.Color(mixHex(cBG, cSelBg, 0.75*fade)))
		}
		return x
	}
	auth := icon("lock")
	if s.KeyFile != "" || s.UseAgent {
		auth = icon("key")
	}
	if s.ProxyType != "" && s.ProxyType != "none" || s.ProxyType == "" && m.gProxyOn() {
		auth = icon("shield")
	}
	addr := s.Host
	if s.User != "" {
		addr = s.User + "@" + s.Host
	}
	nameW := max(8, w*45/100)
	addrW := max(4, w-nameW-7)
	name := runewidth.FillRight(runewidth.Truncate(s.Name, nameW, "…"), nameW)
	addr = runewidth.FillRight(runewidth.Truncate(addr, addrW, "…"), addrW)

	prefix, ic, nameC := st(cDim).Render("  "), st(cViolet).Render(icon("server")+" "), st(cText)
	if hov && !sel {
		prefix = st(cCyan).Render("› ")
	}
	if sel {
		prefix, ic = st(cPink).Render("▌ "), st(cPink).Render(icon("server")+" ")
		nameC = st(cText)
	}
	return prefix + ic + nameC.Render(name) + st(cDim).Render(" "+auth+" ") + st(cCyan).Render(addr)
}

func (m *model) gProxyOn() bool { return m.set.GProxyType != "" }

func (m *model) proxyDesc(s *Session) string {
	switch s.ProxyType {
	case "":
		if g := globalProxy(m.set); g.Type != "" {
			return "default → " + g.String()
		}
		return "direct"
	case "none":
		return "direct"
	case "system":
		return "system → " + m.sysProxy.String()
	}
	d := s.ProxyType + "://" + s.ProxyHost + ":" + strconv.Itoa(s.ProxyPort)
	if s.ProxyUser != "" {
		d += "  (auth)"
	}
	return d
}

func authDesc(s *Session) string {
	var p []string
	if s.KeyFile != "" {
		p = append(p, "key "+filepath.Base(s.KeyFile))
	}
	if s.UseAgent {
		p = append(p, "agent")
	}
	if s.Password != "" {
		p = append(p, "password ✓")
	} else {
		p = append(p, "password (prompt)")
	}
	return strings.Join(p, " · ")
}

func (m *model) viewDetail(w, h int) string {
	s := m.selected()
	inner := w - 4
	if s == nil {
		return panel(w, h, cPanel).Render(lipgloss.Place(inner, h-2, lipgloss.Center, lipgloss.Center,
			fg(cDim).Render("no session selected")))
	}
	port := s.Port
	if port == 0 {
		port = 22
	}
	kv := func(ic, k, v, c string) string {
		return fg(cViolet).Render(icon(ic)) + "  " + fg(cDim).Render(runewidth.FillRight(k, 9)) +
			fg(c).Render(runewidth.Truncate(v, max(4, inner-13), "…"))
	}
	user := s.User
	if user == "" {
		user = "(ask on connect)"
	}
	group := s.Group
	if group == "" {
		group = "—"
	}
	cmd := fmt.Sprintf("ssh -p %d %s", port, s.Host)
	if s.User != "" {
		cmd = fmt.Sprintf("ssh -p %d %s@%s", port, s.User, s.Host)
	}
	const connectRow = 11 // index of the CONNECT chip in lines (below)
	lines := []string{
		gradient(runewidth.Truncate(s.Name, inner, "…"), m.shift, true, cCyan, cViolet, cPink),
		gradient(strings.Repeat("─", max(1, min(inner, runewidth.StringWidth(s.Name)+6))), m.shift, false, cViolet, cPink),
		"",
		kv("globe", "Host", fmt.Sprintf("%s:%d", s.Host, port), cText),
		kv("user", "User", user, cText),
		kv("key", "Auth", authDesc(s), cGreen),
		kv("shield", "Proxy", m.proxyDesc(s), cYellow),
		kv("folder", "Group", group, cText),
		kv("tag", "Source", s.Source, cDim),
		kv("clock", "Last", ago(s.LastUsed), cDim),
		"",
		m.connectChip(),
		"",
		fg(cDim).Render("opens a full truecolor terminal in this window"),
		fg(cDim).Italic(true).Render(runewidth.Truncate("$ "+cmd, inner, "…")),
	}
	// the chip is clickable: register where it was drawn (panel border + padding = 2 columns, 1 row)
	cw := lipgloss.Width(lines[connectRow])
	m.addBtn(uiBtn{x0: m.w - w + 2, x1: m.w - w + 2 + cw, y: m.hdrH + 1 + connectRow, id: "connect",
		keys: [2]tea.KeyMsg{{Type: tea.KeyEnter}, {Type: tea.KeyEnter}}})
	return panel(w, h, cPanel).Render(strings.Join(lines, "\n"))
}

// connectChip: the CONNECT button; it lights up under the pointer like the footer buttons.
func (m *model) connectChip() string {
	lit := 0.0
	if a := m.anims["connect"]; a != nil && m.animOn() {
		lit = a.lit
	} else if m.hov == "connect" {
		lit = 1
	}
	bg := mixHex(cPink, "#ffffff", 0.25*lit)
	if m.press == "connect" && m.hov == "connect" {
		bg = mixHex(cPink, "#000000", 0.35)
	}
	if a := m.anims["connect"]; a != nil && a.flash > 0 {
		bg = mixHex(bg, "#ffffff", 0.6*a.flash)
	}
	return chip(bg, cInk, icon("plug")+"  CONNECT  ⏎")
}

func (m *model) viewForm(h int) string {
	f := m.form
	title := icon("plug") + "  NEW SESSION"
	if !f.isNew {
		title = icon("server") + "  EDIT · " + f.orig.Name
	}
	inputW := max(20, min(52, m.w-34))
	section := func(t string) string {
		return fg(cViolet).Render("  ── " + t + " " + strings.Repeat("─", max(1, inputW+12-len(t))))
	}
	lines := []string{gradient(title, m.shift, true, cPink, cViolet, cCyan), ""}
	f.rows = f.rows[:0]
	var lineOf []int // index in lines of every field
	var optSpans [][][2]int
	for i, fl := range f.fields {
		switch fl.key {
		case "password":
			lines = append(lines, section("Authentication"))
		case "ptype":
			lines = append(lines, section("Proxy"))
		}
		focused := i == f.focus
		marker, lab := "  ", fg(cDim)
		if focused {
			marker, lab = fg(cPink).Render("❯ "), fg(cPink).Bold(true)
		}
		var v string
		var spans [][2]int
		switch fl.kind {
		case fSelect:
			var opts []string
			ox := 19 // marker(2) + label(15) + gap(2)
			for j, o := range fl.opts {
				spans = append(spans, [2]int{ox, ox + len(o) + 2})
				ox += len(o) + 2
				if j == fl.sel {
					opts = append(opts, chip(cPink, cInk, o))
				} else {
					opts = append(opts, fg(cDim).Padding(0, 1).Render(o))
				}
			}
			v = strings.Join(opts, "")
		case fToggle:
			v = fg(cDim).Render("○ off")
			if fl.on {
				v = fg(cGreen).Bold(true).Render("● on") + fg(cDim).Render("  ("+agentName+")")
			}
		default:
			fl.in.Width = inputW
			v = fl.in.View()
		}
		lineOf, optSpans = append(lineOf, len(lines)), append(optSpans, spans)
		lines = append(lines, marker+lab.Render(runewidth.FillLeft(fl.label, 15))+"  "+v)
	}
	if f.err != "" {
		lines = append(lines, "", fg(cRed).Bold(true).Render("  "+icon("cross")+" "+f.err))
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(cViolet)).
		Padding(0, 2).Render(strings.Join(lines, "\n"))
	// lipgloss.Place centres rounding down: same arithmetic here, so the click areas line up
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	ox, oy := (m.w-bw)/2, m.hdrH+(h-bh)/2
	for k, li := range lineOf {
		r := formRow{y: oy + 1 + li, x0: ox + 1, x1: ox + bw - 1}
		for _, sp := range optSpans[k] {
			r.opts = append(r.opts, [2]int{ox + 3 + sp[0], ox + 3 + sp[1]})
		}
		f.rows = append(f.rows, r)
	}
	return lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, box)
}

// mouseForm: click a field to focus it; click a choice to pick it; click a toggle to flip it.
func (m *model) mouseForm(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	f := m.form
	if f == nil || msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	for i, r := range f.rows {
		if msg.Y != r.y || msg.X < r.x0 || msg.X >= r.x1 {
			continue
		}
		if f.focus != i {
			f.move(i - f.focus)
		}
		fl := f.fields[i]
		switch fl.kind {
		case fSelect:
			for j, sp := range r.opts {
				if msg.X >= sp[0] && msg.X < sp[1] {
					fl.sel = j
				}
			}
		case fToggle:
			fl.on = !fl.on
		}
		return m, nil
	}
	return m, nil
}

func (m *model) viewImport(h int) string {
	im := m.imp
	lines := []string{gradient(icon("import")+"  IMPORT SESSIONS", m.shift, true, cCyan, cViolet, cPink), ""}
	for i, src := range importSources {
		if i == im.cur && !im.pathFocus {
			lines = append(lines, fg(cPink).Render("❯ ")+fg(cPink).Render(icon(src.Icon))+"  "+fg(cText).Bold(true).Render(src.Name))
		} else {
			lines = append(lines, "  "+fg(cViolet).Render(icon(src.Icon))+"  "+fg(cText).Render(src.Name))
		}
		lines = append(lines, "     "+fg(cDim).Render(src.Desc))
	}
	im.path.Width = max(20, min(60, m.w-20))
	pl := fg(cDim).Render(icon("folder") + "  path ")
	if im.pathFocus {
		pl = fg(cPink).Bold(true).Render(icon("folder") + "  path ")
	}
	lines = append(lines, "", pl+im.path.View(), "",
		fg(cDim).Render("duplicates (host+port+user) are skipped · secrets: "+secretBackend))
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(cCyan)).
		Padding(1, 3).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, box)
}

func (m *model) viewConfirm(h int) string {
	name := ""
	if s := m.selected(); s != nil {
		name = s.Name
	}
	box := lipgloss.NewStyle().Border(lipgloss.ThickBorder()).BorderForeground(lipgloss.Color(cRed)).
		Padding(1, 4).Render(
		fg(cRed).Bold(true).Render(icon("cross")+"  Delete session?") + "\n\n" +
			fg(cText).Render(name) + "\n\n" +
			chip(cRed, cInk, "y") + fg(cDim).Render(" delete    ") + chip(cPanel, cText, "n") + fg(cDim).Render(" cancel"))
	return lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, box)
}

// footerKeys: the key buttons shown for the current screen ([key, description]).
func (m *model) footerKeys() [][2]string {
	switch m.mode {
	case modeForm:
		return [][2]string{{"tab/↑↓", "field"}, {"←→", "proxy type"}, {"space", "toggle"}, {"ctrl+s", "save"}, {"esc", "cancel"}}
	case modeImport:
		return [][2]string{{"↑↓", "source"}, {"tab", "custom path"}, {"⏎", "import"}, {"esc", "back"}}
	case modeSearch:
		return [][2]string{{"type", "filter"}, {"⏎", "done"}, {"esc", "clear"}}
	case modeConfirm:
		return [][2]string{{"y", "delete"}, {"n", "cancel"}}
	case modeTheme:
		return [][2]string{{"↑↓", "preview"}, {"⏎", "apply"}, {"esc", "cancel"}}
	case modeFiles:
		return m.filesKeys()
	case modeFont:
		return [][2]string{{"↑↓", "move"}, {"⏎", "select"}, {"esc", "cancel"}}
	case modeSettings:
		return [][2]string{{"tab/1-8", "category"}, {"↑↓", "item"}, {"←→", "change"}, {"⏎", "edit / pick"}, {"esc", "save & back"}}
	case modeHelp:
		return [][2]string{{"↑↓", "scroll"}, {"esc", "close"}}
	}
	return [][2]string{{"⏎", "connect"}, {"a", "add"}, {"e", "edit"}, {"c", "clone"}, {"d", "delete"}, {"f", "files"}, {"i", "import"}, {"s", "settings"}, {"/", "search"}, {"?", "help"}, {"q", "quit"}}
}

// ───────────── mouse ─────────────

func (m *model) updateMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	m.mx, m.my = msg.X, msg.Y
	switch {
	case msg.Action == tea.MouseActionMotion:
		return m, nil // hover only: the next View() highlights what is under the mouse
	case msg.Action == tea.MouseActionRelease:
		if m.mode == modeFiles {
			if mdl, cmd, done := m.dragRelease(msg); done {
				m.press = ""
				return mdl, cmd
			}
		}
		if id := m.press; id != "" {
			m.press = ""
			if i := m.btnAt(msg.X, msg.Y); i >= 0 && m.btns[i].id == id {
				return m.fireBtn(m.btns[i], msg.X) // clicked a button: press and release on the same one
			}
		}
		return m, nil
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft:
		m.pressAt = time.Now()
		if m.locked {
			return m, nil
		}
		if m.st != nil && m.st.Encrypted() && msg.Y == m.lockY && msg.X >= m.lockX0 && msg.X < m.lockX1 {
			if m.mode != modeList {
				m.setStatus(false, "go back to the session list (esc) to lock")
				return m, nil
			}
			m.lock()
			return m, nil
		}
		if msg.Y < m.hdrH { // click on the header: flash + ripple
			m.fx, m.clickX = fxClick, msg.X
			m.frame = m.frame/animPeriod*animPeriod + animDelay
			return m, nil
		}
		if i := m.btnAt(msg.X, msg.Y); i >= 0 {
			m.press = m.btns[i].id
			return m, nil
		}
		m.press = ""
	}
	if m.mode == modeTheme || m.mode == modeSettings || m.mode == modeFont {
		return m.mouseDialog(msg)
	}
	if m.mode == modeFiles {
		return m.mouseFiles(msg)
	}
	if m.mode == modeHelp {
		return m.mouseHelp(msg)
	}
	if m.mode == modeForm {
		return m.mouseForm(msg)
	}
	if m.mode != modeList && m.mode != modeSearch {
		return m, nil
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		m.cursor = max(0, m.cursor-1)
		return m, nil
	case tea.MouseButtonWheelDown:
		m.cursor = max(0, min(len(m.view)-1, m.cursor+1))
		return m, nil
	}
	if msg.Button != tea.MouseButtonLeft || msg.Action != tea.MouseActionPress {
		return m, nil
	}
	leftW := max(36, m.w*47/100)
	if m.w-leftW < 30 {
		leftW = m.w
	}
	x0 := 0
	// list rows start after: header + panel border + title + search + separator
	first := lipgloss.Height(m.viewHeader()) + 4
	if msg.X < x0 || msg.X >= x0+leftW {
		return m, nil
	}
	if msg.Y == first-2 { // search line
		m.mode = modeSearch
		return m, m.search.Focus()
	}
	idx := m.offset + msg.Y - first
	if msg.Y < first || idx < 0 || idx >= len(m.view) {
		return m, nil
	}
	if m.mode == modeSearch {
		m.search.Blur()
		m.mode = modeList
	}
	m.cursor = idx
	if idx == m.lastIdx && time.Since(m.lastClk) < 400*time.Millisecond {
		m.lastClk = time.Time{}
		return m.connect() // double click
	}
	m.lastIdx, m.lastClk = idx, time.Now()
	return m, nil
}

// ───────────── theme picker ─────────────

func (m *model) recolor() {
	applyTheme(themeByName(m.set.Theme))
	setTermBG(cBG)
	for _, in := range []*textinput.Model{&m.search, &m.setIn} {
		styleInput(in)
	}
	if m.form != nil {
		for _, f := range m.form.fields {
			styleInput(&f.in)
		}
	}
	if m.imp != nil {
		styleInput(&m.imp.path)
	}
}

func (m *model) openThemePicker(sess bool) {
	m.themeSess = sess
	m.themeOld = m.themeName()
	m.themeCur = 0
	for i, th := range themes {
		if strings.EqualFold(th.Name, m.themeOld) {
			m.themeCur = i
		}
	}
	m.mode = modeTheme
}

func (m *model) themeName() string {
	if m.themeSess {
		return m.set.SessTheme
	}
	return m.set.Theme
}

// pickTheme previews a theme: the manager recolours live, a session theme only changes the setting
// (the preview box in the dialog shows it).
func (m *model) pickTheme(name string) {
	if m.themeSess {
		m.set.SessTheme = name
		return
	}
	m.set.Theme = name
	m.recolor()
}

func (m *model) updateTheme(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	n := len(themes)
	switch msg.String() {
	case "up", "k":
		m.themeCur = (m.themeCur + n - 1) % n
	case "down", "j":
		m.themeCur = (m.themeCur + 1) % n
	case "pgup":
		m.themeCur = max(0, m.themeCur-5)
	case "pgdown":
		m.themeCur = min(n-1, m.themeCur+5)
	case "home", "g":
		m.themeCur = 0
	case "end", "G":
		m.themeCur = n - 1
	case "enter":
		m.mode = modeSettings
		m.applySettings()
		return m, nil
	case "esc", "q":
		m.pickTheme(m.themeOld)
		m.mode = modeSettings
		return m, nil
	default:
		return m, nil
	}
	m.pickTheme(themes[m.themeCur].Name)
	return m, nil
}

func (m *model) viewTheme(h int) string {
	rows := max(5, min(len(themes), h-8))
	start := max(0, min(m.themeCur-rows/2, len(themes)-rows))
	var left []string
	left = append(left, gradient(icon("tag")+"  "+map[bool]string{true: "SESSION THEMES", false: "THEMES"}[m.themeSess], m.shift, true, cPink, cViolet, cCyan), "")
	for i := start; i < start+rows && i < len(themes); i++ {
		th := themes[i]
		sw := ""
		for _, c := range []string{th.A1, th.A2, th.A3, th.Green, th.Yellow, th.Red} {
			sw += lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Render("██") + "  "
		}
		name := runewidth.FillRight(th.Name, 20)
		if i != m.themeCur && i == m.hit.row(m.mx, m.my) {
			left = append(left, fg(cCyan).Render("› ")+fg(cText).Render(name)+"  "+sw)
			continue
		}
		if i == m.themeCur {
			left = append(left, fg(cPink).Render("❯ ")+fg(cText).Render(name)+"  "+sw)
		} else {
			left = append(left, "  "+fg(cDim).Render(name)+"  "+sw)
		}
	}
	left = append(left, "", fg(cDim).Render(fmt.Sprintf("  %d/%d", m.themeCur+1, len(themes))))
	cur := themes[m.themeCur]
	line := func(c, s string) string {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Background(lipgloss.Color(cur.BG)).Render(s)
	}
	pv := []string{
		line(cur.FG, " user@hero:~$ ") + line(cur.A1, "ssh ") + line(cur.A3, "prod-01 "),
		line(cur.Green, " ✓ connected") + line(cur.FG, " · uptime 42d "),
		line(cur.Yellow, " ! 3 updates available ") + line(cur.FG, "  "),
		line(cur.Red, " ✗ failed: auth denied ") + line(cur.FG, "   "),
		line(cur.A2, " ls -la ") + lipgloss.NewStyle().Background(lipgloss.Color(cur.Selection)).Foreground(lipgloss.Color(cur.FG)).Render(" selected ") + line(cur.Cursor, " █ "),
	}
	preview := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(cPanel)).
		Background(lipgloss.Color(cur.BG)).Padding(1, 1).Render(strings.Join(pv, "\n"))
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(cViolet)).Padding(1, 3).
		Render(lipgloss.JoinHorizontal(lipgloss.Top, strings.Join(left, "\n"), "    ", preview))
	ox, oy := m.placeOrigin(box, h)
	m.hit = hitBox{x0: ox + 1, x1: ox + lipgloss.Width(box) - 1, y0: oy + 4, first: start, n: min(rows, len(themes)-start)}
	return lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, box)
}

// hitBox records where a centered dialog's clickable rows were drawn (absolute screen coords).
type hitBox struct {
	x0, x1, y0 int // column range and first row's Y
	first, n   int // index of first visible row, number of visible rows
}

func (m *model) placeOrigin(box string, h int) (int, int) {
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	ox := int(math.Round(float64(max(0, m.w-bw)) * 0.5))
	oy := int(math.Round(float64(max(0, h-bh)) * 0.5))
	return ox, lipgloss.Height(m.viewHeader()) + oy
}

func (h hitBox) row(x, y int) int {
	if x < h.x0 || x >= h.x1 || y < h.y0 || y >= h.y0+h.n {
		return -1
	}
	return h.first + y - h.y0
}

func (m *model) mouseDialog(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	key := func(s string) (tea.Model, tea.Cmd) {
		k := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
		switch s {
		case "enter":
			k = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			k = tea.KeyMsg{Type: tea.KeyEsc}
		case "up":
			k = tea.KeyMsg{Type: tea.KeyUp}
		case "down":
			k = tea.KeyMsg{Type: tea.KeyDown}
		case "left":
			k = tea.KeyMsg{Type: tea.KeyLeft}
		case "right":
			k = tea.KeyMsg{Type: tea.KeyRight}
		}
		switch m.mode {
		case modeTheme:
			return m.updateTheme(k)
		case modeFont:
			return m.updateFont(k)
		}
		return m.updateSettings(k)
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		return key("up")
	case tea.MouseButtonWheelDown:
		return key("down")
	}
	if msg.Action != tea.MouseActionPress || (msg.Button != tea.MouseButtonLeft && msg.Button != tea.MouseButtonRight) {
		return m, nil
	}
	if m.mode == modeSettings && !m.setEdit && msg.Y == m.tabY {
		for i, r := range m.tabX {
			if msg.X >= m.tabOX+r[0] && msg.X < m.tabOX+r[1] {
				m.setCat, m.setSel = i, 0
				return m, nil
			}
		}
	}
	i := m.hit.row(msg.X, msg.Y)
	if i < 0 {
		if m.mode == modeTheme || m.mode == modeFont {
			return key("esc") // click outside the rows = cancel
		}
		return m, nil
	}
	if m.mode == modeFont {
		if i == m.fontCur {
			return key("enter")
		}
		m.fontCur = i
		return m, nil
	}
	if m.mode == modeTheme {
		if i == m.themeCur {
			return key("enter")
		}
		m.themeCur = i
		m.pickTheme(themes[i].Name)
		return m, nil
	}
	if m.setEdit {
		return m, nil
	}
	m.setSel = i
	if strings.HasPrefix(m.curItem().id, "cl:") {
		return m, nil // changelog rows: click just selects
	}
	if msg.Button == tea.MouseButtonRight {
		return key("left")
	}
	return key("enter")
}

// setTermTitle sets the console/terminal window title (OSC 0).
func setTermTitle(s string) { os.Stdout.WriteString("\x1b]0;" + s + "\x07") }
