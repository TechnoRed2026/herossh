package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
)

// In the GUI window the SSH session runs inside this process (no ConPTY in between):
// everything we print goes to `con` (-> xterm.js) and keystrokes from xterm.js arrive in guiIO.
var (
	con      io.Writer   = os.Stdout
	guiIO    *guiConsole // nil = real console
	inWindow bool        // running as `--window` (own terminal window)
)

type guiConsole struct {
	mu         sync.Mutex
	buf        []byte
	sig        chan struct{}
	resize     chan struct{} // poked when the window size changes, so ssh learns of it at once
	cols, rows atomic.Int32
}

func newGuiConsole() *guiConsole {
	g := &guiConsole{sig: make(chan struct{}, 1), resize: make(chan struct{}, 1)}
	g.cols.Store(120)
	g.rows.Store(30)
	return g
}

// setSize records the xterm.js size and wakes the resize watcher.
func (g *guiConsole) setSize(cols, rows int) {
	if cols <= 0 || rows <= 0 {
		return
	}
	g.cols.Store(int32(cols))
	g.rows.Store(int32(rows))
	select {
	case g.resize <- struct{}{}:
	default:
	}
}

// push is called for every chunk xterm.js sends; it never blocks.
func (g *guiConsole) push(s string) {
	g.mu.Lock()
	g.buf = append(g.buf, s...)
	g.mu.Unlock()
	select {
	case g.sig <- struct{}{}:
	default:
	}
}

func (g *guiConsole) read(p []byte, cancel <-chan struct{}) (int, error) {
	for {
		g.mu.Lock()
		if len(g.buf) > 0 {
			n := copy(p, g.buf)
			g.buf = g.buf[n:]
			g.mu.Unlock()
			return n, nil
		}
		g.mu.Unlock()
		select {
		case <-g.sig:
		case <-cancel:
			return 0, io.EOF
		}
	}
}

// guiReader is a cancellable view of the input (satisfies cancelreader.CancelReader).
type guiReader struct {
	g    *guiConsole
	c    chan struct{}
	once sync.Once
}

func (g *guiConsole) reader() *guiReader { return &guiReader{g: g, c: make(chan struct{})} }

func (r *guiReader) Read(p []byte) (int, error) { return r.g.read(p, r.c) }
func (r *guiReader) Cancel() bool               { r.once.Do(func() { close(r.c) }); return true }
func (r *guiReader) Close() error               { r.Cancel(); return nil }

// readLine: cooked-mode line editing with echo (or without, for passwords).
func (g *guiConsole) readLine(echo bool) (string, error) {
	var line []rune
	var part []byte
	esc := 0
	var one [1]byte
	for {
		if _, err := g.read(one[:], nil); err != nil {
			return "", err
		}
		b := one[0]
		switch {
		case esc == 1:
			if b == '[' || b == 'O' {
				esc = 2
			} else {
				esc = 0
			}
			continue
		case esc == 2:
			if b >= 0x40 && b <= 0x7e {
				esc = 0
			}
			continue
		}
		switch b {
		case 0x1b:
			esc = 1
		case '\r', '\n':
			fmt.Fprint(con, "\r\n")
			return string(line), nil
		case 0x03:
			fmt.Fprint(con, "^C\r\n")
			return "", errors.New("interrupted")
		case 0x7f, 0x08:
			if len(line) > 0 {
				line = line[:len(line)-1]
				if echo {
					fmt.Fprint(con, "\b \b")
				}
			}
		default:
			if b < 0x20 {
				continue
			}
			part = append(part, b)
			if utf8.FullRune(part) {
				r, _ := utf8.DecodeRune(part)
				part = part[:0]
				line = append(line, r)
				if echo {
					fmt.Fprint(con, string(r))
				}
			}
		}
	}
}

// windowSession is what the GUI window runs: unlock the store, find the session, connect.
// When it fails or drops, the window stays open: Enter closes it, r + Enter connects again.
func windowSession(name string) {
	for {
		err := connectOnce(name)
		if err == nil {
			return
		}
		fmt.Fprintf(con, "\r\n%s%s %v%s\r\n\r\n  Enter = close, r + Enter = reconnect: ", aRed, icon("cross"), err, aRst)
		if !strings.EqualFold(readLine(), "r") {
			return
		}
		fmt.Fprint(con, "\r\n")
	}
}

func connectOnce(name string) error {
	st, err := LoadStore()
	if err != nil {
		return err
	}
	for i := range st.Sessions {
		s := st.Sessions[i]
		if strings.EqualFold(s.Name, name) || strings.EqualFold(s.Host, name) {
			return runSession(&s)
		}
	}
	return fmt.Errorf("no session named %q", name)
}
