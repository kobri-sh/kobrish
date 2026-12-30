package ui

import (
	"testing"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/system"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// TestTitleBar: the bar the app draws moves the window with its empty parts
// only, has working buttons, also over dialogs and the lock screen, and keeps
// menus below it in place.
func TestTitleBar(t *testing.T) {
	p := newPasteEnv(t)
	u := p.u
	click := func(x, y float32) {
		for _, k := range []pointer.Kind{pointer.Press, pointer.Release} {
			e := pointer.Event{Kind: k, Source: pointer.Mouse, Position: f32.Pt(x, y)}
			if k == pointer.Press {
				e.Buttons = pointer.ButtonPrimary
			}
			p.router.Queue(e)
			p.frames()
		}
	}
	moves := func(x, y float32) bool {
		a, ok := p.router.ActionAt(f32.Pt(x, y))
		return ok && a == system.ActionMove
	}
	w := float32(p.w)
	if u.title.h == 0 || moves(w/2, 20) {
		t.Fatal("no tabs with the system's title bar, or they move the window")
	}
	u.SetWindow(true, false)
	fakeSessions(u, 1, sFailed)
	p.frames()
	if moves(60, 25) || !moves(w/2, 20) || moves(w/2, titleH+100) {
		t.Errorf("moves the window: tab %v, beside the tabs %v, page %v", moves(60, 25), moves(w/2, 20), moves(w/2, titleH+100))
	}
	buttons := func(when string) {
		t.Helper()
		for i, want := range []system.Action{system.ActionClose, system.ActionMaximize, system.ActionMinimize} {
			x := w - 6 - 18 - 36*float32(i)
			if moves(x, 22) {
				t.Errorf("%s: button %d moves the window", when, i)
			}
			click(x, 22)
			if got := u.WindowAction(); got != want {
				t.Errorf("%s: button %d asks for %v, not %v", when, i, got, want)
			}
		}
		if u.WindowAction() != 0 {
			t.Error("asks twice")
		}
	}
	buttons("on a page")
	u.SetWindow(true, true)
	p.frames()
	click(w-60, 22)
	if a := u.WindowAction(); a != system.ActionUnmaximize {
		t.Errorf("a maximized window: %v", a)
	}
	u.SetWindow(true, false)

	u.confirm("?", "", "ok", false, func() {})
	p.frames()
	buttons("over a dialog")
	front := u.active
	if !moves(60, 25) { // so the press never gets to the tab
		t.Error("a tab works behind a dialog")
	}
	u.modal = nil
	u.serverMenu(front)
	p.frames()
	click(60, 25)
	if u.modal != nil {
		t.Error("a click on the tabs leaves the menu open")
	}
	click(300, 300)
	if u.pointerAt.Y != 300-titleH {
		t.Errorf("menus would open at %v", u.pointerAt)
	}
	u.modal = nil
	u.lock()
	p.frames()
	buttons("while locked")
	if u.title.h == 0 {
		t.Error("no title bar while locked")
	}
}

// TestOwnTitle: the setting gives the title bar back to the system.
func TestOwnTitle(t *testing.T) {
	p := newPasteEnv(t)
	u := p.u
	if u.OwnTitle() {
		t.Error("draws a title bar where the app can't")
	}
	u.plat.OwnTitle = true
	if !u.OwnTitle() {
		t.Error("no title bar of its own")
	}
	u.prefs.SysTitle = true
	u.savePrefs()
	if u.OwnTitle() || !store.LoadPrefs(u.plat.DataDir).SysTitle {
		t.Error("the setting isn't kept")
	}
}

// TestSearchPanel: Ctrl+Shift+K finds servers that aren't open and favorite
// folders too, and Enter opens them.
func TestSearchPanel(t *testing.T) {
	p := newPasteEnv(t)
	u, s := p.u, p.s
	u.data.PutHost(store.Host{ID: "far", Name: "Faraway", Addr: "10.9.9.9", Port: 1, User: "root"})
	u.data.ToggleBookmark(s.Host.ID, "/srv/www", "www")
	p.frames()
	p.press("K", key.ModShortcut|key.ModShift)
	sw := p.switcher()
	p.frames()
	var n [4]int
	secs := map[int]int{}
	u.data.Settings.SwitchFolds = map[string]bool{store.FoldOpen: false, store.FoldSaved: false, store.FoldFolders: false}
	for _, r := range sw.build(u, nil, &n) {
		if r.item() {
			secs[r.sec]++
		} else if r.title == "" {
			t.Error("a section without a title")
		}
	}
	if secs[secAll] != 1 || secs[secSaved] == 0 || secs[secPlaces] == 0 {
		t.Fatalf("sections %v", secs)
	}
	sw.field.Editor.SetText("srv/ww")
	p.frames()
	if sw.cur.sec != secPlaces {
		t.Fatalf("marked %+v", sw.cur)
	}
	sw.field.Editor.SetText("10.9.9")
	p.frames()
	p.press(key.NameReturn, 0)
	if u.modal != nil || u.active == nil || u.active.Host.ID != "far" {
		t.Fatal("Enter doesn't connect to the saved server")
	}
	for len(u.sessions) > 0 {
		u.sessions[0].close()
	}
	u.modal = nil
	u.navigateRoot(PageHome)
	p.frames()
	p.press("K", key.ModShortcut|key.ModShift)
	p.switcher() // also when nothing is open
	p.press(key.NameEscape, 0)
	p.press("F", key.ModShortcut)
	p.switcher() // the only search for servers on a desktop
}
