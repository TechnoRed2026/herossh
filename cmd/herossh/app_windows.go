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
	waitForOldWindow()
	width, height, full := windowSize()
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:      data,
		WindowOptions: webview2.WindowOptions{Title: "HeroSSH", Width: width, Height: height, Center: true},
	})
	if w == nil {
		return errors.New("WebView2 runtime not found (install Microsoft Edge WebView2)")
	}
	defer w.Destroy()
	if full {
		_, _, _ = windows.NewLazySystemDLL("user32.dll").NewProc("ShowWindow").Call(uintptr(w.Window()), 3) // SW_MAXIMIZE
	}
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

// windowSize tells Windows that this program draws at the screen's real resolution, then picks a
// size for the display scaling in use. Without the first step Windows stretches the window and the
// page inside is scaled a second time, which leaves everything squeezed. full asks for a
// maximized window because the screen is too small for the usual size.
func windowSize() (width, height uint, full bool) {
	user32 := windows.NewLazySystemDLL("user32.dll")
	if p := user32.NewProc("SetProcessDpiAwarenessContext"); p.Find() == nil {
		_, _, _ = p.Call(^uintptr(3)) // -4: per monitor, version 2
	}
	dpi := uintptr(96)
	if p := user32.NewProc("GetDpiForSystem"); p.Find() == nil {
		if v, _, _ := p.Call(); v >= 96 {
			dpi = v
		}
	}
	width, height = uint(1420*dpi/96), uint(900*dpi/96)
	var area struct{ left, top, right, bottom int32 }
	ok, _, _ := user32.NewProc("SystemParametersInfoW").Call(0x30, 0, uintptr(unsafe.Pointer(&area)), 0) // SPI_GETWORKAREA
	if ok != 0 {
		w, h := uint(area.right-area.left), uint(area.bottom-area.top)
		if width >= w || height >= h {
			width, height, full = min(width, w), min(height, h), true
		}
	}
	return width, height, full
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
