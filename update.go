package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// `herossh update [--deps]` runs scripts/update.sh / scripts/update.bat from the source folder that the one-line
// installer (scripts/get.sh / scripts/get.ps1) cloned: git pull, rebuild, replace the installed binary.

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

func runUpdate(args []string) error {
	dir := srcDir()
	name, cmd := "update.sh", "bash"
	if runtime.GOOS == "windows" {
		name, cmd = "update.bat", "cmd"
	}
	script := filepath.Join(dir, "scripts", name)
	if _, err := os.Stat(script); err != nil {
		hint := oneLiner
		if runtime.GOOS == "windows" {
			hint = oneLinerWin
		}
		return fmt.Errorf("no source folder at %s (set HEROSSH_SRC if you cloned it elsewhere).\nInstall with the one-line command first:\n  %s", dir, hint)
	}
	argv := append([]string{script}, args...)
	if runtime.GOOS == "windows" {
		argv = append([]string{"/c"}, argv...)
	}
	c := exec.Command(cmd, argv...)
	c.Dir = dir
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.Run()
}
