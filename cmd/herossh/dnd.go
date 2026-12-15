package main

import (
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
)

// Dropping files onto the manager.
//
// A terminal cannot receive a real OS drop: when you drag files from Explorer, WinRAR or 7-Zip onto
// the window, the terminal types their paths for you. Where bracketed paste works that arrives as
// one paste (tea.KeyMsg.Paste); on the Windows console it arrives as a burst of single key
// presses. inputFilter holds back a burst that starts like an absolute path for a few
// milliseconds: if it turns out to be a path (or several), it becomes a dropMsg; otherwise the keys
// are replayed untouched, in order.

// dropMsg: existing files/folders that were dropped onto the window.
type dropMsg struct{ paths []string }

// keysMsg: keys the input filter held back and now replays in order.
type keysMsg []tea.KeyMsg

const (
	holdGap    = 30 * time.Millisecond  // a gap this long ends a burst
	passWindow = 250 * time.Millisecond // right after a replay, keys go straight through (key repeat)
)

// ───────────── parsing dropped text ─────────────

func parseDropped(text string) []string { return parseDroppedOS(text, runtime.GOOS == "windows") }

// splitDropTokens splits pasted text into path candidates: "quoted", 'quoted' or bare words
// (with \-escapes on POSIX shells).
func splitDropTokens(text string, windows bool) []string {
	var toks []string
	rs := []rune(text)
	for i := 0; i < len(rs); {
		r := rs[i]
		switch {
		case unicode.IsSpace(r):
			i++
		case r == '"' || r == '\'':
			j := i + 1
			for j < len(rs) && rs[j] != r {
				j++
			}
			toks = append(toks, string(rs[i+1:j]))
			i = j + 1
		default:
			var sb strings.Builder
			for i < len(rs) && !unicode.IsSpace(rs[i]) {
				if !windows && rs[i] == '\\' && i+1 < len(rs) {
					i++
				}
				sb.WriteRune(rs[i])
				i++
			}
			toks = append(toks, sb.String())
		}
	}
	return toks
}

// fromFileURL turns file:///C:/a%20b.txt (what some terminals and file managers paste) into a path.
func fromFileURL(s string, windows bool) (string, bool) {
	if !strings.HasPrefix(strings.ToLower(s), "file://") {
		return s, false
	}
	u, err := url.Parse(s)
	if err != nil {
		return s, false
	}
	p := u.Path
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") { // file://server/share/x
		if !windows {
			return s, false
		}
		return `\\` + u.Host + strings.ReplaceAll(p, "/", `\`), true
	}
	if windows {
		if len(p) >= 3 && p[0] == '/' && p[2] == ':' {
			p = p[1:]
		}
		p = strings.ReplaceAll(p, "/", `\`)
	}
	return p, true
}

// parseDroppedOS returns the existing absolute files/folders named in text.
func parseDroppedOS(text string, windows bool) []string {
	text = strings.ReplaceAll(text, "\x00", "")
	toks := splitDropTokens(text, windows)
	var out []string
	seen := map[string]bool{}
	for i := 0; i < len(toks); {
		matched := 0
		for j := i; j < len(toks) && j < i+12; j++ { // unquoted paths may contain spaces
			cand := strings.Join(toks[i:j+1], " ")
			if p, ok := fromFileURL(cand, windows); ok {
				cand = p
			}
			if !filepath.IsAbs(cand) {
				continue
			}
			if _, err := os.Stat(cand); err == nil {
				cand = filepath.Clean(cand)
				if !seen[cand] {
					seen[cand] = true
					out = append(out, cand)
				}
				matched = j - i + 1
				break
			}
		}
		if matched == 0 {
			matched = 1
		}
		i += matched
	}
	return out
}

// pathLike: 1 = text starts like an absolute path, 0 = it does not, -1 = cannot tell yet.
func pathLike(s string) int {
	s = strings.TrimLeft(s, `"'`)
	r := []rune(s)
	if len(r) == 0 {
		return -1
	}
	switch {
	case r[0] == '/':
		if len(r) < 2 {
			return -1
		}
		if r[1] == ' ' {
			return 0
		}
		return 1
	case r[0] == '~' || r[0] == '\\':
		if len(r) < 2 {
			return -1
		}
		if (r[0] == '~' && r[1] == '/') || (r[0] == '\\' && r[1] == '\\') {
			return 1
		}
		return 0
	case r[0] < 128 && unicode.IsLetter(r[0]):
		lower := strings.ToLower(s)
		if strings.HasPrefix(lower, "file://") {
			return 1
		}
		if len(r) >= 2 && r[1] == ':' {
			if len(r) < 3 {
				return -1
			}
			if r[2] == '\\' || r[2] == '/' {
				return 1
			}
			return 0
		}
		if strings.HasPrefix("file://", lower) {
			return -1 // "f", "fi", "fil" ...
		}
		if len(r) == 1 {
			return -1
		}
	}
	return 0
}

// heldText: the text a run of held keys would have typed (ok=false if it holds a real shortcut).
func heldText(keys []tea.KeyMsg) (string, bool) {
	var sb strings.Builder
	for _, k := range keys {
		if k.Alt || k.Paste {
			return "", false
		}
		switch k.Type {
		case tea.KeyRunes:
			sb.WriteString(string(k.Runes))
		case tea.KeySpace:
			sb.WriteRune(' ')
		case tea.KeyEnter:
			sb.WriteRune('\n')
		default:
			return "", false
		}
	}
	return sb.String(), true
}

func dropFromKeys(keys []tea.KeyMsg) []string {
	s, ok := heldText(keys)
	if !ok || pathLike(s) != 1 {
		return nil
	}
	return parseDropped(s)
}

// ───────────── input filter ─────────────

// hoverPos holds the latest pointer position. Motion events arrive hundreds of times a second;
// instead of a full Update+View for each, the filter records the position here and drops the
// event; the animation tick picks it up.
var (
	hoverPos   atomic.Uint64
	freeMotion atomic.Int64 // UnixNano of the last motion event with no button held
)

type inputFilter struct {
	mu   sync.Mutex
	held []tea.KeyMsg
	t    *time.Timer
	busy bool
	pass time.Time
	send func(tea.Msg) // tea.Program.Send
}

func (f *inputFilter) filter(mod tea.Model, msg tea.Msg) tea.Msg {
	switch mm := msg.(type) {
	case tea.MouseMsg:
		if mm.Action == tea.MouseActionMotion {
			hoverPos.Store(uint64(uint32(mm.X))<<32 | uint64(uint32(mm.Y)))
			if mm.Button == tea.MouseButtonNone {
				freeMotion.Store(time.Now().UnixNano())
			}
			return nil
		}
	case tea.KeyMsg:
		return f.key(mod, mm)
	}
	return msg
}

// candidate: a key that may be the first character of a pasted path.
func candidate(k tea.KeyMsg) bool {
	if k.Alt || k.Paste || k.Type != tea.KeyRunes || len(k.Runes) == 0 {
		return false
	}
	r := k.Runes[0]
	return r == '"' || r == '\'' || r == '/' || r == '\\' || r == '~' || (r < 128 && unicode.IsLetter(r))
}

func (f *inputFilter) key(mod tea.Model, k tea.KeyMsg) tea.Msg {
	if k.Paste {
		return k // real bracketed paste: Update decides
	}
	m, _ := mod.(*model)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.held) == 0 {
		if m == nil || !m.armedNow() || !candidate(k) || time.Now().Before(f.pass) {
			return k
		}
		if len(k.Runes) >= 3 { // a whole chunk at once (Unix terminals without bracketed paste)
			if s := string(k.Runes); pathLike(s) != 1 {
				return k
			}
		}
	}
	f.held = append(f.held, k)
	s, ok := heldText(f.held)
	if !ok || pathLike(s) == 0 {
		go f.fire() // not a path after all: replay everything now, in order
		return nil
	}
	f.arm()
	return nil
}

