package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// runCmd executes a tea.Cmd (and batches) synchronously, feeding results back to the model.
func runCmd(m *model, c tea.Cmd, depth int) {
	if c == nil || depth > 6 {
		return
	}
	switch msg := c().(type) {
	case nil:
	case tea.BatchMsg:
		for _, cc := range msg {
			runCmd(m, cc, depth+1)
		}
	default:
		_, next := m.Update(msg)
		runCmd(m, next, depth+1)
	}
}

// Two local panes, the same file on both sides: copy asks "overwrite? y / n". Typing the copy key and
// then y at every plausible speed - through the real input filter - must always confirm.
func TestConfirmKeyThroughFilter(t *testing.T) {
	for _, gap := range []time.Duration{0, 3 * time.Millisecond, 15 * time.Millisecond, 28 * time.Millisecond,
		31 * time.Millisecond, 45 * time.Millisecond, 120 * time.Millisecond, 300 * time.Millisecond} {
		t.Run(gap.String(), func(t *testing.T) {
			a, b := t.TempDir(), t.TempDir()
			os.WriteFile(filepath.Join(a, "x.txt"), []byte("new"), 0o644)
			os.WriteFile(filepath.Join(b, "x.txt"), []byte("old"), 0o644)
			m := newModel(&Store{Sessions: []Session{{Name: "s", Host: "h"}}})
			m.mode = modeFiles
			m.armed.Store(1)
			loc := &pane{fs: localFS{}, sel: map[string]bool{}, cwd: a}
			rem := &pane{fs: localFS{}, sel: map[string]bool{}, cwd: b}
			m.fm = &fileMgr{sess: Session{Name: "s"}, pn: [2]*pane{loc, rem}, act: 0, pin: newInput(""), st: &progressState{}, lastIdx: -1}
			runCmd(m, m.nav(0, a, "", true), 0)
			runCmd(m, m.nav(1, b, "", true), 0)
			// cursor on x.txt
			for i, e := range loc.ents {
				if e.Name == "x.txt" {
					loc.cur = i
				}
			}

			events := make(chan tea.Msg, 64)
			var mu sync.Mutex
			f := &inputFilter{send: func(msg tea.Msg) { events <- msg }}
			done := make(chan struct{})
			go func() { // the event loop
				for {
					select {
					case msg := <-events:
						mu.Lock()
						_, cmd := m.Update(msg)
						mu.Unlock()
						if cmd != nil {
							go func() { // commands run off-loop and report back
								if r := cmd(); r != nil {
									events <- r
								}
							}()
						}
					case <-done:
						return
					}
				}
			}()
			defer close(done)

			press := func(r rune) {
				k := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
				if out := f.filter(m, k); out != nil {
					events <- out
				}
			}
			press('c')
			time.Sleep(gap)
			press('y')
			time.Sleep(600 * time.Millisecond)

			mu.Lock()
			defer mu.Unlock()
			st := m.fm.status
			if strings.Contains(st, "cancelled") || m.fm.prompt != "" || !strings.Contains(st, "done") {
				t.Fatalf("gap %v: status %q prompt %q", gap, st, m.fm.prompt)
			}
			if got, _ := os.ReadFile(filepath.Join(b, "x.txt")); string(got) != "new" {
				t.Fatalf("gap %v: file not overwritten (%q)", gap, got)
			}
			_ = fmt.Sprint()
		})
	}
}

// Stray keys (the space/Enter that trails a dropped path, key repeat, another keyboard layout) must
// not make a yes/no question disappear; only n / esc cancel it and y confirms.
func TestPromptIgnoresStrayKeys(t *testing.T) {
	setup := func() *model {
		m := newModel(&Store{})
		m.mode = modeFiles
		loc := &pane{fs: localFS{}, sel: map[string]bool{}, cwd: t.TempDir()}
		rem := &pane{fs: localFS{}, sel: map[string]bool{}, cwd: t.TempDir()}
		m.fm = &fileMgr{pn: [2]*pane{loc, rem}, pin: newInput(""), st: &progressState{}, prompt: "drop", promptAt: time.Now()}
		return m
	}
	for _, k := range []tea.KeyMsg{
		{Type: tea.KeySpace, Runes: []rune{' '}}, {Type: tea.KeyEnter}, {Type: tea.KeyRunes, Runes: []rune{'x'}},
		{Type: tea.KeyRunes, Runes: []rune("ن")}, {Type: tea.KeyTab},
	} {
		m := setup()
		m.updateFilesPrompt(k)
		if m.fm.prompt != "drop" {
			t.Errorf("key %q cancelled the question", k.String())
		}
	}
	m := setup()
	m.updateFilesPrompt(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if m.fm.prompt != "" || m.fm.status != "cancelled" {
		t.Errorf("n must cancel: prompt=%q status=%q", m.fm.prompt, m.fm.status)
	}
	m = setup()
	m.updateFilesPrompt(tea.KeyMsg{Type: tea.KeyEsc})
	if m.fm.prompt != "" {
		t.Error("esc must cancel")
	}
}
