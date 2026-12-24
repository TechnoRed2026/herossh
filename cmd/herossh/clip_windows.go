//go:build windows

package main

import "os/exec"

func readClipboard() (string, bool) { return clipGet(), true }

func writeClipboard(s string) bool { return clipSet(s) }

func openURL(u string) error {
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
}
