package ui

import (
	"testing"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

// TestPaneInUse: Ctrl+L and the search box work on the pane used last, not
// always on the server's.
func TestPaneInUse(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u := e.u
	frame := func() { e.frame(w, h); e.frame(w, h) }
	press := func(n key.Name, m key.Modifiers) {
		e.router.Queue(key.Event{Name: n, Modifiers: m, State: key.Press})
		e.router.Queue(key.Event{Name: n, Modifiers: m, State: key.Release})
		frame()
	}
	click := func(x, y float32) {
		e.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x, y)})
		frame()
		e.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(x, y)})
		frame()
	}
	// paths checks which path field is open.
	paths := func(when string, remote, local bool) {
		t.Helper()
		if s.Remote.pathEd.on != remote || u.local.pathEd.on != local {
			t.Fatalf("%s: path fields open: remote %v, local %v", when, s.Remote.pathEd.on, u.local.pathEd.on)
		}
	}
	u.navigateRoot(PageFiles)
	s.panes = bothPanes
	frame()
	// A place in the title row of each pane, found by what it selects.
	y, remoteX, localX := float32(-1), float32(130), float32(-1)
	for yy := float32(100); yy < 400 && y < 0; yy += 12 {
		for x := float32(w) - 40; x > 300; x -= 20 {
			e.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x, yy)})
			e.router.Queue(pointer.Event{Kind: pointer.Cancel, Source: pointer.Mouse, Position: f32.Pt(x, yy)})
			frame()
			if s.onLocal {
				y, localX = yy, x
				break
			}
		}
	}
	if y < 0 {
		t.Fatal("no press reached the local pane")
	}
	s.onLocal = false
	frame()

	press("L", key.ModShortcut)
	paths("at first", true, false)
	press(key.NameEscape, 0)
	paths("after Esc", false, false)

	click(localX, y)
	if !e.router.Source().Focused(&u.local.keys) {
		t.Error("the local pane did not get the keyboard, so a terminal would keep it")
	}
	press("L", key.ModShortcut)
	paths("after a click in the local pane", false, true)
	u.local.pathEd.field.Editor.SetText("typed")
	press("L", key.ModShortcut)
	paths("again, while typing", false, true)
	if ed := &u.local.pathEd.field.Editor; ed.Text() != "typed" || ed.SelectedText() != "typed" {
		t.Errorf("typed text %q, selected %q", ed.Text(), ed.SelectedText())
	}
	press(key.NameEscape, 0)

	u.shell.search.Editor.SetText("zzz")
	frame()
	if s.Remote.query != "" || u.local.query != "zzz" {
		t.Errorf("search: remote %q, local %q", s.Remote.query, u.local.query)
	}
	click(remoteX, y)
	if s.Remote.query != "zzz" || u.local.query != "" {
		t.Errorf("search after a click in the server's pane: remote %q, local %q", s.Remote.query, u.local.query)
	}
	u.shell.search.Editor.SetText("")
	frame()
	press("L", key.ModShortcut)
	paths("back in the server's pane", true, false)
	press(key.NameEscape, 0)

	// The field opened with its pencil counts as well.
	u.local.editPath()
	frame()
	press("L", key.ModShortcut)
	paths("typing in the local path", false, true)
	press(key.NameEscape, 0)

	// Elsewhere Ctrl+L has nothing to open.
	u.navigateRoot(PageTransfers)
	frame()
	press("L", key.ModShortcut)
	paths("on another page", false, false)
}
