package main

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"
)

type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *lockedBuf) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

func TestSpinClearsItsLine(t *testing.T) {
	var b lockedBuf
	stop := spin(&b, "connecting to x")
	time.Sleep(200 * time.Millisecond)
	stop()
	stop() // safe twice
	out := b.String()
	if !strings.Contains(out, "connecting to x") || strings.Count(out, "\r") < 3 {
		t.Fatalf("no animation frames: %q", out)
	}
	if !strings.HasSuffix(out, "\r\x1b[2K\x1b[?25h") {
		t.Fatalf("line not cleared / cursor not restored: %q", out)
	}
	n := len(out)
	time.Sleep(150 * time.Millisecond)
	if len(b.String()) != n {
		t.Fatal("spinner kept writing after stop")
	}
}
