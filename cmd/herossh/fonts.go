package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/term"
)

// Nerd Fonts: HeroSSH draws its icons with them. `herossh font` checks whether one is installed
// and installs it (per user, no admin rights) when it is not.

type nerdFont struct {
	key    string // release asset: nerd-fonts/releases/latest/download/<key>.zip
	prefix string // start of the installed file / family names
	label  string
}

var nerdFonts = []nerdFont{
	{"JetBrainsMono", "JetBrainsMono", "JetBrains Mono"},
	{"FiraCode", "FiraCode", "Fira Code"},
	{"CascadiaCode", "CaskaydiaCove", "Cascadia Code"},
	{"Meslo", "MesloLGS", "Meslo LG S"},
	{"Hack", "Hack", "Hack"},
	{"Iosevka", "Iosevka", "Iosevka"},
	{"UbuntuMono", "UbuntuMono", "Ubuntu Mono"},
	{"RobotoMono", "RobotoMono", "Roboto Mono"},
	{"VictorMono", "VictorMono", "Victor Mono"},
	{"GeistMono", "GeistMono", "Geist Mono"},
	{"SourceCodePro", "SauceCodePro", "Source Code Pro"},
	{"0xProto", "0xProto", "0xProto"},
	{"CommitMono", "CommitMono", "Commit Mono"},
	{"Inconsolata", "Inconsolata", "Inconsolata"},
	{"IBMPlexMono", "BlexMono", "IBM Plex Mono"},
	{"SpaceMono", "SpaceMono", "Space Mono"},
	{"Mononoki", "Mononoki", "Mononoki"},
	{"FantasqueSansMono", "FantasqueSansM", "Fantasque Sans Mono"},
	{"DejaVuSansMono", "DejaVuSansM", "DejaVu Sans Mono"},
}

var fontBaseURL = "https://github.com/ryanoasis/nerd-fonts/releases/latest/download/"

func findNerdFont(name string) (nerdFont, bool) {
	n := normFont(name)
	for _, f := range nerdFonts {
		if n == normFont(f.key) || n == normFont(f.prefix) || n == normFont(f.label) {
			return f, true
		}
	}
	return nerdFont{}, false
}

func normFont(s string) string {
	return strings.NewReplacer(" ", "", "-", "", "_", "").Replace(strings.ToLower(s))
}

// fontState: is the Nerd variant of f among these installed font names / file names, and is the
// plain family (no icons) there?
func fontState(names []string, f nerdFont) (nerd, plain bool) {
	p := normFont(f.prefix)
	for _, name := range names {
		n := normFont(name)
		if !strings.Contains(n, p) {
			continue
		}
		rest := n[strings.Index(n, p)+len(p):]
		if strings.HasPrefix(rest, "nerdfont") || strings.HasPrefix(rest, "nf") {
			nerd = true
		} else {
			plain = true
		}
	}
	return
}

// installedFontNames: every font name this system knows (registry names on Windows) plus the
// file names found in the font folders.
func installedFontNames() []string {
	names := registeredFontNames()
	for _, d := range systemFontDirs() {
		depth := strings.Count(filepath.Clean(d), string(filepath.Separator))
		_ = filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if e.IsDir() {
				if strings.Count(p, string(filepath.Separator))-depth > 3 {
					return filepath.SkipDir
				}
				return nil
			}
			switch strings.ToLower(filepath.Ext(p)) {
			case ".ttf", ".otf", ".ttc":
				names = append(names, e.Name())
			}
			return nil
		})
	}
	return names
}

// extractFonts unpacks the Nerd Font files of f from zipPath into dir. Only <prefix>NerdFont-*
// files are taken (not the Mono/Propo variants); existing files are left alone.
func extractFonts(zipPath, dir string, f nerdFont) (added []string, skipped int, err error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, 0, err
	}
	defer zr.Close()
	if err = os.MkdirAll(dir, 0o755); err != nil {
		return nil, 0, err
	}
	want := normFont(f.prefix) + "nerdfont-"
	for _, e := range zr.File {
		base := filepath.Base(filepath.FromSlash(e.Name)) // never trust paths inside the archive
		ext := strings.ToLower(filepath.Ext(base))
		if e.FileInfo().IsDir() || (ext != ".ttf" && ext != ".otf") || !strings.HasPrefix(strings.ToLower(base), want) {
			continue
		}
		dst := filepath.Join(dir, base)
		if st, e2 := os.Stat(dst); e2 == nil && st.Size() == int64(e.UncompressedSize64) {
			skipped++
			continue
		}
		if err = writeZipFile(e, dst); err != nil {
			return added, skipped, err
		}
		added = append(added, dst)
	}
	sort.Strings(added)
	return added, skipped, nil
}

