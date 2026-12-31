package ui

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// phoneEnv is desktopEnv on a phone's screen.
func phoneEnv(t *testing.T) (*shotEnv, *Session, int, int) {
	e, s, _, _ := desktopEnv(t)
	w, h := int(400*e.scale), int(800*e.scale)
	e.settle(w, h, 200*time.Millisecond, nil)
	return e, s, w, h
}

func settled(e *shotEnv, w, h int, d time.Duration, cond func() bool) bool {
	ok := false
	e.settle(w, h, d, func() bool { ok = cond(); return ok })
	return ok
}

// TestPhoneTerminals: the button under the files opens one terminal and then
// leads back to it, as does the bottom bar.
func TestPhoneTerminals(t *testing.T) {
	e, s, w, h := phoneEnv(t)
	u := e.u
	fs := &u.files
	s.showShell("/")
	s.showShell("/") // impatient
	if !settled(e, w, h, 5*time.Second, func() bool { return u.page == PageTerminal }) {
		t.Fatal("no terminal")
	}
	u.goBack()
	e.frame(w, h)
	s.Remote.open("/")
	for _, again := range []func(){fs.termPill.Click, u.shell.nav[2].Click} {
		again()
		e.settle(w, h, 300*time.Millisecond, nil)
		if u.page != PageTerminal || len(s.Terms) != 1 || s.opening != 0 {
			t.Fatalf("page %v, %d terminals; want the one already open", u.page, len(s.Terms))
		}
		u.goBack()
		e.frame(w, h)
		if u.page != PageFiles {
			t.Fatalf("back led to page %v", u.page)
		}
	}
	// A tab in this folder is preferred to the one used last.
	for n, dir := range []string{"/usr", ""} {
		s.openTerminal(dir, false)
		if !settled(e, w, h, 5*time.Second, func() bool { return len(s.Terms) == n+2 }) {
			t.Fatal("no more terminals")
		}
	}
	s.ActiveTerm = 2
	s.showShell("/usr")
	if s.ActiveTerm != 1 {
		t.Errorf("went to tab %d, want the one in the folder", s.ActiveTerm)
	}
}

// TestPhoneLocal: the switch above the files shows the device's own, which can
// be copied both ways; without access there is a way to ask for it.
func TestPhoneLocal(t *testing.T) {
	e, s, _, _ := deviceEnv(t, true)
	u, w, h := e.u, int(400*e.scale), int(800*e.scale)
	e.settle(w, h, 200*time.Millisecond, nil)
	from, to := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(from, "mine.txt"), []byte("x"), 0o644)
	u.local.open(from)
	s.Remote.open(to)
	e.settle(w, h, 300*time.Millisecond, nil)

	u.files.panes[1].Click()
	e.frame(w, h)
	e.frame(w, h)
	if u.currentBrowser() != u.local || len(u.local.view) != 1 {
		t.Fatal("Local isn't shown")
	}
	u.local.toggle(u.local.view[0].Path)
	e.frame(w, h)
	u.local.dlBtn.Click()
	e.frame(w, h)
	if !settled(e, w, h, 5*time.Second, func() bool { _, err := os.Stat(filepath.Join(to, "mine.txt")); return err == nil }) {
		t.Fatal("not uploaded")
	}
	u.files.panes[0].Click()
	e.frame(w, h)
	if u.currentBrowser() != s.Remote {
		t.Fatal("Server isn't shown")
	}

	asked, allowed := false, false
	u.plat.StorageAccess = func() bool { return allowed }
	u.plat.AskStorage = func() { asked = true }
	u.CheckSystem()
	if !settled(e, w, h, 2*time.Second, func() bool { return u.noStorage }) {
		t.Fatal("missing access not noticed")
	}
	u.files.panes[1].Click()
	e.frame(w, h)
	u.files.allow.Click()
	e.frame(w, h)
	if !asked {
		t.Error("access was not asked for")
	}
	allowed = true
	u.CheckSystem()
	if !settled(e, w, h, 2*time.Second, func() bool { return !u.noStorage && u.local.Path != from }) {
		t.Error("the files don't appear after access is given")
	}
}

// TestListShrinksWhileDrawn: a click handled inside the list may shorten what
// it shows (the filter tabs crashed the app that way).
func TestListShrinksWhileDrawn(t *testing.T) {
	e, s, w, h := phoneEnv(t)
	b := s.Remote
	if len(b.view) < 2 {
		t.Fatal("the test needs a few files")
	}
	shrink := func(gtx C) D { b.setQuery("no such file"); return D{} }
	gtx := layout.Context{Ops: new(op.Ops), Now: time.Now(), Source: e.router.Source(),
		Metric: unit.Metric{PxPerDp: e.scale, PxPerSp: e.scale}, Constraints: layout.Exact(image.Pt(w, h))}
	e.u.browserList(gtx, b, shrink)
	if len(b.view) != 0 {
		t.Fatal("the list didn't shrink")
	}
}

