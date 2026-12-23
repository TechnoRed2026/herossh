//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const appChildEnv = "HEROSSH_GUI_CHILD"

// runApp opens the graphical manager in its own window. The program first starts itself
// again without a console, so no black window stays behind it.
func runApp() error {
	if os.Getenv(appChildEnv) == "" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		cmd := exec.Command(exe, "gui")
		cmd.Env = append(os.Environ(), appChildEnv+"=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW
		return cmd.Start()
	}
	err := appWindow()
	if err != nil { // there is no console to print to
		text, _ := windows.UTF16PtrFromString(err.Error())
		title, _ := windows.UTF16PtrFromString("HeroSSH")
		_, _ = windows.MessageBox(0, text, title, windows.MB_ICONERROR)
	}
	return err
}

func appWindow() error {
	data := filepath.Join(dataDir(), "webview-app")
	// a covered window must keep reading its terminals
	if os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS") == "" {
		os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS",
			"--disable-background-timer-throttling --disable-renderer-backgrounding --disable-backgrounding-occluded-windows")
	}
	_ = os.MkdirAll(data, 0o700)
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:      data,
		WindowOptions: webview2.WindowOptions{Title: "HeroSSH", Width: 1320, Height: 820, Center: true},
	})
	if w == nil {
		return errors.New("WebView2 runtime not found (install Microsoft Edge WebView2)")
	}
	defer w.Destroy()
	setWindowIcon(w.Window())
	setTitleBar(w.Window(), LoadSettings().AppMode)
	url, stop, err := startApp(newAppAPI(), func() { w.Dispatch(func() { w.Terminate() }) })
	if err != nil {
		return err
	}
	defer stop()
	w.Navigate(url)
	w.Run()
	return nil
}

// setTitleBar makes the window's title bar dark or light like the page under it.
func setTitleBar(hwnd unsafe.Pointer, mode string) {
	dark := int32(1)
	if mode == "light" {
		dark = 0
	} else if mode == "system" {
		if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE); err == nil {
			if v, _, err := k.GetIntegerValue("AppsUseLightTheme"); err == nil && v == 1 {
				dark = 0
			}
			k.Close()
		}
	}
	set := windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	if set.Find() == nil { // 20 = DWMWA_USE_IMMERSIVE_DARK_MODE (Windows 10 2004 and newer)
		_, _, _ = set.Call(uintptr(hwnd), 20, uintptr(unsafe.Pointer(&dark)), unsafe.Sizeof(dark))
	}
}
