package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestCheckForUpdate(t *testing.T) {
	sha := "abcdef1234567890abcdef1234567890abcdef12"
	body := sha
	code := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/vnd.github.sha" {
			t.Error("wrong Accept header")
		}
		w.WriteHeader(code)
		w.Write([]byte(body))
	}))
	defer srv.Close()
	old := updateCheckURL
	updateCheckURL = srv.URL
	defer func() { updateCheckURL = old }()

	if got := checkForUpdate("20261212-1200-abcdef1"); got != updCurrent {
		t.Fatalf("same commit: %d", got)
	}
	if got := checkForUpdate("20261212-1200-1111111"); got != updAvailable {
		t.Fatalf("other commit: %d", got)
	}
	if got := checkForUpdate("dev"); got != updUnknown {
		t.Fatalf("dev build: %d", got)
	}
	code = 403 // rate limited
	if got := checkForUpdate("20261212-1200-abcdef1"); got != updUnknown {
		t.Fatalf("403: %d", got)
	}
	code, body = 200, `{"message":"error"}`
	if got := checkForUpdate("20261212-1200-abcdef1"); got != updUnknown {
		t.Fatalf("json body: %d", got)
	}
}

func TestLockUnlockRoundTrip(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("APPDATA", cfg)
	t.Setenv("HOME", cfg)
	t.Setenv(vaultEnv, "")
	st, err := LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	st.Upsert(Session{Name: "box", Host: "example.com", Port: 22, User: "me"})
	if err := st.SetPassword("s3cret"); err != nil {
		t.Fatal(err)
	}
	m := newModel(st)
	m.updState = updAvailable
	if h := m.renderHeader(); !strings.Contains(h, "Click to lock") || !strings.Contains(h, "update available") {
		t.Fatalf("header lacks the chips:\n%s", h)
	}
	if m.lockX1 <= m.lockX0 {
		t.Fatal("lock chip has no hit area")
	}
	m.lock()
	if !m.locked || len(m.st.Sessions) != 0 || m.st.Encrypted() || os.Getenv(vaultEnv) != "" {
		t.Fatal("lock must wipe sessions, key and the child-window key")
	}
	if v := ansiRe.ReplaceAllString(m.View(), ""); strings.Contains(v, "example.com") || !strings.Contains(v, "locked") {
		t.Fatal("locked view leaks or is wrong")
	}
	for _, r := range "wrong" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.locked || m.lockErr == "" {
		t.Fatal("wrong password must stay locked")
	}
	for _, r := range "s3cret" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.locked || len(m.st.Sessions) != 1 || !m.st.Encrypted() {
		t.Fatalf("unlock failed: locked=%v sessions=%d enc=%v err=%q", m.locked, len(m.st.Sessions), m.st.Encrypted(), m.lockErr)
	}
	// a plain (unencrypted) store shows no lock action
	m2 := newModel(&Store{})
	if !strings.Contains(m2.renderHeader(), "not encrypted") {
		t.Fatal("unencrypted header")
	}
	m2.lock()
	if m2.locked {
		t.Fatal("cannot lock without a password")
	}
}
