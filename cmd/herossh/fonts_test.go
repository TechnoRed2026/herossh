package main

import (
	"archive/zip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestFontState(t *testing.T) {
	jb := nerdFonts[0]
	cases := []struct {
		names       []string
		nerd, plain bool
	}{
		{nil, false, false},
		{[]string{"Arial (TrueType)", "Consolas Bold (TrueType)"}, false, false},
		{[]string{"JetBrainsMono-Regular.ttf"}, false, true},
		{[]string{"JetBrains Mono Regular (TrueType)"}, false, true},
		{[]string{"JetBrainsMonoNerdFont-Regular.ttf"}, true, false},
		{[]string{"JetBrainsMono Nerd Font Regular (TrueType)"}, true, false},
		{[]string{"JetBrainsMono NF Bold (TrueType)"}, true, false},
		{[]string{"jetbrainsmono-regular.ttf", "JetBrainsMonoNerdFont-Bold.ttf"}, true, true},
		{[]string{"FiraCodeNerdFont-Regular.ttf"}, false, false}, // other family
	}
	for i, c := range cases {
		n, p := fontState(c.names, jb)
		if n != c.nerd || p != c.plain {
			t.Errorf("case %d %v: got nerd=%v plain=%v", i, c.names, n, p)
		}
	}
	if n, _ := fontState([]string{"CaskaydiaCoveNerdFont-Regular.ttf"}, nerdFonts[2]); !n {
		t.Error("Cascadia is shipped as CaskaydiaCove")
	}
}

func TestFindNerdFont(t *testing.T) {
	for _, n := range []string{"JetBrainsMono", "jetbrains mono", "JETBRAINS-MONO"} {
		if f, ok := findNerdFont(n); !ok || f.key != "JetBrainsMono" {
			t.Errorf("%q not found", n)
		}
	}
	if _, ok := findNerdFont("Comic Sans"); ok {
		t.Error("unknown font accepted")
	}
}

func makeFontZip(t *testing.T, files map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f.zip")
	f, _ := os.Create(p)
	zw := zip.NewWriter(f)
	for n, c := range files {
		w, _ := zw.Create(n)
		w.Write([]byte(c))
	}
	zw.Close()
	f.Close()
	return p
}

func TestExtractFonts(t *testing.T) {
	zp := makeFontZip(t, map[string]string{
		"JetBrainsMonoNerdFont-Regular.ttf":           "regular",
		"JetBrainsMonoNerdFont-Bold.ttf":              "bold",
		"JetBrainsMonoNerdFontMono-Regular.ttf":       "mono variant",
		"JetBrainsMonoNerdFontPropo-Bold.ttf":         "propo variant",
		"OFL.txt":                                     "license",
		"../../evil/JetBrainsMonoNerdFont-Italic.ttf": "path trick",
	})
	dir := filepath.Join(t.TempDir(), "fonts")
	added, skipped, err := extractFonts(zp, dir, nerdFonts[0])
	if err != nil || len(added) != 3 || skipped != 0 {
		t.Fatalf("added=%v skipped=%d err=%v", added, skipped, err)
	}
	for _, a := range added {
		if filepath.Dir(a) != dir {
			t.Errorf("%s escaped the target folder", a)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "JetBrainsMonoNerdFontMono-Regular.ttf")); err == nil {
		t.Error("Mono variant must not be installed")
	}
	added, skipped, _ = extractFonts(zp, dir, nerdFonts[0]) // second run: nothing to do
	if len(added) != 0 || skipped != 3 {
		t.Fatalf("rerun: added=%v skipped=%d", added, skipped)
	}
}

func TestDownload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok.zip" {
			w.Write([]byte("payload"))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	dst := filepath.Join(t.TempDir(), "x")
	if err := download(srv.URL+"/ok.zip", dst, "t"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "payload" {
		t.Fatalf("got %q", b)
	}
	if err := download(srv.URL+"/missing.zip", dst, "t"); err == nil {
		t.Fatal("404 must be an error")
	}
}

func TestInstallNerdFontEndToEnd(t *testing.T) {
	if userFontDir() == "" {
		t.Skip()
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("LOCALAPPDATA", home)
	zp := makeFontZip(t, map[string]string{"JetBrainsMonoNerdFont-Regular.ttf": "x"})
	data, _ := os.ReadFile(zp)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	defer srv.Close()
	old := fontBaseURL
	fontBaseURL = srv.URL + "/"
	defer func() { fontBaseURL = old }()
	if err := installNerdFont(nerdFonts[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(userFontDir(), "JetBrainsMonoNerdFont-Regular.ttf")); err != nil {
		t.Fatal(err)
	}
}
