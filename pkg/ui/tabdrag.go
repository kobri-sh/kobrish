package ui

import (
	"image"
	"slices"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/op"
	"gioui.org/op/clip"
)

const tabTop = 7 // dp above the tabs, which still move the window

// tabDrag is moving a tab of the top bar to another place, as in a browser:
// it follows the pointer and the others make room at once.
type tabDrag struct {
	tag        int // around the tabs, which stays in place while they move
	id         pointer.ID
	down       bool
	moved      bool // far enough to be a drag, so its end is no click
	start, pos f32.Point
	s          *Session // the tab under way, also in the frame it is dropped in
	at         int      // from the tab's left edge to the pointer
	dropped    bool
}

func (d *tabDrag) stop() { *d = tabDrag{} }

func (d *tabDrag) events(gtx C, u *UI) {
	if d.dropped {
		d.stop()
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &d.tag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Press:
			d.stop()
			d.down = (e.Source == pointer.Touch || e.Buttons == pointer.ButtonPrimary) && e.Modifiers == 0
			d.id, d.start, d.pos = e.PointerID, e.Position, e.Position
		case pointer.Drag:
			d.pos = e.Position
		case pointer.Release:
			d.pos, d.dropped = e.Position, d.down
		case pointer.Cancel:
			d.stop()
		}
	}
	if m := d.pos.X - d.start.X; d.down && max(m, -m) >= float32(gtx.Dp(8)) {
		d.moved = true
	}
	if u.modal != nil || u.over != nil {
		d.stop()
	}
}

// tabRow draws the tabs, size each, and moves the one that is dragged.
func (u *UI) tabRow(gtx C, size image.Point, gap int) D {
	d, tabs, step := &u.tabs.drag, u.tabs.slots, size.X+gap
	all := image.Pt(len(tabs)*step, size.Y)
	left := func(i int) int { // of the tab at place i
		if u.th.RTL {
			i = len(tabs) - 1 - i
			return i*step + gap
		}
		return i * step
	}
	if d.moved && d.s == nil && len(tabs) > 1 {
		for i, s := range tabs {
			if x := int(d.start.X) - left(i); x >= 0 && x < size.X {
				d.s, d.at = s, x
				gtx.Execute(pointer.GrabCmd{Tag: &d.tag, ID: d.id})
			}
		}
	}
	x := 0 // of the dragged tab
	if d.s != nil {
		lo := min(left(0), left(len(tabs)-1))
		x = min(max(int(d.pos.X)-d.at, lo), lo+all.X-step)
		to := (x - lo + step/2) / step
		if u.th.RTL {
			to = len(tabs) - 1 - to
		}
		if from := slices.Index(tabs, d.s); from >= 0 && from != to {
			tabs = slices.Insert(slices.Delete(tabs, from, from+1), to, d.s)
			u.tabs.slots = tabs
		}
		if d.dropped {
			u.keepTabOrder()
		}
	}

	defer clip.Rect{Min: image.Pt(0, gtx.Dp(tabTop)), Max: all}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &d.tag)
	draw := func(s *Session, x int) {
		defer op.Offset(image.Pt(x, 0)).Push(gtx.Ops).Pop()
		u.serverTab(gtx, s, size)
	}
	moving := d.s != nil && !d.dropped
	for i, s := range tabs {
		if !moving || s != d.s {
			draw(s, left(i))
		}
	}
	if moving {
		draw(d.s, x)
	}
	if d.dropped { // d goes with the next frame
		gtx.Execute(op.InvalidateCmd{})
	}
	return D{Size: all}
}

// keepTabOrder puts the open servers in the order of their tabs, which is also
// the one they come back in. Servers without a tab stay where they are.
func (u *UI) keepTabOrder() {
	out := slices.Clone(u.sessions) // loops over the old list go on
	i := 0
	for k, s := range out {
		if i < len(u.tabs.slots) && slices.Contains(u.tabs.slots, s) {
			out[k] = u.tabs.slots[i]
			i++
		}
	}
	u.sessions = out
}
