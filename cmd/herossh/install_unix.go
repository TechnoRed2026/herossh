//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const binName = "herossh"

func defaultInstallDir(system bool) string {
	if system {
		return "/usr/local/bin"
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".local", "bin")
}

func home() string { h, _ := os.UserHomeDir(); return h }

func userFontDir() string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(home(), "Library", "Fonts")
	}
	return filepath.Join(home(), ".local", "share", "fonts", "HeroSSH")
}

func systemFontDirs() []string {
	h := home()
	return []string{filepath.Join(h, ".local", "share", "fonts"), filepath.Join(h, ".fonts"), filepath.Join(h, "Library", "Fonts"),
		"/usr/share/fonts", "/usr/local/share/fonts", "/Library/Fonts"}
}

func registeredFontNames() []string { return nil }

func registerFonts(files []string) error {
	if p, err := exec.LookPath("fc-cache"); err == nil {
		return exec.Command(p, "-f", userFontDir()).Run()
	}
	return nil
}

const pathMarker = "# HeroSSH PATH"

// addToPath makes sure dir is on PATH for new shells. changed=false means it already was.
func addToPath(dir string) (changed bool, err error) {
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if filepath.Clean(p) == filepath.Clean(dir) {
			return false, nil
		}
	}
	line := "\nexport PATH=\"" + dir + ":$PATH\" " + pathMarker + "\n"
	if h := home(); strings.HasPrefix(dir, h+string(filepath.Separator)) {
		line = "\nexport PATH=\"$HOME" + strings.TrimPrefix(dir, h) + ":$PATH\" " + pathMarker + "\n"
	}
	for _, rc := range []string{".bashrc", ".zshrc"} {
		p := filepath.Join(home(), rc)
		b, rerr := os.ReadFile(p)
		if rerr != nil || strings.Contains(string(b), pathMarker) {
			continue
		}
		f, oerr := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
		if oerr != nil {
			continue
		}
		_, _ = f.WriteString(line)
		f.Close()
		changed = true
	}
	if fish, lerr := exec.LookPath("fish"); lerr == nil {
		if exec.Command(fish, "-c", "fish_add_path -U "+dir).Run() == nil {
			changed = true
		}
	}
	return changed, nil
}
