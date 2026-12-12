package main

import (
	"math"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Small animation toolkit for the manager: easing, spinner, cursor trail, screen transitions.

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;:?]*[ -/]*[@-~]")

func stripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

func clamp01(t float64) float64 { return math.Min(math.Max(t, 0), 1) }

// easeOut: fast start, soft landing.
func easeOut(t float64) float64 {
	t = clamp01(t)
	return 1 - (1-t)*(1-t)*(1-t)
}

// approach moves cur toward target with exponential smoothing; rate is per second. Frame-rate
// independent: the same motion at 60 fps and at 25 fps.
func approach(cur, target, rate, dt float64) float64 {
	return cur + (target-cur)*(1-math.Exp(-rate*dt))
}

var (
	spinBraille = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	spinASCII   = []string{"|", "/", "-", `\`}
)

// spinner: one frame of a busy indicator (frame = animation frame counter).
func spinner(frame int) string {
	if useIcons {
		return spinBraille[(frame/4)%len(spinBraille)]
	}
	return spinASCII[(frame/6)%len(spinASCII)]
}

// trail makes a selection highlight fade out behind the cursor instead of snapping.
type trail struct {
	v    map[int]float64
	last int
	init bool
	rise float64 // 0..1: how far the highlight has grown into the row the cursor just entered
}

// note records the cursor position; the row it just left starts to fade.
func (t *trail) note(cur int) {
	if !t.init {
		t.init, t.last, t.rise = true, cur, 1
		return
	}
	if cur != t.last {
		if t.v == nil {
			t.v = map[int]float64{}
		}
		t.v[t.last] = 1
		t.last = cur
		t.rise = 0
	}
}

func (t *trail) reset(cur int) { t.v, t.last, t.init, t.rise = nil, cur, true, 1 }

// grown: the selection highlight's strength on the current row (eases in, so it glides instead of snapping).
func (t *trail) grown() float64 {
	if !t.init {
		return 1
	}
	return 0.35 + 0.65*easeOut(t.rise)
}

func (t *trail) decay(dt float64) {
	if t.rise < 1 {
		t.rise = math.Min(1, t.rise+dt/0.16)
	}
	for k, v := range t.v {
		if v -= dt / 0.24; v <= 0 {
			delete(t.v, k)
		} else {
			t.v[k] = v
		}
	}
}

func (t *trail) val(i int) float64 { return t.v[i] }
func (t *trail) active() bool      { return len(t.v) > 0 || t.rise < 1 }

// cascade reveals a screen top-down: rows below the front are blank, the few rows at the front are
// shown as a dim, colourless ghost that firms up as the front passes.
func cascade(body string, age, total int, from, to string) string {
	if age >= total {
		return body
	}
	lines := strings.Split(body, "\n")
	const soft = 5.0
	front := easeOut(float64(age+1)/float64(total)) * (float64(len(lines)) + soft)
	for i, ln := range lines {
		d := front - float64(i)
		switch {
		case d <= 0:
			lines[i] = ""
		case d < soft:
			lines[i] = lipgloss.NewStyle().Foreground(lipgloss.Color(mixHex(from, to, 0.85*d/soft))).Render(stripANSI(ln))
		}
	}
	return strings.Join(lines, "\n")
}

// fitHeight makes s exactly h lines tall (pads with blank lines, or cuts).
func fitHeight(s string, h int) string {
	n := strings.Count(s, "\n") + 1
	switch {
	case n < h:
		return s + strings.Repeat("\n", h-n)
	case n > h:
		lines := strings.Split(s, "\n")
		return strings.Join(lines[:h], "\n")
	}
	return s
}
