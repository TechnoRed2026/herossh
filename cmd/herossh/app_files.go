package main

// The file manager of the graphical interface: connections, listings and transfers.

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type appConn struct {
	fs   FS
	sess Session // with the password typed for this connection, if any
	lock chan struct{}
}

// appJob is one transfer. It has its own connection, so browsing stays responsive.
type appJob struct {
	id, label string
	st        progressState
	cancel    chan struct{}
	started   time.Time
	// guarded by appAPI.connMu
	done      bool
	cancelled bool
	err       string
	ended     time.Time
}

type appItem struct {
	Name string
	Dir  bool
	Size int64
}

type appEntry struct {
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Dir   bool   `json:"dir"`
	MTime int64  `json:"mtime"`
	Mode  string `json:"mode"`
}

func needsPassword(err error) bool {
	m := err.Error()
	return strings.Contains(m, "unable to authenticate") || strings.HasPrefix(m, "530")
}

func (a *appAPI) connect(id, user, pass string) (any, error) {
	s, err := a.session(id)
	if err != nil {
		return nil, err
	}
	if user != "" {
		s.User = user
	}
	if pass != "" {
		s.Password = encryptSecret(pass) // used for this connection only, not saved
	}
	a.dial.Lock()
	defer a.dial.Unlock()
	cfg := LoadSettings()
	if s.Proto == "" && s.User == "" && cfg.DefaultUser == "" {
		return map[string]any{"needAuth": true, "needUser": true, "message": "This session has no user name."}, nil
	}
	f, err := openRemote(&s)
	if err != nil {
		var u *untrustedHostKey
		if errors.As(err, &u) && cfg.HostKeyPolicy != "strict" {
			fp := ssh.FingerprintSHA256(u.key)
			a.connMu.Lock()
			a.pending[u.norm+" "+fp] = u
			a.connMu.Unlock()
			return map[string]any{"needTrust": map[string]string{"host": u.norm, "keyType": u.key.Type(), "fingerprint": fp}}, nil
		}
		if needsPassword(err) {
			return map[string]any{"needAuth": true, "message": err.Error()}, nil
		}
		return nil, err
	}
	c := &appConn{fs: f, sess: s, lock: make(chan struct{}, 1)}
	key := newID()
	a.connMu.Lock()
	a.conns[key] = c
	a.connMu.Unlock()
	home := f.Home()
	_ = a.change(func(st *Store) error {
		if x, ok := st.Find(id); ok && x.ID == id {
			x.LastUsed = time.Now().Unix()
			st.Upsert(x)
		}
		return nil
	})
	return map[string]any{"conn": key, "path": home, "name": s.Name, "proto": f.Name()}, nil
}

// trust saves a host key the user has just accepted on screen.
func (a *appAPI) trust(host, fingerprint string) error {
	a.connMu.Lock()
	u := a.pending[host+" "+fingerprint]
	delete(a.pending, host+" "+fingerprint)
	a.connMu.Unlock()
	if u == nil {
		return errors.New("no such host key is waiting")
	}
	if st, err := lookupHostKey(u.norm, u.key); st != 0 {
		return err
	}
	saveHostKey(u.norm, u.key)
	return nil
}

// use returns the file system of a connection ("local" = this computer) and a func that releases it.
func (a *appAPI) use(conn string) (FS, func(), error) {
	if conn == "local" {
		return localFS{}, func() {}, nil
	}
	a.connMu.Lock()
	c := a.conns[conn]
	a.connMu.Unlock()
	if c == nil {
		return nil, nil, errors.New("not connected")
	}
	c.lock <- struct{}{} // an FTP connection does one thing at a time
	return c.fs, func() { <-c.lock }, nil
}

func (a *appAPI) disconnect(conn string) {
	a.connMu.Lock()
	c := a.conns[conn]
	delete(a.conns, conn)
	a.connMu.Unlock()
	if c != nil {
		_ = c.fs.Close()
	}
}

func (a *appAPI) closeAll() {
	a.connMu.Lock()
	for _, j := range a.jobs {
		j.stopLocked()
	}
	old, terms := a.conns, a.terms
	a.conns, a.terms = map[string]*appConn{}, map[string]*appTerm{}
	a.connMu.Unlock()
	for _, t := range terms {
		t.close()
	}
	for _, c := range old {
		_ = c.fs.Close()
	}
	a.closeArchives("")
}

const drivesPath = "@drives" // the "This PC" level on Windows

