package main

import (
	"math"
	"strings"
	"testing"
)

func TestFitHeight(t *testing.T) {
	for _, c := range []struct {
		in   string
		h    int
		want int
	}{{"a", 4, 4}, {"a\nb\nc", 2, 2}, {"a\nb", 2, 2}, {"", 3, 3}} {
		got := fitHeight(c.in, c.h)
		if n := strings.Count(got, "\n") + 1; n != c.want {
			t.Errorf("fitHeight(%q,%d) has %d lines, want %d", c.in, c.h, n, c.want)
		}
	}
}

func TestCascadeReveals(t *testing.T) {
	body := strings.Repeat("row\n", 19) + "row"
	if cascade(body, 12, 12, cBG, cDim) != body {
		t.Error("finished cascade must return the body untouched")
	}
	first := cascade(body, 0, 12, cBG, cDim)
	lines := strings.Split(first, "\n")
	if len(lines) != 20 {
		t.Fatalf("height changed: %d", len(lines))
	}
	if lines[19] != "" {
		t.Error("bottom row must still be hidden at the start")
	}
	last := cascade(body, 11, 12, cBG, cDim)
	if strings.Split(last, "\n")[19] == "" {
		t.Error("bottom row must be visible near the end")
	}
}

func TestApproachIsFrameRateIndependent(t *testing.T) {
	a := 0.0
	for i := 0; i < 60; i++ {
		a = approach(a, 1, 10, 1.0/60)
	}
	b := 0.0
	for i := 0; i < 20; i++ {
		b = approach(b, 1, 10, 1.0/20)
	}
	if math.Abs(a-b) > 1e-9 {
		t.Errorf("60fps %.6f vs 20fps %.6f", a, b)
	}
	if a < 0.99 {
		t.Errorf("should have nearly arrived after 1s, got %.3f", a)
	}
}

func TestTrail(t *testing.T) {
	var tr trail
	tr.note(0)
	if tr.active() {
		t.Fatal("no trail on first note")
	}
	tr.note(3)
	if tr.val(0) != 1 || !tr.active() {
		t.Fatal("row 0 should be fading")
	}
	tr.decay(1)
	if tr.active() {
		t.Fatal("trail should be gone after a second")
	}
}

func TestSpinnerCycles(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 80; i++ {
		seen[spinner(i)] = true
	}
	if len(seen) < 4 {
		t.Errorf("spinner shows %d distinct frames", len(seen))
	}
}

func TestTrailRiseGlidesIn(t *testing.T) {
	var tr trail
	tr.reset(0)
	if tr.grown() != 1 || tr.active() {
		t.Fatal("a fresh trail is settled")
	}
	tr.note(1) // cursor moves
	g0 := tr.grown()
	if g0 >= 0.5 || !tr.active() {
		t.Fatalf("new row must start faint: %v", g0)
	}
	tr.decay(0.05)
	g1 := tr.grown()
	if g1 <= g0 {
		t.Fatal("highlight must grow")
	}
	for i := 0; i < 20; i++ {
		tr.decay(0.05)
	}
	if tr.grown() < 0.999 || tr.active() {
		t.Fatalf("must settle: %v active=%v", tr.grown(), tr.active())
	}
}
