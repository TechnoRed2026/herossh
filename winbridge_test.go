package main

import "testing"

func TestTap(t *testing.T) {
	var m modeTap
	got := string(m.process([]byte("a\x1b[?1000h\x1b[?25lb\x1b[?1")))
	got += string(m.process([]byte("006;2004hz\x1b")))
	got += string(m.process([]byte("[?1000lq")))
	want := "a\x1b[?1000h\x1b]7777;h;1000\x07\x1b[?25lb\x1b[?1006;2004h\x1b]7777;h;1006;2004\x07z\x1b[?1000l\x1b]7777;l;1000\x07q"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if s := string(untapInput([]byte("\x1d[<0;5;5Mx\x1d[Mabc"))); s != "\x1b[<0;5;5Mx\x1b[Mabc" {
		t.Fatalf("untap %q", s)
	}
}