func (a *appAPI) list(conn, path string) (any, error) {
	f, release, err := a.use(conn)
	if err != nil {
		return nil, err
	}
	defer release()
	dir := path
	switch {
	case conn == "local" && path == drivesPath:
		dir = ""
	case path == "":
		dir = f.Home()
		path = dir
	}
	from, real, inArchive := f, dir, false
	if conn == "local" {
		a.closeArchives(path)
		af, inside, in, done, err := a.localSide(dir)
		if err != nil {
			return nil, err
		}
		defer done()
		from, real, inArchive = af, inside, in
	}
	l, err := from.List(real)
	if err != nil {
		return nil, err
	}
	parent := ""
	if path != drivesPath {
		if up := f.Dir(path); up != path {
			parent = up
		} else if conn == "local" && hasDrives {
			parent = drivesPath
		}
	}
	out := []appEntry{}
	for _, e := range l {
		if e.Up {
			continue
		}
		out = append(out, appEntry{e.Name, e.Size, e.Dir, e.MTime.Unix(), e.Mode})
	}
	return map[string]any{"path": path, "parent": parent, "entries": out, "readonly": inArchive}, nil
}

func checkNames(dir string, names ...string) error {
	if dir == "" || dir == drivesPath {
		return errors.New("open a folder first")
	}
	for _, n := range names {
		if !safeName(n) {
			return fmt.Errorf("%q is not a valid file name", n)
		}
	}
	return nil
}

func (a *appAPI) mkdir(conn, dir, name string) error {
	if err := checkNames(dir, name); err != nil {
		return err
	}
	f, release, err := a.useToChange(conn, dir)
	if err != nil {
		return err
	}
	defer release()
	return f.Mkdir(f.Join(dir, name))
}

func (a *appAPI) rename(conn, dir, name, newName string) error {
	if err := checkNames(dir, name, newName); err != nil {
		return err
	}
	f, release, err := a.useToChange(conn, dir)
	if err != nil {
		return err
	}
	defer release()
	l, err := f.List(dir)
	if err != nil {
		return err
	}
	for _, e := range l {
		if e.Name == newName && !strings.EqualFold(name, newName) {
			return fmt.Errorf("%q already exists", newName)
		}
	}
	return f.Rename(f.Join(dir, name), f.Join(dir, newName))
}

func (a *appAPI) remove(conn, dir string, items []appItem) error {
	for _, it := range items {
		if err := checkNames(dir, it.Name); err != nil {
			return err
		}
	}
	f, release, err := a.useToChange(conn, dir)
	if err != nil {
		return err
	}
	defer release()
	for _, it := range items {
		if err := f.Remove(f.Join(dir, it.Name), it.Dir); err != nil {
			return fmt.Errorf("%s: %w", it.Name, err)
		}
	}
	return nil
}

// existing returns which of the items are already in dir.
func (a *appAPI) existing(conn, dir string, items []appItem) ([]string, error) {
	f, real, _, release, err := a.useAt(conn, dir)
	if err != nil {
		return nil, err
	}
	defer release()
	l, err := f.List(real)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, e := range l {
		have[e.Name] = true
	}
	var out []string
	for _, it := range items {
		if have[it.Name] {
			out = append(out, it.Name)
		}
	}
	return out, nil
}

// remoteSide checks that a transfer goes between this computer and a server, and returns the server.
func (a *appAPI) remoteSide(from, to string) (Session, error) {
	if (from == "local") == (to == "local") {
		return Session{}, errors.New("copy between this computer and a server")
	}
	id := from
	if from == "local" {
		id = to
	}
	a.connMu.Lock()
	defer a.connMu.Unlock()
	c := a.conns[id]
	if c == nil {
		return Session{}, errors.New("not connected")
	}
	return c.sess, nil
}

func (a *appAPI) openForJob(s Session) (FS, error) {
	a.dial.Lock()
	defer a.dial.Unlock()
	return openRemote(&s)
}

func (a *appAPI) newJob(label string) *appJob {
	j := &appJob{id: newID(), label: label, cancel: make(chan struct{}), started: time.Now()}
	a.connMu.Lock()
	a.jobs = append(a.jobs, j)
	a.connMu.Unlock()
	return j
}

func (a *appAPI) finish(j *appJob, err error) {
	a.connMu.Lock()
	defer a.connMu.Unlock()
	j.done, j.ended = true, time.Now()
	switch {
	case j.cancelled:
		j.err = "cancelled"
	case err != nil:
		j.err = err.Error()
	}
}

