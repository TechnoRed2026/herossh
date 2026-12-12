package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestPathLike(t *testing.T) {
	for in, want := range map[string]int{
		"": -1, `"`: -1, "C": -1, `C:`: -1, `C:\`: 1, `c:/x`: 1, `"C:\Users`: 1, `'/home`: 1, "/": -1, "/h": 1, "/ ": 0,
		`\\srv`: 1, `\`: -1, `\x`: 0, "~": -1, "~/a": 1, "~x": 0, "f": -1, "fi": -1, "file:": -1, "file://x": 1,
		"fx": 0, "ls": 0, "q": -1, "qu": 0, "1a": 0, "j": -1, "jj": 0, "dd": 0,
	} {
		if got := pathLike(in); got != want {
			t.Errorf("pathLike(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestParseDropped(t *testing.T) {
	dir := t.TempDir()
	mk := func(rel string) string {
		p := filepath.Join(dir, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b, sp := mk("a.txt"), mk("b.txt"), mk("my docs/some file.txt")
	folder := filepath.Join(dir, "my docs")
	check := func(name, text string, windows bool, want ...string) {
		t.Helper()
		got := parseDroppedOS(text, windows)
		sort.Strings(got)
		sort.Strings(want)
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%s: got %q want %q", name, got, want)
		}
	}
	check("plain", a, false, a)
	check("two", a+" "+b, false, a, b)
	check("quoted", `"`+sp+`" "`+a+`"`, true, sp, a)
	check("single quoted", `'`+sp+`'`, false, sp)
	check("escaped spaces", strings.ReplaceAll(sp, " ", `\ `), false, sp)
	check("unquoted spaces", sp, true, sp)
	check("newlines", a+"\r\n"+b+"\n", false, a, b)
	check("dedupe", a+" "+a, false, a)
	check("folder", folder, false, folder)
	check("missing", filepath.Join(dir, "nope.txt"), false)
	check("relative ignored", "a.txt", false)
	check("not a path", "hello world", false)
	check("file url", "file://"+strings.ReplaceAll(sp, " ", "%20"), false, sp)
	check("file url + file", "file://"+a+"\nfile://"+b, false, a, b)
	if p, ok := fromFileURL("file:///C:/Users/me/a%20b.txt", true); !ok || p != `C:\Users\me\a b.txt` {
		t.Errorf("windows file url: %q %v", p, ok)
	}
	if p, ok := fromFileURL("file://srv/share/x.txt", true); !ok || p != `\\srv\share\x.txt` {
		t.Errorf("unc file url: %q %v", p, ok)
	}
}

func keysOf(s string) []tea.KeyMsg {
	var out []tea.KeyMsg
	for _, r := range s {
		if r == ' ' {
			out = append(out, tea.KeyMsg{Type: tea.KeySpace}) // Windows console: no runes for space
		} else {
			out = append(out, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
	}
	return out
}

func newTestFilter() (*inputFilter, chan tea.Msg) {
	ch := make(chan tea.Msg, 16)
	return &inputFilter{send: func(m tea.Msg) { ch <- m }}, ch
}

func recv(t *testing.T, ch chan tea.Msg) tea.Msg {
	t.Helper()
	select {
	case m := <-ch:
		return m
	case <-time.After(time.Second):
		t.Fatal("no message")
		return nil
	}
}

func TestFilterDropBurst(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "my file.txt")
	os.WriteFile(p, []byte("x"), 0o644)
	f, ch := newTestFilter()
	m := &model{mode: modeList}
	for _, k := range keysOf(`"` + p + `"`) { // what the Windows console delivers key by key
		if got := f.filter(m, k); got != nil {
			t.Fatalf("key %v should be held, got %v", k, got)
		}
	}
	d, ok := recv(t, ch).(dropMsg)
	if !ok || len(d.paths) != 1 || d.paths[0] != p {
		t.Fatalf("want drop of %s, got %+v", p, d)
	}
}

func TestFilterReplaysTyping(t *testing.T) {
	f, ch := newTestFilter()
	m := &model{mode: modeList}
	// 'd' (delete) is a candidate first key: held ~30ms, then replayed unchanged
	if got := f.filter(m, keysOf("d")[0]); got != nil {
		t.Fatalf("first key should be held, got %v", got)
	}
	ks, ok := recv(t, ch).(keysMsg)
	if !ok || len(ks) != 1 || string(ks[0].Runes) != "d" {
		t.Fatalf("want replay of d, got %v", ks)
	}
	// right after a replay keys pass straight through (key repeat stays snappy)
	k := keysOf("j")[0]
	time.Sleep(10 * time.Millisecond)
	if got := f.filter(m, k); got == nil {
		t.Fatal("key right after a replay must pass through")
	}
	// two letters in a burst that are not a path: replayed immediately, in order
	f2, ch2 := newTestFilter()
	f2.filter(m, keysOf("j")[0])
	f2.filter(m, keysOf("k")[0])
	ks, _ = recv(t, ch2).(keysMsg)
	if len(ks) != 2 || string(ks[0].Runes) != "j" || string(ks[1].Runes) != "k" {
		t.Fatalf("want j,k in order, got %v", ks)
	}
}

func TestFilterIgnoresWhenNotArmed(t *testing.T) {
	f, _ := newTestFilter()
	for _, m := range []*model{{mode: modeForm}, {mode: modeSearch}, {mode: modeSettings}} {
		if got := f.filter(m, keysOf("C")[0]); got == nil {
			t.Errorf("mode %v: keys must pass through", m.mode)
		}
	}
	if got := f.filter(&model{mode: modeList}, tea.KeyMsg{Type: tea.KeyEnter}); got == nil {
		t.Error("enter must pass through")
	}
	if got := f.filter(&model{mode: modeList}, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("1")}); got == nil {
		t.Error("digits are not path starts")
	}
}

func TestPinFS(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.txt")
	os.WriteFile(a, []byte("hello"), 0o644)
	os.MkdirAll(filepath.Join(dir, "d"), 0o755)
	os.WriteFile(filepath.Join(dir, "d", "b.txt"), []byte("bb"), 0o644)
	pins := pinPaths([]string{a, filepath.Join(dir, "d")})
	defer pins.release()
	if len(pins.f) != 2 {
		t.Fatalf("want 2 pinned files, got %d", len(pins.f))
	}
	os.Remove(a) // the archive manager "cleans up": we still hold the handle (POSIX keeps the data)
	fsys := pinFS{pins: pins}
	r, size, err := fsys.Open(a)
	if err != nil || size != 5 {
		t.Fatalf("open pinned: %v size %d", err, size)
	}
	r.Close()
	if len(pins.f) != 1 {
		t.Errorf("pin should be consumed, %d left", len(pins.f))
	}
	pins.release()
	if len(pins.f) != 0 {
		t.Error("release must close everything")
	}
}
