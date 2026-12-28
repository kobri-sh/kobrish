package ui

import (
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// TestHiddenRail: the rail comes out when the pointer rests at the edge, and
// goes when it leaves or a page was chosen.
func TestHiddenRail(t *testing.T) {
	p := newPasteEnv(t)
	u := p.u
	for _, lang := range []string{"en", "ar"} {
		u.prefs.Language = lang
		u.applyPrefs()
		u.navigateRoot(PageHome)
		u.prefs.HideRail = false
		p.router.Queue(key.Event{Name: "B", Modifiers: key.ModShortcut | key.ModShift, State: key.Press})
		p.frames()
		if !u.prefs.HideRail || u.shell.peek.open {
			t.Fatal("the keys don't hide it")
		}
		to := func(x float32, b pointer.Buttons) {
			if lang == "ar" {
				x = float32(p.w) - x
			}
			k := pointer.Move
			p.router.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Position: f32.Pt(x, 300), Buttons: b})
			p.frames()
		}
		wait := func(d time.Duration) {
			time.Sleep(d)
			p.frames()
		}
		open := func(what string, want bool) {
			t.Helper()
			if u.shell.peek.open != want {
				t.Fatalf("%s, %s: open %v", lang, what, !want)
			}
		}
		to(2, 0)
		to(400, 0)
		wait(railShowAfter + 30*time.Millisecond)
		open("passed over", false)
		to(2, 0)
		open("at once", false)
		wait(railShowAfter + 30*time.Millisecond)
		open("at the edge", true)
		to(50, 0)
		wait(railHideAfter + 30*time.Millisecond)
		open("inside", true)
		to(400, 0)
		to(50, 0)
		wait(railHideAfter + 30*time.Millisecond)
		open("came back", true)
		to(400, 0)
		wait(railHideAfter + 30*time.Millisecond)
		open("left", false)

		to(2, 0)
		wait(railShowAfter + 30*time.Millisecond)
		u.shell.nav[len(u.railItems())-1].Click() // Add Server
		p.frames()
		open("clicked", false)
		if u.page != PageHostEdit {
			t.Error("the click went nowhere")
		}
		to(400, 0)
	}
}

// TestConnectPage: without an open server the files page lists the saved ones,
// and typing part of a name and Enter connects.
func TestConnectPage(t *testing.T) {
	e, srv, s, wait := criticalEnv(t, false)
	u := e.u
	u.data.PutHost(store.Host{Name: "billing", Addr: srv.Addr, Port: srv.Port, User: srv.User, Password: srv.Password, Auth: store.AuthPassword})
	s.State = sFailed
	u.askClose(s)
	u.navigateRoot(PageFiles)
	wait("list", func() bool { return u.files.connect != nil })
	// Back from another page, and after a window over it, typing goes to its search again.
	u.navigateRoot(PageSettings)
	e.frame(1280, 800)
	u.navigateRoot(PageFiles)
	focused := func() bool {
		return u.files.connect != nil && e.router.Source().Focused(&u.files.connect.field.Editor)
	}
	wait("keyboard", focused)
	u.openSwitcher(swAll)
	wait("other list", func() bool { return !focused() })
	u.closeModal()
	wait("keyboard after the list", focused)
	sw := u.files.connect
	sw.field.Editor.SetText("bill")
	wait("found", func() bool { return sw.cur.id != "" && sw.query == "bill" })
	e.router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	wait("connected", func() bool {
		if d, ok := u.modal.(*Dialog); ok {
			d.press(u, 1) // the server's key
		}
		return u.active != nil && u.active.connected() && u.active.Host.Name == "billing"
	})
	e.frame(1280, 800)
	if u.files.connect != nil || u.page != PageFiles {
		t.Error("the list is kept, or another page shown")
	}
}

// TestTabCategory: an open server can be put into a category from its tab.
func TestTabCategory(t *testing.T) {
	e, _, s, _ := criticalEnv(t, true)
	u := e.u
	has := func() bool {
		for _, it := range u.serverItems(s) {
			if it.Icon == Icon(icLabel) {
				it.Action()
				return true
			}
		}
		return false
	}
	c := u.data.AddCategory("Clients")
	if !has() {
		t.Fatal("not in the menu")
	}
	for _, it := range u.modal.(*Menu).Items {
		if it.Label == "Clients" {
			it.Action()
		}
	}
	if h, _ := u.data.Host(s.Host.ID); h.Category != c.ID {
		t.Error("not moved")
	}
	u.plat.ProState = func() ProState { return ProState{} }
	if has() {
		t.Error("offered without Pro")
	}
}