func (a *appAPI) copy(from, fromPath, to, toPath string, items []appItem, overwrite bool) (any, error) {
	if len(items) == 0 {
		return nil, errors.New("select something to copy")
	}
	if err := checkNames(fromPath); err != nil {
		return nil, err
	}
	for _, it := range items {
		if err := checkNames(toPath, it.Name); err != nil {
			return nil, err
		}
	}
	s, err := a.remoteSide(from, to)
	if err != nil {
		return nil, err
	}
	if to == "local" {
		if _, _, in := splitArchive(toPath); in {
			return nil, errInArchive
		}
	}
	if !overwrite {
		ex, err := a.existing(to, toPath, items)
		if err != nil {
			return nil, err
		}
		if len(ex) > 0 {
			return map[string]any{"exists": ex}, nil
		}
	}
	// the folder on this computer: upload from inside an archive, never download into one
	var here FS = localFS{}
	herePath, release := fromPath, func() {}
	if from == "local" {
		var inside string
		if here, inside, _, release, err = a.localSide(fromPath); err != nil {
			return nil, err
		}
		herePath = inside
	}
	label := items[0].Name
	if len(items) > 1 {
		label = fmt.Sprintf("%s and %d more", label, len(items)-1)
	}
	if from == "local" {
		label = "Upload " + label
	} else {
		label = "Download " + label
	}
	j := a.newJob(label)
	go func() {
		defer release()
		rf, err := a.openForJob(s)
		if err != nil {
			a.finish(j, err)
			return
		}
		defer rf.Close()
		src, dst, srcDir := here, rf, herePath
		if from != "local" {
			src, dst, srcDir = rf, FS(localFS{}), fromPath
		}
		var total int64
		var files int
		known, budget, deadline := true, 4000, time.Now().Add(2*time.Second)
		for _, it := range items {
			b, n, ok := scanPlan(src, src.Join(srcDir, it.Name), it.Dir, it.Size, &budget, deadline)
			if !ok {
				known = false
				break
			}
			total, files = total+b, files+n
		}
		if known {
			j.st.setPlan(total, files)
		}
		for _, it := range items {
			if err = copyTree(src, src.Join(srcDir, it.Name), it.Dir, dst, dst.Join(toPath, it.Name), &j.st, j.cancel); err != nil {
				break
			}
		}
		a.finish(j, err)
	}()
	return map[string]any{"job": j.id}, nil
}

// upload stores a file that was dropped on the window into a server folder.
func (a *appAPI) upload(conn, dir, name string, size int64, overwrite bool, body io.Reader) (any, error) {
	if conn == "local" {
		return nil, errors.New("drop files on the server side")
	}
	if err := checkNames(dir, name); err != nil {
		return nil, err
	}
	s, err := a.remoteSide("local", conn)
	if err != nil {
		return nil, err
	}
	if !overwrite {
		ex, err := a.existing(conn, dir, []appItem{{Name: name}})
		if err != nil {
			return nil, err
		}
		if len(ex) > 0 {
			return map[string]any{"exists": ex}, nil
		}
	}
	j := a.newJob("Upload " + name)
	err = func() error {
		rf, err := a.openForJob(s)
		if err != nil {
			return err
		}
		defer rf.Close()
		j.st.setFile(name, size)
		j.st.setPlan(size, 1)
		w, err := rf.Create(rf.Join(dir, name))
		if err != nil {
			return err
		}
		n, err := io.CopyBuffer(&countW{w: w, n: &j.st.done, sum: &j.st.sum, c: j.cancel}, body, make([]byte, 256*1024))
		if cerr := w.Close(); err == nil {
			err = cerr
		}
		if err == nil && size >= 0 && n != size {
			err = fmt.Errorf("only %d of %d bytes arrived", n, size)
		}
		return err
	}()
	a.finish(j, err)
	return map[string]any{"job": j.id}, err
}

func (j *appJob) stopLocked() {
	if !j.done && !j.cancelled {
		j.cancelled = true
		close(j.cancel)
	}
}

// cancelJob stops a running transfer, or removes a finished one from the list.
func (a *appAPI) cancelJob(id string) {
	a.connMu.Lock()
	defer a.connMu.Unlock()
	for i, j := range a.jobs {
		if j.id != id {
			continue
		}
		if j.done {
			a.jobs = append(a.jobs[:i], a.jobs[i+1:]...)
		} else {
			j.stopLocked()
		}
		return
	}
}

type appJobView struct {
	ID      string  `json:"id"`
	Label   string  `json:"label"`
	File    string  `json:"file"`
	Sum     int64   `json:"sum"`
	Plan    int64   `json:"plan"`
	Files   int     `json:"files"`
	Seconds float64 `json:"seconds"`
	Done    bool    `json:"done"`
	Error   string  `json:"error"`
}

func (a *appAPI) jobList() []appJobView {
	a.connMu.Lock()
	defer a.connMu.Unlock()
	out := []appJobView{}
	for _, j := range a.jobs {
		p := j.st.snap()
		end := j.ended
		if !j.done {
			end = time.Now()
		}
		out = append(out, appJobView{j.id, j.label, p.file, p.sum, p.plan, p.files, end.Sub(j.started).Seconds(), j.done, j.err})
	}
	return out
}