func (f *inputFilter) arm() { // f.mu held
	if f.t == nil {
		f.t = time.AfterFunc(holdGap, f.fire)
		return
	}
	f.t.Reset(holdGap)
}

// fire hands the held keys to the event loop: as a drop if they spell paths, else replayed.
// Keys that arrive meanwhile queue up behind them, so nothing is ever reordered.
func (f *inputFilter) fire() {
	f.mu.Lock()
	if f.busy || len(f.held) == 0 {
		f.mu.Unlock()
		return
	}
	f.busy = true
	snap := append([]tea.KeyMsg(nil), f.held...)
	f.mu.Unlock()

	var msg tea.Msg = keysMsg(snap)
	if paths := dropFromKeys(snap); len(paths) > 0 {
		msg = dropMsg{paths}
	}
	if f.send != nil {
		f.send(msg) // blocks until the event loop takes it: never call from the loop itself
	}

	f.mu.Lock()
	f.busy = false
	f.held = f.held[len(snap):]
	if len(f.held) == 0 {
		f.held = nil
		f.pass = time.Now().Add(passWindow)
	} else {
		f.arm()
	}
	f.mu.Unlock()
}

// armedNow is what the input goroutine asks: the value the event loop published after its last
// Update (reading the model's own fields from here would be a data race).
func (m *model) armedNow() bool {
	switch m.armed.Load() {
	case 1:
		return true
	case 2:
		return false
	}
	return m.dropArmed() // never updated (tests)
}

// dropArmed: is a drop meaningful right now? (not while typing into a text field)
func (m *model) dropArmed() bool {
	switch m.mode {
	case modeList:
		return true
	case modeFiles:
		return m.fm != nil && m.fm.prompt == ""
	}
	return false
}

// ───────────── keep dropped files alive ─────────────

// WinRAR and 7-Zip hand out temp files and may delete them as soon as the drop ends. Holding every
// dropped file open (Windows refuses to delete an open file) keeps them until the upload reads them.
type pinSet struct {
	mu sync.Mutex
	f  map[string]*os.File
}

const maxPins = 400

func pinPaths(paths []string) *pinSet {
	p := &pinSet{f: map[string]*os.File{}}
	for _, root := range paths {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() || len(p.f) >= maxPins {
				return nil
			}
			if f, err := os.Open(path); err == nil {
				p.f[path] = f
			}
			return nil
		})
	}
	return p
}

func (p *pinSet) take(name string) *os.File {
	p.mu.Lock()
	defer p.mu.Unlock()
	f := p.f[name]
	delete(p.f, name)
	return f
}

// release closes whatever was not used (after an error or a cancel).
func (p *pinSet) release() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, f := range p.f {
		f.Close()
		delete(p.f, k)
	}
}

// pinFS is the local file system, reading dropped files through their pinned handles.
type pinFS struct {
	localFS
	pins *pinSet
}

func (p pinFS) Open(name string) (io.ReadCloser, int64, error) {
	if f := p.pins.take(name); f != nil {
		st, err := f.Stat()
		if err != nil {
			f.Close()
			return nil, 0, err
		}
		return f, st.Size(), nil
	}
	return p.localFS.Open(name)
}
