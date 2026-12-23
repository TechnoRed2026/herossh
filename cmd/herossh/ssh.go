package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kayrus/putty"
	"github.com/muesli/cancelreader"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
	"golang.org/x/term"
)

const (
	aPink  = "\x1b[38;2;255;78;205m"
	aCyan  = "\x1b[38;2;0;229;255m"
	aDim   = "\x1b[38;2;108;111;147m"
	aRed   = "\x1b[38;2;255;85;119m"
	aGreen = "\x1b[38;2;61;255;162m"
	aYel   = "\x1b[38;2;255;209;102m"
	aBold  = "\x1b[1m"
	aRst   = "\x1b[0m"
)

// sshExec plugs into tea.Exec: the TUI releases the console, we own it, then hand it back.
type sshExec struct{ s Session }

func (e *sshExec) SetStdin(io.Reader)  {}
func (e *sshExec) SetStdout(io.Writer) {}
func (e *sshExec) SetStderr(io.Writer) {}

func (e *sshExec) Run() error {
	err := runSession(&e.s)
	if err != nil {
		fmt.Fprintf(con, "\r\n  %s%s  %v%s\r\n\r\n  %spress Enter to return to HeroSSH…%s", aRed, icon("cross"), err, aRst, aDim, aRst)
		readLine()
	}
	return err
}

// readLine reads one cooked-mode line without over-buffering stdin.
func readLine() string {
	if guiIO != nil {
		l, _ := guiIO.readLine(true)
		return strings.TrimSpace(l)
	}
	var b []byte
	buf := make([]byte, 1)
	for {
		n, err := os.Stdin.Read(buf)
		if n > 0 {
			if buf[0] == '\n' {
				break
			}
			if buf[0] != '\r' {
				b = append(b, buf[0])
			}
		}
		if err != nil {
			break
		}
	}
	return strings.TrimSpace(string(b))
}

// noPrompt is set by the graphical interface: it has no console to type a secret into.
var noPrompt bool

func readSecret(prompt string) (string, error) {
	if noPrompt {
		return "", errors.New("a passphrase is needed: save it in the session")
	}
	fmt.Fprint(con, aCyan+prompt+aRst)
	if guiIO != nil {
		return guiIO.readLine(false)
	}
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprint(con, "\r\n")
	return string(b), err
}

var gset = defaultSettings() // loaded at session start

func runSession(s *Session) error {
	restore := enableVT()
	defer restore()
	gset = LoadSettings()

	port := s.Port
	if port == 0 {
		port = gset.DefaultPort
	}
	target := net.JoinHostPort(s.Host, strconv.Itoa(port))
	px := resolveProxy(s)

	fmt.Fprint(con, "\x1b[0m\x1b[2J\x1b[H")
	fmt.Fprintf(con, "\x1b]0;HeroSSH - %s\x07", s.Name)
	fmt.Fprintf(con, "%s%s HeroSSH%s %s→%s %s%s%s\r\n", aPink, icon("term"), aRst, aDim, aRst, aBold, s.Name, aRst)
	fmt.Fprintf(con, "%s  %s  via %s%s\r\n\r\n", aDim, target, px.String(), aRst)

	user := s.User
	if user == "" {
		user = gset.DefaultUser
	}
	if user == "" {
		fmt.Fprint(con, aCyan+"login as: "+aRst)
		if user = readLine(); user == "" {
			return errors.New("no username")
		}
	}

	auths, cleanup := buildAuth(s, user)
	defer cleanup()

	cfg := &ssh.ClientConfig{
		User:            user,
		Auth:            auths,
		HostKeyCallback: checkHostKey,
		BannerCallback: func(msg string) error {
			fmt.Fprint(con, aDim+strings.ReplaceAll(msg, "\n", "\r\n")+aRst)
			return nil
		},
		Timeout: time.Duration(gset.ConnectTimeout) * time.Second,
		Config: ssh.Config{ // fastest AEAD ciphers first
			Ciphers: []string{"chacha20-poly1305@openssh.com", "aes128-gcm@openssh.com", "aes256-gcm@openssh.com", "aes128-ctr", "aes256-ctr"},
		},
	}

	stop := spin(con, "connecting to "+s.Host)
	t0 := time.Now()
	conn, err := dialVia(px, target)
	stop()
	if err != nil {
		return fmt.Errorf("dial %s via %s: %w", target, px.String(), err)
	}
	fmt.Fprintf(con, "%s%s%s reachable %s(%dms)%s\r\n", aGreen, icon("check"), aRst, aDim, time.Since(t0).Milliseconds(), aRst)
	_ = conn.SetDeadline(time.Now().Add(3 * time.Minute)) // handshake + prompts
	c, chans, reqs, err := ssh.NewClientConn(conn, target, cfg)
	if err != nil {
		conn.Close()
		return err
	}
	_ = conn.SetDeadline(time.Time{})
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true) // no Nagle: keystrokes go out immediately
	}
	client := ssh.NewClient(c, chans, reqs)
	defer client.Close()
	return shell(client)
}

