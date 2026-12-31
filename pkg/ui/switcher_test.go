package ui

import (
	"fmt"
	"image"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// fakeSessions opens n more servers that aren't connected to anything.
func fakeSessions(u *UI, n int, state SessState) []*Session {
	var out []*Session
	names := []string{"web", "db", "cache", "mail", "backup"}
	for i := range n {
		h := store.Host{ID: fmt.Sprintf("f%d", i), Name: fmt.Sprintf("%s-%02d", names[i%len(names)], i), Addr: fmt.Sprintf("10.0.%d.%d", i/250, i%250+1), Port: 22, User: "deploy"}
		u.data.PutHost(h)
		h, _ = u.data.Host(h.ID)
		u.nextSID++
		s := &Session{u: u, ID: u.nextSID, Host: h, State: state, panes: minLocal}
		u.sessions = append(u.sessions, s)
		out = append(out, s)
	}
	return out
}

func (p *pasteEnv) switcher() *switcher {
	p.t.Helper()
	sw, ok := p.u.modal.(*switcher)
	if !ok {
		p.t.Fatalf("the list isn't open but %T", p.u.modal)
	}
	return sw
}

func TestServerTabs(t *testing.T) {
	p := newPasteEnv(t)
	u, first := p.u, p.s
	if len(u.tabs.slots) != 1 {
		t.Error("no tab for a single server")
	}
	f := fakeSessions(u, 2, sFailed)
	p.frames()
	if !slices.Equal(u.tabs.slots, []*Session{first, f[0], f[1]}) {
		t.Fatalf("%d tabs", len(u.tabs.slots))
	}
	gtx := C{Ops: new(op.Ops), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Constraints{Max: image.Pt(700, 40)}}
	if w := u.topTabs(gtx).Size.X; w != 700 {
		t.Errorf("the tabs take %d of 700: the search button moves away from the edge", w)
	}
	f[1].tabSel.Click()
	p.frames()
	if u.active != f[1] || u.page != PageFiles {
		t.Fatal("a click on a tab doesn't switch")
	}
	f = append(f, fakeSessions(u, 60, sFailed)[2:]...)
	p.frames()
	slots := slices.Clone(u.tabs.slots)
	if n := len(slots); n < 2 || n > 8 || !slices.Contains(slots, f[1]) || !slices.Contains(slots, first) {
		t.Fatalf("%d tabs of 61 servers", n)
	}
	// Going to a server that has no tab moves none of the others.
	first.pinned = true
	for _, s := range f[20:40] {
		before := slices.Clone(u.tabs.slots)
		u.switchTo(s)
		p.frames()
		moved := 0
		for i, x := range u.tabs.slots {
			if x != before[i] {
				moved++
			}
		}
		if moved > 1 || !slices.Contains(u.tabs.slots, s) || !slices.Contains(u.tabs.slots, first) {
			t.Fatalf("%d tabs changed", moved)
		}
	}
	// A narrow window keeps the one in front.
	u.switchTo(f[50])
	p.frame(1100, p.h)
	if !slices.Contains(u.tabs.slots, f[50]) {
		t.Error("the front server has no tab")
	}
	last := u.active
	u.switchTo(f[3])
	p.frames()
	f[3].tabCls.Click()
	p.frames()
	if u.hasSession(f[3]) || u.active != last || slices.Contains(u.tabs.slots, f[3]) || u.modal != nil {
		t.Error("closing a tab should go back to the server used before")
	}
}

func TestCtrlTab(t *testing.T) {
	p := newPasteEnv(t)
	u, a := p.u, p.s
	f := fakeSessions(u, 3, sFailed)
	ctrlTab := func(n int, release bool) {
		for range n {
			p.press(key.NameTab, key.ModCtrl)
		}
		if release {
			p.router.Queue(key.Event{Name: key.NameCtrl, State: key.Release})
			p.frames()
		}
	}
	u.switchTo(f[0])
	p.frames()
	u.switchTo(f[1])
	p.frames()
	ctrlTab(1, true)
	if u.active != f[0] {
		t.Fatal("not the last one used")
	}
	ctrlTab(1, true)
	if u.active != f[1] {
		t.Fatal("not back")
	}
	ctrlTab(2, true)
	if u.active != a {
		t.Fatalf("twice while holding Ctrl went to %s", u.active.Host.Title())
	}
	p.press(key.NameTab, key.ModCtrl|key.ModShift)
	if u.active != f[2] {
		t.Fatalf("Shift went to %s", u.active.Host.Title())
	}
	p.router.Queue(key.Event{Name: key.NameCtrl, State: key.Release})
	p.frames()

	// From a terminal, which goes on having the keyboard.
	u.switchTo(a)
	a.openTerminal("", true)
	p.wait("a shell", func() bool { return len(a.Terms) > 0 && a.activeTerm().Focused() })
	ctrlTab(1, true)
	if u.active == a {
		t.Fatal("the terminal kept Ctrl+Tab")
	}
	ctrlTab(1, true)
	if u.active != a {
		t.Fatal("not back at the terminal")
	}
	p.press("K", key.ModShortcut|key.ModShift)
	p.switcher()
}

func TestSwitcher(t *testing.T) {
	p := newPasteEnv(t)
	u := p.u
	web := u.data.AddCategory("Customers")
	f := fakeSessions(u, 40, sConnecting)
	for i, s := range f {
		if i%2 == 0 {
			h := s.Host
			h.Category = web.ID
			u.data.PutHost(h)
		}
	}
	f[4].State, f[7].State = sFailed, sClosed
	u.switchTo(f[9])
	p.frames()
	u.switchTo(p.s)
	p.press("K", key.ModShortcut|key.ModShift)
	sw := p.switcher()
	p.frames()
	if !p.router.Source().Focused(&sw.field.Editor) {
		t.Error("typing doesn't search")
	}
	var n [4]int
	rows := sw.build(u, nil, &n)
	if n != [4]int{41, 2, 0, len2(p.s)} || rows[0].sec != secLost || rows[1].s != f[4] {
		t.Fatalf("counts %v", n)
	}
	if len(rows) > 15 {
		t.Errorf("%d rows: categories should start folded", len(rows))
	}
	sw.field.Editor.SetText("CUSTOMERS 10.0.0.3")
	p.frames()
	if sw.cur.s == nil || !strings.HasPrefix(sw.cur.s.Host.Addr, "10.0.0.3") {
		t.Fatalf("found %+v", sw.cur)
	}
	p.press(key.NameDownArrow, 0)
	want := sw.cur.s
	if want == f[2] {
		t.Error("Down doesn't move")
	}
	p.press(key.NameReturn, 0)
	if u.modal != nil || u.active != want {
		t.Fatal("Enter doesn't open the marked server")
	}

	u.openSwitcher(swLost)
	p.frames()
	sw = p.switcher()
	if rows := sw.build(u, nil, &n); len(rows) != 3 {
		t.Errorf("%d disconnected", len(rows))
	}
	// The marked server closes meanwhile: Enter must not open the wrong one by surprise.
	gone := sw.cur.s
	gone.close()
	p.frames()
	if sw.cur.s == gone || len(sw.rows) > 1 {
		t.Error("a closed server is still held")
	}
	sw.field.Editor.SetText("nothing like it")
	p.frames()
	p.press(key.NameReturn, 0)
	if u.modal == nil {
		t.Error("Enter opened something nobody asked for")
	}
	p.press(key.NameEscape, 0)
	if u.modal != nil {
		t.Error("Esc doesn't close the list")
	}

	// Without Pro a phone shows no categories.
	u.plat.ProState = func() ProState { return ProState{} }
	u.openSwitcher(swAll)
	sw = p.switcher()
	for _, r := range sw.build(u, nil, &n) {
		if r.can && !strings.HasPrefix(r.cat, "@") {
			t.Error("a category without Pro")
		}
	}
}

func len2(s *Session) int { return min(1, len(s.Terms)) }

// TestCloseAsks: closing a server asks when something would be cut off.
func TestCloseAsks(t *testing.T) {
	p := newPasteEnv(t)
	u, s := p.u, p.s
	fakeSessions(u, 2, sFailed)
	p.frames()
	done := s.busyCopy()
	s.tabCls.Click()
	p.frames()
	d, ok := u.modal.(*Dialog)
	if !ok || !u.hasSession(s) || !strings.Contains(d.Message, i18n.T("close.transfers")) {
		t.Fatalf("no question: %T", u.modal)
	}
	d.press(u, 0)
	if !u.hasSession(s) {
		t.Fatal("Cancel closed it")
	}
	done()
	u.askClose(s)
	if u.modal != nil || u.hasSession(s) {
		t.Fatal("asks although nothing runs")
	}
}

// TestShellDoesNotSteal: a shell that opens late doesn't bring its server back.
func TestShellDoesNotSteal(t *testing.T) {
	p := newPasteEnv(t)
	other := fakeSessions(p.u, 1, sFailed)[0]
	p.wait("the first shell", func() bool { return p.s.opening == 0 && len(p.s.Terms) > 0 })
	n := len(p.s.Terms)
	p.s.openTerminal("", true)
	p.u.switchTo(other)
	p.wait("a shell", func() bool { return len(p.s.Terms) > n })
	if p.u.active != other {
		t.Fatal("the new shell brought its server to the front")
	}
}

// TestThousandTabs: the bar and the list stay cheap with many servers.
func TestThousandTabs(t *testing.T) {
	p := newPasteEnv(t)
	u := p.u
	fakeSessions(u, 1000, sFailed)
	p.frames()
	time1 := func(what string, limit time.Duration) {
		start := time.Now()
		for range 20 {
			p.frame(p.w, p.h)
		}
		d := time.Since(start) / 20
		t.Logf("%s: %v per frame", what, d)
		if d > limit {
			t.Errorf("%s takes %v per frame", what, d)
		}
	}
	time1("tabs", 60*time.Millisecond)
	u.openSwitcher(swAll)
	p.frames()
	time1("list", 60*time.Millisecond)
	if n := len(p.switcher().rows); n > 40 {
		t.Errorf("%d rows were made", n)
	}
	for _, s := range slices.Clone(u.sessions) {
		s.close()
	}
	p.frames()
	held := len(u.tabs.slots) > 0 || u.tabs.last != nil
	for k := range p.switcher().rows { // still open: it finds saved servers too
		held = held || k.s != nil
	}
	if held {
		t.Error("closed servers are still held")
	}
}

func TestPhoneStrip(t *testing.T) {
	e, _, s, _ := criticalEnv(t, true)
	u, w, h := e.u, 360, 740
	f := fakeSessions(u, 3, sFailed)
	e.frame(w, h)
	e.frame(w, h)
	f[1].tabSel.Click()
	e.frame(w, h)
	e.frame(w, h)
	if u.active != f[1] || u.page != PageFiles {
		t.Fatal("a tap on the strip doesn't switch")
	}
	// It is there while the server in front has no files to show.
	s.tabSel.Click()
	e.frame(w, h)
	if u.active != s {
		t.Fatal("no way back")
	}
	s.showShell("")
	if !settled(e, w, h, 5*time.Second, u.termShown) {
		t.Fatal("no terminal")
	}
	u.termScr.servers.Click()
	e.frame(w, h)
	if _, ok := u.modal.(*switcher); !ok {
		t.Fatal("the terminal's title doesn't open the list")
	}
	e.frame(w, h)
	u.goBack()
	if u.modal != nil {
		t.Error("Back doesn't close it")
	}
}

// TestSwitcherShots renders the tabs and the list: FEATURE_SHOTS=dir.
func TestSwitcherShots(t *testing.T) {
	out := os.Getenv("FEATURE_SHOTS")
	if out == "" {
		t.Skip("set FEATURE_SHOTS=dir")
	}
	for _, mobile := range []bool{false, true} {
		for _, lang := range []string{"en", "ar"} {
			e, _, s, wait := criticalEnv(t, mobile)
			u, w, h, tag := e.u, 1280, 800, "sw-desktop-"+lang+"-"
			if mobile {
				w, h, tag = 360, 740, "sw-phone-"+lang+"-"
			}
			e.out = out
			if mobile {
				e.scale = 2
			}
			u.prefs.Language = lang
			if lang == "ar" {
				u.prefs.Theme = "dark"
			}
			u.applyPrefs()
			if !mobile {
				wait("shell", func() bool { return len(s.Terms) > 0 })
			}
			up := func(list []*Session) {
				for _, x := range list {
					x.State = sConnected
				}
			}
			few := fakeSessions(u, 2, sFailed)
			up(few[:1])
			e.shoot(tag+"few", w, h)
			many := fakeSessions(u, 500, sConnecting)[2:]
			a, b := u.data.AddCategory("Customers"), u.data.AddCategory("Work")
			for i, x := range many {
				hh := x.Host
				hh.Category = []string{a.ID, b.ID, ""}[i%3]
				u.data.PutHost(hh)
			}
			many[3].State, many[8].State = sFailed, sClosed
			u.switchTo(many[5])
			e.frame(w, h)
			u.switchTo(many[6])
			e.frame(w, h)
			u.switchTo(s)
			e.shoot(tag+"many", w, h)
			u.openSwitcher(swAll)
			e.shoot(tag+"list", w, h)
			u.modal.(*switcher).field.Editor.SetText("web-20")
			e.shoot(tag+"search", w, h)
			u.modal = nil
			u.serverMenu(s)
			e.shoot(tag+"menu", w, h)
			u.modal = nil
			if mobile {
				u.navigate(PageTerminal)
				e.shoot(tag+"term", w, h)
			}
		}
	}
}
