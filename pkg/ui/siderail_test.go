package ui

import (
	"github.com/kobri-sh/kobrish/pkg/i18n"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/widget"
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

// TestNoServerOpen: on a wide window the files page goes with the last server,
// and the bar at the side has no item for it.
func TestNoServerOpen(t *testing.T) {
	e, _, s, _ := criticalEnv(t, false)
	u := e.u
	u.navigateRoot(PageFiles)
	e.frame(1280, 800)
	for _, it := range u.railItems() {
		if it.act == nil && (it.page == PageFiles || it.page == PageTerminal) {
			t.Error("the tabs lead there already")
		}
	}
	if u.page != PageFiles {
		t.Fatal("not on the files page")
	}
	s.State = sFailed
	s.tabCls.Click()
	e.frame(1280, 800)
	e.frame(1280, 800)
	if len(u.sessions) != 0 || u.page != PageHome {
		t.Fatalf("%d servers, page %v", len(u.sessions), u.page)
	}
	// A narrow window has the files and the terminal on pages of their own.
	e.frame(900, 700)
	if n := len(u.railItems()); n != 9 {
		t.Errorf("%d items", n)
	}
}

// TestHomeFolders: the saved folders of a server under its card.
func TestHomeFolders(t *testing.T) {
	e, _, s, wait := criticalEnv(t, false)
	u := e.u
	dir := s.Remote.Path
	u.data.Bookmarks = nil
	u.data.ToggleBookmark("h1", dir, "x")
	u.data.ToggleBookmark("h1", dir+"/assets", "assets")
	u.navigateRoot(PageHome)
	e.frame(1280, 800)
	r := u.home.hostRow("h1")
	if len(r.folders) != 2 || u.data.FoldersOpen("h1") {
		t.Fatalf("%d folders, open %v", len(r.folders), u.data.FoldersOpen("h1"))
	}
	r.fold.Click()
	e.frame(1280, 800)
	e.frame(1280, 800)
	if !u.data.FoldersOpen("h1") || u.page != PageHome {
		t.Fatal("the button doesn't list them, or opened the server")
	}
	id := u.data.Bookmarks[1].ID
	r.folder(id).click.Click()
	wait("the folder", func() bool { return u.page == PageFiles && u.active == s && s.Remote.Path == dir+"/assets" })

	// While choosing servers a folder isn't opened.
	u.navigateRoot(PageHome)
	u.hostSel.set(true, "h1")
	e.frame(1280, 800)
	r.folder(id).click.Click()
	e.frame(1280, 800)
	e.frame(1280, 800)
	if u.page != PageHome {
		t.Error("opened while choosing")
	}
	u.hostSel.set(false, "h1")
	e.frame(1280, 800)

	// A right-click is about the folder, not the server.
	at := f32.Pt(0, 0)
	for y := float32(90); y < 400 && at.Y == 0; y += 8 {
		p := f32.Pt(500, y)
		e.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: p},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: p})
		e.frame(1280, 800)
		e.frame(1280, 800)
		if m, ok := u.modal.(*Menu); ok && len(m.Items) == 2 {
			at = p
			m.Items[1].Action()
		}
		u.modal = nil
	}
	if at.Y == 0 || len(u.data.Bookmarks) != 1 {
		t.Fatalf("at %v, %d left", at, len(u.data.Bookmarks))
	}

	// The × of a row takes it out, without opening it.
	r.folder(u.data.Bookmarks[0].ID).del.Click()
	e.frame(1280, 800)
	e.frame(1280, 800)
	if len(u.data.Bookmarks) != 0 || u.page != PageHome {
		t.Fatalf("×: %d left, page %v", len(u.data.Bookmarks), u.page)
	}
}

