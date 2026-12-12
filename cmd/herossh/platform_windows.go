//go:build windows

package main

import (
	"encoding/base64"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	osIcon        = "win"
	agentName     = "Windows OpenSSH agent"
	agentHint     = "ssh-agent not running (Start-Service ssh-agent)"
	secretBackend = "Windows DPAPI"
	puttyDesc     = `registry · HKCU\Software\SimonTatham\PuTTY\Sessions`
)

func dialAgent() (net.Conn, error) { return winio.DialPipe(`\\.\pipe\openssh-ssh-agent`, nil) }

// ───────────── DPAPI (secrets bound to the current Windows user) ─────────────

const secretPrefix = "dpapi:"

var dpapiEntropy = []byte("HeroSSH-v1")

func blob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func takeBlob(out windows.DataBlob) []byte {
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	res := make([]byte, out.Size)
	copy(res, unsafe.Slice(out.Data, out.Size))
	return res
}

func encryptSecret(plain string) string {
	if plain == "" {
		return ""
	}
	var out windows.DataBlob
	if err := windows.CryptProtectData(blob([]byte(plain)), nil, blob(dpapiEntropy), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return ""
	}
	return secretPrefix + base64.StdEncoding.EncodeToString(takeBlob(out))
}

func decryptSecret(enc string) string {
	if strings.HasPrefix(enc, "aesgcm:") { // encrypted on Linux → not portable
		return ""
	}
	if !strings.HasPrefix(enc, secretPrefix) {
		return enc
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, secretPrefix))
	if err != nil || len(raw) == 0 {
		return ""
	}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(blob(raw), nil, blob(dpapiEntropy), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return ""
	}
	return string(takeBlob(out))
}

// ───────────── console (UTF-8 + VT / truecolor) ─────────────

var (
	k32             = windows.NewLazySystemDLL("kernel32.dll")
	procSetOutputCP = k32.NewProc("SetConsoleOutputCP")
	procSetInputCP  = k32.NewProc("SetConsoleCP")
)

func setUTF8Console() {
	_, _, _ = procSetOutputCP.Call(65001)
	_, _, _ = procSetInputCP.Call(65001)
}

func enableVT() func() {
	h := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		return func() {}
	}
	_ = windows.SetConsoleMode(h, mode|windows.ENABLE_PROCESSED_OUTPUT|
		windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING|windows.DISABLE_NEWLINE_AUTO_RETURN)
	return func() { _ = windows.SetConsoleMode(h, mode) }
}

// enableVTPlain: colours, but "\n" returns to column 0 like in any ordinary command. enableVT turns the
// automatic return off for the TUI, which made line-by-line output (update, install, font) stair-step.
func enableVTPlain() func() {
	h := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		return func() {}
	}
	_ = windows.SetConsoleMode(h, (mode|windows.ENABLE_PROCESSED_OUTPUT|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)&^windows.DISABLE_NEWLINE_AUTO_RETURN)
	return func() { _ = windows.SetConsoleMode(h, mode) }
}

// openWindow launches this exe in a brand-new console window for the session.
func openWindow(name string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	name = strings.ReplaceAll(name, `"`, ``)
	// own GUI window (WebView2 + xterm.js); no console window at all
	cmd := exec.Command(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
		CmdLine:       `"` + exe + `" --gui "` + name + `"`,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// ───────────── system proxy (WinINet) ─────────────

func systemProxy() proxySpec {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return proxySpec{}
	}
	defer k.Close()
	if en, _, err := k.GetIntegerValue("ProxyEnable"); err != nil || en == 0 {
		return proxySpec{}
	}
	srv, _, err := k.GetStringValue("ProxyServer")
	if err != nil {
		return proxySpec{}
	}
	typ, addr := "http", strings.TrimSpace(srv)
	if strings.Contains(addr, "=") { // "http=h:p;https=h:p;socks=h:p"
		m := map[string]string{}
		for _, part := range strings.Split(addr, ";") {
			if kv := strings.SplitN(part, "=", 2); len(kv) == 2 {
				m[strings.ToLower(strings.TrimSpace(kv[0]))] = strings.TrimSpace(kv[1])
			}
		}
		switch {
		case m["socks"] != "":
			typ, addr = "socks5", m["socks"]
		case m["https"] != "":
			addr = m["https"]
		case m["http"] != "":
			addr = m["http"]
		default:
			return proxySpec{}
		}
	}
	return parseProxyURL(addr, typ)
}

// ───────────── PuTTY (registry) ─────────────

func importPuTTY(_ string) ([]Session, error) {
	root, err := registry.OpenKey(registry.CURRENT_USER, `Software\SimonTatham\PuTTY\Sessions`,
		registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		return nil, errNoPuTTY
	}
	defer root.Close()
	names, err := root.ReadSubKeyNames(-1)
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, raw := range names {
		k, err := registry.OpenKey(root, raw, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		str := func(n string) string { v, _, _ := k.GetStringValue(n); return strings.TrimSpace(v) }
		num := func(n string) int {
			v, _, err := k.GetIntegerValue(n)
			if err != nil {
				return 0
			}
			return int(v)
		}
		if s, ok := puttySession(raw, str, num); ok {
			out = append(out, s)
		}
		k.Close()
	}
	return out, nil
}

// installedFonts lists monospace-looking font families from the registry.
func installedFonts() []string {
	seen := map[string]bool{}
	var out []string
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		k, err := registry.OpenKey(root, `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Fonts`, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		names, _ := k.ReadValueNames(-1)
		k.Close()
		for _, n := range names {
			n = strings.TrimSpace(n)
			if i := strings.LastIndex(n, " ("); i > 0 {
				n = n[:i]
			}
			for _, suf := range []string{" Regular", " Bold Italic", " Bold", " Italic", " Light", " SemiBold", " Medium", " Thin", " ExtraLight", " ExtraBold", " Retina", " Oblique"} {
				n = strings.TrimSuffix(n, suf)
			}
			l := strings.ToLower(n)
			ok := false
			for _, w := range []string{"mono", "nerd", " nf", "code", "consol", "courier", "hack", "fira", "cascadia", "terminal", "iosevka", "meslo", "ubuntu", "source", "dejavu sans m", "lucida console"} {
				if strings.Contains(l, w) {
					ok = true
				}
			}
			if ok && !seen[l] {
				seen[l] = true
				out = append(out, n)
			}
		}
	}
	return out
}

// listDrives: the logical drives (C:\, D:\ ...) shown as "This PC" above a drive root.
func listDrives() []FileEntry {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	var out []FileEntry
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) != 0 {
			out = append(out, FileEntry{Name: string(rune('A'+i)) + `:\`, Dir: true})
		}
	}
	return out
}

// hasDrives: this OS has a "This PC" level above the file system roots.
const hasDrives = true
