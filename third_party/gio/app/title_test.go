// SPDX-License-Identifier: Unlicense OR MIT

//go:build (linux && !android) || freebsd || openbsd

package app

import (
	"image"
	"testing"
	"time"
)

func TestEdgeAt(t *testing.T) {
	size := image.Pt(800, 600)
	for _, c := range []struct{ x, y, want int }{
		{0, 0, 0}, {10, 1, 0}, {400, 0, 1}, {799, 0, 2}, {799, 9, 2}, {799, 300, 3}, {799, 599, 4},
		{400, 599, 5}, {0, 599, 6}, {0, 300, 7}, {400, 300, -1}, {4, 4, -1}, {795, 595, -1},
	} {
		if got := edgeAt(image.Pt(c.x, c.y), size, 4, 12); got != c.want {
			t.Errorf("edge at %d,%d is %d, not %d", c.x, c.y, got, c.want)
		}
	}
}

func TestTitleDoubleClick(t *testing.T) {
	var g titleGesture
	ms := time.Millisecond
	p := image.Pt(100, 10)
	if g.press(p, 1000*ms, 4) || !g.held {
		t.Error("the first press isn't held")
	}
	if g.dragged(p.Add(image.Pt(3, 0)), 4) || !g.dragged(p.Add(image.Pt(5, 0)), 4) {
		t.Error("a drag starts at the wrong distance")
	}
	if !g.press(p, 1200*ms, 4) || g.held {
		t.Error("the second press isn't a double click")
	}
	if g.press(p, 1300*ms, 4) {
		t.Error("the third press is a double click too")
	}
	if g.press(p.Add(image.Pt(50, 0)), 1400*ms, 4) || g.press(p, 3000*ms, 4) {
		t.Error("presses far apart are a double click")
	}
}
