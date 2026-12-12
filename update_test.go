package main

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestSrcDir(t *testing.T) {
	t.Setenv("HEROSSH_SRC", "/custom/src")
	if got := srcDir(); got != "/custom/src" {
		t.Fatalf("env override ignored: %q", got)
	}
	t.Setenv("HEROSSH_SRC", "")
	t.Setenv("XDG_DATA_HOME", "/data")
	t.Setenv("LOCALAPPDATA", "/data")
	want := filepath.Join("/data", "herossh", "src")
	if runtime.GOOS == "windows" {
		want = filepath.Join("/data", "HeroSSH", "src")
	}
	if got := srcDir(); got != want {
		t.Fatalf("default: got %q want %q", got, want)
	}
}

func TestRunUpdateMissing(t *testing.T) {
	t.Setenv("HEROSSH_SRC", t.TempDir())
	if err := runUpdate(nil); err == nil {
		t.Fatal("expected an error with a hint when there is no source folder")
	}
}