func shell(client *ssh.Client) error {
	sess, err := client.NewSession()
	if err != nil {
		return err
	}
	defer sess.Close()

	inFd := int(os.Stdin.Fd())
	w, h, err := termSize()
	if err != nil {
		w, h = 120, 30
	}
	_ = sess.Setenv("COLORTERM", "truecolor") // honoured if server AcceptEnv allows
	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.IUTF8:         1,
		ssh.TTY_OP_ISPEED: 115200,
		ssh.TTY_OP_OSPEED: 115200,
	}
	if err := sess.RequestPty(gset.TermType, h, w, modes); err != nil {
		return fmt.Errorf("pty: %w", err)
	}
	sess.Stderr = con
	outPipe, err := sess.StdoutPipe()
	if err != nil {
		return err
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		return err
	}

	var cr cancelreader.CancelReader
	if guiIO != nil {
		cr = guiIO.reader()
	} else {
		if old, err := term.MakeRaw(inFd); err == nil {
			defer term.Restore(inFd, old)
		}
		if cr, err = cancelreader.NewReader(os.Stdin); err != nil { // VT input mode, cancellable
			return err
		}
	}
	defer cr.Close()

	if err := sess.Shell(); err != nil {
		return err
	}
	var lastIn atomic.Int64
	lastIn.Store(time.Now().UnixNano())
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := cr.Read(buf)
			if n > 0 {
				lastIn.Store(time.Now().UnixNano())
				if _, werr := stdin.Write(buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	outDone := make(chan struct{})
	go func() { // big reads → fewer console writes → smoother scrolling
		defer close(outDone)
		_, _ = io.CopyBuffer(con, outPipe, make([]byte, 64*1024))
	}()

	done := make(chan struct{})
	go func() { // Windows has no SIGWINCH → poll
		every := 60 * time.Millisecond
		var wake <-chan struct{}
		if guiIO != nil { // the window pokes us on resize; the ticker is only a safety net
			every, wake = time.Second, guiIO.resize
		}
		t := time.NewTicker(every)
		defer t.Stop()
		lw, lh := w, h
		check := func() {
			if nw, nh, err := termSize(); err == nil && (nw != lw || nh != lh) {
				lw, lh = nw, nh
				_ = sess.WindowChange(nh, nw)
			}
		}
		for {
			select {
			case <-done:
				return
			case <-t.C:
				check()
			case <-wake:
				check()
			}
		}
	}()
	if gset.IdleTimeout > 0 {
		limit := time.Duration(gset.IdleTimeout) * time.Minute
		go func() {
			t := time.NewTicker(5 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-done:
					return
				case <-t.C:
					if time.Since(time.Unix(0, lastIn.Load())) >= limit {
						fmt.Fprintf(con, "\r\n%s%s idle timeout (%d min) - disconnecting%s\r\n", aYel, icon("cross"), gset.IdleTimeout, aRst)
						_ = client.Close()
						return
					}
				}
			}
		}()
	}
	go func() {
		if gset.KeepAlive <= 0 {
			return
		}
		t := time.NewTicker(time.Duration(gset.KeepAlive) * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				_, _, _ = client.SendRequest("keepalive@openssh.com", true, nil)
			}
		}
	}()

	err = sess.Wait()
	<-outDone // flush remaining output before resetting modes
	close(done)
	cr.Cancel()
	// undo modes a remote app may have left on (mouse, bracketed paste, alt screen)
	fmt.Fprint(con, "\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?2004l\x1b[?1049l\x1b[0m\x1b[?25h\r\n")

	var exitErr *ssh.ExitError
	var missing *ssh.ExitMissingError
	if err == nil || errors.As(err, &exitErr) || errors.As(err, &missing) || errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// ───────────── auth ─────────────

