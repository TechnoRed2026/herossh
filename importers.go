package main

import (
	"bufio"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

type importSource struct {
	Name, Desc, Icon string
	Run              func(path string) ([]Session, error)
}

var errNoPuTTY = fmt.Errorf("no PuTTY sessions found")

var importSources = []importSource{
	{"PuTTY", puttyDesc, "server", importPuTTY},
	{"MobaXterm", `MobaXterm.ini · default location / wine prefix (or custom path)`, "term", importMoba},
	{"OpenSSH", `~\.ssh\config (or custom path)`, "linux", importOpenSSH},
	{"Bitvise SSH Client", `*.tlp profiles · Documents (or custom file/folder) · best-effort`, "shield", importBitvise},
}

// ───────────── PuTTY ─────────────

// puttySession builds a Session from PuTTY settings (registry on Windows, ~/.putty/sessions on Linux).
func puttySession(raw string, str func(string) string, num func(string) int) (Session, bool) {
	proto, host := str("Protocol"), str("HostName")
	if host == "" || (proto != "" && proto != "ssh") {
		return Session{}, false
	}
	name, err := url.PathUnescape(raw)
	if err != nil {
		name = raw
	}
	s := Session{ID: newID(), Name: name, Group: "putty", Source: "putty",
		Host: host, Port: num("PortNumber"), User: str("UserName"), KeyFile: str("PublicKeyFile")}
	if i := strings.LastIndex(s.Host, "@"); i >= 0 {
		if s.User == "" {
			s.User = s.Host[:i]
		}
		s.Host = s.Host[i+1:]
	}
	switch num("ProxyMethod") {
	case 1:
		s.ProxyType = "socks4"
	case 2:
		s.ProxyType = "socks5"
	case 3:
		s.ProxyType = "http"
	}
	if s.ProxyType != "" {
		s.ProxyHost, s.ProxyPort = str("ProxyHost"), num("ProxyPort")
		s.ProxyUser, s.ProxyPass = str("ProxyUsername"), encryptSecret(str("ProxyPassword"))
	}
	return s, true
}

// ───────────── MobaXterm ─────────────

func importMoba(path string) ([]Session, error) {
	home, _ := os.UserHomeDir()
	var cands []string
	if path != "" {
		path = expandPath(path)
		if st, err := os.Stat(path); err == nil && st.IsDir() {
			path = filepath.Join(path, "MobaXterm.ini")
		}
		cands = []string{path}
	} else {
		cands = []string{
			filepath.Join(os.Getenv("APPDATA"), "MobaXterm", "MobaXterm.ini"),
			filepath.Join(home, "Documents", "MobaXterm", "MobaXterm.ini"),
			filepath.Join(home, ".wine", "drive_c", "users", os.Getenv("USER"), "AppData", "Roaming", "MobaXterm", "MobaXterm.ini"),
			filepath.Join(home, "MobaXterm.ini"),
		}
	}
	var file string
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			file = c
			break
		}
	}
	if file == "" {
		return nil, fmt.Errorf("MobaXterm.ini not found — give a custom path")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	repl := strings.NewReplacer(
		"_ProfileDir_", home,
		"_CurrentDrive_", os.Getenv("SystemDrive"),
		"_MyDocuments_", filepath.Join(home, "Documents"),
		"_AppDataDir_", os.Getenv("APPDATA"))

	var out []Session
	section, group := "", "mobaxterm"
	for _, line := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section, group = strings.ToLower(line[1:len(line)-1]), "mobaxterm"
			continue
		}
		if !strings.HasPrefix(section, "bookmarks") {
			continue
		}
		eq := strings.Index(line, "=")
		if eq <= 0 {
			continue
		}
		key, val := line[:eq], line[eq+1:]
		switch key {
		case "SubRep":
			if val != "" {
				group = val
			}
			continue
		case "ImgNum":
			continue
		}
		// name=#109#0%host%port%user%...%keyfile(14)%...#terminal-settings
		parts := strings.Split(val, "#")
		if len(parts) < 3 || parts[1] != "109" {
			continue
		}
		f := strings.Split(parts[2], "%")
		if len(f) < 4 || f[1] == "" {
			continue
		}
		port, _ := strconv.Atoi(f[2])
		s := Session{ID: newID(), Name: key, Group: group, Source: "mobaxterm", Host: f[1], Port: port, User: f[3]}
		if len(f) > 14 && f[14] != "" {
			s.KeyFile = repl.Replace(f[14])
		}
		out = append(out, s)
	}
	return out, nil
}

