package main

// Archives on this computer's side of the file manager: a path that goes through an archive
// file, such as downloads/site.zip/css, lists and copies what is inside it. Read only.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type appArchive struct {
	res   archiveResult
	stamp string // size and time of the file when it was opened
	refs  int    // listings and transfers using it now; guarded by appAPI.connMu
}

func (ar *appArchive) close() {
	if ar.res.tmp != "" {
		removeTemp(ar.res.tmp)
		return
	}
	_ = ar.res.fs.Close()
}

var errInArchive = errors.New("an archive is read only; choose a normal folder")

// splitArchive finds the archive file a path goes through, and the path inside it.
func splitArchive(p string) (file, inner string, ok bool) {
	if p == "" || p == drivesPath {
		return "", "", false
	}
	p = filepath.Clean(p)
	for cur := p; ; cur = filepath.Dir(cur) {
		st, err := os.Stat(cur)
		if err == nil {
			if !st.Mode().IsRegular() || archiveKind(cur) == "" {
				return "", "", false
			}
			inner, err := filepath.Rel(cur, p)
			return cur, inner, err == nil
		}
		if filepath.Dir(cur) == cur {
			return "", "", false
		}
	}
}

// localSide returns the file system that holds a local path, and the path within it.
func (a *appAPI) localSide(p string) (f FS, real string, inArchive bool, release func(), err error) {
	file, inner, ok := splitArchive(p)
	if !ok {
		return localFS{}, p, false, func() {}, nil
	}
	ar, err := a.archive(file)
	if err != nil {
		return nil, "", false, nil, fmt.Errorf("%s: %w", filepath.Base(file), err)
	}
	release = func() {
		a.connMu.Lock()
		ar.refs--
		a.connMu.Unlock()
	}
	if ar.res.tmp == "" { // a zip, read in place
		return ar.res.fs, path.Join(ar.res.root, filepath.ToSlash(inner)), true, release, nil
	}
	return ar.res.fs, filepath.Join(ar.res.root, inner), true, release, nil
}

// archive opens an archive file, or returns it if it is open and has not changed. It counts as in use.
func (a *appAPI) archive(file string) (*appArchive, error) {
	st, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	stamp := fmt.Sprint(st.Size(), " ", st.ModTime().UnixNano())
	a.connMu.Lock()
	if ar := a.archives[file]; ar != nil && ar.stamp == stamp {
		ar.refs++
		a.connMu.Unlock()
		return ar, nil
	}
	a.connMu.Unlock()
	res, err := openArchive(file) // may take a while, so without the lock
	if err != nil {
		return nil, err
	}
	if res.tmp != "" {
		dropLinks(res.tmp)
	}
	a.connMu.Lock()
	defer a.connMu.Unlock()
	ar := a.archives[file]
	if ar != nil && ar.stamp == stamp { // opened twice at once
		(&appArchive{res: res}).close()
	} else {
		if ar != nil && ar.refs == 0 {
			ar.close()
		}
		ar = &appArchive{res: res, stamp: stamp}
		if a.archives == nil {
			a.archives = map[string]*appArchive{}
		}
		a.archives[file] = ar
	}
	ar.refs++
	return ar, nil
}

// dropLinks removes links from an unpacked archive: one could point at a private file here.
func dropLinks(dir string) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type()&fs.ModeSymlink != 0 {
			_ = os.Remove(p)
		}
		return nil
	})
}

// closeArchives closes the archives not in use, except the one that holds keep, so a zip file
// is not kept open after the user has left it.
func (a *appAPI) closeArchives(keep string) {
	a.connMu.Lock()
	defer a.connMu.Unlock()
	for file, ar := range a.archives {
		if ar.refs == 0 && keep != file && !strings.HasPrefix(keep, file+string(filepath.Separator)) {
			ar.close()
			delete(a.archives, file)
		}
	}
}

// useAt is use for a folder: on this computer the folder may be inside an archive.
func (a *appAPI) useAt(conn, dir string) (f FS, real string, inArchive bool, release func(), err error) {
	if conn == "local" {
		return a.localSide(dir)
	}
	f, release, err = a.use(conn)
	return f, dir, false, release, err
}

// useToChange is useAt for steps that write, which an archive does not allow.
func (a *appAPI) useToChange(conn, dir string) (FS, func(), error) {
	f, _, inArchive, release, err := a.useAt(conn, dir)
	if err != nil {
		return nil, nil, err
	}
	if inArchive {
		release()
		return nil, nil, errInArchive
	}
	return f, release, nil
}
