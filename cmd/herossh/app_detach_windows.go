//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// detach keeps a helper program from opening a console window.
func detach(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} } // CREATE_NO_WINDOW
