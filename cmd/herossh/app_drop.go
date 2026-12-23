package main

// Files and folders dropped on the window. The page reads them and sends the files one by one;
// one drop is one transfer, with one connection for all of it.

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
)

type appDrop struct {
	mu   sync.Mutex // one step at a time: the connection is one
	job  *appJob
	fs   FS
	dir  string
	made map[string]bool // folders known to be there
}

// dropBegin opens the transfer for a drop into a server folder.
func (a *appAPI) dropBegin(conn, dir, label string, total int64, files int) (any, error) {
	if conn == "local" {
		return nil, errors.New("drop files on the server side")
	}
	if err := checkNames(dir); err != nil {
		return nil, err
	}
	s, err := a.remoteSide("local", conn)
	if err != nil {
		return nil, err
	}
	j := a.newJob("Upload " + label)
	f, err := a.openForJob(s)
	if err != nil {
		a.finish(j, err)
		return nil, err
	}
	j.st.setPlan(total, files)
	id := newID()
	a.connMu.Lock()
	defer a.connMu.Unlock()
	if a.drops == nil {
		a.drops = map[string]*appDrop{}
	}
	a.drops[id] = &appDrop{job: j, fs: f, dir: dir, made: map[string]bool{}}
	return map[string]any{"drop": id, "job": j.id}, nil
}

func (a *appAPI) drop(id string) (*appDrop, error) {
	a.connMu.Lock()
	defer a.connMu.Unlock()
	d := a.drops[id]
	if d == nil {
		return nil, errors.New("that transfer has ended")
	}
	return d, nil
}

// folder makes sure the folder sub ("a/b", or "" for none) exists below the target.
func (d *appDrop) folder(sub string) (string, error) {
	at := d.dir
	if sub == "" {
		return at, nil
	}
	for _, name := range strings.Split(sub, "/") {
		if !safeName(name) {
			return "", fmt.Errorf("%q is not a valid folder name", name)
		}
		at = d.fs.Join(at, name)
		if d.made[at] {
			continue
		}
		if err := d.fs.Mkdir(at); err != nil {
			if _, lerr := d.fs.List(at); lerr != nil { // already there is fine
				return "", fmt.Errorf("%s: %w", sub, err)
			}
		}
		d.made[at] = true
	}
	return at, nil
}

func (d *appDrop) cancelled() error {
	select {
	case <-d.job.cancel:
		return errors.New("cancelled")
	default:
		return nil
	}
}

// dropFolder creates a dropped folder, also when it is empty.
func (a *appAPI) dropFolder(id, sub string) error {
	d, err := a.drop(id)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.cancelled(); err != nil {
		return err
	}
	_, err = d.folder(sub)
	return err
}

// dropFile stores one dropped file, replacing one of the same name: the page has asked first.
func (a *appAPI) dropFile(id, sub, name string, size int64, body io.Reader) error {
	d, err := a.drop(id)
	if err != nil {
		return err
	}
	if !safeName(name) {
		return fmt.Errorf("%q is not a valid file name", name)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.cancelled(); err != nil {
		return err
	}
	dir, err := d.folder(sub)
	if err != nil {
		return err
	}
	j := d.job
	j.st.setFile(name, size)
	w, err := d.fs.Create(d.fs.Join(dir, name))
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
	if err == nil {
		j.st.fileDone()
	}
	return err
}

// dropEnd closes a drop. failed says why it stopped early, if it did.
func (a *appAPI) dropEnd(id, failed string) {
	a.connMu.Lock()
	d := a.drops[id]
	delete(a.drops, id)
	a.connMu.Unlock()
	if d == nil {
		return
	}
	d.mu.Lock()
	_ = d.fs.Close()
	d.mu.Unlock()
	var err error
	if failed != "" {
		err = errors.New(failed)
	}
	a.finish(d.job, err)
}