// TestEditUnreachable: a server that refuses the connection can be edited from
// where the failure is shown, and connects with the new settings in place.
func TestEditUnreachable(t *testing.T) {
	e, good, w, h := phoneEnv(t)
	u := e.u
	bad, _ := u.data.Host("h1")
	bad.ID, bad.Name, bad.Port = "bad", "wrong-port", 1
	u.data.PutHost(bad)
	u.page = PageHome
	s := u.connect(bad, nil)
	if !settled(e, w, h, 5*time.Second, func() bool { return s.State == sFailed }) {
		t.Fatal("port 1 answered")
	}
	fail := func() {
		if u.page != PageHostEdit || u.hostEdit.id != "bad" {
			t.Fatalf("page %v, editing %q", u.page, u.hostEdit.id)
		}
		u.goBack()
		e.frame(w, h)
	}
	if out := os.Getenv("SHOTS"); out != "" {
		e.out = out
		e.shoot("failed-home", 400, 800)
	}
	u.termScr.edit.Click()
	u.navigate(PageTerminal)
	e.frame(w, h)
	fail()
	u.navigateRoot(PageFiles)
	e.frame(w, h)
	if os.Getenv("SHOTS") != "" {
		e.shoot("failed-files", 400, 800)
		u.page = PageTerminal
		e.shoot("failed-term", 400, 800)
		u.page = PageFiles
	}
	u.files.edit.Click()
	e.frame(w, h)

	u.hostEdit.port.Editor.SetText(itoa(good.Host.Port))
	e.frame(w, h)
	u.hostEdit.saveConnect.Click()
	e.frame(w, h)
	if !settled(e, w, h, 5*time.Second, func() bool { return s.connected() && s.Remote != nil }) {
		t.Fatalf("not connected: %v %q", s.State, s.Err)
	}
	if len(u.sessions) != 2 || u.active != s || u.page != PageFiles {
		t.Errorf("%d sessions, page %v; want the failed one reused", len(u.sessions), u.page)
	}
}

// TestEditWhileConnecting: saving new settings replaces an attempt under way,
// whose late answer must not count.
func TestEditWhileConnecting(t *testing.T) {
	e, good, w, h := phoneEnv(t)
	u := e.u
	bad, _ := u.data.Host("h1")
	bad.ID, bad.Port = "bad", 1
	u.data.PutHost(bad)
	s := u.connect(bad, nil)
	bad.Port = good.Host.Port
	u.data.PutHost(bad)
	if u.connect(bad, nil) != s {
		t.Fatal("a second session")
	}
	if !settled(e, w, h, 5*time.Second, func() bool { return s.connected() && s.Remote != nil }) {
		t.Fatalf("not connected: %v %q", s.State, s.Err)
	}
}

