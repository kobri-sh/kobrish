package ui

import (
	"fmt"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/kobri-sh/kobrish/pkg/store"
)

func (p *pasteEnv) tapAt(x, y float32) {
	for _, k := range []pointer.Kind{pointer.Press, pointer.Release} {
		p.router.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x, y)})
		p.frame(p.w, p.h)
	}
	p.frame(p.w, p.h)
}

// TestPickersMany: every list to choose from has a search once it is long, draws
// only what shows, and has what adds one beside Cancel.
func TestPickersMany(t *testing.T) {
	p, id := manyEnv(t)
	u := p.u
	for i := range 1000 {
		u.data.Categories = append(u.data.Categories, store.Category{ID: fmt.Sprint("c", i), Name: fmt.Sprint("team-", i)})
		u.data.Networks = append(u.data.Networks, store.Network{ID: fmt.Sprint("n", i), Name: fmt.Sprint("net-", i), Gates: []string{fmt.Sprint("h", i)}})
	}
	find := func(what, query string) {
		t.Helper()
		d, ok := u.modal.(*Dialog)
		if !ok || d.First == nil || d.Rows == nil {
			t.Fatalf("%s: no search: %T", what, u.modal)
		}
		p.frames()
		if n := len(d.Buttons); n != 2 && what != "tunnel" {
			t.Errorf("%s: %d buttons, want Cancel and what adds one", what, n)
		}
		if n := d.Rows.Position.Count; n < 1 || n > 4 {
			t.Errorf("%s: %d rows while folded", what, n)
		}
		d.First.Editor.SetText(query)
		p.frames()
		if n := d.Rows.Position.Count; n != 1 {
			t.Errorf("%s: %d found", what, n)
		}
	}
	u.pickCategory("server", "", func(string) {})
	find("categories", "team-777")
	u.pickCategory("server", "", func(string) {})
	find("no category", "General")
	u.pickHost("server", func(store.Host) {})
	find("servers", "server-777")
	u.savedFolders(p.s.Remote)
	find("folders", "dir-777")
	u.pickNet("server", "", "", func(string) {})
	find("networks", "net-777")

	// Unfolded it stays so the next time, and still draws only what shows.
	u.data.Settings.SwitchFolds = u.data.FoldIn(u.data.Settings.SwitchFolds, false, pickNetworks.fold)
	for range 2 {
		u.pickNet("server", "", "", func(string) {})
		d := u.modal.(*Dialog)
		p.frames()
		if n := d.Rows.Position.Count; n < 5 || n > 12 || d.Rows.Position.First != 0 {
			t.Errorf("%d rows unfolded, from %d", n, d.Rows.Position.First)
		}
	}
	u.pickNet("server", "n500", "", func(string) {})
	p.frames()
	if at := u.modal.(*Dialog).Rows.Position.First; at < 400 {
		t.Errorf("the current one isn't in view: %d", at)
	}

	// A click on the header folds and unfolds.
	u.pickCategory("server", "", func(string) {})
	d := u.modal.(*Dialog)
	p.frames()
	folded := d.Rows.Position.Count
	for y := float32(p.h) - 5; y > 0 && store.FoldedIn(u.data.Settings.SwitchFolds, pickCategories.fold) && u.modal == Modal(d); y -= 10 {
		p.tapAt(float32(p.w)/2-150, y) // beside the buttons
	}
	if u.modal != Modal(d) || d.Rows.Position.Count <= folded {
		t.Error("the header doesn't unfold")
	}

	// The tunnel comes back with its text, chosen or not.
	u.tunnelDialog(store.Tunnel{Kind: store.TunnelLocal, HostID: id})
	tun := u.modal.(*Dialog)
	p.frames()
	tun.First.Editor.SetText("mine")
	for _, choose := range []bool{false, true} {
		for y := float32(100); y < float32(p.h) && u.modal == Modal(tun); y += 15 {
			p.tapAt(float32(p.w)/2, y)
		}
		pick := u.modal.(*Dialog)
		if pick == tun {
			t.Fatal("no list of servers")
		}
		if choose {
			find("tunnel", "server-777")
			p.press(key.NameReturn, 0)
		} else {
			pick.press(u, 0)
		}
		p.frames()
		if u.modal != Modal(tun) || tun.First.Text() != "mine" {
			t.Fatalf("back at %T, %q", u.modal, tun.First.Text())
		}
	}
}

// TestPickerFoldsLikeHome: with every server in General the pages that choose
// servers have its header too, folded, as on the home page.
func TestPickerFoldsLikeHome(t *testing.T) {
	p, _ := manyEnv(t)
	u := p.u
	u.data.Categories = []store.Category{{ID: "empty", Name: "work"}}
	u.navigateRoot(PageRunMany)
	p.frames()
	hp := u.runScr.pick
	if hp.cats[""] == nil {
		t.Error("no header for General")
	}
	if len(hp.hosts) != 0 {
		t.Errorf("%d servers drawn while folded", len(hp.hosts))
	}
}

// TestPickerAdds: what adds one is a button, also with few to choose from, and
// what it opens stays.
func TestPickerAdds(t *testing.T) {
	p, _ := manyEnv(t)
	u := p.u
	u.pickNet("server", "", "", func(string) {})
	u.modal.(*Dialog).press(u, 1)
	if u.modal == nil {
		t.Error("New network opens nothing")
	}
	u.modal = nil
	u.pickHost("server", func(store.Host) { t.Error("chose a server") })
	u.modal.(*Dialog).press(u, 1)
	if p.frames(); u.modal != nil || u.page != PageHostEdit {
		t.Errorf("Add servers led to page %v, %T", u.page, u.modal)
	}
}

// TestTerminalsWithoutServer: the page looks like Files then: the bar at the
// bottom stays, and no list opens by itself.
func TestTerminalsWithoutServer(t *testing.T) {
	e, _, w, h := phoneEnv(t)
	u := e.u
	open := u.active
	u.sessions, u.active = nil, nil
	u.navigateRoot(PageHome)
	e.frame(w, h)
	u.shell.nav[2].Click()
	e.frame(w, h)
	e.frame(w, h)
	if u.page != PageTerminal || u.modal != nil || u.fullScreen() {
		t.Fatalf("page %v, modal %T, full screen %v", u.page, u.modal, u.fullScreen())
	}
	top, bottom := u.SystemBars()
	u.page = PageFiles
	if ft, fb := u.SystemBars(); ft != top || fb != bottom {
		t.Error("other colours than Files")
	}
	u.page = PageTerminal
	u.termScr.pick.Click()
	e.frame(w, h)
	if u.modal == nil {
		t.Error("the button doesn't list the servers")
	}
	u.modal = nil
	open.close()
}
