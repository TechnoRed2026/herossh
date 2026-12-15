package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

// archState describes a pane that is looking inside an archive; leaving it restores prev*.
type archState struct {
	name     string // archive file name
	root     string // top folder inside the archive's file system
	tmp      string // temp dir to delete when leaving ("" = none)
	prevFS   FS
	prevCwd  string
	prevHist []string
	prevHpos int
}

// pane = one side of the dual-pane file manager.
type pane struct {
	fs      FS
	cwd     string
	ents    []FileEntry
	cur     int
	off     int
	sel     map[string]bool
	loading bool
	err     string
	gen     int // bumped by every listing request: answers to older requests are ignored
	hist    []string
	hpos    int
	arch    *archState
}

type dragState struct {
	from   int
	idx    int
	x, y   int
	active bool
	over   int // pane under the pointer, -1 = none
	ents   []FileEntry
}

// dropJob is a set of files dropped onto the window from outside (Explorer, WinRAR, ...).
type dropJob struct {
	paths []string
	pins  *pinSet // handles that keep the files from being deleted before the upload reads them
}

type fileMgr struct {
	sess      Session
	pn        [2]*pane // 0 = local, 1 = remote
	act       int
	status    string
	promptAt  time.Time // when a yes/no question was asked
	prompt    string    // "", "mkdir", "rename", "delete", "overwrite", "goto", "find", "drop"
	pin       textinput.Model
	pending   []xfer // queued after overwrite confirm
	pendVerb  string
	pendDrop  *dropJob // pins to release when the transfer ends or is cancelled
	st        *progressState
	cancel    chan struct{}
	busy      bool
	started   time.Time
	hit       [2]struct{ x0, x1, y0, rows int }
	cancelled bool
	ready     bool     // the remote listing has arrived once
	queued    *dropJob // dropped on the session list: asks to upload once connected
	drag      *dragState
	pulse     [2]float64 // drop-target glow per pane
	find      string
	findFrom  int
	lastClk   time.Time
	lastIdx   int
	lastSide  int
	statusAt  int
}

type xfer struct {
	src, dst string
	dir      bool
	size     int64
	from, to int // pane index
	sfs, dfs FS  // override the pane file systems (dropped files are read through pinFS)
}

type fmListMsg struct {
	side int
	cwd  string
	ents []FileEntry
	err  error
	gen  int
	keep string // put the cursor on this name
	push bool   // add to the history
}
type fmOpenMsg struct {
	fs  FS
	err error
}
type fmDoneMsg struct {
	err   error
	files int
	verb  string
}
type fmArchiveMsg struct {
	side int
	file string
	res  archiveResult
	ents []FileEntry
	err  error
}

func (fm *fileMgr) setStatus(s string, frame int) { fm.status, fm.statusAt = s, frame }

func (m *model) openFiles() (tea.Model, tea.Cmd) {
	s := m.selected()
	if s == nil {
		return m, nil
	}
	loc := &pane{fs: localFS{}, sel: map[string]bool{}, loading: true}
	loc.cwd = loc.fs.Home()
	rem := &pane{sel: map[string]bool{}, loading: true}
	pin := newInput("")
	pin.Width = 40
	m.fm = &fileMgr{sess: *s, pn: [2]*pane{loc, rem}, act: 1, pin: pin, st: &progressState{}, lastIdx: -1,
		status: "connecting to " + s.Host + " …"}
	m.mode = modeFiles
	m.trAge = 0
	cp := *s
	return m, tea.Batch(m.nav(0, loc.cwd, "", true), func() tea.Msg {
		fs, err := openRemote(&cp)
		return fmOpenMsg{fs, err}
	})
}

// nav lists dir in a pane. keep: name to put the cursor on; push: record in the history.
func (m *model) nav(side int, dir, keep string, push bool) tea.Cmd {
	p := m.fm.pn[side]
	if p.fs == nil {
		return nil
	}
	p.gen++
	p.loading = true
	gen, fs := p.gen, p.fs
	return func() tea.Msg {
		l, err := fs.List(dir)
		return fmListMsg{side, dir, l, err, gen, keep, push}
	}
}

// refresh re-reads the pane's current folder, keeping the cursor and selection.
func (m *model) refresh(side int) tea.Cmd {
	p := m.fm.pn[side]
	return m.nav(side, p.cwd, "", false)
}

func (m *model) onFmOpen(msg fmOpenMsg) (tea.Model, tea.Cmd) {
	fm := m.fm
	if fm == nil {
		if msg.fs != nil {
			msg.fs.Close()
		}
		return m, nil
	}
	if msg.err != nil {
		fm.setStatus("✗ "+msg.err.Error(), m.frame)
		fm.pn[1].loading = false
		fm.pn[1].err = msg.err.Error()
		if q := fm.queued; q != nil {
			q.pins.release()
			fm.queued = nil
		}
		return m, nil
	}
	p := fm.pn[1]
	p.fs, p.cwd = msg.fs, msg.fs.Home()
	fm.setStatus("connected · "+msg.fs.Name(), m.frame)
	return m, m.nav(1, p.cwd, "", true)
}

// upTarget says where "up" goes from cwd: a folder, leaving the archive, or the drive list ("").
func (p *pane) upTarget(cwd string) (target string, leave, ok bool) {
	if p.arch != nil && cwd == p.arch.root {
		return "", true, true
	}
	if cwd == "" || p.fs == nil {
		return "", false, false
	}
	if par := p.fs.Dir(cwd); par != cwd {
		return par, false, true
	}
	if _, local := p.fs.(localFS); local && hasDrives && p.arch == nil {
		return "", false, true
	}
	return "", false, false
}

func (p *pane) index(name string) int {
	for i, e := range p.ents {
		if e.Name == name && !e.Up {
			return i
		}
	}
	return -1
}

func (p *pane) firstReal() int {
	if len(p.ents) > 1 && p.ents[0].Up {
		return 1
	}
	return 0
}

