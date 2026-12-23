package main

// The Updates page of the graphical manager. Checking asks git in the source folder, so it works
// with whatever access this computer already has to the repository. Updating runs
// `herossh update` as a separate process and shows what it prints.

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

const appRestartEnv = "HEROSSH_GUI_WAIT" // set for the new window so the old one can close first

type appUpdate struct {
	checkMu sync.Mutex

	mu            sync.Mutex
	running, done bool
	failed        string
	log           []byte
	target        string // where the program is installed; asked before it is replaced
	installed     string // its version afterwards
}

type updateCheckResult struct {
	State   string   `json:"state"` // current, available, unknown (a build without a commit), unavailable, error
	Message string   `json:"message"`
	Changes []string `json:"changes"`
	Command string   `json:"command,omitempty"` // how to install, when there is no source folder
}

// updateCommand is replaced by the tests.
var updateCommand = func(ctx context.Context) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, exe, "update"), nil
}

// appEnv is the environment for a new herossh: the same, without the "I am the window" mark.
func appEnv(more ...string) []string {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "HEROSSH_GUI_CHILD=") && !strings.HasPrefix(e, appRestartEnv+"=") {
			env = append(env, e)
		}
	}
	return append(env, more...)
}

func updateGit(ctx context.Context, dir string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, "git", args...)
	c.Dir = dir
	// never stop and wait for a password nobody can see
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "GIT_PAGER=cat")
	c.WaitDelay = 3 * time.Second
	detach(c)
	out, err := c.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (a *appAPI) updateCheck() updateCheckResult {
	a.upd.checkMu.Lock()
	defer a.upd.checkMu.Unlock()
	res := updateCheckResult{Changes: []string{}}
	hint := oneLiner
	if hasDrives {
		hint = oneLinerWin
	}
	dir := srcDir()
	if _, err := exec.LookPath("git"); err != nil {
		res.State, res.Message = "unavailable", "Git is not installed, so HeroSSH cannot look for updates."
		return res
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if _, err := updateGit(ctx, dir, "rev-parse", "--git-dir"); err != nil {
		res.State, res.Command = "unavailable", hint
		res.Message = "There is no source folder at " + dir + ". Install HeroSSH once with this command, then updates work from here."
		return res
	}
	if out, err := updateGit(ctx, dir, "fetch", "--quiet"); err != nil {
		res.State, res.Message = "error", "Could not reach GitHub. "+tail(out, 3)
		return res
	}
	latest, err := updateGit(ctx, dir, "rev-parse", "@{u}")
	if err != nil {
		res.State, res.Message = "error", "The source folder does not follow a branch on GitHub."
		return res
	}
	mine := commitOf("herossh " + build)
	switch {
	case mine == "":
		res.State, res.Message = "unknown", "This copy was built by hand, so its age is not known. Updating rebuilds it from the newest source."
	case strings.HasPrefix(latest, mine):
		res.State, res.Message = "current", "You have the newest version."
	default:
		res.State, res.Message = "available", "A newer version is ready."
		if log, err := updateGit(ctx, dir, "log", "--no-merges", "-n", "12", "--pretty=format:%s", mine+".."+latest); err == nil && log != "" {
			res.Changes = strings.Split(log, "\n")
		}
	}
	return res
}

// updateLog collects what the updater prints.
type updateLog struct{ u *appUpdate }

func (w updateLog) Write(p []byte) (int, error) {
	w.u.mu.Lock()
	defer w.u.mu.Unlock()
	w.u.log = append(w.u.log, p...)
	if over := len(w.u.log) - 64<<10; over > 0 {
		w.u.log = w.u.log[over:]
	}
	return len(p), nil
}

// colors and the other terminal codes (window title, background color) mean nothing on the page
var ansiCodes = regexp.MustCompile(`\x1b(\[[0-9;?]*[A-Za-z]|\][^\x07\x1b]*(\x07|\x1b\\))`)

func (a *appAPI) updateStart() error {
	u := &a.upd
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.running {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	cmd, err := updateCommand(ctx)
	if err != nil {
		cancel()
		return err
	}
	cmd.Env = appEnv()
	cmd.Stdout, cmd.Stderr = updateLog{u}, updateLog{u}
	cmd.WaitDelay = 3 * time.Second
	detach(cmd)
	target := installTarget()
	if err := cmd.Start(); err != nil {
		cancel()
		return err
	}
	u.running, u.done, u.failed, u.log, u.target, u.installed = true, false, "", nil, target, ""
	go func() {
		defer cancel()
		err := cmd.Wait()
		installed := ""
		if err == nil {
			installed = versionOf(target)
		}
		u.mu.Lock()
		defer u.mu.Unlock()
		u.running, u.done, u.installed = false, true, installed
		if err != nil {
			u.failed = "The update did not finish. The old version is still installed."
		}
	}()
	return nil
}

func (a *appAPI) updateStatus() map[string]any {
	u := &a.upd
	u.mu.Lock()
	defer u.mu.Unlock()
	log := strings.ReplaceAll(ansiCodes.ReplaceAllString(string(u.log), ""), "\r", "")
	return map[string]any{"running": u.running, "done": u.done, "failed": u.failed, "installed": u.installed, "log": strings.TrimSpace(log)}
}

// restartApp opens the newly installed program. The page then quits this one.
func (a *appAPI) restartApp() error {
	a.upd.mu.Lock()
	target, done := a.upd.target, a.upd.done && a.upd.failed == ""
	a.upd.mu.Unlock()
	if !done {
		return errors.New("there is no finished update to restart into")
	}
	cmd := exec.Command(target, "gui")
	cmd.Env = appEnv(appRestartEnv + "=1")
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// waitForOldWindow gives the window that started this one time to close.
func waitForOldWindow() {
	if os.Getenv(appRestartEnv) != "" {
		os.Unsetenv(appRestartEnv)
		time.Sleep(1500 * time.Millisecond)
	}
}

type appRelease struct {
	Version string   `json:"version"`
	Date    string   `json:"date"`
	Title   string   `json:"title"`
	Notes   []string `json:"notes"`
}

func appReleases(n int) []appRelease {
	out := []appRelease{}
	for _, r := range changelog[:min(n, len(changelog))] {
		var notes []string
		for _, l := range r.notes {
			notes = append(notes, strings.TrimSpace(strings.TrimLeft(l, "+~-!· ")))
		}
		out = append(out, appRelease{r.ver, r.date, r.title, notes})
	}
	return out
}
