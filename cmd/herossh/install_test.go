package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallBinaryReplacesAndKeepsNoLeftovers(t *testing.T) {
	d := t.TempDir()
	src := filepath.Join(d, "new")
	dst := filepath.Join(d, "bin", "herossh")
	os.WriteFile(src, []byte("v2"), 0o755)
	for _, aside := range []bool{false, true} {
		os.MkdirAll(filepath.Dir(dst), 0o755)
		os.WriteFile(dst, []byte("v1"), 0o755)
		if err := installBinary(src, dst, aside); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(dst); string(b) != "v2" {
			t.Fatalf("aside=%v: got %q", aside, b)
		}
		for _, x := range []string{".new", ".old"} {
			if _, err := os.Stat(dst + x); err == nil {
				t.Errorf("aside=%v: %s left behind", aside, x)
			}
		}
	}
}

func TestInstallBinaryFreshFolderAndMissingSource(t *testing.T) {
	d := t.TempDir()
	src := filepath.Join(d, "new")
	os.WriteFile(src, []byte("x"), 0o755)
	if err := installBinary(src, filepath.Join(d, "a", "b", "herossh"), false); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(d, "keep")
	os.WriteFile(dst, []byte("old"), 0o755)
	if err := installBinary(filepath.Join(d, "nope"), dst, true); err == nil {
		t.Fatal("missing source must fail")
	}
	if b, _ := os.ReadFile(dst); string(b) != "old" {
		t.Fatal("a failed install must leave the old program alone")
	}
}

func TestInstallTargetEnv(t *testing.T) {
	t.Setenv("HEROSSH_BIN", "/x/y/herossh")
	if installTarget() != "/x/y/herossh" {
		t.Fatal("HEROSSH_BIN ignored")
	}
}

func TestRunInstallRejectsUnknownFlag(t *testing.T) {
	if err := runInstall([]string{"--bogus"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestCommitOf(t *testing.T) {
	if commitOf("1.0.8 20261212-1659-4eb0904") != "4eb0904" || commitOf("1.0.7 dev") != "" || commitOf("") != "" {
		t.Fatal("commitOf")
	}
}

func TestPathMarkerIdempotent(t *testing.T) {
	if strings.Contains(os.Getenv("OS"), "Windows") {
		t.Skip("unix rc files")
	}
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("PATH", "/usr/bin")
	rc := filepath.Join(h, ".bashrc")
	os.WriteFile(rc, []byte("# mine\n"), 0o644)
	dir := filepath.Join(h, ".local", "bin")
	if _, err := addToPath(dir); err != nil {
		t.Fatal(err)
	}
	addToPath(dir)
	b, _ := os.ReadFile(rc)
	if strings.Count(string(b), "HeroSSH PATH") != 1 || !strings.Contains(string(b), `$HOME/.local/bin`) {
		t.Fatalf("rc file: %q", b)
	}
	t.Setenv("PATH", dir+":/usr/bin")
	if ch, _ := addToPath(dir); ch {
		t.Fatal("already on PATH must report no change")
	}
}
