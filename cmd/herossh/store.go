package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

type Session struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Group     string `json:"group,omitempty"`
	Proto     string `json:"proto,omitempty"` // sftp (default)|ftp|ftps|ftps-implicit
	Host      string `json:"host"`
	Port      int    `json:"port,omitempty"`
	User      string `json:"user,omitempty"`
	Password  string `json:"password,omitempty"` // DPAPI
	KeyFile   string `json:"key_file,omitempty"`
	KeyPass   string `json:"key_pass,omitempty"` // DPAPI
	UseAgent  bool   `json:"use_agent,omitempty"`
	ProxyType string `json:"proxy_type,omitempty"` // socks4|socks5|http|system
	ProxyHost string `json:"proxy_host,omitempty"`
	ProxyPort int    `json:"proxy_port,omitempty"`
	ProxyUser string `json:"proxy_user,omitempty"`
	ProxyPass string `json:"proxy_pass,omitempty"` // DPAPI
	Source    string `json:"source,omitempty"`
	LastUsed  int64  `json:"last_used,omitempty"`
}

type Store struct {
	Version  int       `json:"version"`
	Sessions []Session `json:"sessions"`
	path     string
	key      []byte // non-nil = encrypted at rest
	salt     []byte
}

var interactiveUnlock = true

func (s *Store) Encrypted() bool { return s.key != nil }

// SetPassword turns encryption on (or changes the password). "" turns it off.
func (s *Store) SetPassword(p string) error {
	if p == "" {
		s.key, s.salt = nil, nil
		_ = os.Unsetenv(vaultEnv)
	} else {
		s.salt = newSalt()
		s.key = deriveKey(p, s.salt)
		_ = os.Setenv(vaultEnv, hex.EncodeToString(s.key))
	}
	return s.Save()
}

func dataDir() string {
	base, err := os.UserConfigDir() // %APPDATA%
	if err != nil {
		base = "."
	}
	d := filepath.Join(base, "HeroSSH")
	_ = os.MkdirAll(d, 0o700)
	return d
}

func LoadStore() (*Store, error) {
	st := &Store{path: filepath.Join(dataDir(), "sessions.json")}
	data, err := os.ReadFile(st.path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if isVault(data) {
		k, err := unlockKey(data, interactiveUnlock)
		if err != nil {
			return nil, err
		}
		if data, err = vaultOpen(k, data); err != nil {
			return nil, err
		}
		st.key, st.salt = k, vaultSalt(mustRead(st.path))
		_ = os.Setenv(vaultEnv, hex.EncodeToString(k))
	}
	if err := json.Unmarshal(data, st); err != nil {
		return nil, err
	}
	st.Sort()
	return st, nil
}

func (s *Store) Save() error {
	s.Version = 1
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if s.key != nil {
		if data, err = vaultSeal(s.key, s.salt, data); err != nil {
			return err
		}
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func mustRead(p string) []byte { b, _ := os.ReadFile(p); return b }

func (s *Store) Sort() {
	sort.SliceStable(s.Sessions, func(i, j int) bool {
		a, b := s.Sessions[i], s.Sessions[j]
		if !strings.EqualFold(a.Group, b.Group) {
			return strings.ToLower(a.Group) < strings.ToLower(b.Group)
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
}

func (s *Store) Upsert(x Session) {
	for i := range s.Sessions {
		if s.Sessions[i].ID == x.ID {
			s.Sessions[i] = x
			return
		}
	}
	s.Sessions = append(s.Sessions, x)
}

func (s *Store) Delete(id string) {
	for i := range s.Sessions {
		if s.Sessions[i].ID == id {
			s.Sessions = append(s.Sessions[:i], s.Sessions[i+1:]...)
			return
		}
	}
}

func dedupKey(x Session) string {
	p := x.Port
	if p == 0 {
		p = 22
	}
	return strings.ToLower(x.Host) + ":" + strconv.Itoa(p) + ":" + strings.ToLower(x.User)
}

// Find looks a session up by ID, then by name or host.
func (s *Store) Find(q string) (Session, bool) {
	for _, x := range s.Sessions {
		if x.ID != "" && x.ID == q {
			return x, true
		}
	}
	for _, x := range s.Sessions {
		if strings.EqualFold(x.Name, q) || strings.EqualFold(x.Host, q) {
			return x, true
		}
	}
	return Session{}, false
}

// Merge adds imported sessions, skipping duplicates (host+port+user).
func (s *Store) Merge(in []Session) int {
	seen := map[string]bool{}
	for _, x := range s.Sessions {
		seen[dedupKey(x)] = true
	}
	n := 0
	for _, x := range in {
		if x.Host == "" || seen[dedupKey(x)] {
			continue
		}
		if x.ID == "" {
			x.ID = newID()
		}
		if x.Name == "" {
			x.Name = x.Host
		}
		seen[dedupKey(x)] = true
		s.Sessions = append(s.Sessions, x)
		n++
	}
	return n
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

var envRe = regexp.MustCompile(`%([^%]+)%`)

func expandPath(p string) string {
	p = strings.Trim(strings.TrimSpace(p), `"`)
	if strings.HasPrefix(p, "~") {
		home, _ := os.UserHomeDir()
		p = filepath.Join(home, p[1:])
	}
	p = envRe.ReplaceAllStringFunc(p, func(m string) string {
		if v := os.Getenv(m[1 : len(m)-1]); v != "" {
			return v
		}
		return m
	})
	if runtime.GOOS != "windows" {
		p = os.ExpandEnv(p)
	}
	return p
}