// ───────────── OpenSSH ~/.ssh/config ─────────────

var proxyCmdRe = regexp.MustCompile(`-X\s*(4|5|connect)\s+-x\s*(\S+)`)

func importOpenSSH(path string) ([]Session, error) {
	if path == "" {
		path = "~/.ssh/config"
	}
	f, err := os.Open(expandPath(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var all, cur []*Session
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		i := strings.IndexAny(line, " \t=")
		if i < 0 {
			continue
		}
		key := strings.ToLower(line[:i])
		val := strings.Trim(strings.TrimLeft(line[i:], " \t="), `"`)
		switch key {
		case "host":
			cur = nil
			for _, a := range strings.Fields(val) {
				if strings.ContainsAny(a, "*?!") {
					continue
				}
				s := &Session{ID: newID(), Name: a, Host: a, Group: "ssh-config", Source: "openssh"}
				cur, all = append(cur, s), append(all, s)
			}
			continue
		case "match":
			cur = nil
			continue
		}
		for _, s := range cur {
			switch key {
			case "hostname":
				s.Host = val
			case "user":
				s.User = val
			case "port":
				s.Port, _ = strconv.Atoi(val)
			case "identityfile":
				if s.KeyFile == "" {
					s.KeyFile = val
				}
			case "proxycommand": // nc -X 5 -x host:port %h %p
				if m := proxyCmdRe.FindStringSubmatch(val); m != nil {
					if h, p, err := net.SplitHostPort(m[2]); err == nil {
						s.ProxyHost = h
						s.ProxyPort, _ = strconv.Atoi(p)
						s.ProxyType = map[string]string{"4": "socks4", "5": "socks5", "connect": "http"}[m[1]]
					}
				}
			}
		}
	}
	out := make([]Session, 0, len(all))
	for _, s := range all {
		out = append(out, *s)
	}
	return out, sc.Err()
}

// ───────────── Bitvise (.tlp is a closed binary format → heuristic host extraction) ─────────────

var hostRe = regexp.MustCompile(`^(?:\d{1,3}(?:\.\d{1,3}){3}|(?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]{2,63})$`)

func importBitvise(path string) ([]Session, error) {
	var files []string
	addDir := func(dir string) {
		m, _ := filepath.Glob(filepath.Join(dir, "*.tlp"))
		files = append(files, m...)
	}
	if path != "" {
		p := expandPath(path)
		st, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if st.IsDir() {
			addDir(p)
		} else {
			files = append(files, p)
		}
	} else {
		home, _ := os.UserHomeDir()
		addDir(filepath.Join(home, "Documents"))
		addDir(filepath.Join(home, "Documents", "Bitvise"))
		addDir(filepath.Join(home, "Desktop"))
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no .tlp profiles found — give a file or folder path")
	}
	var out []Session
	for _, fp := range files {
		data, err := os.ReadFile(fp)
		if err != nil {
			continue
		}
		if host := guessHost(data); host != "" {
			name := strings.TrimSuffix(filepath.Base(fp), filepath.Ext(fp))
			out = append(out, Session{ID: newID(), Name: name, Host: host, Group: "bitvise", Source: "bitvise"})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%d .tlp files found but no host could be extracted", len(files))
	}
	return out, nil
}

func guessHost(b []byte) string {
	for _, s := range append(asciiRuns(b), utf16Runs(b)...) {
		if hostRe.MatchString(s) && !strings.Contains(strings.ToLower(s), "bitvise") {
			return s
		}
	}
	return ""
}

func asciiRuns(b []byte) []string {
	var out []string
	start := -1
	for i := 0; i <= len(b); i++ {
		if i < len(b) && b[i] > 0x20 && b[i] < 0x7f {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 && i-start >= 4 {
			out = append(out, string(b[start:i]))
		}
		start = -1
	}
	return out
}

func utf16Runs(b []byte) []string {
	var out []string
	for off := 0; off < 2; off++ {
		var cur []uint16
		flush := func() {
			if len(cur) >= 4 {
				out = append(out, string(utf16.Decode(cur)))
			}
			cur = cur[:0]
		}
		for i := off; i+1 < len(b); i += 2 {
			if c := uint16(b[i]) | uint16(b[i+1])<<8; c > 0x20 && c < 0x7f {
				cur = append(cur, c)
			} else {
				flush()
			}
		}
		flush()
	}
	return out
}
