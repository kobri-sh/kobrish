package ui

import (
	"slices"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/io/system"

	"github.com/kobri-sh/kobrish/pkg/i18n"
)

// TestDragTabs: a tab goes where it is dragged, in both directions of
// writing, without opening it or its menu, and the order is kept.
func TestDragTabs(t *testing.T) {
	p := newPasteEnv(t)
	u, a := p.u, p.s
	u.SetWindow(true, false)
	f := fakeSessions(u, 3, sFailed)
	b, c, d := f[0], f[1], f[2]
	p.frames()
	send := func(k pointer.Kind, x float32) {
		e := pointer.Event{Kind: k, Source: pointer.Mouse, Position: f32.Pt(x, 25)}
		if k != pointer.Release {
			e.Buttons = pointer.ButtonPrimary
		}
		if k == pointer.Drag {
			e.Kind = pointer.Move
		}
		p.router.Queue(e)
	}
	at := func(i int) float32 { // the middle of the name of tab i
		x := float32(i*(tabMaxW+4) + 60)
		if u.th.RTL {
			return float32(p.w) - x
		}
		return x
	}
	drag := func(from, to int) {
		send(pointer.Press, at(from))
		p.frames()
		for i := range 5 {
			send(pointer.Drag, at(from)+(at(to)-at(from))*float32(i+1)/5)
			p.frame(p.w, p.h)
		}
		send(pointer.Release, at(to))
		p.frames()
	}
	check := func(what string, want ...*Session) {
		t.Helper()
		if !slices.Equal(u.tabs.slots, want) || !slices.Equal(u.sessions, want) {
			t.Errorf("%s: wrong order", what)
		}
		if u.active != a || u.modal != nil || u.tabs.drag.s != nil {
			t.Errorf("%s: active %s, modal %T, dragging %v", what, u.active.Host.Title(), u.modal, u.tabs.drag.s != nil)
		}
	}
	drag(0, 2)
	check("first to third", b, c, a, d)
	drag(3, 0)
	check("last to first", d, b, c, a)
	if o := u.openState(); o.Servers[0].Host != d.Host.ID || o.Servers[3].Host != a.Host.ID {
		t.Error("the order isn't what the next start gets")
	}
	drag(1, 9) // past the end
	check("past the end", d, c, a, b)
	send(pointer.Press, at(2)) // all in one frame
	send(pointer.Drag, at(0))
	send(pointer.Release, at(0))
	p.frames()
	check("quickly", a, d, c, b)

	u.prefs.Language = i18n.Arabic
	u.savePrefs()
	p.frames()
	if !u.th.RTL {
		t.Fatal("not in Arabic")
	}
	drag(0, 1)
	check("in Arabic", d, a, c, b)

	// A tab that closes while it is dragged is let go.
	send(pointer.Press, at(3))
	p.frames()
	send(pointer.Drag, at(1))
	p.frames()
	if u.tabs.drag.s != b {
		t.Fatal("not dragging")
	}
	b.close()
	p.frames()
	if u.tabs.drag.s != nil {
		t.Error("holds on to a closed server")
	}
	send(pointer.Release, at(1))
	p.frames()
	check("closed", d, a, c)

	send(pointer.Press, at(2))
	send(pointer.Release, at(2)+2)
	p.frames()
	if u.active != c {
		t.Error("a click no longer switches")
	}
	if act, ok := p.router.ActionAt(f32.Pt(300, 25)); !ok || act != system.ActionMove {
		t.Error("the empty part no longer moves the window")
	}
}

// TestKeepTabOrder: servers without a tab keep their place.
func TestKeepTabOrder(t *testing.T) {
	p := newPasteEnv(t)
	u, a := p.u, p.s
	f := fakeSessions(u, 3, sFailed)
	u.tabs.slots = []*Session{f[2], a}
	u.keepTabOrder()
	if !slices.Equal(u.sessions, []*Session{f[2], f[0], f[1], a}) {
		t.Error("wrong order")
	}
}
