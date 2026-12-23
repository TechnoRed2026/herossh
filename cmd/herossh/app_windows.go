//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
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
	_ = os.MkdirAll(data, 0o700)
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:      data,
		WindowOptions: webview2.WindowOptions{Title: "HeroSSH", Width: 1180, Height: 760, Center: true},
	})
	if w == nil {
		return errors.New("WebView2 runtime not found (install Microsoft Edge WebView2)")
	}
	defer w.Destroy()
	setWindowIcon(w.Window())
	url, stop, err := startApp(newAppAPI(), func() { w.Dispatch(func() { w.Terminate() }) })
	if err != nil {
		return err
	}
	defer stop()
	w.Navigate(url)
	w.Run()
	return nil
}