func buildAuth(s *Session, user string) ([]ssh.AuthMethod, func()) {
	var methods []ssh.AuthMethod
	var signers []ssh.Signer
	cleanup := func() {}

	if s.KeyFile != "" {
		if sg, err := loadKey(expandPath(s.KeyFile), decryptSecret(s.KeyPass)); err != nil {
			fmt.Fprintf(con, "%s%s key: %v%s\r\n", aYel, icon("key"), err, aRst)
		} else {
			signers = append(signers, sg)
		}
	}
	if s.KeyFile == "" && gset.DefaultKey != "" {
		if sg, err := loadKey(expandPath(gset.DefaultKey), ""); err == nil {
			signers = append(signers, sg)
		} else {
			fmt.Fprintf(con, "%s%s default key: %v%s\r\n", aYel, icon("key"), err, aRst)
		}
	}
	if s.UseAgent || gset.AgentDefault {
		if c, err := dialAgent(); err == nil {
			if list, err := agent.NewClient(c).Signers(); err == nil {
				signers = append(signers, list...)
			}
			cleanup = func() { c.Close() }
		} else {
			fmt.Fprintf(con, "%s%s %s%s\r\n", aYel, icon("key"), agentHint, aRst)
		}
	}
	if len(signers) == 0 && s.KeyFile == "" { // like OpenSSH: try default unencrypted keys
		for _, n := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
			if data, err := os.ReadFile(expandPath("~/.ssh/" + n)); err == nil {
				if sg, err := ssh.ParsePrivateKey(data); err == nil {
					signers = append(signers, sg)
				}
			}
		}
	}
	if len(signers) > 0 {
		methods = append(methods, ssh.PublicKeys(signers...))
	}

	stored, used := decryptSecret(s.Password), false
	next := func(prompt string) (string, error) {
		if stored != "" && !used {
			used = true
			return stored, nil
		}
		return readSecret(prompt)
	}
	methods = append(methods,
		ssh.RetryableAuthMethod(ssh.PasswordCallback(func() (string, error) {
			return next(fmt.Sprintf("%s@%s's password: ", user, s.Host))
		}), 3),
		ssh.RetryableAuthMethod(ssh.KeyboardInteractive(func(name, instr string, qs []string, echos []bool) ([]string, error) {
			if name != "" {
				fmt.Fprint(con, aBold+name+aRst+"\r\n")
			}
			if instr != "" {
				fmt.Fprint(con, instr+"\r\n")
			}
			ans := make([]string, len(qs))
			for i, q := range qs {
				if echos[i] {
					fmt.Fprint(con, aCyan+q+aRst)
					ans[i] = readLine()
					continue
				}
				a, err := next(q)
				if err != nil {
					return nil, err
				}
				ans[i] = a
			}
			return ans, nil
		}), 3),
	)
	return methods, cleanup
}

// loadKey supports OpenSSH/PEM keys and PuTTY .ppk (v2/v3).
func loadKey(path, pass string) (ssh.Signer, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if bytes.HasPrefix(data, []byte("PuTTY-User-Key-File")) {
		k, err := putty.NewFromFile(path)
		if err != nil {
			return nil, err
		}
		var pw []byte
		if k.Encryption != "none" {
			if pass == "" {
				if pass, err = readSecret("Passphrase for " + filepath.Base(path) + ": "); err != nil {
					return nil, err
				}
			}
			pw = []byte(pass)
		}
		raw, err := k.ParseRawPrivateKey(pw)
		if err != nil {
			return nil, err
		}
		return ssh.NewSignerFromKey(raw)
	}
	if pass != "" {
		return ssh.ParsePrivateKeyWithPassphrase(data, []byte(pass))
	}
	sg, err := ssh.ParsePrivateKey(data)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		p, err := readSecret("Passphrase for " + filepath.Base(path) + ": ")
		if err != nil {
			return nil, err
		}
		return ssh.ParsePrivateKeyWithPassphrase(data, []byte(p))
	}
	return sg, err
}

// ───────────── host keys (TOFU, %APPDATA%\HeroSSH\known_hosts) ─────────────

// lookupHostKey: 1 = known & matches, 0 = unknown, -1 = changed (err set).
func lookupHostKey(norm string, key ssh.PublicKey) (int, error) {
	path := filepath.Join(dataDir(), "known_hosts")
	data, _ := os.ReadFile(path)
	for len(data) > 0 {
		_, hosts, pk, _, rest, err := ssh.ParseKnownHosts(data)
		if err != nil {
			break
		}
		data = rest
		for _, h := range hosts {
			if h == norm && pk.Type() == key.Type() {
				if bytes.Equal(pk.Marshal(), key.Marshal()) {
					return 1, nil
				}
				return -1, fmt.Errorf("HOST KEY CHANGED for %s - possible MITM!\n  got %s\n  fix: remove the line from %s",
					norm, ssh.FingerprintSHA256(key), path)
			}
		}
	}
	return 0, nil
}

