//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const binName = "herossh.exe"

func localAppData() string {
	if b := os.Getenv("LOCALAPPDATA"); b != "" {
		return b
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "AppData", "Local")
}

func defaultInstallDir(bool) string { return filepath.Join(localAppData(), "Programs", "HeroSSH") }

func userFontDir() string { return filepath.Join(localAppData(), "Microsoft", "Windows", "Fonts") }

func systemFontDirs() []string {
	return []string{userFontDir(), filepath.Join(os.Getenv("WINDIR"), "Fonts")}
}

const fontsKey = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Fonts`

// registeredFontNames: the names Windows lists in the registry, e.g. "JetBrainsMono NF Regular (TrueType)".
func registeredFontNames() []string {
	var out []string
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		k, err := registry.OpenKey(root, fontsKey, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		n, _ := k.ReadValueNames(-1)
		k.Close()
		out = append(out, n...)
	}
	return out
}

var (
	u32dll           = syscall.NewLazyDLL("user32.dll")
	gdi32dll         = syscall.NewLazyDLL("gdi32.dll")
	pSendMsgTimeout  = u32dll.NewProc("SendMessageTimeoutW")
	pAddFontResource = gdi32dll.NewProc("AddFontResourceW")
)

const (
	hwndBroadcast = 0xFFFF
	wmSettingChg  = 0x001A
	wmFontChange  = 0x001D
)

func broadcast(msg uintptr, lparam uintptr) {
	var res uintptr
	_, _, _ = pSendMsgTimeout.Call(hwndBroadcast, msg, 0, lparam, 2 /*SMTO_ABORTIFHUNG*/, 3000, uintptr(unsafe.Pointer(&res)))
}

// registerFonts makes per-user fonts visible: registry entry (survives reboots) + AddFontResource
// (visible now, without logging out).
func registerFonts(files []string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, fontsKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	for _, f := range files {
		kind := "TrueType"
		if strings.EqualFold(filepath.Ext(f), ".otf") {
			kind = "OpenType"
		}
		base := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
		if err = k.SetStringValue(base+" ("+kind+")", f); err != nil {
			return err
		}
		if p, perr := syscall.UTF16PtrFromString(f); perr == nil {
			_, _, _ = pAddFontResource.Call(uintptr(unsafe.Pointer(p)))
		}
	}
	broadcast(wmFontChange, 0)
	return nil
}

// addToPath appends dir to the user PATH (registry, no 1024-char limit like setx).
func addToPath(dir string) (bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false, err
	}
	defer k.Close()
	cur, _, err := k.GetStringValue("Path")
	if err != nil && err != registry.ErrNotExist {
		return false, err
	}
	for _, p := range strings.Split(cur, ";") {
		if strings.EqualFold(strings.TrimRight(strings.TrimSpace(p), `\`), strings.TrimRight(dir, `\`)) {
			return false, nil
		}
	}
	nv := dir
	if t := strings.Trim(cur, "; "); t != "" {
		nv = t + ";" + dir
	}
	if err = k.SetExpandStringValue("Path", nv); err != nil {
		return false, err
	}
	env, _ := syscall.UTF16PtrFromString("Environment")
	broadcast(wmSettingChg, uintptr(unsafe.Pointer(env)))
	return true, nil
}
