// SPDX-License-Identifier: Unlicense OR MIT

//go:build (linux && !android) || freebsd || openbsd

package app

// kobrish: what X11 and Wayland share for windows that draw their own title bar.

import (
	"image"
	"time"
)

const (
	edgeWidth  = 4  // dp from the border where the window can be resized
	edgeCorner = 12 // dp from a corner where both sides are
)

// doubleClick is the longest time between the two presses.
const doubleClick = 400 * time.Millisecond

// titleGesture follows the button on the title bar the app draws.
type titleGesture struct {
	held bool // pressed on the title bar, not dragged yet
	at   image.Point
	last time.Duration // when it was pressed, 0 = not
	edge int           // the edge under the pointer (X11)
}

// press notes a press at p and reports whether it was the second of two.
func (g *titleGesture) press(p image.Point, t time.Duration, slop int) bool {
	double := g.last != 0 && t-g.last < doubleClick && near(p, g.at, slop)
	g.at, g.last, g.held = p, t, !double
	if double {
		g.last = 0
	}
	return double
}

// dragged reports whether p is far enough from the press to be a drag.
func (g *titleGesture) dragged(p image.Point, slop int) bool {
	return !near(p, g.at, slop)
}

func near(a, b image.Point, slop int) bool {
	d := a.Sub(b)
	return d.X <= slop && d.X >= -slop && d.Y <= slop && d.Y >= -slop
}

// edgeAt is the edge of a window of the given size at p: 0 is the top left
// corner, and on clockwise to 7, the left side; -1 is none.
func edgeAt(p, size image.Point, border, corner int) int {
	n, s := p.Y < border, p.Y >= size.Y-border
	l, r := p.X < border, p.X >= size.X-border
	if !n && !s && !l && !r {
		return -1
	}
	n, s = p.Y < corner, p.Y >= size.Y-corner
	l, r = p.X < corner, p.X >= size.X-corner
	switch {
	case n && l:
		return 0
	case n && r:
		return 2
	case s && r:
		return 4
	case s && l:
		return 6
	case n:
		return 1
	case r:
		return 3
	case s:
		return 5
	}
	return 7
}
