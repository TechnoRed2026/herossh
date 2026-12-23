//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

// runApp serves the graphical manager and opens it in the web browser.
func runApp() error {
	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGTERM)
	waitForOldWindow()
	url, stop, err := startApp(newAppAPI(), func() { done <- os.Interrupt })
	if err != nil {
		return err
	}
	defer stop()
	fmt.Printf("HeroSSH is running. If the browser does not open, go to:\n\n  %s\n\nPress Ctrl+C here (or Quit in the page) to stop.\n", url)
	if os.Getenv("HEROSSH_NO_BROWSER") == "" {
		opener := "xdg-open"
		if _, err := exec.LookPath(opener); err != nil {
			opener = "open" // macOS
		}
		cmd := exec.Command(opener, url)
		if cmd.Start() == nil {
			go func() { _ = cmd.Wait() }()
		}
	}
	<-done
	return nil
}