func baseName(p string) string {
	p = strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func (m *model) onFmList(msg fmListMsg) (tea.Model, tea.Cmd) {
	fm := m.fm
	if fm == nil {
		return m, nil
	}
	p := fm.pn[msg.side]
	if msg.gen != p.gen {
		return m, nil // an answer to a request that has since been replaced
	}
	p.loading = false
	if msg.err != nil {
		p.err = msg.err.Error()
		fm.setStatus("✗ "+msg.err.Error(), m.frame)
		return m, nil
	}
	same := msg.cwd == p.cwd && len(p.ents) > 0
	oldName := ""
	if e := p.current(); e != nil && !e.Up {
		oldName = e.Name
	}
	oldSel := p.sel
	oldOff := p.off

	ents := msg.ents
	if _, leave, ok := p.upTarget(msg.cwd); ok {
		_ = leave
		ents = append([]FileEntry{{Name: "..", Dir: true, Up: true}}, ents...)
	}
	p.err, p.cwd, p.ents = "", msg.cwd, ents
	p.sel, p.cur, p.off = map[string]bool{}, p.firstReal(), 0
	switch {
	case msg.keep != "":
		if i := p.index(msg.keep); i >= 0 {
			p.cur = i
		}
	case same:
		if i := p.index(oldName); i >= 0 {
			p.cur = i
		}
		p.off = oldOff
		for _, e := range p.ents { // the selection survives a refresh
			if oldSel[e.Name] && !e.Up {
				p.sel[e.Name] = true
			}
		}
	}
	if msg.push && (len(p.hist) == 0 || p.hist[p.hpos] != msg.cwd) {
		p.hist = append(p.hist[:min(len(p.hist), p.hpos+1)], msg.cwd)
		p.hpos = len(p.hist) - 1
	}
	if msg.side == 1 && !fm.ready {
		fm.ready = true
		fm.setStatus("connected · "+p.fs.Name(), m.frame)
		if q := fm.queued; q != nil { // files were dropped on the session list: confirm the upload
			fm.queued = nil
			return m, m.askDrop(q)
		}
	}
	return m, nil
}

func (m *model) onFmDone(msg fmDoneMsg) (tea.Model, tea.Cmd) {
	fm := m.fm
	if fm == nil {
		return m, nil
	}
	fm.busy = false
	if fm.pendDrop != nil {
		fm.pendDrop.pins.release()
		fm.pendDrop = nil
	}
	switch {
	case msg.err != nil:
		fm.setStatus("✗ "+msg.verb+": "+msg.err.Error(), m.frame)
	case fm.cancelled:
		fm.setStatus(fmt.Sprintf("✗ %s cancelled · %d file(s) done", msg.verb, msg.files), m.frame)
	default:
		fm.setStatus(fmt.Sprintf("✓ %s done · %d file(s)", msg.verb, msg.files), m.frame)
	}
	var cmds []tea.Cmd
	for i, p := range fm.pn {
		if p.fs != nil {
			cmds = append(cmds, m.refresh(i))
		}
	}
	return m, tea.Batch(cmds...)
}

func (m *model) closeFiles() {
	if fm := m.fm; fm != nil {
		if fm.busy && !fm.cancelled {
			close(fm.cancel)
		}
		fm.drag = nil
		if fm.queued != nil {
			fm.queued.pins.release()
		}
		if fm.pendDrop != nil {
			fm.pendDrop.pins.release()
		}
		for _, p := range fm.pn {
			fs, arch := p.fs, p.arch
			if fs == nil {
				continue
			}
			go func() {
				fs.Close()
				if arch != nil {
					if arch.tmp != "" {
						removeTemp(arch.tmp)
					}
					arch.prevFS.Close()
				}
			}()
		}
	}
	m.fm, m.mode = nil, modeList
}

func (p *pane) current() *FileEntry {
	if p.cur >= 0 && p.cur < len(p.ents) {
		return &p.ents[p.cur]
	}
	return nil
}

// targets: the marked entries, or the one under the cursor.
func (fm *fileMgr) targets(p *pane) []FileEntry {
	var out []FileEntry
	for _, e := range p.ents {
		if p.sel[e.Name] && !e.Up {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		if e := p.current(); e != nil && !e.Up {
			out = append(out, *e)
		}
	}
	return out
}

// ───────────── navigation ─────────────

func (m *model) enter(side int) tea.Cmd {
	fm := m.fm
	p := fm.pn[side]
	e := p.current()
	if e == nil || p.fs == nil {
		return nil
	}
	switch {
	case e.Up:
		return m.goUp(side)
	case e.Dir:
		return m.nav(side, p.fs.Join(p.cwd, e.Name), "", true)
	case side == 0 && archiveKind(e.Name) != "":
		return m.enterArchive(side, *e)
	}
	fm.setStatus("press c to copy "+e.Name+" to the other pane", m.frame)
	return nil
}

func (m *model) goUp(side int) tea.Cmd {
	p := m.fm.pn[side]
	target, leave, ok := p.upTarget(p.cwd)
	switch {
	case !ok:
		return nil
	case leave:
		return m.leaveArchive(side)
	}
	keep := baseName(p.cwd)
	if target == "" {
		keep = p.cwd // up to the drive list: stay on the drive we came from
	}
	return m.nav(side, target, keep, true)
}

// history: step < 0 goes back, > 0 forward.
func (m *model) goHist(side, step int) tea.Cmd {
	p := m.fm.pn[side]
	n := p.hpos + step
	if n < 0 || n >= len(p.hist) {
		return nil
	}
	p.hpos = n
	return m.nav(side, p.hist[n], "", false)
}

func (m *model) enterArchive(side int, e FileEntry) tea.Cmd {
	fm := m.fm
	p := fm.pn[side]
	if _, local := p.fs.(localFS); !local || p.arch != nil {
		fm.setStatus("✗ archives can only be opened from a local folder", m.frame)
		return nil
	}
	file := p.fs.Join(p.cwd, e.Name)
	fm.setStatus("opening "+e.Name+" …", m.frame)
	p.loading = true
	return func() tea.Msg {
		res, err := openArchive(file)
		var ents []FileEntry
		if err == nil {
			if ents, err = res.fs.List(res.root); err != nil {
				res.fs.Close()
				if res.tmp != "" {
					removeTemp(res.tmp)
				}
			}
		}
		return fmArchiveMsg{side, file, res, ents, err}
	}
}

func (m *model) onFmArchive(msg fmArchiveMsg) (tea.Model, tea.Cmd) {
	fm := m.fm
	discard := func() {
		if msg.err == nil {
			msg.res.fs.Close()
			if msg.res.tmp != "" {
				removeTemp(msg.res.tmp)
			}
		}
	}
	if fm == nil {
		discard()
		return m, nil
	}
	p := fm.pn[msg.side]
	p.loading = false
	if msg.err != nil {
		fm.setStatus("✗ "+msg.err.Error(), m.frame)
		return m, nil
	}
	if p.arch != nil {
		discard()
		return m, nil
	}
	p.arch = &archState{name: filepath.Base(msg.file), root: msg.res.root, tmp: msg.res.tmp,
		prevFS: p.fs, prevCwd: p.cwd, prevHist: p.hist, prevHpos: p.hpos}
	p.gen++ // anything still in flight belongs to the old file system
	p.fs, p.hist, p.hpos = msg.res.fs, nil, 0
	ents := append([]FileEntry{{Name: "..", Dir: true, Up: true}}, msg.ents...)
	p.cwd, p.ents, p.sel, p.cur, p.off, p.err = msg.res.root, ents, map[string]bool{}, p.firstReal(), 0, ""
	p.hist = []string{p.cwd}
	fm.act = msg.side
	fm.setStatus("inside "+p.arch.name+" (read-only) · select files and press u, or drag them to the remote pane", m.frame)
	return m, nil
}

func (m *model) leaveArchive(side int) tea.Cmd {
	fm := m.fm
	p := fm.pn[side]
	a := p.arch
	if a == nil {
		return nil
	}
	if fm.busy {
		fm.setStatus("✗ a transfer is running - wait for it to finish", m.frame)
		return nil
	}
	fs := p.fs
	p.fs, p.arch, p.hist, p.hpos = a.prevFS, nil, a.prevHist, a.prevHpos
	go func() {
		fs.Close()
		if a.tmp != "" {
			removeTemp(a.tmp)
		}
	}()
	return m.nav(side, a.prevCwd, a.name, false)
}

func (m *model) startGoto(side int) tea.Cmd {
	fm := m.fm
	p := fm.pn[side]
	if p.fs == nil || p.arch != nil {
		return nil
	}
	fm.prompt = "goto"
	fm.act = side
	fm.pin.SetValue(p.cwd)
	fm.pin.CursorEnd()
	return fm.pin.Focus()
}

func (m *model) gotoPath(side int, v string) tea.Cmd {
	p := m.fm.pn[side]
	v = strings.TrimSpace(strings.Trim(strings.TrimSpace(v), `"`))
	if v == "" || p.fs == nil {
		return nil
	}
	home := p.fs.Home()
	switch {
	case v == "~":
		v = home
	case strings.HasPrefix(v, "~/") || strings.HasPrefix(v, `~\`):
		v = p.fs.Join(home, v[2:])
	default:
		if _, local := p.fs.(localFS); local {
			if !filepath.IsAbs(v) {
				v = filepath.Join(p.cwd, v)
			}
		} else if !strings.HasPrefix(v, "/") {
			v = p.fs.Join(p.cwd, v)
		}
	}
	return m.nav(side, v, "", true)
}

// findJump moves the cursor to the first entry (after from) whose name contains q.
func (p *pane) findJump(q string, from int, dir int) bool {
	q = strings.ToLower(q)
	if q == "" || len(p.ents) == 0 {
		return false
	}
	n := len(p.ents)
	for k := 0; k < n; k++ {
		i := ((from+k*dir)%n + n) % n
		if e := p.ents[i]; !e.Up && strings.Contains(strings.ToLower(e.Name), q) {
			p.cur = i
			return true
		}
	}
	return false
}

// ───────────── transfers ─────────────

func (m *model) writable(p *pane) bool {
	return p.fs != nil && p.arch == nil && !isReadOnly(p.fs)
}

// scanPlan sizes a transfer up front (for the progress bar), within a small time/entry budget.
func scanPlan(f FS, p string, dir bool, size int64, budget *int, deadline time.Time) (int64, int, bool) {
	if !dir {
		return size, 1, true
	}
	if *budget <= 0 || time.Now().After(deadline) {
		return 0, 0, false
	}
	*budget--
	l, err := f.List(p)
	if err != nil {
		return 0, 0, false
	}
	var tb int64
	var tf int
	for _, e := range l {
		b, n, ok := scanPlan(f, f.Join(p, e.Name), e.Dir, e.Size, budget, deadline)
		if !ok {
			return 0, 0, false
		}
		tb, tf = tb+b, tf+n
	}
	return tb, tf, true
}

func (m *model) startTransfer(list []xfer, verb string) tea.Cmd {
	fm := m.fm
	fm.busy, fm.started, fm.cancelled = true, time.Now(), false
	fm.cancel = make(chan struct{})
	fm.st = &progressState{}
	a, b := fm.pn[0].fs, fm.pn[1].fs
	st, cancel := fm.st, fm.cancel
	return func() tea.Msg {
		fsOf := func(x xfer) (FS, FS) {
			src, dst := a, b
			if x.from == 1 {
				src, dst = b, a
			}
			if x.sfs != nil {
				src = x.sfs
			}
			if x.dfs != nil {
				dst = x.dfs
			}
			return src, dst
		}
		// size everything first (bounded), so the bar can show a real percentage and ETA
		var pb int64
		var pf int
		known := true
		budget, deadline := 4000, time.Now().Add(2*time.Second)
		for _, x := range list {
			src, _ := fsOf(x)
			bb, nn, ok := scanPlan(src, x.src, x.dir, x.size, &budget, deadline)
			if !ok {
				known = false
				break
			}
			pb, pf = pb+bb, pf+nn
		}
		if known {
			st.setPlan(pb, pf)
		}
		var err error
		for _, x := range list {
			src, dst := fsOf(x)
			if err = copyTree(src, x.src, x.dir, dst, x.dst, st, cancel); err != nil {
				break
			}
		}
		return fmDoneMsg{err, st.snap().files, verb}
	}
}

// xfersFor lists what copying ents from pane `from` to the other pane means.
func (m *model) xfersFor(from int, ents []FileEntry) ([]xfer, []string) {
	fm := m.fm
	src, dst := fm.pn[from], fm.pn[1-from]
	var list []xfer
	var exists []string
	have := map[string]bool{}
	for _, e := range dst.ents {
		have[e.Name] = true
	}
	for _, e := range ents {
		if e.Up {
			continue
		}
		list = append(list, xfer{src: src.fs.Join(src.cwd, e.Name), dst: dst.fs.Join(dst.cwd, e.Name), dir: e.Dir,
			size: e.Size, from: from, to: 1 - from})
		if have[e.Name] && !e.Dir {
			exists = append(exists, e.Name)
		}
	}
	return list, exists
}

// beginCopy copies ents from pane `from` to the other pane (asking first when files would be replaced).
func (m *model) beginCopy(from int, ents []FileEntry) (tea.Model, tea.Cmd) {
	fm := m.fm
	if fm.pn[0].fs == nil || fm.pn[1].fs == nil {
		fm.setStatus("✗ remote is not connected", m.frame)
		return m, nil
	}
	if !m.writable(fm.pn[1-from]) {
		fm.setStatus("✗ "+fm.pn[1-from].fsName()+" is read-only - choose another destination", m.frame)
		return m, nil
	}
	list, exists := m.xfersFor(from, ents)
	if len(list) == 0 {
		return m, nil
	}
	return m.runOrAsk(list, exists, map[int]string{0: "upload", 1: "download"}[from], nil)
}

func (m *model) runOrAsk(list []xfer, exists []string, verb string, job *dropJob) (tea.Model, tea.Cmd) {
	fm := m.fm
	if len(exists) > 0 {
		fm.pending, fm.pendVerb, fm.pendDrop = list, verb, job
		fm.prompt, fm.promptAt = "overwrite", time.Now()
		fm.setStatus(fmt.Sprintf("%d file(s) exist (%s…) - overwrite? y / n", len(exists), exists[0]), m.frame)
		return m, nil
	}
	fm.pendDrop = job
	return m, m.startTransfer(list, verb)
}

// ───────────── drag and drop from outside ─────────────

// handleDrop: files were dropped onto the window (Explorer, WinRAR, 7-Zip ... arrive as pasted paths).
func (m *model) handleDrop(paths []string) (tea.Model, tea.Cmd) {
	var ok []string
	for _, p := range paths {
		p = filepath.Clean(p)
		if _, err := os.Stat(p); err == nil {
			ok = append(ok, p)
		}
	}
	if len(ok) == 0 {
		m.setStatus(false, "dropped file(s) not found - the program that dropped them may have removed them")
		if m.fm != nil {
			m.fm.setStatus("✗ dropped file(s) not found", m.frame)
		}
		return m, nil
	}
	job := &dropJob{paths: ok, pins: pinPaths(ok)} // pin right away: the source may delete them any moment
	switch {
	case m.mode == modeList && m.selected() != nil:
		_, cmd := m.openFiles()
		m.fm.queued = job
		m.fm.setStatus(fmt.Sprintf("%d item(s) dropped - connecting to %s …", len(ok), m.fm.sess.Name), m.frame)
		return m, cmd
	case m.mode == modeFiles && m.fm != nil && m.fm.prompt == "":
		return m, m.uploadDrop(job)
	}
	job.pins.release()
	return m, nil
}

func dropNames(job *dropJob) string {
	n := len(job.paths)
	if n == 1 {
		return filepath.Base(job.paths[0])
	}
	return fmt.Sprintf("%d items", n)
}

func (m *model) askDrop(job *dropJob) tea.Cmd {
	fm := m.fm
	fm.pendDrop = job
	fm.prompt, fm.promptAt = "drop", time.Now()
	fm.act = 1
	fm.setStatus(fmt.Sprintf("upload %s to %s:%s ? y / n", dropNames(job), fm.sess.Name, fm.pn[1].cwd), m.frame)
	return nil
}

func (m *model) uploadDrop(job *dropJob) tea.Cmd {
	fm := m.fm
	rem := fm.pn[1]
	switch {
	case fm.busy:
		job.pins.release()
		fm.setStatus("✗ a transfer is running - drop again when it is done", m.frame)
		return nil
	case rem.fs == nil:
		if fm.queued != nil {
			fm.queued.pins.release()
		}
		fm.queued = job
		fm.setStatus("waiting for the connection, then your files are uploaded …", m.frame)
		return nil
	case !m.writable(rem):
		job.pins.release()
		fm.setStatus("✗ the remote folder is read-only", m.frame)
		return nil
	}
	have := map[string]bool{}
	for _, e := range rem.ents {
		have[e.Name] = true
	}
	var list []xfer
	var exists []string
	for _, p := range job.paths {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		name := filepath.Base(p)
		list = append(list, xfer{src: p, dst: rem.fs.Join(rem.cwd, name), dir: st.IsDir(), size: st.Size(), from: 0, to: 1,
			sfs: pinFS{pins: job.pins}})
		if have[name] && !st.IsDir() {
			exists = append(exists, name)
		}
	}
	if len(list) == 0 {
		job.pins.release()
		return nil
	}
	fm.act = 1
	_, cmd := m.runOrAsk(list, exists, "upload", job)
	return cmd
}

// ───────────── in-app drag between panes ─────────────

func (fm *fileMgr) animating() bool {
	if fm.busy || fm.drag != nil || fm.pn[0].loading || fm.pn[1].loading {
		return true
	}
	return fm.pulse[0] > 0.01 || fm.pulse[1] > 0.01
}

// tick: called every animation frame (sec = seconds since the last one).
func (fm *fileMgr) tick(m *model, sec float64) {
	pw := m.w / 2
	if d := fm.drag; d != nil {
		if !d.active {
			dx, dy := m.mx-d.x, m.my-d.y
			if dx < 0 {
				dx = -dx
			}
			if dy < 0 {
				dy = -dy
			}
			if dx >= 2 || dy >= 2 {
				p := fm.pn[d.from]
				if d.idx >= 0 && d.idx < len(p.ents) {
					if e := p.ents[d.idx]; p.sel[e.Name] {
						d.ents = fm.targets(p)
					} else {
						d.ents = []FileEntry{e}
					}
				}
				d.active = len(d.ents) > 0
			}
		}
		d.over = -1
		if m.my >= m.hdrH && m.my < m.footY {
			d.over = 0
			if m.mx >= pw {
				d.over = 1
			}
		}
	}
	for i := range fm.pulse {
		t := 0.0
		if d := fm.drag; d != nil && d.active && d.over == i && i != d.from {
			t = 1
		}
		if !m.animOn() {
			fm.pulse[i] = t
			continue
		}
		fm.pulse[i] = approach(fm.pulse[i], t, 14, sec)
	}
}

// dragRelease ends a drag: dropping on the other pane copies there.
func (m *model) dragRelease(msg tea.MouseMsg) (tea.Model, tea.Cmd, bool) {
	fm := m.fm
	if fm == nil || fm.drag == nil {
		return m, nil, false
	}
	d := fm.drag
	fm.drag = nil
	if !d.active {
		return m, nil, false
	}
	side := 0
	if msg.X >= m.w/2 {
		side = 1
	}
	if msg.Y < m.hdrH || msg.Y >= m.footY || side == d.from {
		fm.setStatus("drag cancelled (drop it on the other pane to copy)", m.frame)
		return m, nil, true
	}
	if fm.prompt != "" || fm.busy {
		return m, nil, true
	}
	mdl, cmd := m.beginCopy(d.from, d.ents)
	return mdl, cmd, true
}

// ───────────── keys ─────────────

func (m *model) updateFiles(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	fm := m.fm
	p := fm.pn[fm.act]
	if fm.prompt != "" {
		return m.updateFilesPrompt(msg)
	}
	if msg.String() == "esc" && fm.drag != nil && fm.drag.active {
		fm.drag = nil
		fm.setStatus("drag cancelled", m.frame)
		return m, nil
	}
	if fm.busy {
		if (msg.String() == "esc" || msg.String() == "x") && !fm.cancelled {
			close(fm.cancel)
			fm.cancelled = true
			fm.setStatus("cancelling…", m.frame)
		}
		return m, nil
	}
	n := len(p.ents)
	page := max(1, fm.hit[fm.act].rows-1)
	switch msg.String() {
	case "esc", "q":
		m.closeFiles()
		return m, nil
	case "tab", "shift+tab":
		fm.act = 1 - fm.act
	case "left", "h":
		fm.act = 0
	case "right", "l":
		fm.act = 1
	case "up", "k":
		p.cur = max(0, p.cur-1)
	case "down", "j":
		p.cur = min(max(0, n-1), p.cur+1)
	case "pgup", "ctrl+b":
		p.cur = max(0, p.cur-page)
	case "pgdown", "ctrl+f":
		p.cur = min(max(0, n-1), p.cur+page)
	case "home", "g":
		p.cur = 0
	case "end", "G":
		p.cur = max(0, n-1)
	case "enter":
		return m, m.enter(fm.act)
	case "backspace", "-":
		return m, m.goUp(fm.act)
	case "alt+left", "[", "alt+b":
		return m, m.goHist(fm.act, -1)
	case "alt+right", "]", "alt+f":
		return m, m.goHist(fm.act, 1)
	case "alt+up":
		return m, m.goUp(fm.act)
	case "alt+down":
		return m, m.enter(fm.act)
	case "~":
		if p.fs != nil && p.arch == nil {
			return m, m.nav(fm.act, p.fs.Home(), "", true)
		}
	case "?", "f1":
		m.openHelp()
	case "p", "ctrl+l", "f4":
		return m, m.startGoto(fm.act)
	case "/", "ctrl+s":
		fm.prompt, fm.findFrom = "find", p.cur
		fm.pin.SetValue("")
		return m, fm.pin.Focus()
	case "n":
		p.findJump(fm.find, p.cur+1, 1)
	case "N":
		p.findJump(fm.find, p.cur-1, -1)
	case " ", "insert":
		if e := p.current(); e != nil && !e.Up {
			p.sel[e.Name] = !p.sel[e.Name]
			p.cur = min(n-1, p.cur+1)
		}
	case "a", "ctrl+a":
		for _, e := range p.ents {
			if !e.Up {
				p.sel[e.Name] = true
			}
		}
	case "A":
		p.sel = map[string]bool{}
	case "*":
		for _, e := range p.ents {
			if !e.Up {
				p.sel[e.Name] = !p.sel[e.Name]
			}
		}
	case "r", "ctrl+r":
		if p.fs != nil {
			return m, m.refresh(fm.act)
		}
	case "c", "f5", "u", "d":
		// c/F5: copy active -> other; u: upload (local->remote); d: download (remote->local)
		from := fm.act
		switch msg.String() {
		case "u":
			from = 0
		case "d":
			from = 1
		}
		return m.beginCopy(from, fm.targets(fm.pn[from]))
	case "m", "f7":
		if !m.writable(p) {
			fm.setStatus("✗ "+p.fsName()+" is read-only", m.frame)
			return m, nil
		}
		fm.prompt = "mkdir"
		fm.pin.SetValue("")
		return m, fm.pin.Focus()
	case "R", "f6":
		if e := p.current(); e != nil && !e.Up && m.writable(p) {
			fm.prompt = "rename"
			fm.pin.SetValue(e.Name)
			fm.pin.CursorEnd()
			return m, fm.pin.Focus()
		}
	case "delete", "f8", "D":
		if !m.writable(p) {
			fm.setStatus("✗ "+p.fsName()+" is read-only", m.frame)
			return m, nil
		}
		if len(fm.targets(p)) > 0 {
			fm.prompt, fm.promptAt = "delete", time.Now()
			fm.setStatus(fmt.Sprintf("delete %d item(s) from %s? y / n", len(fm.targets(p)), p.fsName()), m.frame)
		}
	}
	return m, nil
}

func (p *pane) fsName() string {
	if p.fs == nil {
		return "?"
	}
	if p.arch != nil {
		return "archive " + p.arch.name
	}
	return p.fs.Name()
}

func (m *model) updateFilesPrompt(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	fm := m.fm
	p := fm.pn[fm.act]
	yes := msg.String() == "y" || msg.String() == "Y"
	switch fm.prompt {
	case "overwrite", "drop", "delete":
		// A yes/no question is only answered by y or by n / esc. Anything else is ignored: the text that
		// follows a dropped path (a trailing space or Enter), key repeat, or a non-Latin keyboard layout
		// used to count as "any key = cancel" and made the question vanish before it was read.
		switch k := msg.String(); {
		case yes, k == "n", k == "N", k == "esc", k == "q":
		default:
			return m, nil
		}
	}
	switch fm.prompt {
	case "overwrite", "drop":
		kind := fm.prompt
		pend, verb, job := fm.pending, fm.pendVerb, fm.pendDrop
		fm.prompt, fm.pending = "", nil
		if yes {
			if kind == "drop" {
				fm.pendDrop = nil
				return m, m.uploadDrop(job)
			}
			return m, m.startTransfer(pend, verb)
		}
		if job != nil {
			job.pins.release()
			fm.pendDrop = nil
		}
		fm.setStatus("cancelled", m.frame)
	case "delete":
		fm.prompt = ""
		if yes {
			ts := fm.targets(p)
			fs, cwd := p.fs, p.cwd
			return m, func() tea.Msg {
				var err error
				for _, e := range ts {
					if err = fs.Remove(fs.Join(cwd, e.Name), e.Dir); err != nil {
						break
					}
				}
				return fmDoneMsg{err, len(ts), "delete"}
			}
		}
		fm.setStatus("cancelled", m.frame)
	case "find":
		switch msg.String() {
		case "esc":
			fm.prompt = ""
			fm.pin.Blur()
			p.cur = fm.findFrom
		case "enter":
			fm.prompt, fm.find = "", fm.pin.Value()
			fm.pin.Blur()
			if fm.find != "" {
				fm.setStatus("n / N: next / previous match for \""+fm.find+"\"", m.frame)
			}
		case "down", "tab":
			p.findJump(fm.pin.Value(), p.cur+1, 1)
		case "up", "shift+tab":
			p.findJump(fm.pin.Value(), p.cur-1, -1)
		default:
			var cmd tea.Cmd
			fm.pin, cmd = fm.pin.Update(msg)
			if !p.findJump(fm.pin.Value(), fm.findFrom, 1) {
				p.cur = fm.findFrom
			}
			return m, cmd
		}
	case "goto", "mkdir", "rename":
		switch msg.String() {
		case "esc":
			fm.prompt = ""
			fm.pin.Blur()
		case "enter":
			v := strings.TrimSpace(fm.pin.Value())
			kind := fm.prompt
			fm.prompt = ""
			fm.pin.Blur()
			if kind == "goto" {
				return m, m.gotoPath(fm.act, v)
			}
			if v == "" || strings.ContainsAny(v, `/\`) {
				fm.setStatus("✗ invalid name", m.frame)
				return m, nil
			}
			fs, cwd := p.fs, p.cwd
			var old string
			if e := p.current(); e != nil {
				old = e.Name
			}
			return m, func() tea.Msg {
				var err error
				if kind == "mkdir" {
					err = fs.Mkdir(fs.Join(cwd, v))
				} else {
					err = fs.Rename(fs.Join(cwd, old), fs.Join(cwd, v))
				}
				return fmDoneMsg{err, 1, kind}
			}
		default:
			var cmd tea.Cmd
			fm.pin, cmd = fm.pin.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

func (m *model) filesKeys() [][2]string {
	switch {
	case m.fm == nil:
		return nil
	case m.fm.prompt == "mkdir" || m.fm.prompt == "rename" || m.fm.prompt == "goto":
		return [][2]string{{"⏎", "ok"}, {"esc", "cancel"}}
	case m.fm.prompt == "find":
		return [][2]string{{"type", "find"}, {"↑↓", "next / prev"}, {"⏎", "keep"}, {"esc", "cancel"}}
	case m.fm.prompt != "":
		return [][2]string{{"y", "yes"}, {"n", "cancel"}}
	case m.fm.busy:
		return [][2]string{{"esc", "cancel transfer"}}
	}
	return [][2]string{{"tab", "pane"}, {"⏎", "open"}, {"⌫", "up"}, {"space", "mark"}, {"c", "copy →"}, {"u", "upload"}, {"d", "download"},
		{"/", "find"}, {"p", "go to path"}, {"m", "make folder"}, {"R", "rename"}, {"del", "delete"}, {"esc", "close"}, {"?", "help"}}
}

var filesTips = []string{
	"drag rows from one pane to the other to copy them",
	"drop files from Explorer, WinRAR or 7-Zip onto this window to upload them",
	"open a .zip / .rar / .7z / .tar.gz with ⏎ and send single files out of it",
	"/ finds as you type · n / N jump to the next / previous match",
	"p or click the path to type a folder · alt+← / alt+→ go back / forward",
	"right-click or space marks a row · a selects all · * inverts",
}

func (fm *fileMgr) tip(frame int) string { return filesTips[(frame/420)%len(filesTips)] }

func humanSize(n int64) string {
	const u = "KMGTP"
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	f, i := float64(n), -1
	for f >= 1024 && i < len(u)-1 {
		f /= 1024
		i++
	}
	return fmt.Sprintf("%.1f %cB", f, u[i])
}

func humanDur(s float64) string {
	if s < 0 || s > 99*3600 {
		return "--:--"
	}
	t := int(s + 0.5)
	if t >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", t/3600, t/60%60, t%60)
	}
	return fmt.Sprintf("%d:%02d", t/60, t%60)
}

// ───────────── view ─────────────

func (m *model) viewFiles(h int) string {
	fm := m.fm
	if fm == nil {
		return ""
	}
	pw := m.w / 2
	widths := [2]int{pw, m.w - pw}
	hh := max(5, h-1) // the last line is the progress / prompt / status bar
	var cols [2]string
	for i := 0; i < 2; i++ {
		cols[i] = m.viewPane(i, widths[i], hh)
	}
	body := lipgloss.JoinHorizontal(lipgloss.Top, cols[0], cols[1])
	return lipgloss.JoinVertical(lipgloss.Left, body, m.viewFilesBar())
}

func (m *model) viewFilesBar() string {
	fm := m.fm
	var bar string
	switch {
	case fm.prompt == "mkdir" || fm.prompt == "rename" || fm.prompt == "goto" || fm.prompt == "find":
		label := map[string]string{"goto": "go to", "find": "find", "mkdir": "mkdir", "rename": "rename"}[fm.prompt]
		fm.pin.Width = max(10, m.w-len(label)-6)
		bar = fg(cCyan).Render(" "+label+": ") + fm.pin.View()
	case fm.busy:
		bar = m.progressBar()
	case fm.drag != nil && fm.drag.active:
		d := fm.drag
		what := fmt.Sprintf("%d item(s)", len(d.ents))
		if len(d.ents) == 1 {
			what = d.ents[0].Name
		}
		tgt := "drop on the other pane to copy"
		if d.over == 1-d.from {
			tgt = "release to copy into " + fm.pn[1-d.from].cwd
		}
		bar = " " + fg(cPink).Bold(true).Render("⇢ "+runewidth.Truncate(what, 30, "…")) + fg(cDim).Render("  "+tgt+" · esc cancels")
	default:
		c := fg(cDim)
		switch {
		case strings.HasPrefix(fm.status, "✗"):
			c = fg(cRed)
		case strings.HasPrefix(fm.status, "✓"):
			c = fg(cGreen)
		}
		if m.animOn() {
			if age := float64(m.frame-fm.statusAt) / 30; age < 1 {
				c = fg(mixHex("#ffffff", cDim, easeOut(age)))
				if strings.HasPrefix(fm.status, "✗") {
					c = fg(mixHex("#ffffff", cRed, easeOut(age)))
				} else if strings.HasPrefix(fm.status, "✓") {
					c = fg(mixHex("#ffffff", cGreen, easeOut(age)))
				}
			}
		}
		bar = " " + c.Render(fm.status)
	}
	return lipgloss.NewStyle().MaxWidth(m.w).Render(bar)
}

// progressBar: spinner, a bar with a moving shine, percentage, sizes, speed and ETA, file name.
func (m *model) progressBar() string {
	fm := m.fm
	pr := fm.st.snap()
	pct, total, done := 0.0, pr.size, pr.done
	if pr.plan > 0 {
		total, done = pr.plan, pr.sum
	}
	if total > 0 {
		pct = clamp01(float64(done) / float64(total))
	}
	w := max(12, min(40, m.w/3))
	fill := int(pct * float64(w))
	var b strings.Builder
	shine := (m.frame / 2) % (w + 8)
	for i := 0; i < w; i++ {
		if i >= fill {
			b.WriteString(fg(cPanel).Render("░"))
			continue
		}
		c := mixHex(cPink, cViolet, float64(i)/float64(w))
		if m.animOn() {
			if d := float64(i - (shine - 4)); d > -3 && d < 3 {
				c = mixHex(c, "#ffffff", 0.55*(1-abs(d)/3))
			}
		}
		b.WriteString(fg(c).Render("█"))
	}
	el := time.Since(fm.started).Seconds()
	speed, eta := "", ""
	if el > 0.6 && pr.sum > 0 {
		sp := float64(pr.sum) / el
		speed = " · " + humanSize(int64(sp)) + "/s"
		if pr.plan > 0 && sp > 0 {
			eta = " · ETA " + humanDur(float64(pr.plan-pr.sum)/sp)
		}
	}
	cnt := fmt.Sprintf("#%d", pr.files+1)
	if pr.planFiles > 0 {
		cnt = fmt.Sprintf("%d/%d", min(pr.files+1, pr.planFiles), pr.planFiles)
	}
	return " " + fg(cCyan).Render(spinner(m.frame)) + " " + b.String() +
		fg(cText).Render(fmt.Sprintf(" %3.0f%% ", pct*100)) +
		fg(cDim).Render(fmt.Sprintf("%s / %s%s%s · %s · %s", humanSize(done), humanSize(total), speed, eta, cnt, pr.file))
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func (m *model) viewPane(i, w, h int) string {
	fm := m.fm
	p := fm.pn[i]
	inner := w - 4
	title := "LOCAL"
	if i == 1 {
		title = strings.ToUpper(fm.sess.Name)
		if p.fs != nil {
			title += " · " + strings.ToUpper(p.fs.Name())
		}
	}
	titleIcon := icon("server")
	if p.arch != nil {
		title, titleIcon = "ARCHIVE · "+strings.ToUpper(p.arch.name), icon("folder")
	}
	busy := ""
	if p.loading {
		busy = " " + spinner(m.frame)
	}
	cwd := p.cwd
	switch {
	case cwd == "" && p.fs != nil:
		cwd = "This PC"
	case cwd == "":
		cwd = "…"
	case p.arch != nil:
		cwd = strings.TrimPrefix(cwd, p.arch.root)
		if !strings.HasPrefix(cwd, "/") && !strings.HasPrefix(cwd, `\`) {
			cwd = "/" + cwd
		}
	}
	cwd = runewidth.Truncate(cwd, max(4, inner-2), "…")
	sep := fg(cPanel).Render(strings.Repeat("─", max(1, inner)))
	d := fm.drag
	if d != nil && d.active && d.over == i && i != d.from {
		banner := " ⇣ drop here to copy "
		if inner > runewidth.StringWidth(banner)+2 {
			side := (inner - runewidth.StringWidth(banner)) / 2
			sep = fg(cPink).Render(strings.Repeat("─", side) + banner + strings.Repeat("─", inner-side-runewidth.StringWidth(banner)))
		}
	}
	lines := []string{fg(cPink).Bold(true).Render(titleIcon+" "+runewidth.Truncate(title, max(4, inner-5), "…")) + fg(cCyan).Render(busy),
		fg(cCyan).Render(cwd), sep}
	rows := max(1, h-2-len(lines)-1)
	if p.cur >= len(p.ents) {
		p.cur = max(0, len(p.ents)-1)
	}
	if p.cur < p.off {
		p.off = p.cur
	}
	if p.cur >= p.off+rows {
		p.off = p.cur - rows + 1
	}
	if p.off > 0 && p.off+rows > len(p.ents) {
		p.off = max(0, len(p.ents)-rows)
	}
	x0 := 0
	if i == 1 {
		x0 = m.w / 2
	}
	fm.hit[i].x0, fm.hit[i].x1, fm.hit[i].y0, fm.hit[i].rows = x0, x0+w, m.hdrH+1+3, rows
	realCount := len(p.ents)
	if realCount > 0 && p.ents[0].Up {
		realCount--
	}
	sizeW := 9
	nameW := max(6, inner-sizeW-3)
	dragging := map[string]bool{}
	if d != nil && d.active && d.from == i {
		for _, e := range d.ents {
			dragging[e.Name] = true
		}
	}
	for k := p.off; k < len(p.ents) && k < p.off+rows; k++ {
		e := p.ents[k]
		ic := "  "
		nc := fg(cText)
		switch {
		case e.Up:
			ic, nc = fg(cDim).Render("↑ "), fg(cDim)
		case e.Dir:
			ic, nc = fg(cCyan).Render("▸ "), fg(cCyan)
		}
		mark := " "
		if p.sel[e.Name] && !e.Up {
			mark = fg(cYellow).Render("●")
		}
		name := e.Name
		if e.Dir && !e.Up {
			name += "/"
		}
		size := ""
		if !e.Dir {
			size = humanSize(e.Size)
		}
		row := mark + ic + nc.Render(runewidth.FillRight(runewidth.Truncate(name, nameW, "…"), nameW)) + fg(cDim).Render(runewidth.FillLeft(size, sizeW))
		bg := ""
		switch {
		case dragging[e.Name] && !e.Up:
			bg = mixHex(cSelBg, cPink, 0.5)
		case k == p.cur:
			bg = cSelBg
			if i != fm.act {
				bg = cPanel
			}
		case m.hovRow(i, k):
			bg = mixHex(cBG, cSelBg, 0.55)
		}
		if bg != "" {
			row = lipgloss.NewStyle().Background(lipgloss.Color(bg)).Render(row)
		}
		lines = append(lines, row)
	}
	switch {
	case p.err != "" && realCount == 0:
		lines = append(lines, "", fg(cRed).Render(" "+runewidth.Truncate(p.err, inner-1, "…")))
	case p.loading && len(p.ents) == 0:
		lines = append(lines, "", fg(cDim).Render(" loading…"))
	case realCount == 0:
		lines = append(lines, "", fg(cDim).Render(" (empty)"))
	}
	foot := fmt.Sprintf(" %d items", realCount)
	if n := len(p.sel); n > 0 {
		foot += fmt.Sprintf(" · %d selected", n)
	}
	if len(p.ents) > rows {
		foot += fmt.Sprintf(" · %d-%d/%d", p.off+1, min(len(p.ents), p.off+rows), len(p.ents))
	}
	for len(lines) < h-3 {
		lines = append(lines, "")
	}
	lines = append(lines[:min(len(lines), h-3)], fg(cDim).Render(runewidth.Truncate(foot, inner, "…")))
	border := cPanel
	switch {
	case p.arch != nil && i == fm.act:
		border = cYellow
	case p.arch != nil:
		border = mixHex(cYellow, cPanel, 0.6)
	case i == fm.act:
		border = cViolet
	}
	if fm.pulse[i] > 0.01 {
		border = mixHex(border, cPink, fm.pulse[i])
	}
	return panel(w, h, border).Render(strings.Join(lines, "\n"))
}

// hovRow: is the pointer over row k of pane i? (a quiet hover highlight)
func (m *model) hovRow(i, k int) bool {
	fm := m.fm
	h := fm.hit[i]
	if m.mx < h.x0 || m.mx >= h.x1 || m.my < h.y0 || m.my >= h.y0+h.rows {
		return false
	}
	return fm.pn[i].off+m.my-h.y0 == k
}

// ───────────── mouse ─────────────

func (m *model) mouseFiles(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	fm := m.fm
	if fm == nil || fm.prompt != "" || fm.busy {
		return m, nil
	}
	side := 0
	if msg.X >= m.w/2 {
		side = 1
	}
	p := fm.pn[side]
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		fm.act = side
		p.cur = max(0, p.cur-3)
		return m, nil
	case tea.MouseButtonWheelDown:
		fm.act = side
		p.cur = min(max(0, len(p.ents)-1), p.cur+3)
		return m, nil
	case tea.MouseButtonRight:
		if msg.Action == tea.MouseActionPress { // right click marks / unmarks the row
			fm.act = side
			if idx, ok := m.rowAt(side, msg.Y); ok && !p.ents[idx].Up {
				p.cur = idx
				p.sel[p.ents[idx].Name] = !p.sel[p.ents[idx].Name]
			}
		}
		return m, nil
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	fm.act = side
	if msg.Y == m.hdrH+2 { // click on the path: type a new one
		return m, m.startGoto(side)
	}
	idx, ok := m.rowAt(side, msg.Y)
	if !ok {
		return m, nil
	}
	if msg.Ctrl && !p.ents[idx].Up { // ctrl+click marks
		p.cur = idx
		p.sel[p.ents[idx].Name] = !p.sel[p.ents[idx].Name]
		return m, nil
	}
	if idx == fm.lastIdx && side == fm.lastSide && time.Since(fm.lastClk) < 400*time.Millisecond {
		fm.lastClk, fm.drag = time.Time{}, nil
		p.cur = idx
		return m, m.enter(side) // double click: open (a folder, ".." or an archive)
	}
	p.cur = idx
	fm.lastIdx, fm.lastSide, fm.lastClk = idx, side, time.Now()
	if !p.ents[idx].Up && p.fs != nil {
		fm.drag = &dragState{from: side, idx: idx, x: msg.X, y: msg.Y, over: side} // the press may turn into a drag
	}
	return m, nil
}

// rowAt: the entry index shown on screen row y of a pane.
func (m *model) rowAt(side, y int) (int, bool) {
	fm := m.fm
	h := fm.hit[side]
	idx := fm.pn[side].off + y - h.y0
	if y < h.y0 || y >= h.y0+h.rows || idx < 0 || idx >= len(fm.pn[side].ents) {
		return 0, false
	}
	return idx, true
}
