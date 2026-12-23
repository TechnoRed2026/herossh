package main

import (
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jlaffaye/ftp"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// FileEntry is one row of a directory listing.
type FileEntry struct {
	Name  string
	Size  int64
	Dir   bool
	MTime time.Time
	Mode  string
	Up    bool // synthetic ".." row (go to the parent folder / leave the archive)
}

// readOnlyFS is implemented by file systems that cannot be written to (archives).
type readOnlyFS interface{ ReadOnly() bool }

func isReadOnly(f FS) bool {
	r, ok := f.(readOnlyFS)
	return ok && r.ReadOnly()
}

// FS is a minimal file system abstraction: local disk, SFTP, FTP/FTPS.
type FS interface {
	Name() string
	Home() string
	Join(elem ...string) string
	Dir(p string) string
	List(dir string) ([]FileEntry, error)
	Open(p string) (io.ReadCloser, int64, error)
	Create(p string) (io.WriteCloser, error)
	Mkdir(p string) error
	Remove(p string, dir bool) error // dir: recursive
	Rename(from, to string) error
	Close() error
}

func sortEntries(l []FileEntry) {
	sort.SliceStable(l, func(i, j int) bool {
		if l[i].Dir != l[j].Dir {
			return l[i].Dir
		}
		return strings.ToLower(l[i].Name) < strings.ToLower(l[j].Name)
	})
}

// ───────────── local ─────────────

type localFS struct{}

func (localFS) Name() string { return "local" }
func (localFS) Home() string {
	h, _ := os.UserHomeDir()
	if h == "" {
		h = "."
	}
	return h
}
func (localFS) Join(e ...string) string { return filepath.Join(e...) }
func (localFS) Dir(p string) string     { return filepath.Dir(p) }
func (localFS) List(dir string) ([]FileEntry, error) {
	if dir == "" { // "This PC": the list of drives (Windows only; empty elsewhere)
		return listDrives(), nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []FileEntry
	for _, e := range ents {
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, FileEntry{Name: e.Name(), Size: fi.Size(), Dir: e.IsDir(), MTime: fi.ModTime(), Mode: fi.Mode().String()})
	}
	sortEntries(out)
	return out, nil
}
func (localFS) Open(p string) (io.ReadCloser, int64, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, fi.Size(), nil
}
func (localFS) Create(p string) (io.WriteCloser, error) { return os.Create(p) }
func (localFS) Mkdir(p string) error                    { return os.MkdirAll(p, 0o755) }
func (localFS) Remove(p string, dir bool) error {
	if dir {
		return os.RemoveAll(p)
	}
	return os.Remove(p)
}
func (localFS) Rename(a, b string) error { return os.Rename(a, b) }
func (localFS) Close() error             { return nil }

// ───────────── SFTP (over the same ssh stack: proxy, keys, host-key policy) ─────────────

type sftpFS struct {
	c  *sftp.Client
	sc *ssh.Client
	nm string
}

// dialSSH opens an authenticated ssh client for the session (used by SFTP).
func dialSSH(s *Session) (*ssh.Client, error) {
	gset = LoadSettings()
	port := s.Port
	if port == 0 {
		port = gset.DefaultPort
	}
	user := s.User
	if user == "" {
		user = gset.DefaultUser
	}
	if user == "" {
		return nil, fmt.Errorf("no username set for this session (edit it with e)")
	}
	target := net.JoinHostPort(s.Host, strconv.Itoa(port))
	auths, cleanup := buildAuthQuiet(s, user)
	defer cleanup()
	cfg := &ssh.ClientConfig{User: user, Auth: auths, HostKeyCallback: hostKeyQuiet,
		Timeout: time.Duration(gset.ConnectTimeout) * time.Second}
	conn, err := dialVia(resolveProxy(s), target)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(time.Duration(gset.ConnectTimeout)*time.Second + 20*time.Second))
	c, chans, reqs, err := ssh.NewClientConn(conn, target, cfg)
	if err != nil {
		conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

func openSFTP(s *Session) (FS, error) {
	sc, err := dialSSH(s)
	if err != nil {
		return nil, err
	}
	c, err := sftp.NewClient(sc, sftp.MaxPacket(1<<15), sftp.UseConcurrentWrites(true))
	if err != nil {
		sc.Close()
		return nil, fmt.Errorf("sftp subsystem: %w", err)
	}
	keepAlive(sc)
	return &sftpFS{c: c, sc: sc, nm: "sftp"}, nil
}

// keepAlive pings the server every 30 s for as long as the connection lives. Firewalls, NATs and
// sshd itself drop connections that stay quiet (you read a folder, think for a minute, press y -
// and the next transfer fails with "timeout" / "EOF").
func keepAlive(c *ssh.Client) {
	gone := make(chan struct{})
	go func() { _ = c.Wait(); close(gone) }()
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-gone:
				return
			case <-t.C:
				if _, _, err := c.SendRequest("keepalive@openssh.com", true, nil); err != nil {
					return
				}
			}
		}
	}()
}

