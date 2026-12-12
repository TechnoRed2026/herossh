package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// installBinary puts src at dst without ever leaving a half-written program there. A running .exe
// can't be overwritten on Windows but it can be renamed, so the old one steps aside first and is
// put back if anything goes wrong.
func installBinary(src, dst string, aside bool) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".new"
	if err := copyExe(src, tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	old := dst + ".old"
	moved := false
	if _, err := os.Stat(dst); err == nil && aside {
		os.Remove(old)
		if err := os.Rename(dst, old); err != nil {
			os.Remove(tmp)
			return fmt.Errorf("%s is in use - close every herossh window and try again (%w)", dst, err)
		}
		moved = true
	}
	if err := os.Rename(tmp, dst); err != nil {
		if moved {
			_ = os.Rename(old, dst)
		}
		os.Remove(tmp)
		return err
	}
	if moved {
		os.Remove(old) // fails while the old one is still running; cleanStale removes it next time
	}
	return nil
}

func copyExe(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func cleanStale(dst string) {
	os.Remove(dst + ".old")
	os.Remove(dst + ".new")
}

// placeBinary installs src at dst, falling back to sudo on Unix when the folder isn't writable.
func placeBinary(src, dst string) error {
	err := installBinary(src, dst, runtime.GOOS == "windows")
	if err != nil && runtime.GOOS != "windows" && errors.Is(err, os.ErrPermission) {
		infof("%s needs administrator rights - asking sudo", filepath.Dir(dst))
		c := exec.Command("sudo", "install", "-m", "755", src, dst)
		c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
		return c.Run()
	}
	return err
}

// runInstall: `herossh install [--system] [--no-font] [--dir D]` copies this binary into place,
// puts it on PATH and offers the Nerd Font. scripts/install.* build the binary and call this.
func runInstall(args []string) error {
	system, noFont := false, false
	dir := ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--system":
			system = true
		case "--no-font":
			noFont = true
		case "--dir":
			if i+1 >= len(args) {
				return errors.New("--dir needs a folder")
			}
			i++
			dir = args[i]
		default:
			return fmt.Errorf("unknown option %q (use --system, --no-font, --dir <folder>)", args[i])
		}
	}
	if dir == "" {
		dir = defaultInstallDir(system)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dst := filepath.Join(dir, binName)
	head("HeroSSH installer")
	cleanStale(dst)
	if same(exe, dst) {
		sameFmt("already installed here: %s", dst)
	} else {
		if err = placeBinary(exe, dst); err != nil {
			return err
		}
		okf("installed %s %s to %s", version, build, dst)
	}
	if !system || dir != "/usr/local/bin" {
		changed, perr := addToPath(dir)
		switch {
		case perr != nil:
			warnf("could not add %s to PATH: %v", dir, perr)
		case changed:
			okf("added %s to PATH (new terminals only)", dir)
		default:
			sameFmt("already in PATH")
		}
	}
	if !noFont {
		fmt.Println()
		_ = runFontQuiet()
	}
	fmt.Printf("\n  %s[OK]%s open a NEW terminal and run:  %sherossh%s\n\n", aGreen, aRst, aBold, aRst)
	return nil
}

// runFontQuiet: the font step of install/update: one status line, ask only when it is missing.
func runFontQuiet() error {
	f := nerdFonts[0]
	if fontStatusLine(f, installedFontNames()) {
		return nil
	}
	if askYN("install "+f.label+" Nerd Font now (per user, no admin rights)?", true) {
		if err := installNerdFont(f); err != nil {
			errf("%v", err)
			return err
		}
		infof("select %q in your terminal's font setting (restart it first)", f.label+" Nerd Font")
	} else {
		sameFmt("skipped - run  herossh font  any time, or use  herossh --no-icons")
	}
	return nil
}

func same(a, b string) bool {
	x, e1 := os.Stat(a)
	y, e2 := os.Stat(b)
	return e1 == nil && e2 == nil && os.SameFile(x, y)
}

// installTarget: the herossh binary that `herossh update` replaces.
func installTarget() string {
	if p := os.Getenv("HEROSSH_BIN"); p != "" {
		return p
	}
	if exe, err := os.Executable(); err == nil {
		if r, e := filepath.EvalSymlinks(exe); e == nil {
			exe = r
		}
		inSrc := strings.HasPrefix(strings.ToLower(exe), strings.ToLower(srcDir())+string(filepath.Separator))
		if !strings.Contains(exe, "go-build") && !inSrc && strings.HasPrefix(strings.ToLower(filepath.Base(exe)), "herossh") {
			return exe
		}
	}
	if p, err := exec.LookPath("herossh"); err == nil {
		return p
	}
	return filepath.Join(defaultInstallDir(false), binName)
}
