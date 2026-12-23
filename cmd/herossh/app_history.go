package main

// Commands typed in the manager's terminals, used for suggestions. The file is encrypted like
// saved passwords, and anything that looks like it carries a secret is not kept.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type histEntry struct {
	Cmd  string `json:"c"`
	Uses int    `json:"n"`
	Last int64  `json:"t"`
}

const maxHistory = 500

var secretLike = regexp.MustCompile(`(?i)(passw|passphrase|secret|token|api[_-]?key|authorization:|bearer |sshpass|://[^/\s:]+:[^@\s]+@|mysql.*\s-p\S|\s-u\s+\S+:\S+|sk-[a-z0-9_-]{16,}|gh[pousr]_[a-z0-9]{20,}|AKIA[0-9A-Z]{16})`)

func historyPath() string { return filepath.Join(dataDir(), "history.dat") }

func loadHistory() []histEntry {
	data, err := os.ReadFile(historyPath())
	if err != nil {
		return nil
	}
	var h []histEntry
	_ = json.Unmarshal([]byte(decryptSecret(string(data))), &h)
	return h
}

func saveHistory(h []histEntry) error {
	data, err := json.Marshal(h)
	if err != nil {
		return err
	}
	tmp := historyPath() + ".tmp"
	if err := os.WriteFile(tmp, []byte(encryptSecret(string(data))), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, historyPath())
}

func (a *appAPI) historyAdd(cmd string) error {
	// a leading space is the shell's own way to say "do not remember this"
	if strings.HasPrefix(cmd, " ") || LoadSettings().AppNoHistory {
		return nil
	}
	cmd = strings.TrimSpace(cmd)
	if len(cmd) < 2 || len(cmd) > 400 || strings.ContainsAny(cmd, "\r\n\x00\x1b") || secretLike.MatchString(cmd) {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	h := loadHistory()
	e := histEntry{Cmd: cmd}
	for i := range h {
		if h[i].Cmd == cmd {
			e = h[i]
			h = append(h[:i], h[i+1:]...)
			break
		}
	}
	e.Uses++
	e.Last = time.Now().Unix()
	h = append([]histEntry{e}, h...)
	if len(h) > maxHistory {
		h = h[:maxHistory]
	}
	return saveHistory(h)
}

// historyList: the most used first, the newest first among equals.
func (a *appAPI) historyList() []string {
	a.mu.Lock()
	h := loadHistory()
	a.mu.Unlock()
	sort.SliceStable(h, func(i, j int) bool { return h[i].Uses > h[j].Uses })
	out := []string{}
	for _, e := range h {
		out = append(out, e.Cmd)
	}
	return out
}

func (a *appAPI) historyClear() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := os.Remove(historyPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
