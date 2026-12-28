package ui

import (
	"image"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
)

// The rail can hide (Prefs.HideRail, desktop), as the dock of Ubuntu does: it
// comes out over the page when the pointer rests at the edge of the window,
// and goes when the pointer leaves it.

const (
	railShowAfter = 120 * time.Millisecond // passing over the edge isn't enough
	railHideAfter = 300 * time.Millisecond

	railEdgeW unit.Dp = 8 // wider than the edge that resizes the window
)

type railPeek struct {
	open   bool
	due    time.Time // when it opens or closes, zero = it stays as it is
	edge   int       // tags
	inside int
}

func (u *UI) railHidden() bool { return u.prefs.HideRail && !u.mobile() }

// toggleRail hides the rail, or keeps it on the screen again.
func (u *UI) toggleRail() {
	u.prefs.HideRail = !u.prefs.HideRail
	u.shell.peek = railPeek{}
	u.savePrefs()
}

// besideRail lays out page with the rail beside it, or over it while it hides.
func (u *UI) besideRail(gtx C, page layout.Widget) D {
	th := u.th
	items := u.railItems()
	if !u.railHidden() {
		return th.Row(gtx, layout.Start,
			rigid(func(gtx C) D { return u.layoutRail(gtx, items, true) }),
			rigid(func(gtx C) D {
				gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
				return vdivider(gtx, th)
			}),
			flexed(1, page),
		)
	}
	size := gtx.Constraints.Max
	gtx.Constraints.Min = size
	page(gtx)
	gtx.Constraints.Min = image.Point{}

	p := &u.shell.peek
	was := p.open
	p.events(gtx)
	if !p.due.IsZero() {
		if gtx.Now.Before(p.due) {
			gtx.Execute(op.InvalidateCmd{At: p.due})
		} else {
			p.open, p.due = !p.open, time.Time{}
		}
	}
	if u.modal != nil || u.locked {
		p.open, p.due = false, time.Time{}
	}
	if p.open != was {
		gtx.Execute(op.InvalidateCmd{})
	}
	at := func(w int) image.Rectangle {
		if th.RTL {
			return image.Rect(size.X-w, 0, size.X, size.Y)
		}
		return image.Rect(0, 0, w, size.Y)
	}
	if !p.open {
		if u.modal != nil {
			return D{Size: size}
		}
		defer pointer.PassOp{}.Push(gtx.Ops).Pop()
		defer clip.Rect(at(gtx.Dp(railEdgeW))).Push(gtx.Ops).Pop()
		event.Op(gtx.Ops, &p.edge)
		return D{Size: size}
	}
	u.shell.railHit = false
	m := op.Record(gtx.Ops)
	d := u.layoutRail(gtx, items, true)
	rail := m.Stop()
	if u.shell.railHit {
		u.shell.railHit = false
		p.open, p.due = false, time.Time{}
	}
	r, line := at(d.Size.X), max(1, gtx.Dp(1))
	edge := image.Rect(r.Max.X, 0, r.Max.X+line, size.Y)
	if th.RTL {
		edge = image.Rect(r.Min.X-line, 0, r.Min.X, size.Y)
	}
	fill(gtx, edge, th.P.Border)
	defer clip.Rect(r).Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &p.inside)
	defer op.Offset(r.Min).Push(gtx.Ops).Pop()
	rail.Add(gtx.Ops)
	return D{Size: size}
}

// events follows the pointer: due is set when it comes to the edge or leaves
// the rail, and taken back when it turns round.
func (p *railPeek) events(gtx C) {
	for {
		ev, ok := gtx.Event(
			pointer.Filter{Target: &p.edge, Kinds: pointer.Enter | pointer.Move | pointer.Leave | pointer.Cancel},
			pointer.Filter{Target: &p.inside, Kinds: pointer.Enter | pointer.Move | pointer.Leave | pointer.Cancel})
		if !ok {
			return
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		away := e.Kind == pointer.Leave || e.Kind == pointer.Cancel
		switch {
		case away != p.open:
			p.due = time.Time{}
		case !p.due.IsZero() || e.Buttons != 0: // text being selected, a file being dragged
		case p.open:
			p.due = gtx.Now.Add(railHideAfter)
		default:
			p.due = gtx.Now.Add(railShowAfter)
		}
	}
}
