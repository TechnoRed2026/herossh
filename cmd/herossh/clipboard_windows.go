//go:build windows

package main

import (
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

// Native clipboard access. navigator.clipboard in WebView2 can pop a permission prompt or just fail,
// which made right-click paste and Ctrl+Shift+V flaky; the Win32 clipboard always works.
var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	pOpenClipboard    = user32.NewProc("OpenClipboard")
	pCloseClipboard   = user32.NewProc("CloseClipboard")
	pEmptyClipboard   = user32.NewProc("EmptyClipboard")
	pGetClipboardData = user32.NewProc("GetClipboardData")
	pSetClipboardData = user32.NewProc("SetClipboardData")
	pGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	pGlobalLock       = kernel32.NewProc("GlobalLock")
	pGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	pGlobalFree       = kernel32.NewProc("GlobalFree")
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
)

// ptr turns an address returned by GlobalLock into a pointer (vet dislikes the direct conversion).
func ptr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

func openClipboard() bool {
	for i := 0; i < 10; i++ { // another program may hold it for a moment
		if r, _, _ := pOpenClipboard.Call(0); r != 0 {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// clipGet returns the clipboard text ("" when there is none).
func clipGet() string {
	if !openClipboard() {
		return ""
	}
	defer pCloseClipboard.Call()
	h, _, _ := pGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return ""
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		return ""
	}
	defer pGlobalUnlock.Call(h)
	var u []uint16
	for i := uintptr(0); ; i += 2 { // NUL-terminated UTF-16
		c := *(*uint16)(unsafe.Add(ptr(p), i))
		if c == 0 {
			break
		}
		u = append(u, c)
		if len(u) > 64<<20 {
			break
		}
	}
	return string(utf16.Decode(u))
}

// clipSet puts text on the clipboard.
func clipSet(s string) bool {
	s = strings.ReplaceAll(s, "\x00", "")
	u := utf16.Encode([]rune(s))
	u = append(u, 0)
	size := uintptr(len(u) * 2)
	h, _, _ := pGlobalAlloc.Call(gmemMoveable, size)
	if h == 0 {
		return false
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		pGlobalFree.Call(h)
		return false
	}
	copy(unsafe.Slice((*uint16)(ptr(p)), len(u)), u)
	pGlobalUnlock.Call(h)
	if !openClipboard() {
		pGlobalFree.Call(h)
		return false
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()
	if r, _, _ := pSetClipboardData.Call(cfUnicodeText, h); r == 0 {
		pGlobalFree.Call(h)
		return false
	}
	return true // the system owns the memory now
}
