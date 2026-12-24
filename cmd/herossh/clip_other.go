//go:build !windows

package main

import "os/exec"

// The browser does the clipboard itself outside Windows.
func readClipboard() (string, bool) { return "", false }

func writeClipboard(string) bool { return false }

func openURL(u string) error {
	opener := "xdg-open"
	if _, err := exec.LookPath(opener); err != nil {
		opener = "open" // macOS
	}
	cmd := exec.Command(opener, u)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