// TestShotSelectionBar renders a selection and the server form at several
// sizes.
func TestShotSelectionBar(t *testing.T) {
	out := os.Getenv("SHOTS")
	if out == "" {
		t.Skip("set SHOTS")
	}
	for _, lang := range []string{"en", "ar"} {
		e, _ := newShotEnv(t, out, lang, "light", 2.25)
		u := e.u
		v, err := store.Open(u.plat.DataDir, "correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		u.unlocked(v)
		host, _ := u.data.Host("h1")
		s := u.connect(host, nil)
		u.navigate(PageFiles)
		e.settle(900, 1800, 5*time.Second, func() bool { return s.Remote != nil && len(s.Remote.view) > 0 })
		s.Remote.toggle(s.Remote.view[0].Path)
		for _, w := range []int{320, 400} {
			e.shoot("select-"+lang+"-"+itoa(w), w, 800)
		}
		s.Remote.selectAll()
		e.shoot("select-all-"+lang, 400, 800)
		e.shoot("select-land-"+lang, 800, 360)
		e.shoot("select-tab-"+lang, 800, 700)
		u.editHost(host)
		for _, w := range []int{320, 400} {
			e.shoot("edit-"+lang+"-"+itoa(w), w, 800)
		}
		u.goBack()
		e.scale = 1
		u.plat.Mobile = false
		e.shoot("desk-all-"+lang, 1440, 800)
		s.Remote.selected = map[string]bool{s.Remote.view[2].Path: true}
		e.shoot("desk-narrow-"+lang, 1100, 800)
		u.shell.dockOpen = false
		e.shoot("desk-wide-"+lang, 1440, 800)
		e.shoot("desk-low-"+lang, 1440, 420)
		s.Remote.selected = map[string]bool{}
		e.shoot("desk-none-"+lang, 1440, 800)
		u.editHost(host)
		e.shoot("desk-edit-"+lang, 1440, 800)
		u.Shutdown()
	}
}

// TestSelectionButtons: the bar at the bottom acts on the selection and takes
// the place of the tabs; desktop panes have the same buttons.
func TestSelectionButtons(t *testing.T) {
	e, s, w, h := phoneEnv(t)
	u := e.u
	for _, size := range []image.Point{{X: w, Y: h}, {X: 1280, Y: 820}, {X: 1280, Y: 420}} {
		b := s.Remote
		b.selected = map[string]bool{b.view[0].Path: true}
		e.frame(size.X, size.Y)
		if got := u.phoneSelecting(); got != (size.X == w) {
			t.Errorf("%v: phoneSelecting=%v", size, got)
		}
		more := 0 // copy and cut, which a desktop has in the menu
		if size.X == w {
			more = 2
		}
		if n := len(b.selActions()); n != 3+more {
			t.Errorf("%d actions for one file", n)
		}
		for _, c := range []func(){b.renBtn.Click, b.delBtn.Click} {
			c()
			e.frame(size.X, size.Y)
			if u.modal == nil {
				t.Fatalf("%v: no dialog", size)
			}
			u.closeModal()
			e.frame(size.X, size.Y)
		}
		b.selAllBtn.Click()
		e.frame(size.X, size.Y)
		if !b.allSelected() || len(b.selActions()) != 2+more {
			t.Errorf("%v: select all: %d of %d, %d actions", size, len(b.selected), len(b.view), len(b.selActions()))
		}
		b.closeSel.Click()
		e.frame(size.X, size.Y)
		if b.selecting() || u.phoneSelecting() {
			t.Errorf("%v: still selecting", size)
		}
	}
}

// TestPasswordKeyboard: phone keyboards are told which fields hold passwords,
// so they neither learn nor suggest them.
func TestPasswordKeyboard(t *testing.T) {
	e, _ := newShotEnv(t, "", "en", "light", 2.625)
	e.u.lock()
	e.frame(1080, 2340)
	e.frame(1080, 2340)
	if h := e.u.lockScr.pw.Editor.InputHint; h != key.HintPassword {
		t.Errorf("the master password asks for keyboard %v", h)
	}
	if h, ok := e.router.TextInputHint(); !ok || h != key.HintPassword {
		t.Errorf("the keyboard gets hint %v (%v)", h, ok)
	}
}

// TestNewFileShownPhone: a new file is scrolled to, without starting a selection.
func TestNewFileShownPhone(t *testing.T) {
	e, s, w, h := phoneEnv(t)
	b := s.Remote
	for i := range 40 {
		f, err := b.fs.OpenWrite(b.fs.Join(b.Path, "m"+itoa(i)+".txt"), false)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	b.newFile("zz.txt")
	p := b.fs.Join(b.Path, "zz.txt")
	if !settled(e, w, h, 3*time.Second, func() bool { return b.has(p) && b.revealNext == "" }) {
		t.Fatal("the file isn't listed")
	}
	if b.selecting() {
		t.Error("creating a file starts a selection")
	}
	for i, en := range b.view {
		if pos, row := b.list.Position, i+b.headRows; en.Path == p && (row < pos.First || row >= pos.First+pos.Count) {
			t.Errorf("out of sight: row %d, shown %d to %d", row, pos.First, pos.First+pos.Count)
		}
	}
}

// TestSelectingKeepsRows: selecting at the end of a long list doesn't move it.
func TestSelectingKeepsRows(t *testing.T) {
	e, s, w, h := phoneEnv(t)
	b := s.Remote
	for i := range 30 {
		f, err := b.fs.OpenWrite(b.fs.Join(b.Path, "m"+itoa(i)+".txt"), false)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	b.load()
	settled(e, w, h, 3*time.Second, func() bool { return !b.loading && len(b.view) > 30 })
	b.list.ScrollTo(1000)
	e.frame(w, h)
	e.frame(w, h)
	at := func() [2]int { return [2]int{b.list.Position.First, b.list.Position.Offset} }
	before := at()
	b.selected = map[string]bool{b.view[len(b.view)-1].Path: true}
	e.frame(w, h)
	e.frame(w, h)
	if at() != before {
		t.Errorf("the list moved from %v to %v", before, at())
	}
	b.selected = map[string]bool{}
	e.frame(w, h)
	e.frame(w, h)
	if at() != before {
		t.Errorf("the list moved from %v to %v afterwards", before, at())
	}
}

// TestRailShowsPage: on a phone on its side the rail is too low for all its
// items, but the open page is always one of those in sight.
func TestRailShowsPage(t *testing.T) {
	e, _, _, _ := phoneEnv(t)
	u := e.u
	w, h := int(860*e.scale), int(380*e.scale)
	for _, pg := range []Page{PageTransfers, PageHome, PageTunnels, PageGateways, PageKeys} {
		u.navigateRoot(pg)
		e.settle(w, h, 200*time.Millisecond, nil)
		idx := -1
		for i, it := range u.railItems() {
			if it.act == nil && it.page == pg {
				idx = i
			}
		}
		p := u.shell.railList.Position
		if p.Count == 0 || idx < p.First || idx == p.First && p.Offset > 0 ||
			idx > p.First+p.Count-1 || idx == p.First+p.Count-1 && p.OffsetLast < 0 {
			t.Errorf("page %v: item %d out of sight, rail at %+v", pg, idx, p)
		}
	}
}