// TestHomeFoldersPhone: on a phone with Pro a line below the card lists them, and their
// menu (⋮, or holding one) opens, moves and removes; holding isn't choosing the server.
func TestHomeFoldersPhone(t *testing.T) {
	e, _, s, wait := criticalEnv(t, true)
	u := e.u
	const w, h = 360, 780
	dir := s.Remote.Path
	u.data.Bookmarks = nil
	for _, n := range []string{"", "/assets", "/public"} {
		u.data.ToggleBookmark("h1", dir+n, "x")
	}
	bought := false
	u.plat.ProState = func() ProState { return ProState{Bought: bought} }
	if u.homeFolders("h1") != nil {
		t.Error("shown without Pro")
	}
	bought = true
	u.navigateRoot(PageHome)
	e.frame(w, h)
	r := u.home.hostRow("h1")
	tapUntil := func(what string, ok func() bool) f32.Point {
		t.Helper()
		for y := float32(200); y < 700; y += 10 {
			p := f32.Pt(180, y)
			e.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, Position: p},
				pointer.Event{Kind: pointer.Release, Source: pointer.Touch, Position: p})
			e.frame(w, h)
			e.frame(w, h)
			if ok() {
				return p
			}
			if u.page != PageHome {
				u.navigateRoot(PageHome)
				e.frame(w, h)
			}
		}
		t.Fatal(what)
		return f32.Point{}
	}
	tapUntil("the line doesn't list them", func() bool { return u.data.FoldersOpen("h1") })
	if u.page != PageHome {
		t.Fatal("the line opened the server")
	}

	order := func() (out string) {
		for _, b := range u.data.Folders("h1") {
			out += strings.TrimPrefix(b.Path, dir) + ","
		}
		return out
	}
	menu := func() *Menu {
		t.Helper()
		m, ok := u.modal.(*Menu)
		u.modal = nil
		if !ok {
			t.Fatalf("no menu: %T", u.modal)
		}
		return m
	}
	press := func(m *Menu, key string) {
		t.Helper()
		for _, it := range m.Items {
			if it.Label == i18n.T(key) {
				it.Action()
				return
			}
		}
		t.Fatalf("no %s in the menu", key)
	}
	folder := func(n string) *folderRowW {
		for _, b := range u.data.Bookmarks {
			if b.Path == dir+n {
				return r.folder(b.ID)
			}
		}
		return nil
	}
	folder("/assets").del.Click()
	e.frame(w, h)
	m := menu()
	if len(m.Items) != 4 || len(u.data.Bookmarks) != 3 {
		t.Fatalf("%d entries, %d folders", len(m.Items), len(u.data.Bookmarks))
	}
	press(m, "cat.up")
	if order() != "/assets,,/public," {
		t.Errorf("moved up: %q", order())
	}
	e.frame(w, h)
	folder("/public").del.Click()
	e.frame(w, h)
	if m = menu(); len(m.Items) != 3 {
		t.Error("the last one can go down")
	}
	press(m, "fold.remove")
	if order() != "/assets,," {
		t.Errorf("removed: %q", order())
	}
	e.frame(w, h)

	// Holding one.
	p := tapUntil("no folder found", func() bool { return u.page == PageFiles && s.Remote.Path == dir+"/assets" || s.Remote.loading })
	wait("the folder", func() bool { return u.page == PageFiles && s.Remote.Path == dir+"/assets" && !s.Remote.loading })
	u.navigateRoot(PageHome)
	e.frame(w, h)
	e.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, Position: p})
	wait("the menu", func() bool { e.frame(w, h); return u.modal != nil })
	e.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, Position: p})
	e.frame(w, h)
	if u.selectingHosts() {
		t.Error("holding a folder chose the server")
	}
	if m = menu(); !strings.HasSuffix(m.Title, "assets") && !strings.Contains(m.Title, "assets") {
		t.Errorf("the menu of %q", m.Title)
	}
	e.frame(w, h)
	e.frame(w, h)
	if u.page != PageHome {
		t.Error("letting go opened it")
	}
	// Dragging a finger scrolls.
	r.drag = folderDrag{}
	e.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, Position: p},
		pointer.Event{Kind: pointer.Move, Source: pointer.Touch, Position: p.Add(f32.Pt(0, 60))},
		pointer.Event{Kind: pointer.Release, Source: pointer.Touch, Position: p.Add(f32.Pt(0, 60))})
	e.frame(w, h)
	if order() != "/assets,," {
		t.Error("a finger moved it")
	}
}

