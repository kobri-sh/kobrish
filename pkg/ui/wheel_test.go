package ui

import (
	"testing"

	"gioui.org/f32"
	"gioui.org/io/pointer"
)

// TestMouseWheelScrolls: the wheel reaches the lists under the pointer.
func TestMouseWheelScrolls(t *testing.T) {
	e, _, w, h := desktopEnv(t)
	u := e.u
	wheel := func(x, y int) {
		for i := 0; i < 5; i++ {
			e.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(float32(x), float32(y)), Scroll: f32.Pt(0, 30)})
			e.frame(w, h)
		}
	}
	u.navigateRoot(PageSettings)
	e.frame(w, h)
	e.frame(w, h)
	wheel(w/2, h/2)
	if p := u.setScr.list.Position; p.First == 0 && p.Offset == 0 {
		t.Error("the settings page doesn't scroll")
	}
}
