//go:build windows

package main

import "os/exec"

func readClipboard() (string, bool) { return clipGet(), true }

func openURL(u string) error {
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
}
