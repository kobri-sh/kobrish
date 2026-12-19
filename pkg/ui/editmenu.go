package ui

import (
	"image"
	"io"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
)

// longPress is how long a finger rests on something to open its menu.
const longPress = 500 * time.Millisecond

// editMenu gives a text editor the usual Cut/Copy/Paste menu: with the right
// mouse button, or by holding a finger on it.
type editMenu struct {
	tag   bool
	down  bool // a finger is on it
	since time.Time
	at    f32.Point
	moved bool
	size  image.Point // last drawn
	// skip is a button's width at the end, where a tap isn't for the text.
	skip unit.Dp
}

// Layout draws w, which contains ed, and opens the menu when asked for. A
// tap beside the text, on the field's padding, goes to the text too.
// masked means ed shows a hidden password, which can't be copied.
func (m *editMenu) Layout(gtx C, th *Theme, ed *widget.Editor, masked bool, w layout.Widget) D {
	open := false
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &m.tag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Press:
			open = open || e.Buttons.Contain(pointer.ButtonSecondary)
			m.down = e.Source == pointer.Touch
			m.since, m.at, m.moved = gtx.Now, e.Position, !e.Buttons.Contain(pointer.ButtonPrimary) && e.Source == pointer.Mouse
		case pointer.Drag:
			if d := e.Position.Sub(m.at); d.X*d.X+d.Y*d.Y > float32(gtx.Dp(10)*gtx.Dp(10)) {
				m.down, m.moved = false, true
			}
		case pointer.Release:
			m.down = false
			if !m.moved && !m.onButton(gtx, th) {
				m.focus(gtx, ed)
			}
		default:
			m.down = false
		}
	}
	if m.down {
		if wait := longPress - gtx.Now.Sub(m.since); wait > 0 {
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(wait)})
		} else {
			m.down, m.moved, open = false, true, true
		}
	}
	if open && th.editMenu != nil {
		gtx.Execute(key.FocusCmd{Tag: ed})
		th.editMenu(ed, masked)
	}

	rec := op.Record(gtx.Ops)
	dims := w(gtx)
	call := rec.Stop()
	m.size = dims.Size
	defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &m.tag)
	call.Add(gtx.Ops)
	return dims
}

// onButton reports whether the last press was on the button at the end.
func (m *editMenu) onButton(gtx C, th *Theme) bool {
	w := float32(gtx.Dp(m.skip))
	if th.RTL {
		return m.at.X < w
	}
	return m.at.X >= float32(m.size.X)-w
}

func (m *editMenu) focus(gtx C, ed *widget.Editor) {
	if !gtx.Focused(ed) {
		if a, b := ed.Selection(); ed.SingleLine && a == 0 && b == 0 {
			ed.SetCaret(ed.Len(), ed.Len())
		}
		gtx.Execute(key.FocusCmd{Tag: ed})
	}
	gtx.Execute(key.SoftKeyboardCmd{Show: true})
}

// openEditMenu shows the menu of a text editor above everything, also above
// the dialog that the editor may be in.
func (u *UI) openEditMenu(ed *widget.Editor, masked bool) {
	// Lifting the finger that opened the menu moves the caret, so each
	// action goes back to the selection of this moment.
	from, to := ed.Selection()
	p := &popupMenu{keepFocus: true, width: 210}
	run := func(f func(gtx C)) func() {
		return func() {
			u.overDo = func(gtx C) {
				ed.SetCaret(from, to)
				f(gtx)
				gtx.Execute(key.FocusCmd{Tag: ed})
			}
		}
	}
	copySel := func(gtx C) {
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(ed.SelectedText()))})
	}
	noCopy := from == to || masked
	p.add("action.cut", "Ctrl+X", run(func(gtx C) { copySel(gtx); ed.Delete(1) })).Disabled = noCopy || ed.ReadOnly
	p.add("action.copy", "Ctrl+C", run(copySel)).Disabled = noCopy
	p.add("term.paste", "Ctrl+V", run(func(gtx C) { gtx.Execute(clipboard.ReadCmd{Tag: ed}) })).Disabled = ed.ReadOnly
	p.sep()
	p.add("term.selectall", "Ctrl+A", run(func(gtx C) {
		ed.SetCaret(ed.Len(), 0)
		if u.mobile() && !masked {
			u.openEditMenu(ed, masked) // now with Cut and Copy
			u.over.at = p.at
		}
	})).Disabled = ed.Len() == 0
	u.over = p
	u.plat.Invalidate()
}

// layoutOver draws the open editor menu; a tap elsewhere closes it.
func (u *UI) layoutOver(gtx C) {
	if f := u.overDo; f != nil {
		u.overDo = nil
		f(gtx)
	}
	p := u.over
	if p == nil {
		return
	}
	area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, p)
	area.Pop()
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: p, Kinds: pointer.Press | pointer.Scroll,
			ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20}})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok && e.Kind == pointer.Press {
			u.over = nil
			gtx.Execute(op.InvalidateCmd{})
			return
		}
	}
	p.Layout(gtx, u)
	if u.over != p {
		gtx.Execute(op.InvalidateCmd{}) // it is still in this frame
	}
}
