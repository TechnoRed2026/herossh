package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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

// A throw-away "origin" with a tiny Go program: drives the whole updater (fetch, merge, build, swap).
func TestRunUpdateEndToEnd(t *testing.T) {
	for _, tool := range []string{"git", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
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
	write := func(dir, name, body string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644)
	}
	prog := func(v string) string {
		return `package main
import (
	"fmt"
	"os"
)
var build = "dev"
func main() { if len(os.Args) > 1 && os.Args[1] == "--version" { fmt.Println("herossh", "` + v + `", build) } }
`
	}
	origin := filepath.Join(root, "origin")
	os.MkdirAll(origin, 0o755)
	git(origin, "init", "-q", "-b", "main")
	write(origin, "go.mod", "module herossh\n\ngo 1.21\n")
	write(origin, "cmd/herossh/main.go", prog("1.0.0"))
	git(origin, "add", "-A")
	git(origin, "commit", "-q", "-m", "first")
	src := filepath.Join(root, "src")
	git(root, "clone", "-q", origin, src)

	bin := filepath.Join(root, "bin", binName)
	t.Setenv("HEROSSH_SRC", src)
	t.Setenv("HEROSSH_BIN", bin)

	if err := runUpdate(nil); err != nil { // first run: nothing installed yet
		t.Fatal(err)
	}
	v1 := versionOf(bin)
	if !strings.HasPrefix(v1, "1.0.0 ") || commitOf(v1) == "" {
		t.Fatalf("first install: %q", v1)
	}
	if err := runUpdate(nil); err != nil { // same commit: must not rebuild
		t.Fatal(err)
	}
	if versionOf(bin) != v1 {
		t.Fatalf("an up-to-date update must keep the binary: %q vs %q", versionOf(bin), v1)
	}

	write(origin, "cmd/herossh/main.go", prog("1.0.1"))
	git(origin, "commit", "-q", "-am", "second")
	// an old `go mod tidy` left the module file dirty: that must not block the pull
	write(src, "go.mod", "module herossh\n\ngo 1.21\n\n")
	if err := runUpdate(nil); err != nil {
		t.Fatal(err)
	}
	if v := versionOf(bin); !strings.HasPrefix(v, "1.0.1 ") || v == v1 {
		t.Fatalf("after update: %q", v)
	}
	for _, x := range []string{".new", ".old"} {
		if _, err := os.Stat(bin + x); err == nil {
			t.Errorf("%s left behind", x)
		}
	}

	// a broken commit must leave the working binary alone
	write(origin, "cmd/herossh/main.go", "package main\nfunc main() { undefined() }\n")
	git(origin, "commit", "-q", "-am", "broken")
	before := versionOf(bin)
	if err := runUpdate(nil); err == nil || !strings.Contains(err.Error(), "build failed") {
		t.Fatalf("want build failure, got %v", err)
	}
	if versionOf(bin) != before {
		t.Fatal("failed build replaced the binary")
	}
}
