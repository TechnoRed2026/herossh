package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// `herossh update [--deps] [--force]`: git pull the source folder that the one-line installer
// (scripts/get.sh / scripts/get.ps1) cloned, rebuild, and replace the installed binary. Nothing is
// rebuilt when you are already on the newest commit.

const oneLiner = "curl -fsSL https://raw.githubusercontent.com/TechnoRed2026/herossh/main/scripts/get.sh | bash"
const oneLinerWin = "irm https://raw.githubusercontent.com/TechnoRed2026/herossh/main/scripts/get.ps1 | iex"

// srcDir is where the source lives: $HEROSSH_SRC, else the installer's default folder.
func srcDir() string {
	if d := os.Getenv("HEROSSH_SRC"); d != "" {
		return d
	}
	if runtime.GOOS == "windows" {
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			base, _ = os.UserHomeDir()
		}
		return filepath.Join(base, "HeroSSH", "src")
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		h, _ := os.UserHomeDir()
		base = filepath.Join(h, ".local", "share")
	}
	return filepath.Join(base, "herossh", "src")
}

// versionOf asks a herossh binary for "version build"; "" when it is missing or broken.
func versionOf(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(out)), "herossh"))
}

// commitOf pulls the commit out of a build id like 20261212-1659-4eb0904.
func commitOf(ver string) string {
	f := strings.Fields(ver)
	if len(f) < 2 {
		return ""
	}
	if i := strings.LastIndex(f[1], "-"); i >= 0 && f[1] != "dev" {
		return f[1][i+1:]
	}
	return ""
}

