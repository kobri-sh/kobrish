package window

import (
	"image"

	"gioui.org/app"
	"gioui.org/unit"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// placement remembers the size of the desktop window and whether it was
// maximized. It is written once, when the window closes. Where the window
// stands is up to the system (Wayland doesn't even tell).
type placement struct {
	dir       string
	was       store.Prefs // as at the start
	now       image.Point // size in dp when not maximized
	before    image.Point // and the one before that
	max       bool
	maximize  bool // still to be done
	frameSize image.Point
}

const (
	usualW, usualH = 1280, 820
	leastW, leastH = 360, 560 // as in cmd/kobrish
	mostSide       = 16000
)

func newPlacement(dir string) *placement {
	p := &placement{dir: dir, was: store.LoadPrefs(dir)}
	p.now = image.Pt(p.was.WinW, p.was.WinH)
	if p.now.X < leastW || p.now.Y < leastH || p.now.X > mostSide || p.now.Y > mostSide {
		p.now = image.Point{}
	}
	p.maximize = p.was.WinMax
	return p
}

// size is what the window starts with, also a maximized one: it goes back to it.
func (p *placement) size() (w, h unit.Dp) {
	if p.now == (image.Point{}) {
		return usualW, usualH
	}
	return unit.Dp(p.now.X), unit.Dp(p.now.Y)
}

// maximizeNow reports, once, that the window must be maximized. Ask after the
// first frame: a window manager on X11 doesn't listen before it shows the
// window, and with the first options Gio would leave out the smallest size.
func (p *placement) maximizeNow() bool {
	m := p.maximize
	p.maximize = false
	return m
}

// config notes the window's mode.
func (p *placement) config(m app.WindowMode) {
	switch m {
	case app.Maximized:
		p.max = true
	case app.Windowed:
		p.now, p.max = p.windowed(), false
		p.note() // the size may have come before the mode here too
	}
}

func (p *placement) frame(px image.Point, m unit.Metric) {
	if m.PxPerDp <= 0 {
		return
	}
	p.frameSize = image.Pt(int(m.PxToDp(px.X)+.5), int(m.PxToDp(px.Y)+.5))
	p.note()
}

// windowed is the size when not maximized. X11 may tell the size before the
// mode: then the maximized size was taken for it, and it is the one before.
func (p *placement) windowed() image.Point {
	if p.max && p.frameSize == p.now && p.before != (image.Point{}) {
		return p.before
	}
	return p.now
}

func (p *placement) note() {
	if s := p.frameSize; !p.max && s != p.now && s != (image.Point{}) {
		p.before, p.now = p.now, s
	}
}

func (p *placement) save() {
	n := p.was
	size := p.windowed()
	n.WinW, n.WinH, n.WinMax = size.X, size.Y, p.max
	if size == image.Pt(usualW, usualH) {
		n.WinW, n.WinH = 0, 0
	}
	if n.WinW == p.was.WinW && n.WinH == p.was.WinH && n.WinMax == p.was.WinMax {
		return
	}
	if !store.Exists(p.dir) {
		return // not set up yet, or just reset: nothing is left behind
	}
	store.SavePrefs(p.dir, p.was, n)
}
