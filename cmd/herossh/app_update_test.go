package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The Updates page against a throw-away repository: what it says before and after a new commit.
func TestAppUpdateCheck(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	git := func(dir string, a ...string) string {
		t.Helper()
		out, err := runIn(dir, []string{"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"}, "git", a...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
		return out
	}
	origin, src := filepath.Join(root, "origin"), filepath.Join(root, "src")
	os.MkdirAll(origin, 0o755)
	git(origin, "init", "-q")
	commit := func(msg string) {
		os.WriteFile(filepath.Join(origin, "f"), []byte(msg), 0o644)
		git(origin, "add", "f")
		git(origin, "commit", "-qm", msg)
	}
	commit("first")
	git(root, "clone", "-q", origin, src)

	old := build
	defer func() { build = old }()
	build = "20261223-1200-" + git(src, "rev-parse", "--short", "HEAD")
	a := newAppAPI()

	t.Setenv("HEROSSH_SRC", filepath.Join(root, "nothing"))
	if r := a.updateCheck(); r.State != "unavailable" || r.Command == "" {
		t.Fatalf("no source: %+v", r)
	}
	t.Setenv("HEROSSH_SRC", src)
	if r := a.updateCheck(); r.State != "current" {
		t.Fatalf("same commit: %+v", r)
	}
	commit("add a shiny thing")
	if r := a.updateCheck(); r.State != "available" || len(r.Changes) != 1 || r.Changes[0] != "add a shiny thing" {
		t.Fatalf("new commit: %+v", r)
	}
	build = "dev"
	if r := a.updateCheck(); r.State != "unknown" {
		t.Fatalf("hand build: %+v", r)
	}
}

func TestAppUpdateRun(t *testing.T) {
	old := updateCommand
	defer func() { updateCommand = old }()
	a := newAppAPI()
	if err := a.restartApp(); err == nil {
		t.Fatal("restart without an update must be refused")
	}
	wait := func() map[string]any {
		for i := 0; i < 300; i++ {
			if s := a.updateStatus(); s["done"] == true {
				return s
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("the updater never finished")
		return nil
	}
	for _, c := range []struct {
		arg string
		ok  bool
	}{{"version", true}, {"no-such-command", false}} {
		updateCommand = func(ctx context.Context) (*exec.Cmd, error) { return exec.CommandContext(ctx, "go", c.arg), nil }
		if err := a.updateStart(); err != nil {
			t.Skip("go not installed: " + err.Error())
		}
		s := wait()
		if (s["failed"] == "") != c.ok || !strings.Contains(s["log"].(string), "go") {
			t.Fatalf("%s: %+v", c.arg, s)
		}
	}
	if got := appReleases(2); len(got) != 2 || got[0].Version != version || strings.HasPrefix(got[0].Notes[0], "~") {
		t.Fatalf("releases: %+v", got)
	}
	for _, e := range appEnv() {
		if strings.HasPrefix(e, "HEROSSH_GUI_CHILD=") {
			t.Fatal("the window mark leaked into the new program")
		}
	}
}