func runUpdate(args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	deps := fs.Bool("deps", false, "also upgrade Go dependencies")
	force := fs.Bool("force", false, "rebuild even if already up to date")
	noPull := fs.Bool("no-pull", false, "skip git (used by scripts/update.*)")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%v\nusage: herossh update [--deps] [--force]", err)
	}

	dir := srcDir()
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		hint := oneLiner
		if runtime.GOOS == "windows" {
			hint = oneLinerWin
		}
		return fmt.Errorf("no source folder at %s (set HEROSSH_SRC if you cloned it elsewhere).\nInstall with the one-line command first:\n  %s", dir, hint)
	}
	head("HeroSSH updater")
	if _, err := exec.LookPath("go"); err != nil {
		return errors.New("Go not found - install it from https://go.dev/dl/ and run this again")
	}
	target := installTarget()
	cleanStale(target)
	oldVer := versionOf(target)

	// ── 1. source ──
	oldHead, _ := runIn(dir, nil, "git", "rev-parse", "--short", "HEAD")
	newHead, behind := oldHead, 0
	if !*noPull {
		if _, err := exec.LookPath("git"); err != nil {
			return errors.New("git not found - install it from https://git-scm.com/ and run this again")
		}
		infof("checking GitHub...")
		// go.mod/go.sum may have been touched by an old `go mod tidy`; they must never block a pull
		if st, _ := runIn(dir, nil, "git", "status", "--porcelain", "--untracked-files=no"); st != "" {
			only := true
			for _, l := range strings.Split(st, "\n") {
				if f := strings.TrimSpace(l[min(3, len(l)):]); f != "go.mod" && f != "go.sum" {
					only = false
				}
			}
			if only {
				_, _ = runIn(dir, nil, "git", "checkout", "--", "go.mod", "go.sum")
			}
		}
		if out, err := runIn(dir, nil, "git", "fetch", "--quiet"); err != nil {
			return fmt.Errorf("could not reach GitHub (offline?)\n%s", tail(out, 4))
		}
		if n, err := runIn(dir, nil, "git", "rev-list", "--count", "HEAD..@{u}"); err == nil && n != "0" {
			fmt.Sscan(n, &behind)
		}
		if behind > 0 {
			if out, err := runIn(dir, nil, "git", "merge", "--ff-only", "--quiet", "@{u}"); err != nil {
				return fmt.Errorf("could not update the source in %s:\n%s\n\nIf you changed files there on purpose, commit or stash them; to discard them run:\n  git -C \"%s\" reset --hard @{u}", dir, tail(out, 6), dir)
			}
			newHead, _ = runIn(dir, nil, "git", "rev-parse", "--short", "HEAD")
			okf("source %s -> %s  (%d new commit%s)", oldHead, newHead, behind, map[bool]string{true: "s", false: ""}[behind != 1])
			if log, err := runIn(dir, nil, "git", "log", "--no-merges", "-n", "10", "--pretty=format:%s", oldHead+".."+newHead); err == nil && log != "" {
				for _, l := range strings.Split(log, "\n") {
					fmt.Printf("      %s•%s %s\n", aDim, aRst, l)
				}
			}
		} else {
			sameFmt("source is current (%s)", newHead)
		}
	}

	if behind == 0 && !*force && !*deps && oldVer != "" && newHead != "" && commitOf(oldVer) == newHead {
		okf("already up to date: %s", oldVer)
		fontHint()
		return nil
	}

	// ── 2. build ──
	if *deps {
		infof("upgrading dependencies (go get -u)...")
		if out, err := runIn(dir, nil, "go", "get", "-u", "./..."); err != nil {
			return fmt.Errorf("go get -u failed:\n%s", tail(out, 15))
		}
	}
	id := time.Now().Format("20060102-1504")
	if newHead != "" {
		id += "-" + newHead
	}
	out := filepath.Join(os.TempDir(), fmt.Sprintf("herossh-build-%d%s", os.Getpid(), filepath.Ext(binName)))
	defer os.Remove(out)
	infof("building %s ...", id)
	t0 := time.Now()
	build := func() (string, error) {
		return runIn(dir, []string{"CGO_ENABLED=0"}, "go", "build", "-trimpath", "-ldflags", "-s -w -X main.build="+id, "-o", out, "./cmd/herossh")
	}
	log, err := build()
	if err != nil { // new dependencies / go.sum out of date: tidy once and retry
		infof("resolving modules...")
		_, _ = runIn(dir, nil, "go", "mod", "tidy")
		if log, err = build(); err != nil {
			return fmt.Errorf("build failed:\n%s", tail(log, 25))
		}
	}
	newVer := versionOf(out)
	if newVer == "" {
		return errors.New("the new build does not start - keeping the old version")
	}
	okf("built in %s", took(t0))

	// ── 3. replace ──
	if err = placeBinary(out, target); err != nil {
		return fmt.Errorf("could not replace %s: %w", target, err)
	}
	if oldVer == "" {
		oldVer = "not installed"
	}
	okf("%s  ->  %s", oldVer, newVer)
	fmt.Printf("\n  %s[OK]%s updated: %s\n\n", aGreen, aRst, target)
	fontHint()
	return nil
}

// fontHint: one line when the Nerd Font that HeroSSH's icons need is missing.
func fontHint() {
	if ok, _ := fontState(installedFontNames(), nerdFonts[0]); !ok {
		warnf("JetBrains Mono Nerd Font is not installed - icons may show as boxes.  Fix:  herossh font")
	}
}

// ───────────── "is there a newer version?" (shown in the manager's header) ─────────────

const (
	updChecking = iota
	updCurrent
	updAvailable
	updUnknown // offline, rate limited, or a dev build without a commit id
)

var updateCheckURL = "https://api.github.com/repos/TechnoRed2026/herossh/commits/main"

// checkForUpdate compares the commit this binary was built from with the tip of main on GitHub.
func checkForUpdate(buildID string) int {
	mine := commitOf("herossh " + buildID)
	if mine == "" {
		return updUnknown
	}
	req, err := http.NewRequest("GET", updateCheckURL, nil)
	if err != nil {
		return updUnknown
	}
	req.Header.Set("Accept", "application/vnd.github.sha") // the reply is just the commit hash
	req.Header.Set("User-Agent", "herossh/"+version)
	resp, err := (&http.Client{Timeout: 6 * time.Second}).Do(req)
	if err != nil {
		return updUnknown
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return updUnknown
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
	sha := strings.TrimSpace(string(b))
	if len(sha) < 7 || strings.ContainsAny(sha, " \n{}\"") {
		return updUnknown
	}
	if strings.HasPrefix(sha, mine) {
		return updCurrent
	}
	return updAvailable
}