func (f *sftpFS) Name() string { return f.nm }
func (f *sftpFS) Home() string {
	if w, err := f.c.Getwd(); err == nil {
		return w
	}
	return "/"
}
func (f *sftpFS) Join(e ...string) string { return path.Join(e...) }
func (f *sftpFS) Dir(p string) string     { return path.Dir(p) }
func (f *sftpFS) List(dir string) ([]FileEntry, error) {
	l, err := f.c.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []FileEntry
	for _, fi := range l {
		d := fi.IsDir()
		if fi.Mode()&os.ModeSymlink != 0 { // follow symlinks to know if it is a dir
			if st, err := f.c.Stat(path.Join(dir, fi.Name())); err == nil {
				d = st.IsDir()
			}
		}
		out = append(out, FileEntry{Name: fi.Name(), Size: fi.Size(), Dir: d, MTime: fi.ModTime(), Mode: fi.Mode().String()})
	}
	sortEntries(out)
	return out, nil
}
func (f *sftpFS) Open(p string) (io.ReadCloser, int64, error) {
	r, err := f.c.Open(p)
	if err != nil {
		return nil, 0, err
	}
	st, err := r.Stat()
	if err != nil {
		r.Close()
		return nil, 0, err
	}
	return r, st.Size(), nil
}
func (f *sftpFS) Create(p string) (io.WriteCloser, error) { return f.c.Create(p) }
func (f *sftpFS) Mkdir(p string) error                    { return f.c.MkdirAll(p) }
func (f *sftpFS) Remove(p string, dir bool) error {
	if dir {
		return f.c.RemoveAll(p)
	}
	return f.c.Remove(p)
}
func (f *sftpFS) Rename(a, b string) error { return f.c.Rename(a, b) }
func (f *sftpFS) Close() error {
	f.c.Close()
	return f.sc.Close()
}

// ───────────── FTP / FTPS ─────────────

type ftpFS struct {
	c  *ftp.ServerConn
	nm string
}

func openFTP(s *Session, tlsMode string) (FS, error) {
	gset = LoadSettings()
	port := s.Port
	if port == 0 {
		port = 21
	}
	addr := net.JoinHostPort(s.Host, strconv.Itoa(port))
	to := time.Duration(gset.ConnectTimeout) * time.Second
	opts := []ftp.DialOption{ftp.DialWithTimeout(to), ftp.DialWithDisabledEPSV(false)}
	if px := resolveProxy(s); px.Type != "" {
		opts = append(opts, ftp.DialWithDialFunc(func(_, a string) (net.Conn, error) { return dialVia(px, a) }))
	}
	tcfg := &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
	switch tlsMode {
	case "ftps": // explicit TLS (AUTH TLS)
		opts = append(opts, ftp.DialWithExplicitTLS(tcfg))
	case "ftps-implicit":
		opts = append(opts, ftp.DialWithTLS(tcfg))
	}
	c, err := ftp.Dial(addr, opts...)
	if err != nil {
		return nil, err
	}
	user, pass := s.User, decryptSecret(s.Password)
	if user == "" {
		user, pass = "anonymous", "herossh@"
	}
	if err := c.Login(user, pass); err != nil {
		c.Quit()
		return nil, err
	}
	nm := "ftp"
	if tlsMode != "" {
		nm = "ftps"
	}
	return &ftpFS{c: c, nm: nm}, nil
}