func writeZipFile(e *zip.File, dst string) error {
	rc, err := e.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	tmp := dst + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, rc); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err = out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// download fetches url into dest and shows progress on a terminal.
func download(url, dest, label string) error {
	cl := &http.Client{Timeout: 10 * time.Minute}
	resp, err := cl.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, resp.Status)
	}
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer out.Close()
	show := term.IsTerminal(int(os.Stdout.Fd()))
	var got int64
	last := time.Now()
	buf := make([]byte, 64<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return werr
			}
			got += int64(n)
			if show && time.Since(last) > 150*time.Millisecond {
				last = time.Now()
				if resp.ContentLength > 0 {
					fmt.Printf("\r  %s[*]%s %s  %.1f / %.1f MB  ", aPink, aRst, label, float64(got)/1e6, float64(resp.ContentLength)/1e6)
				} else {
					fmt.Printf("\r  %s[*]%s %s  %.1f MB  ", aPink, aRst, label, float64(got)/1e6)
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if show {
		fmt.Print("\r\x1b[2K")
	}
	return nil
}

// fontStatusLine prints whether f is installed; returns true when the Nerd variant is there.
func fontStatusLine(f nerdFont, names []string) bool {
	nerd, plain := fontState(names, f)
	switch {
	case nerd:
		okf("%s Nerd Font is installed", f.label)
	case plain:
		warnf("%s is installed, but not the Nerd Font version (no icons)", f.label)
	default:
		warnf("%s Nerd Font is not installed", f.label)
	}
	return nerd
}

// installNerdFont downloads and installs f for the current user.
func installNerdFont(f nerdFont) error {
	tmp, err := os.MkdirTemp("", "herossh-font-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	zp := filepath.Join(tmp, f.key+".zip")
	if err = download(fontBaseURL+f.key+".zip", zp, "downloading "+f.label+" Nerd Font"); err != nil {
		return fmt.Errorf("download failed: %w", err)
	}
	added, skipped, err := extractFonts(zp, userFontDir(), f)
	if err != nil {
		return err
	}
	if len(added) == 0 && skipped == 0 {
		return errors.New("no font files found in the download")
	}
	if len(added) > 0 {
		if err = registerFonts(added); err != nil {
			warnf("fonts copied, but could not be registered: %v", err)
		}
	}
	okf("%s Nerd Font: %d installed, %d already present  (%s)", f.label, len(added), skipped, userFontDir())
	return nil
}

// runFont: `herossh font [--check] [--yes] [name ...]` (default: JetBrainsMono).
func runFont(args []string) error {
	var check, yes bool
	var want []nerdFont
	for _, a := range args {
		switch a {
		case "--check", "-c":
			check = true
		case "--yes", "-y":
			yes = true
		case "--list", "-l":
			for _, f := range nerdFonts {
				fmt.Printf("  %-14s %s\n", f.key, f.label)
			}
			return nil
		default:
			f, ok := findNerdFont(a)
			if !ok {
				return fmt.Errorf("unknown font %q (herossh font --list)", a)
			}
			want = append(want, f)
		}
	}
	if len(want) == 0 {
		want = []nerdFont{nerdFonts[0]}
	}
	head("HeroSSH fonts")
	names := installedFontNames()
	for _, f := range want {
		if fontStatusLine(f, names) || check {
			continue
		}
		if !yes && !askYN("install it now (per user, no admin rights)?", false) {
			sameFmt("skipped - run  herossh font  any time, or use  herossh --no-icons")
			continue
		}
		if err := installNerdFont(f); err != nil {
			errf("%v", err)
			continue
		}
		infof("select %q in your terminal's font setting (restart it first)", f.label+" Nerd Font")
	}
	return nil
}
