package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// testSFTP runs a small SSH + SFTP server on this computer (user "u", password "secret").
func testSFTP(t *testing.T) int {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		if c.User() == "u" && string(p) == "secret" {
			return nil, nil
		}
		return nil, errors.New("no")
	}}
	cfg.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				defer sc.Close()
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					ch, creqs, err := nc.Accept()
					if err != nil {
						return
					}
					go func() {
						for r := range creqs {
							_ = r.Reply(r.Type == "subsystem" || r.Type == "pty-req" || r.Type == "shell" || r.Type == "window-change" || r.Type == "exec", nil)
							if r.Type == "exec" && len(r.Payload) > 4 {
								go runExec(ch, string(r.Payload[4:]))
							}
							if r.Type == "shell" {
								go fakeShell(ch)
							}
							if r.Type == "subsystem" {
								go func() {
									if s, err := sftp.NewServer(ch); err == nil {
										_ = s.Serve()
										ch.Close()
									}
								}()
							}
						}
					}()
				}
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

// runExec runs a command on this computer, as a server would.
func runExec(ch ssh.Channel, command string) {
	cmd := exec.Command("sh", "-c", command)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = ch, ch, ch.Stderr()
	status := byte(0)
	if cmd.Run() != nil {
		status = 1
	}
	_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, status})
	_ = ch.Close()
}

// fakeShell echoes what is typed like a shell does, hides what follows a password prompt and
// ends on "exit".
func fakeShell(ch ssh.Channel) {
	const prompt = "u@test:~$ "
	_, _ = ch.Write([]byte(prompt))
	var line []byte
	hidden := false
	buf := make([]byte, 256)
	for {
		n, err := ch.Read(buf)
		if err != nil {
			return
		}
		for _, b := range buf[:n] {
			switch {
			case b == '\r':
				cmd := string(line)
				line = line[:0]
				_, _ = ch.Write([]byte("\r\n"))
				switch {
				case hidden:
					hidden = false
					_, _ = ch.Write([]byte("done\r\n" + prompt))
				case cmd == "exit":
					_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
					ch.Close()
					return
				case strings.HasPrefix(cmd, "sudo"):
					hidden = true
					_, _ = ch.Write([]byte("[sudo] password for u: "))
				default:
					_, _ = ch.Write([]byte("ran: " + cmd + "\r\n" + prompt))
				}
			case b == 0x15: // Ctrl+U clears the line
				for range line {
					if !hidden {
						_, _ = ch.Write([]byte("\b \b"))
					}
				}
				line = line[:0]
			case b == 0x7f:
				if len(line) > 0 {
					line = line[:len(line)-1]
					if !hidden {
						_, _ = ch.Write([]byte("\b \b"))
					}
				}
			case b >= 0x20:
				line = append(line, b)
				if !hidden {
					_, _ = ch.Write([]byte{b})
				}
			}
		}
	}
}

func testHome(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", d)
	t.Setenv("APPDATA", d)
	t.Setenv("HOME", d)
	t.Setenv(vaultEnv, "")
	t.Setenv("HEROSSH_PASSWORD", "")
}

func call(t *testing.T, a *appAPI, method string, args any) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(args)
	v, err := a.Call(method, raw)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	var m map[string]any
	b, _ := json.Marshal(v)
	_ = json.Unmarshal(b, &m)
	return m
}