func (f *ftpFS) Name() string { return f.nm }
func (f *ftpFS) Home() string {
	if d, err := f.c.CurrentDir(); err == nil && d != "" {
		return d
	}
	return "/"
}
func (f *ftpFS) Join(e ...string) string { return path.Join(e...) }
func (f *ftpFS) Dir(p string) string     { return path.Dir(p) }
func (f *ftpFS) List(dir string) ([]FileEntry, error) {
	l, err := f.c.List(dir)
	if err != nil {
		return nil, err
	}
	var out []FileEntry
	for _, e := range l {
		if e.Name == "." || e.Name == ".." {
			continue
		}
		out = append(out, FileEntry{Name: e.Name, Size: int64(e.Size), Dir: e.Type == ftp.EntryTypeFolder, MTime: e.Time})
	}
	sortEntries(out)
	return out, nil
}

type ftpReader struct{ *ftp.Response }

func (f *ftpFS) Open(p string) (io.ReadCloser, int64, error) {
	var size int64
	if sz, err := f.c.FileSize(p); err == nil {
		size = sz
	}
	r, err := f.c.Retr(p)
	if err != nil {
		return nil, 0, err
	}
	return r, size, nil
}

type ftpWriter struct {
	pw   *io.PipeWriter
	done chan error
}

func (w *ftpWriter) Write(b []byte) (int, error) { return w.pw.Write(b) }
func (w *ftpWriter) Close() error {
	w.pw.Close()
	return <-w.done
}

func (f *ftpFS) Create(p string) (io.WriteCloser, error) {
	pr, pw := io.Pipe()
	w := &ftpWriter{pw: pw, done: make(chan error, 1)}
	go func() {
		err := f.c.Stor(p, pr)
		pr.CloseWithError(err)
		w.done <- err
	}()
	return w, nil
}
func (f *ftpFS) Mkdir(p string) error { return f.c.MakeDir(p) }
func (f *ftpFS) Remove(p string, dir bool) error {
	if dir {
		return f.c.RemoveDirRecur(p)
	}
	return f.c.Delete(p)
}
func (f *ftpFS) Rename(a, b string) error { return f.c.Rename(a, b) }
func (f *ftpFS) Close() error             { return f.c.Quit() }

// openRemote picks the backend from the session protocol.
func openRemote(s *Session) (FS, error) {
	switch s.Proto {
	case "ftp":
		return openFTP(s, "")
	case "ftps":
		return openFTP(s, "ftps")
	case "ftps-implicit":
		return openFTP(s, "ftps-implicit")
	}
	return openSFTP(s)
}

// ───────────── transfers ─────────────

type countW struct {
	w   io.Writer
	n   *int64 // bytes of the current file
	sum *int64 // bytes of the whole transfer (may be nil)
	c   <-chan struct{}
}

func (c *countW) Write(b []byte) (int, error) {
	select {
	case <-c.c:
		return 0, fmt.Errorf("cancelled")
	default:
	}
	n, err := c.w.Write(b)
	atomicAdd(c.n, int64(n))
	if c.sum != nil {
		atomicAdd(c.sum, int64(n))
	}
	return n, err
}

// safeName reports whether n is a plain file name (no path inside it).
func safeName(n string) bool {
	return n != "" && n != "." && n != ".." && !strings.ContainsRune(n, '/') && !strings.ContainsRune(n, filepath.Separator)
}

// copyTree copies a file or directory src(on a) -> dst(on b).
func copyTree(a FS, src string, isDir bool, b FS, dst string, st *progressState, cancel <-chan struct{}) error {
	if isDir {
		if err := b.Mkdir(dst); err != nil {
			if _, lerr := b.List(dst); lerr != nil { // already there is fine: merge into it
				return err
			}
		}
		l, err := a.List(src)
		if err != nil {
			return err
		}
		for _, e := range l {
			if !safeName(e.Name) { // a hostile server must not be able to write outside dst
				return fmt.Errorf("refusing unsafe file name %q", e.Name)
			}
			if err := copyTree(a, a.Join(src, e.Name), e.Dir, b, b.Join(dst, e.Name), st, cancel); err != nil {
				return err
			}
		}
		return nil
	}
	r, size, err := a.Open(src)
	if err != nil {
		return err
	}
	defer r.Close()
	st.setFile(path.Base(strings.ReplaceAll(src, `\`, "/")), size)
	w, err := b.Create(dst)
	if err != nil {
		return err
	}
	_, err = io.CopyBuffer(&countW{w: w, n: &st.done, sum: &st.sum, c: cancel}, r, make([]byte, 256*1024))
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	st.fileDone()
	return err
}
