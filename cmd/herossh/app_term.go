package main

// Terminals inside the graphical manager. The SSH channel is read by the program and streamed
// to the page; the page sends keystrokes back.

import (
	"errors"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

type appTerm struct {
	client   *ssh.Client
	sess     *ssh.Session
	stdin    io.WriteCloser
	out      chan []byte // small and bounded: a slow page slows the server down
	done     chan struct{}
	once     sync.Once
	attached atomic.Bool
	lastIn   atomic.Int64
	inMu     sync.Mutex
	mon      monState
}

func (t *appTerm) close() {
	t.once.Do(func() {
		close(t.done)
		_ = t.sess.Close()
		_ = t.client.Close()
	})
}

type chanWriter struct{ t *appTerm }

func (w chanWriter) Write(p []byte) (int, error) {
	b := append([]byte(nil), p...)
	select {
	case w.t.out <- b:
		return len(p), nil
	case <-w.t.done:
		return 0, io.ErrClosedPipe
	}
}

func clampSize(cols, rows int) (int, int) {
	if cols < 2 || cols > 1000 {
		cols = 80
	}
	if rows < 1 || rows > 500 {
		rows = 24
	}
	return cols, rows
}

// termOpen connects and starts a shell. Like connect, it first asks the page to trust a new
// server key or to sign in when that is needed.
func (a *appAPI) termOpen(id, user, pass string, cols, rows int) (any, error) {
	s, err := a.session(id)
	if err != nil {
		return nil, err
	}
	if s.Proto != "" {
		return nil, errors.New("an FTP session has no terminal")
	}
	if user != "" {
		s.User = user
	}
	if pass != "" {
		s.Password = encryptSecret(pass) // used for this connection only, not saved
		if s.KeyFile != "" && s.KeyPass == "" {
			s.KeyPass = encryptSecret(pass) // the same box unlocks a protected key
		}
	}
	a.dial.Lock()
	defer a.dial.Unlock()
	cfg := LoadSettings()
	if s.User == "" && cfg.DefaultUser == "" {
		return map[string]any{"needAuth": true, "needUser": true, "message": "This session has no user name."}, nil
	}
	client, err := dialSSH(&s)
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
	t, err := startShell(client, cfg, cols, rows)
	if err != nil {
		client.Close()
		return nil, err
	}
	key := newID()
	a.connMu.Lock()
	a.terms[key] = t
	a.connMu.Unlock()
	// a page that never starts reading must not leave a shell behind
	time.AfterFunc(30*time.Second, func() {
		if !t.attached.Load() {
			a.termClose(key)
		}
	})
	_ = a.change(func(st *Store) error {
		if x, ok := st.Find(id); ok && x.ID == id {
			x.LastUsed = time.Now().Unix()
			st.Upsert(x)
		}
		return nil
	})
	return map[string]any{"term": key}, nil
}

func startShell(client *ssh.Client, cfg Settings, cols, rows int) (*appTerm, error) {
	sess, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	cols, rows = clampSize(cols, rows)
	_ = sess.Setenv("COLORTERM", "truecolor")
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.IUTF8: 1, ssh.TTY_OP_ISPEED: 115200, ssh.TTY_OP_OSPEED: 115200}
	if err := sess.RequestPty(cfg.TermType, rows, cols, modes); err != nil {
		return nil, err
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		return nil, err
	}
	t := &appTerm{client: client, sess: sess, stdin: stdin, out: make(chan []byte, 32), done: make(chan struct{})}
	sess.Stdout, sess.Stderr = chanWriter{t}, chanWriter{t}
	if err := sess.Shell(); err != nil {
		return nil, err
	}
	t.lastIn.Store(time.Now().UnixNano())
	go func() {
		_ = sess.Wait() // returns once both outputs are copied
		close(t.out)
	}()
	go func() {
		keep := time.Duration(cfg.KeepAlive) * time.Second
		if keep <= 0 {
			keep = time.Hour
		}
		alive, idle := time.NewTicker(keep), time.NewTicker(5*time.Second)
		defer alive.Stop()
		defer idle.Stop()
		for {
			select {
			case <-t.done:
				return
			case <-alive.C:
				if cfg.KeepAlive > 0 {
					_, _, _ = client.SendRequest("keepalive@openssh.com", true, nil)
				}
			case <-idle.C:
				if cfg.IdleTimeout > 0 && time.Since(time.Unix(0, t.lastIn.Load())) >= time.Duration(cfg.IdleTimeout)*time.Minute {
					t.close()
					return
				}
			}
		}
	}()
	return t, nil
}

func (a *appAPI) term(key string) *appTerm {
	a.connMu.Lock()
	defer a.connMu.Unlock()
	return a.terms[key]
}

func (a *appAPI) termClose(key string) {
	a.connMu.Lock()
	t := a.terms[key]
	delete(a.terms, key)
	a.connMu.Unlock()
	if t != nil {
		t.close()
	}
}

func (a *appAPI) termResize(key string, cols, rows int) {
	if t := a.term(key); t != nil {
		cols, rows = clampSize(cols, rows)
		_ = t.sess.WindowChange(rows, cols)
	}
}

func (a *appAPI) termInput(key string, data []byte) error {
	t := a.term(key)
	if t == nil {
		return errors.New("that terminal is closed")
	}
	t.inMu.Lock()
	defer t.inMu.Unlock()
	t.lastIn.Store(time.Now().UnixNano())
	_, err := t.stdin.Write(data)
	return err
}

// termStream sends the shell's output to the page until the shell ends or the page goes away.
func (a *appAPI) termStream(w http.ResponseWriter, r *http.Request, key string) {
	t := a.term(key)
	fl, ok := w.(http.Flusher)
	if t == nil || !ok || !t.attached.CompareAndSwap(false, true) {
		http.Error(w, "no such terminal", http.StatusNotFound)
		return
	}
	defer a.termClose(key)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	fl.Flush()
	for {
		select {
		case b, ok := <-t.out:
			if !ok {
				return
			}
			if _, err := w.Write(b); err != nil {
				return
			}
			fl.Flush()
		case <-r.Context().Done():
			return
		case <-t.done:
			return
		}
	}
}
