//go:build !windows

package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	osIcon        = "linux"
	agentName     = "$SSH_AUTH_SOCK"
	agentHint     = "no ssh-agent (eval $(ssh-agent) && ssh-add)"
	secretBackend = "AES-256-GCM, local key (0600)"
	puttyDesc     = `~/.putty/sessions (or custom folder)`
)

func dialAgent() (net.Conn, error) {
	sock := os.Getenv("SSH_AUTH_SOCK")
	if sock == "" {
		return nil, errors.New("SSH_AUTH_SOCK not set")
	}
	return net.Dial("unix", sock)
}

// Linux terminals already speak UTF-8 + VT.
func setUTF8Console()       {}
func enableVT() func()      { return func() {} }
func enableVTPlain() func() { return func() {} }

func runGUI(string) error { return errors.New("--gui is Windows only") }

// openWindow tries to open the session in a new terminal emulator window.
func openWindow(name string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("no GUI display")
	}
	args := []string{exe, "--window", name}
	for _, t := range [][]string{
		{"x-terminal-emulator", "-e"}, {"gnome-terminal", "--"}, {"konsole", "-e"},
		{"xfce4-terminal", "-x"}, {"alacritty", "-e"}, {"kitty"}, {"xterm", "-e"},
	} {
		if p, err := exec.LookPath(t[0]); err == nil {
			cmd := exec.Command(p, append(t[1:], args...)...)
			if err := cmd.Start(); err != nil {
				continue
			}
			go func() { _ = cmd.Wait() }()
			return nil
		}
	}
	return errors.New("no terminal emulator found")
}

// ───────────── secrets: AES-256-GCM with a per-user key in ~/.config/HeroSSH ─────────────

const secretPrefix = "aesgcm:"

func aead() (cipher.AEAD, error) {
	path := filepath.Join(dataDir(), ".secret.key")
	key, err := os.ReadFile(path)
	if err != nil || len(key) != 32 {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, key, 0o600); err != nil {
			return nil, err
		}
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

func encryptSecret(plain string) string {
	if plain == "" {
		return ""
	}
	g, err := aead()
	if err != nil {
		return ""
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return ""
	}
	return secretPrefix + base64.StdEncoding.EncodeToString(g.Seal(nonce, nonce, []byte(plain), nil))
}

func decryptSecret(enc string) string {
	if strings.HasPrefix(enc, "dpapi:") { // encrypted on Windows → not portable
		return ""
	}
	if !strings.HasPrefix(enc, secretPrefix) {
		return enc
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, secretPrefix))
	if err != nil {
		return ""
	}
	g, err := aead()
	if err != nil || len(raw) < g.NonceSize() {
		return ""
	}
	out, err := g.Open(nil, raw[:g.NonceSize()], raw[g.NonceSize():], nil)
	if err != nil {
		return ""
	}
	return string(out)
}

// ───────────── system proxy: env vars, then GNOME/KDE-via-gsettings ─────────────

func systemProxy() proxySpec {
	for _, k := range []string{"ALL_PROXY", "all_proxy", "HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		if v := os.Getenv(k); v != "" {
			if p := parseProxyURL(v, "http"); p.Type != "" {
				return p
			}
		}
	}
	gs := func(args ...string) string {
		out, err := exec.Command("gsettings", append([]string{"get"}, args...)...).Output()
		if err != nil {
			return ""
		}
		return strings.Trim(strings.TrimSpace(string(out)), "'")
	}
	if gs("org.gnome.system.proxy", "mode") != "manual" {
		return proxySpec{}
	}
	for _, t := range [][2]string{{"socks", "socks5"}, {"https", "http"}, {"http", "http"}} {
		host := gs("org.gnome.system.proxy."+t[0], "host")
		port, _ := strconv.Atoi(gs("org.gnome.system.proxy."+t[0], "port"))
		if host != "" && port > 0 {
			return proxySpec{Type: t[1], Host: host, Port: port}
		}
	}
	return proxySpec{}
}

// ───────────── PuTTY (~/.putty/sessions/<name>, Key=Value) ─────────────

func importPuTTY(path string) ([]Session, error) {
	dir := expandPath(path)
	if path == "" {
		dir = expandPath("~/.putty/sessions")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, errNoPuTTY
	}
	var out []Session
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		kv := map[string]string{}
		for _, line := range strings.Split(string(data), "\n") {
			if i := strings.IndexByte(line, '='); i > 0 {
				kv[line[:i]] = strings.TrimSpace(line[i+1:])
			}
		}
		str := func(n string) string { return kv[n] }
		num := func(n string) int { v, _ := strconv.Atoi(kv[n]); return v }
		if s, ok := puttySession(e.Name(), str, num); ok {
			out = append(out, s)
		}
	}
	return out, nil
}

func installedFonts() []string { return nil }

// listDrives: only Windows has drive letters.
func listDrives() []FileEntry { return nil }

// hasDrives: this OS has no "This PC" level above the file system root.
const hasDrives = false
