package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"golang.org/x/term"
)

// Small console helpers shared by `herossh update`, `install` and `font`.

func head(title string) {
	fmt.Printf("\n  %s██%s %s\n  %s───────────────────────────────%s\n", aPink, aRst, title, aDim, aRst)
}

func stepf(tag, color, format string, a ...any) {
	fmt.Printf("  %s%s%s %s\n", color, tag, aRst, fmt.Sprintf(format, a...))
}
func infof(format string, a ...any) { stepf("[*]", aPink, format, a...) }
func okf(format string, a ...any)   { stepf("[+]", aGreen, format, a...) }
func warnf(format string, a ...any) { stepf("[!]", aYel, format, a...) }
func errf(format string, a ...any)  { stepf("[x]", aRed, format, a...) }
func sameFmt(format string, a ...any) {
	stepf("[=]", aDim, format, a...)
}

func interactive() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

// askYN asks a yes/no question; without a keyboard (piped input) it answers def.
func askYN(q string, def bool) bool {
	if !interactive() {
		return def
	}
	hint := "[y/N]"
	if def {
		hint = "[Y/n]"
	}
	fmt.Printf("  %s[?]%s %s %s: ", aCyan, aRst, q, hint)
	l, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(l)) {
	case "y", "yes":
		return true
	case "n", "no":
		return false
	}
	return def
}

// runIn runs a command and returns its trimmed combined output. git never waits for a password.
func runIn(dir string, env []string, name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	c.Dir = dir
	c.Env = append(os.Environ(), append([]string{"GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat"}, env...)...)
	out, err := c.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func tail(s string, n int) string {
	l := strings.Split(strings.TrimRight(s, "\r\n"), "\n")
	if len(l) > n {
		l = l[len(l)-n:]
	}
	return strings.Join(l, "\n")
}

func took(t time.Time) string {
	d := time.Since(t).Round(100 * time.Millisecond)
	return d.String()
}