func waitJobs(t *testing.T, a *appAPI) {
	t.Helper()
	for i := 0; i < 500; i++ {
		busy := false
		for _, j := range a.jobList() {
			if j.Error != "" {
				t.Fatalf("%s: %s", j.Label, j.Error)
			}
			busy = busy || !j.Done
		}
		if !busy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("transfer did not finish")
}

func TestAppSessionsAndTransfers(t *testing.T) {
	testHome(t)
	port := testSFTP(t)
	a := newAppAPI()
	defer a.closeAll()
	var opened string
	a.open = func(n string) error { opened = n; return nil }

	id := call(t, a, "saveSession", map[string]any{"name": "srv", "host": "u@127.0.0.1", "port": port, "password": "secret"})["id"].(string)
	st := call(t, a, "state", nil)
	text, _ := json.Marshal(st)
	if strings.Contains(string(text), "secret") || strings.Contains(string(text), "aesgcm:") {
		t.Fatal("a saved secret reached the page")
	}
	// saving again without a password keeps the old one
	call(t, a, "saveSession", map[string]any{"id": id, "name": "srv", "host": "127.0.0.1", "port": port, "user": "u"})
	call(t, a, "terminal", map[string]any{"id": id})
	if opened != "srv" {
		t.Fatalf("opened %q", opened)
	}

	r := call(t, a, "connect", map[string]any{"id": id})
	trust, ok := r["needTrust"].(map[string]any)
	if !ok {
		t.Fatalf("an unknown host key must be confirmed, got %v", r)
	}
	if _, err := a.Call("trust", []byte(`{"host":"x","fingerprint":"y"}`)); err == nil {
		t.Fatal("trusting a key that is not waiting must fail")
	}
	call(t, a, "trust", trust)
	r = call(t, a, "connect", map[string]any{"id": id})
	conn, ok := r["conn"].(string)
	if !ok {
		t.Fatalf("connect: %v", r)
	}

	local, remote := t.TempDir(), t.TempDir()
	_ = os.MkdirAll(filepath.Join(local, "dir", "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(local, "dir", "sub", "a.txt"), []byte("hello"), 0o644)
	items := []map[string]any{{"name": "dir", "dir": true}}
	up := map[string]any{"from": "local", "fromPath": local, "to": conn, "toPath": remote, "items": items}
	call(t, a, "copy", up)
	waitJobs(t, a)
	if b, _ := os.ReadFile(filepath.Join(remote, "dir", "sub", "a.txt")); string(b) != "hello" {
		t.Fatal("upload failed")
	}
	if r := call(t, a, "copy", up); r["exists"] == nil {
		t.Fatal("must ask before replacing")
	}
	back := t.TempDir()
	call(t, a, "copy", map[string]any{"from": conn, "fromPath": remote, "to": "local", "toPath": back, "items": items})
	waitJobs(t, a)
	if b, _ := os.ReadFile(filepath.Join(back, "dir", "sub", "a.txt")); string(b) != "hello" {
		t.Fatal("download failed")
	}
	drop := call(t, a, "dropBegin", map[string]any{"conn": conn, "path": remote, "name": "d.bin", "total": 3, "files": 1})["drop"].(string)
	defer a.dropEnd(drop, "")
	if err := a.dropFile(drop, "", "d.bin", 3, bytes.NewReader([]byte("abc"))); err != nil {
		t.Fatal(err)
	}
	call(t, a, "rename", map[string]any{"conn": conn, "path": remote, "name": "d.bin", "newName": "e.bin"})
	if l := call(t, a, "list", map[string]any{"conn": conn, "path": remote}); len(l["entries"].([]any)) != 2 {
		t.Fatalf("list: %v", l)
	}
	for _, bad := range []string{"..", "a/b", ""} {
		raw, _ := json.Marshal(map[string]any{"conn": conn, "path": remote, "items": []map[string]any{{"name": bad, "dir": true}}})
		if _, err := a.Call("remove", raw); err == nil {
			t.Fatalf("remove %q must be refused", bad)
		}
	}
	call(t, a, "remove", map[string]any{"conn": conn, "path": remote, "items": []map[string]any{{"name": "e.bin"}, {"name": "dir", "dir": true}}})
	if l, _ := os.ReadDir(remote); len(l) != 0 {
		t.Fatal("remove left files behind")
	}
}

func TestAppMasterPassword(t *testing.T) {
	testHome(t)
	a := newAppAPI()
	call(t, a, "saveSession", map[string]any{"host": "example.com"})
	call(t, a, "setMaster", map[string]any{"next": "pw1"})
	if _, err := a.Call("setMaster", []byte(`{"current":"wrong","next":"x"}`)); err == nil {
		t.Fatal("changing the password needs the current one")
	}
	call(t, a, "lock", nil)
	if call(t, a, "state", nil)["locked"] != true {
		t.Fatal("expected locked")
	}
	if _, err := a.Call("saveSession", []byte(`{"host":"b"}`)); !errors.Is(err, errLocked) {
		t.Fatalf("locked store must refuse changes, got %v", err)
	}
	if _, err := a.Call("unlock", []byte(`{"pass":"nope"}`)); err == nil {
		t.Fatal("wrong password accepted")
	}
	call(t, a, "unlock", map[string]any{"pass": "pw1"})
	if n := len(call(t, a, "state", nil)["sessions"].([]any)); n != 1 {
		t.Fatalf("sessions: %d", n)
	}
}

func TestAppServerNeedsToken(t *testing.T) {
	testHome(t)
	url, stop, err := startApp(newAppAPI(), func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	base, token, _ := strings.Cut(url, "/#")
	post := func(tok, host string) int {
		req, _ := http.NewRequest("POST", base+"/rpc", strings.NewReader(`{"method":"state"}`))
		req.Header.Set(appTokenHeader, tok)
		if host != "" {
			req.Host = host
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	port := base[strings.LastIndex(base, ":")+1:]
	if _, err := strconv.Atoi(port); err != nil {
		t.Fatal(err)
	}
	if c := post(token, ""); c != 200 {
		t.Fatal("with token:", c)
	}
	if c := post("x", ""); c != 403 {
		t.Fatal("without token:", c)
	}
	if c := post(token, "evil.example:"+port); c != 403 {
		t.Fatal("foreign host name:", c)
	}
}
