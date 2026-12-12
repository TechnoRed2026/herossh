package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Archives in the file manager.
//
//	zip            browsed in place (nothing is extracted): entries stream straight to the server
//	tar/tgz/tbz    unpacked to a temp folder by us (stdlib), then browsed like a folder
//	rar/7z/xz/...  unpacked to a temp folder with 7-Zip, UnRAR/WinRAR or bsdtar when one is installed
//
// Temp folders are removed when you leave the archive, close the file manager or quit.

var errReadOnly = errors.New("archive is read-only")

// archiveKind: "zip", "tar", "ext" or "" (not an archive we can open).
func archiveKind(name string) string {
	n := strings.ToLower(name)
	has := func(sfx ...string) bool {
		for _, s := range sfx {
			if strings.HasSuffix(n, s) {
				return true
			}
		}
		return false
	}
	switch {
	case has(".zip", ".jar"):
		return "zip"
	case has(".tar", ".tar.gz", ".tgz", ".tar.bz2", ".tbz", ".tbz2"):
		return "tar"
	case has(".rar", ".7z", ".tar.xz", ".txz", ".tar.zst", ".tzst", ".cab"):
		return "ext"
	}
	return ""
}

// ───────────── zip, browsed in place ─────────────

type zipFS struct {
	f     *os.File
	files map[string]*zip.File            // "/a/b.txt" -> entry
	dirs  map[string]map[string]FileEntry // "/a" -> name -> entry
}

