package ui

import (
	"image"
	"image/color"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

// paneDrag is dragging files with the mouse from one file pane into the other,
// which copies them there. A pane never drops into itself: a drag by mistake
// shouldn't move anything.
type paneDrag struct {
	tag        int // around both panes; not empty, so that it has an address of its own
	down, on   bool
	start, pos f32.Point // in the area of both
	from       *Browser
	es         []sftpx.Entry
}

func (d *paneDrag) stop() { *d = paneDrag{pos: d.pos} }

// dragPanes draws the two panes with w and lets files be dragged between them.
func (u *UI) dragPanes(gtx C, remote, local *Browser, w layout.Widget) D {
	d := &u.drag
	drop := false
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
			d.down = e.Source == pointer.Mouse && e.Buttons == pointer.ButtonPrimary && e.Modifiers == 0
			d.start, d.pos = e.Position, e.Position
		case pointer.Drag:
			d.pos = e.Position
		case pointer.Release:
			d.pos = e.Position
			drop = d.on
			if !drop {
				d.stop()
			}
		case pointer.Cancel:
			d.stop()
		}
	}
	size := gtx.Constraints.Max
	at := func(p f32.Point) *Browser {
		if p.X < 0 || p.Y < 0 || p.X >= float32(size.X) || p.Y >= float32(size.Y) {
			return nil
		}
		if (p.X < float32(size.X)/2) != u.th.RTL {
			return remote
		}
		return local
	}
	usable := u.modal == nil && u.over == nil && !u.mobile() && remote.sess.connected()
	switch {
	case !usable:
		d.stop()
	case d.on && at(d.start) != d.from: // another server came to the front
		d.stop()
	case drop:
		if to := at(d.pos); to != nil && to != d.from && to.Path != "" {
			to.pasteFrom(&fileClip{from: d.from, dir: d.from.Path, es: d.es})
		}
		d.stop()
	case d.down && !d.on:
		if m := d.pos.Sub(d.start); max(m.X, -m.X, m.Y, -m.Y) < float32(gtx.Dp(8)) {
			break
		}
		from := at(d.start)
		for _, e := range from.view {
			if r := from.rows[e.Path]; r != nil && r.click.Pressed() {
				d.on, d.from, d.es = true, from, []sftpx.Entry{e}
				if from.selected[e.Path] {
					d.es = from.selection()
				}
				break
			}
		}
	}
	m := op.Record(gtx.Ops)
	dims := w(gtx)
	call := m.Stop()
	defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &d.tag)
	call.Add(gtx.Ops)
	if d.on {
		u.drawDrag(gtx, size, at(d.pos))
	}
	return dims
}

func (u *UI) drawDrag(gtx C, size image.Point, to *Browser) {
	th, d := u.th, &u.drag
	m := op.Record(gtx.Ops)
	if to != nil && to != d.from {
		w := (size.X - gtx.Dp(12)) / 2
		r := image.Rect(0, 0, w, size.Y)
		if (to.sess == nil) != th.RTL {
			r = r.Add(image.Pt(size.X-w, 0))
		}
		fillRRect(gtx, r, gtx.Dp(12), withAlpha(th.P.Primary, 0x18))
		strokeRRect(gtx, r.Inset(gtx.Dp(1)), gtx.Dp(12), float32(gtx.Dp(2)), th.P.Primary)
	}
	op.Offset(d.pos.Round().Add(image.Pt(gtx.Dp(12), gtx.Dp(12)))).Add(gtx.Ops)
	gtx.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(260), gtx.Dp(60))}
	label := i18n.Plural("xfer.items", len(d.es))
	if len(d.es) == 1 {
		label = i18n.Keep(d.es[0].Name)
	}
	box(gtx, 8, th.P.Text, color.NRGBA{}, func(gtx C) D {
		return layout.UniformInset(8).Layout(gtx, func(gtx C) D { return th.Text(gtx, 13, label, th.P.Surface, true) })
	})
	op.Defer(gtx.Ops, m.Stop())
}