// TestSelectedThenFiltered: files that the search hides are no longer selected,
// and the buttons of an empty selection do nothing.
func TestSelectedThenFiltered(t *testing.T) {
	e, _, s, _ := criticalEnv(t, false)
	u, b := e.u, s.Remote
	u.navigateRoot(PageFiles)
	b.selectAll()
	b.setQuery("config")
	if es := b.selection(); len(es) != 1 || len(b.selected) != 1 {
		t.Fatalf("%d of %d selected", len(es), len(b.selected))
	}
	e.frame(1280, 800)
	b.setQuery("nothing has this name")
	if b.selecting() {
		t.Fatal("selected without being shown")
	}
	b.selected["/gone"] = true
	for _, c := range []*widget.Clickable{&b.delBtn, &b.dlBtn, &b.renBtn, &b.copyBtn, &b.cutBtn, &b.moreBtn} {
		c.Click()
		e.frame(1280, 800)
		e.frame(1280, 800)
		u.modal = nil
	}
}

// TestArrowToHome: beside the rail every page has an arrow that leads to Home,
// except Home.
func TestArrowToHome(t *testing.T) {
	e, u := openEnv(t)
	for _, w := range []int{1280, 800} {
		for page, bar := range map[Page]*appBarState{PageKeys: &u.keysScr.bar, PageTunnels: &u.tunScr.bar, PageGateways: &u.gwScr.bar,
			PageTransfers: &u.xferScr.bar, PageSettings: &u.setScr.bar, PageHostEdit: &u.hostEdit.bar} {
			u.navigateRoot(PageHome)
			if page == PageHostEdit {
				u.startNewHost()
			} else {
				u.navigateRoot(page)
			}
			e.frame(w, 800)
			bar.lead.Click()
			e.frame(w, 800)
			if u.page != PageHome || u.modal != nil {
				t.Errorf("%d wide: the arrow of page %d leads to %d", w, page, u.page)
			}
		}
	}
}

// TestFolderDrag: the saved folders of a server are put in order with the mouse.
func TestFolderDrag(t *testing.T) {
	e, _, _, _ := criticalEnv(t, false)
	u := e.u
	u.data.Bookmarks = nil
	for _, d := range []string{"/a", "/b", "/c"} {
		u.data.ToggleBookmark("h1", d, d[1:])
	}
	u.data.OpenFolders("h1", true)
	u.navigateRoot(PageHome)
	e.frame(1280, 800)
	e.frame(1280, 800)
	order := func() (out string) {
		for _, b := range u.data.Folders("h1") {
			out += b.Name
		}
		return
	}
	send := func(k pointer.Kind, y float32) {
		ev := pointer.Event{Kind: k, Source: pointer.Mouse, Position: f32.Pt(500, y)}
		if k != pointer.Release {
			ev.Buttons = pointer.ButtonPrimary
		}
		e.router.Queue(ev)
		e.frame(1280, 800)
	}
	// Find the first row.
	r, top := u.home.hostRow("h1"), float32(0)
	for y := float32(90); y < 500 && top == 0; y += 4 {
		send(pointer.Press, y)
		if r.drag.down {
			top = y
		}
		e.router.Queue(pointer.Event{Kind: pointer.Cancel})
		e.frame(1280, 800)
	}
	if top == 0 {
		t.Fatal("no rows")
	}
	top += 15
	drag := func(from, to float32) {
		send(pointer.Press, from)
		for i := float32(1); i <= 4; i++ {
			send(pointer.Move, from+(to-from)*i/4)
		}
		send(pointer.Release, to)
		e.frame(1280, 800)
		e.frame(1280, 800)
	}
	drag(top, top+200)
	if order() != "bca" || u.page != PageHome {
		t.Fatalf("first to the end: %s, page %v", order(), u.page)
	}
	drag(top+76, top+38)
	if order() != "bac" {
		t.Fatalf("last one up: %s", order())
	}
	drag(top, top+3) // hardly moved: a click
	if order() != "bac" || u.page != PageFiles {
		t.Errorf("a click: %s, page %v", order(), u.page)
	}
	u.data.ToggleBookmark("h1", "/d", "d")
	if order() != "bacd" {
		t.Errorf("a new one: %s", order())
	}
}
