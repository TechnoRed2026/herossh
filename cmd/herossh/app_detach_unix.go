//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// detach keeps a helper program away from any terminal, so nothing can wait there for typing.
func detach(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