func openZipFS(file string) (*zipFS, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	zr, err := zip.NewReader(f, st.Size())
	if err != nil {
		f.Close()
		return nil, err
	}
	z := &zipFS{f: f, files: map[string]*zip.File{}, dirs: map[string]map[string]FileEntry{"/": {}}}
	for _, e := range zr.File {
		name := strings.ReplaceAll(e.Name, `\`, "/") // zips made on Windows
		clean := path.Clean("/" + name)              // also neutralises ../ tricks: nothing can leave "/"
		if clean == "/" {
			continue
		}
		if strings.HasSuffix(name, "/") || e.FileInfo().IsDir() {
			z.ensureDir(clean)
			if d := z.dirs[path.Dir(clean)]; d != nil {
				ent := d[path.Base(clean)]
				ent.MTime = e.Modified
				d[path.Base(clean)] = ent
			}
			continue
		}
		dir := path.Dir(clean)
		z.ensureDir(dir)
		z.dirs[dir][path.Base(clean)] = FileEntry{Name: path.Base(clean), Size: int64(e.UncompressedSize64), MTime: e.Modified, Mode: e.Mode().String()}
		z.files[clean] = e
	}
	return z, nil
}

func (z *zipFS) ensureDir(dir string) {
	if _, ok := z.dirs[dir]; ok {
		return
	}
	z.dirs[dir] = map[string]FileEntry{}
	parent := path.Dir(dir)
	z.ensureDir(parent)
	z.dirs[parent][path.Base(dir)] = FileEntry{Name: path.Base(dir), Dir: true}
}

func (z *zipFS) Name() string                          { return "zip" }
func (z *zipFS) Home() string                          { return "/" }
func (z *zipFS) Join(e ...string) string               { return path.Join(e...) }
func (z *zipFS) Dir(p string) string                   { return path.Dir(p) }
func (z *zipFS) ReadOnly() bool                        { return true }
func (z *zipFS) Close() error                          { return z.f.Close() }
func (z *zipFS) Mkdir(string) error                    { return errReadOnly }
func (z *zipFS) Remove(string, bool) error             { return errReadOnly }
func (z *zipFS) Rename(a, b string) error              { return errReadOnly }
func (z *zipFS) Create(string) (io.WriteCloser, error) { return nil, errReadOnly }

func (z *zipFS) List(dir string) ([]FileEntry, error) {
	d, ok := z.dirs[path.Clean("/"+dir)]
	if !ok {
		return nil, fmt.Errorf("%s: no such folder in the archive", dir)
	}
	out := make([]FileEntry, 0, len(d))
	for _, e := range d {
		out = append(out, e)
	}
	sortEntries(out)
	return out, nil
}

func (z *zipFS) Open(p string) (io.ReadCloser, int64, error) {
	e, ok := z.files[path.Clean("/"+p)]
	if !ok {
		return nil, 0, os.ErrNotExist
	}
	if e.Flags&0x1 != 0 {
		return nil, 0, fmt.Errorf("%s is password protected: extract it with 7-Zip/WinRAR first", path.Base(p))
	}
	rc, err := e.Open()
	if err != nil {
		return nil, 0, err
	}
	return rc, int64(e.UncompressedSize64), nil
}

// ───────────── temp folders ─────────────

var tmpDirs struct {
	sync.Mutex
	list []string
}

func newTempDir() (string, error) {
	d, err := os.MkdirTemp("", "herossh-x-")
	if err != nil {
		return "", err
	}
	tmpDirs.Lock()
	tmpDirs.list = append(tmpDirs.list, d)
	tmpDirs.Unlock()
	return d, nil
}

func removeTemp(dir string) {
	if dir == "" {
		return
	}
	_ = os.RemoveAll(dir)
	tmpDirs.Lock()
	for i, d := range tmpDirs.list {
		if d == dir {
			tmpDirs.list = append(tmpDirs.list[:i], tmpDirs.list[i+1:]...)
			break
		}
	}
	tmpDirs.Unlock()
}

// cleanupTemps removes every temp folder still around (called when the program exits).
func cleanupTemps() {
	tmpDirs.Lock()
	l := tmpDirs.list
	tmpDirs.list = nil
	tmpDirs.Unlock()
	for _, d := range l {
		_ = os.RemoveAll(d)
	}
}

// ───────────── tar / tgz / tbz (stdlib) ─────────────

// extractTar unpacks a .tar / .tar.gz / .tar.bz2 into dest. Only regular files and folders are
// written; links and devices are skipped, and no entry can land outside dest.
func extractTar(archive, dest string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	br := bufio.NewReader(f)
	var r io.Reader = br
	if head, _ := br.Peek(3); len(head) >= 2 && head[0] == 0x1f && head[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return err
		}
		defer gz.Close()
		r = gz
	} else if len(head) == 3 && string(head) == "BZh" {
		r = bzip2.NewReader(br)
	}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(h.Name, `\`, "/")), "/")
		if rel == "" || !filepath.IsLocal(filepath.FromSlash(rel)) {
			continue
		}
		target := filepath.Join(dest, filepath.FromSlash(rel))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, 0:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, tr)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		}
	}
}

// ───────────── rar / 7z / xz ... through an installed tool ─────────────

func programFiles() []string {
	var out []string
	for _, k := range []string{"ProgramFiles", "ProgramW6432", "ProgramFiles(x86)"} {
		if v := os.Getenv(k); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func findExe(names []string, under []string, rel string) string {
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	for _, base := range under {
		p := filepath.Join(base, rel)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

// extractCommands lists the command lines that could unpack archive into dest, best first.
func extractCommands(archive, dest string) [][]string {
	var out [][]string
	pfs := programFiles()
	sep := string(filepath.Separator)
	if strings.HasSuffix(strings.ToLower(archive), ".rar") {
		if exe := findExe([]string{"unrar", "UnRAR.exe"}, pfs, `WinRAR\UnRAR.exe`); exe != "" {
			out = append(out, []string{exe, "x", "-y", "-idq", "-p-", archive, dest + sep})
		}
		if exe := findExe([]string{"WinRAR.exe"}, pfs, `WinRAR\WinRAR.exe`); exe != "" {
			out = append(out, []string{exe, "x", "-ibck", "-y", "-p-", archive, dest + sep})
		}
	}
	if exe := findExe([]string{"7z", "7zz", "7za", "7zr"}, pfs, `7-Zip\7z.exe`); exe != "" {
		out = append(out, []string{exe, "x", "-y", "-bd", "-o" + dest, archive})
	}
	if exe := findExe([]string{"bsdtar"}, nil, ""); exe != "" {
		out = append(out, []string{exe, "-xf", archive, "-C", dest})
	} else if runtime.GOOS == "windows" { // Windows ships bsdtar as tar.exe
		if exe := findExe([]string{"tar"}, []string{os.Getenv("SystemRoot")}, `System32\tar.exe`); exe != "" {
			out = append(out, []string{exe, "-xf", archive, "-C", dest})
		}
	}
	return out
}

func lastLine(b []byte) string {
	l := strings.Split(strings.TrimSpace(string(b)), "\n")
	return strings.TrimSpace(l[len(l)-1])
}

func extractExternal(archive, dest string) error {
	cmds := extractCommands(archive, dest)
	if len(cmds) == 0 {
		return errors.New("no extractor found: install 7-Zip or WinRAR (UnRAR.exe) to open this kind of archive")
	}
	var last error
	for _, c := range cmds {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		out, err := exec.CommandContext(ctx, c[0], c[1:]...).CombinedOutput() // stdin is empty: a password prompt fails instead of hanging
		cancel()
		if err == nil {
			return nil
		}
		last = fmt.Errorf("%s: %v %s", filepath.Base(c[0]), err, lastLine(out))
	}
	return last
}

// ───────────── open ─────────────

// archiveResult is what a pane switches to when you enter an archive.
type archiveResult struct {
	fs   FS
	root string // the archive's top folder inside fs
	tmp  string // temp folder to delete when leaving ("" = none)
}

func openArchive(file string) (archiveResult, error) {
	switch archiveKind(file) {
	case "zip":
		z, err := openZipFS(file)
		if err == nil {
			return archiveResult{fs: z, root: "/"}, nil
		}
		if res, xerr := unpackTemp(file, extractExternal); xerr == nil {
			return res, nil
		}
		return archiveResult{}, err
	case "tar":
		return unpackTemp(file, extractTar)
	case "ext":
		return unpackTemp(file, extractExternal)
	}
	return archiveResult{}, fmt.Errorf("%s is not an archive type HeroSSH can open", filepath.Base(file))
}

func unpackTemp(file string, fn func(archive, dest string) error) (archiveResult, error) {
	tmp, err := newTempDir()
	if err != nil {
		return archiveResult{}, err
	}
	if err := fn(file, tmp); err != nil {
		removeTemp(tmp)
		return archiveResult{}, err
	}
	return archiveResult{fs: localFS{}, root: tmp, tmp: tmp}, nil
}