func saveHostKey(norm string, key ssh.PublicKey) {
	f, err := os.OpenFile(filepath.Join(dataDir(), "known_hosts"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		fmt.Fprintln(f, knownhosts.Line([]string{norm}, key))
		f.Close()
	}
}

func checkHostKey(hostport string, _ net.Addr, key ssh.PublicKey) error {
	norm := knownhosts.Normalize(hostport)
	st, err := lookupHostKey(norm, key)
	if st != 0 {
		return err
	}
	fmt.Fprintf(con, "%s%s New host%s %s%s%s\r\n", aYel, icon("shield"), aRst, aBold, norm, aRst)
	fmt.Fprintf(con, "  %s %s%s%s\r\n", key.Type(), aCyan, ssh.FingerprintSHA256(key), aRst)
	switch gset.HostKeyPolicy {
	case "strict":
		return errors.New("host key unknown (policy: strict)")
	case "accept-new":
	default:
		fmt.Fprint(con, "  Trust and save? [y/N]: ")
		if a := strings.ToLower(readLine()); a != "y" && a != "yes" {
			return errors.New("host key rejected")
		}
	}
	saveHostKey(norm, key)
	fmt.Fprintf(con, "  %s%s saved%s\r\n\r\n", aGreen, icon("check"), aRst)
	return nil
}

// buildAuthQuiet: like buildAuth but never prompts on the console (used inside the TUI).
func buildAuthQuiet(s *Session, user string) ([]ssh.AuthMethod, func()) {
	var methods []ssh.AuthMethod
	var signers []ssh.Signer
	cleanup := func() {}
	keyPath := s.KeyFile
	if keyPath == "" {
		keyPath = gset.DefaultKey
	}
	if keyPath != "" {
		if sg, err := loadKey(expandPath(keyPath), decryptSecret(s.KeyPass)); err == nil {
			signers = append(signers, sg)
		}
	}
	if s.UseAgent || gset.AgentDefault {
		if c, err := dialAgent(); err == nil {
			if list, err := agent.NewClient(c).Signers(); err == nil {
				signers = append(signers, list...)
			}
			cleanup = func() { c.Close() }
		}
	}
	if len(signers) == 0 && keyPath == "" {
		for _, n := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
			if data, err := os.ReadFile(expandPath("~/.ssh/" + n)); err == nil {
				if sg, err := ssh.ParsePrivateKey(data); err == nil {
					signers = append(signers, sg)
				}
			}
		}
	}
	if len(signers) > 0 {
		methods = append(methods, ssh.PublicKeys(signers...))
	}
	if pw := decryptSecret(s.Password); pw != "" {
		methods = append(methods, ssh.Password(pw),
			ssh.KeyboardInteractive(func(_, _ string, qs []string, _ []bool) ([]string, error) {
				a := make([]string, len(qs))
				for i := range a {
					a[i] = pw
				}
				return a, nil
			}))
	}
	return methods, cleanup
}

// untrustedHostKey lets the graphical interface show the fingerprint and ask before saving it.
type untrustedHostKey struct {
	norm string
	key  ssh.PublicKey
}

func (e *untrustedHostKey) Error() string {
	return fmt.Sprintf("host key of %s not trusted yet (%s): open an SSH session to it once, or set Host key policy = accept-new", e.norm, ssh.FingerprintSHA256(e.key))
}

// hostKeyQuiet: known host must match; unknown hosts follow policy (ask is treated as strict
// inside the TUI because there is no prompt: connect once in a session window to trust it).
func hostKeyQuiet(hostport string, _ net.Addr, key ssh.PublicKey) error {
	norm := knownhosts.Normalize(hostport)
	st, err := lookupHostKey(norm, key)
	if st != 0 {
		return err
	}
	if gset.HostKeyPolicy == "accept-new" {
		saveHostKey(norm, key)
		return nil
	}
	return &untrustedHostKey{norm, key}
}

// termSize: size of the real console, or of the xterm.js view inside the GUI window.
func termSize() (int, int, error) {
	if guiIO != nil {
		return int(guiIO.cols.Load()), int(guiIO.rows.Load()), nil
	}
	return term.GetSize(int(os.Stdout.Fd()))
}

// spin shows a small busy indicator on the current line until the returned stop func is called;
// the line is cleared again, so whatever prints next starts on a clean row.
func spin(w io.Writer, label string) (stop func()) {
	done, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		t := time.NewTicker(80 * time.Millisecond)
		defer t.Stop()
		fmt.Fprint(w, "\x1b[?25l")
		for i := 0; ; i++ {
			fmt.Fprintf(w, "\r%s%s%s %s%s%s", aPink, spinner(i*4), aRst, aDim, label, aRst)
			select {
			case <-done:
				fmt.Fprint(w, "\r\x1b[2K\x1b[?25h")
				return
			case <-t.C:
			}
		}
	}()
	var once sync.Once
	return func() { once.Do(func() { close(done); <-finished }) }
}
