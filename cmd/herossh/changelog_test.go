package main

import (
	"strings"
	"testing"
)

func TestChangelogGrouped(t *testing.T) {
	m := &model{w: 100}
	m.setCat = len(setItems) - 1
	for i, it := range setItems[m.setCat] {
		if !strings.HasPrefix(it.id, "cl:") {
			continue
		}
		m.setSel = i
		txt := ansiRe.ReplaceAllString(strings.Join(m.infoLines(), "\n"), "")
		if i == 0 {
			t.Log("\n" + txt)
		}
		if !strings.Contains(txt, "v"+changelog[i].ver) {
			t.Fatalf("release %d: header missing", i)
		}
		for _, n := range changelog[i].notes {
			if n[0] != '+' && n[0] != '~' && n[0] != '!' && n[0] != '-' {
				t.Fatalf("release %s: note without a kind mark: %q", changelog[i].ver, n)
			}
		}
	}
}
