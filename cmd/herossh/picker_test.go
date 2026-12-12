package main

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestSessionThemePicker(t *testing.T) {
	m := &model{w: 100, h: 40}
	m.set.Theme, m.set.SessTheme = "hero", "nord"
	m.openThemePicker(true)
	if m.mode != modeTheme || themes[m.themeCur].Name != "nord" {
		t.Fatalf("picker should start on the current session theme, got %q", themes[m.themeCur].Name)
	}
	m.updateTheme(tea.KeyMsg{Type: tea.KeyDown})
	if m.set.SessTheme != themes[m.themeCur].Name || m.set.SessTheme == "nord" {
		t.Fatal("moving must preview the session theme")
	}
	if m.set.Theme != "hero" {
		t.Fatal("the manager theme must not change while picking a session theme")
	}
	m.updateTheme(tea.KeyMsg{Type: tea.KeyEsc})
	if m.set.SessTheme != "nord" {
		t.Fatalf("esc must restore, got %q", m.set.SessTheme)
	}
	if v := m.viewTheme(30); v == "" {
		t.Fatal("empty view")
	}
}

func TestFontCatalogUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, f := range fontCatalog {
		k := normFont(f)
		if seen[k] {
			t.Errorf("duplicate font %q", f)
		}
		seen[k] = true
	}
	if len(fontCatalog) < 40 {
		t.Fatal("catalog shrank")
	}
}
