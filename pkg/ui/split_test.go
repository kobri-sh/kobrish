package ui

import (
	"image"
	"math/rand/v2"
	"runtime"
	"slices"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/kobri-sh/kobrish/pkg/store"
	"github.com/kobri-sh/kobrish/pkg/term"
)

// splitOn splits the active part with the keys and waits for the new one.
func splitOn(e *shotEnv, s *Session, wait func(string, func() bool), name key.Name) *termTab {
	n := len(s.Terms)
	s.activeTerm().RequestFocus(false)
	wait("focus", func() bool { return s.activeTerm().Focused() })
	e.router.Queue(key.Event{Name: name, Modifiers: key.ModCtrl | key.ModShift, State: key.Press})
	wait("a part", func() bool { return len(s.Terms) == n+1 && s.activeTerm().Focused() })
	return s.Terms[s.ActiveTerm]
}

func partRect(tab *termTab) image.Rectangle {
	n, _ := tab.in.root.find(tab)
	return n.rect
}

func TestSplit(t *testing.T) {
	e, _, s, wait := criticalEnv(t, false)
	u := e.u
	u.shell.dockMax = true // room for all
	wait("shell", func() bool { return s.opening == 0 && len(s.Terms) == 1 && u.splitDp > 0 })
	left := s.Terms[0]
	left.name = "logs"
	right := splitOn(e, s, wait, "E")
	low := splitOn(e, s, wait, "O")
	wait("drawn", func() bool { return partRect(low).Dy() > 0 })

	if len(s.groups()) != 1 || !slices.Equal(s.Terms, []*termTab{left, right, low}) || low != s.Terms[s.ActiveTerm] {
		t.Fatalf("%d tabs, active %d", len(s.groups()), s.ActiveTerm)
	}
	l, r, b := partRect(left), partRect(right), partRect(low)
	if l.Max.X >= r.Min.X || r.Max.Y >= b.Min.Y || r.Min.X != b.Min.X || l.Dy() <= r.Dy() {
		t.Fatalf("left %v right %v low %v", l, r, b)
	}
	if shown := *u.shownTerms.Load(); len(shown) != 3 {
		t.Errorf("%d terminals ask for redraws, want 3", len(shown))
	}
	if s.tabLabel(s.frontGroup().chip()) != "logs" {
		t.Error("the tab lost its name")
	}

	// Each part has its own shell and size.
	if c0, _ := left.t.Size(); c0 <= 10 {
		t.Errorf("%d columns", c0)
	}
	_, hl := left.t.Size()
	if _, hr := right.t.Size(); hr >= hl {
		t.Errorf("rows: left %d right %d", hl, hr)
	}

	arrow := func(n key.Name, want *termTab) {
		t.Helper()
		e.router.Queue(key.Event{Name: n, Modifiers: partKeys(), State: key.Press})
		wait("arrow "+string(n), func() bool { return want.t.Focused() && s.Terms[s.ActiveTerm] == want })
	}
	arrow(key.NameLeftArrow, left)
	arrow(key.NameRightArrow, right)
	arrow(key.NameDownArrow, low)
	arrow(key.NameDownArrow, low) // nothing there: it stays
	arrow(key.NameUpArrow, right)

	// Another tab, and back to the part used last.
	s.openTerminal("", false)
	wait("tab", func() bool { return len(s.groups()) == 2 && len(s.Terms) == 4 && s.activeTerm().Focused() })
	u.termAction(s, s.activeTerm(), term.PrevTab, "")
	wait("back", func() bool { return right.t.Focused() })
	if u.termAction(s, right.t, term.GoToTab, "3") {
		t.Error("there is no third tab")
	}

	// Closing the first part: the tab goes on with its name.
	s.setFront(left)
	u.termAction(s, left.t, term.CloseTab, "")
	if len(s.Terms) != 3 || s.tabLabel(right.in.chip()) != "logs" || s.Terms[s.ActiveTerm] != right || len(s.groups()) != 2 {
		t.Fatalf("after closing: %d terms, name %q, active %d", len(s.Terms), s.tabLabel(right.in.chip()), s.ActiveTerm)
	}
	// A shell that ends by itself.
	s.shellEnded(low.t, nil)
	wait("ended", func() bool { return len(s.Terms) == 2 && !right.in.split() })
	s.closeGroup(right.in)
	if len(s.Terms) != 1 || len(s.groups()) != 1 {
		t.Fatal("the tab is still there")
	}
}

// TestSplitEdge drags the edge between two parts, and clicks into them.
func TestSplitEdge(t *testing.T) {
	e, _, s, wait := criticalEnv(t, false)
	u := e.u
	u.shell.dockMax = true
	wait("shell", func() bool { return s.opening == 0 && len(s.Terms) == 1 && u.splitDp > 0 })
	left := s.Terms[0]
	right := splitOn(e, s, wait, "E")
	wait("drawn", func() bool { return partRect(right).Dx() > 0 && partRect(left).Dx() < 1280/2 })
	root := left.in.root
	// The panel fills the page: the middle of the edge is found by trying.
	at := func(x, y float32, kind pointer.Kind, b pointer.Buttons) {
		e.router.Queue(pointer.Event{Kind: kind, Source: pointer.Mouse, Buttons: b, Position: f32.Pt(x, y)})
		e.frame(1280, 800)
	}
	right0 := float32(1280 - dockGap - 1) // the area's end
	edge := right0 - float32(partRect(right).Dx())
	at(edge, 400, pointer.Move, 0)
	at(edge, 400, pointer.Press, pointer.ButtonPrimary)
	at(edge-60, 400, pointer.Move, pointer.ButtonPrimary)
	at(edge-150, 400, pointer.Move, pointer.ButtonPrimary)
	at(edge-150, 400, pointer.Release, 0)
	if root.at > 0.42 || root.at < 0.3 {
		t.Fatalf("share %v after dragging left by 150", root.at)
	}
	// Far beyond the end: the part keeps a width that can be read.
	at(edge-150, 400, pointer.Press, pointer.ButtonPrimary)
	at(edge-300, 400, pointer.Move, pointer.ButtonPrimary)
	at(3, 400, pointer.Move, pointer.ButtonPrimary)
	at(3, 400, pointer.Release, 0)
	e.frame(1280, 800)
	if w := partRect(left).Dx(); w < minSplitW-2 {
		t.Errorf("the left part is %d wide", w)
	}
	x := right0 - float32(partRect(right).Dx()) - 40
	at(x, 400, pointer.Press, pointer.ButtonPrimary)
	at(x, 400, pointer.Release, 0)
	wait("click left", func() bool { return left.t.Focused() && s.Terms[s.ActiveTerm] == left })
	at(right0-60, 400, pointer.Press, pointer.ButtonPrimary)
	at(right0-60, 400, pointer.Release, 0)
	wait("click right", func() bool { return right.t.Focused() && s.Terms[s.ActiveTerm] == right })
}

// TestSplitNoRoom: a part too small for two says so, and phones never split.
func TestSplitNoRoom(t *testing.T) {
	e, _, s, wait := criticalEnv(t, false)
	u := e.u
	wait("shell", func() bool { return s.opening == 0 && len(s.Terms) == 1 && u.splitDp > 0 })
	for range 6 {
		n := len(s.Terms)
		u.splitTerm(s, s.activeTerm(), false)
		if s.opening == 0 {
			break
		}
		wait("part", func() bool { return len(s.Terms) == n+1 })
		e.frame(1280, 800)
	}
	if n := len(s.Terms); n < 2 || n > 5 || u.toast.msg == "" {
		t.Errorf("%d parts, toast %q", n, u.toast.msg)
	}
	for _, tab := range s.Terms {
		if w := partRect(tab).Dx(); w < minSplitW-2 {
			t.Errorf("a part is %d wide", w)
		}
	}

	e, _, s, wait = criticalEnv(t, true)
	e.u.navigate(PageTerminal)
	s.showShell("")
	wait("shell", func() bool { return len(s.Terms) > 0 && s.opening == 0 })
	e.u.splitTerm(s, s.activeTerm(), false)
	if s.opening != 0 {
		t.Error("a phone split its terminal")
	}
}

// TestSplitDrop: a connection that comes back leaves the parts where they were.
func TestSplitDrop(t *testing.T) {
	e, _, s, wait := criticalEnv(t, false)
	e.u.shell.dockMax = true
	wait("shell", func() bool { return s.opening == 0 && len(s.Terms) == 1 && e.u.splitDp > 0 })
	right := splitOn(e, s, wait, "E")
	g, conn := right.in, s.Conn
	conn.Close()
	wait("back", func() bool { return s.connected() && s.Conn != conn && s.reviving == 0 && right.t.Alive() })
	if len(s.Terms) != 2 || right.in != g || !g.split() || len(g.root.parts()) != 2 {
		t.Fatal("the parts didn't stay")
	}
}

func TestSplitResume(t *testing.T) {
	e, _, s, wait := criticalEnv(t, false)
	u := e.u
	u.shell.dockMax = true
	dir := t.TempDir()
	wait("shell", func() bool { return s.opening == 0 && len(s.Terms) == 1 && u.splitDp > 0 })
	s.Terms[0].name = "first"
	s.startShell(dir, "", nil)
	wait("tab", func() bool { return len(s.Terms) == 2 && s.opening == 0 })
	s.Terms[1].name = "work"
	e.frame(1280, 800)
	splitOn(e, s, wait, "E")
	splitOn(e, s, wait, "O")
	e.frame(1280, 800)
	s.Terms[1].in.root.at = 0.3
	s.setFront(s.Terms[2])
	u.active, u.page = s, PageFiles
	u.Shutdown()

	n, wait := startAgain(t, e)
	s = n.u.active
	wait("back again", func() bool { return s.want == nil && len(s.Terms) == 4 })
	gs := s.groups()
	if len(gs) != 2 || gs[0].split() || !gs[1].split() || s.ActiveTerm != 2 || gs[1].front != s.Terms[2] {
		t.Fatalf("%d tabs, active %d", len(gs), s.ActiveTerm)
	}
	root := gs[1].root
	if root.down || root.at != 0.3 || root.a.tab != s.Terms[1] || root.b.tab != nil || !root.b.down || s.tabLabel(gs[1].chip()) != "work" {
		t.Fatalf("%+v", root)
	}
}

// TestSplitSaved: what is saved gives the same tree, and nonsense gives none.
func TestSplitSaved(t *testing.T) {
	for range 200 {
		first := &termTab{}
		s := &Session{Terms: []*termTab{first}}
		newGroup(first)
		for range rand.IntN(7) {
			tab := &termTab{}
			newGroup(tab)
			s.Terms = append(s.Terms, tab)
			s.joinTerm(tab, s.Terms[rand.IntN(len(s.Terms)-1)], rand.IntN(2) == 0)
		}
		root := first.in.root
		if !slices.Equal(root.parts(), s.Terms) {
			t.Fatal("the parts are not in the order of the terminals")
		}
		again := splitFrom(root.saved(), s.Terms)
		if again == nil || !slices.Equal(again.saved(), root.saved()) || !slices.Equal(again.parts(), s.Terms) {
			t.Fatal("not the same")
		}
		for len(s.Terms) > 1 {
			i := rand.IntN(len(s.Terms))
			tab := s.Terms[i]
			s.Terms = slices.Delete(s.Terms, i, i+1)
			if next := tab.in.partGone(tab); next == nil || !slices.Contains(s.Terms, next) || !slices.Equal(s.Terms[0].in.root.parts(), s.Terms) {
				t.Fatal("closing broke the tab")
			}
		}
	}
	two := []*termTab{{}, {}}
	for _, how := range [][]store.OpenSplit{nil, {{First: 0}}, {{First: 2}}, {{First: 1}, {First: 1}}, {{First: -1}}} {
		if splitFrom(how, two) != nil {
			t.Errorf("%v made a tab", how)
		}
	}
	if n := splitFrom([]store.OpenSplit{{First: 1, At: 7}}, two); n == nil || n.at != 0.5 {
		t.Error("a wrong share")
	}
}

// TestZoomPart: one part fills the tab, the others go on, and all come back as
// they were.
func TestZoomPart(t *testing.T) {
	e, _, s, wait := criticalEnv(t, false)
	u := e.u
	u.shell.dockMax = true
	wait("shell", func() bool { return s.opening == 0 && len(s.Terms) == 1 && u.splitDp > 0 })
	x := func() {
		e.router.Queue(key.Event{Name: "X", Modifiers: key.ModCtrl | key.ModShift, State: key.Press})
	}
	left := s.Terms[0]
	if u.termAction(s, left.t, term.ZoomPart, "") {
		t.Error("the key was taken from the shell of a tab that isn't split")
	}
	right := splitOn(e, s, wait, "E")
	low := splitOn(e, s, wait, "O")
	wait("drawn", func() bool { return partRect(low).Dy() > 0 })
	g := left.in
	wait("sizes", func() bool { c0, _ := left.t.Size(); c1, _ := low.t.Size(); return c0 < 90 && c1 < 90 })
	c0, r0 := low.t.Size()
	lc, lr := left.t.Size()
	x()
	wait("not zoomed", func() bool {
		c, r := low.t.Size()
		return g.zoom == low && c > c0*3/2 && r > r0*3/2 && len(*u.shownTerms.Load()) == 1 && low.t.Focused()
	})
	if c, r := left.t.Size(); c != lc || r != lr || !left.t.Alive() {
		t.Errorf("the hidden part became %d×%d", c, r)
	}
	x()
	wait("not back", func() bool {
		c, r := low.t.Size()
		return g.zoom == nil && c == c0 && r == r0 && len(*u.shownTerms.Load()) == 3
	})
	x()
	wait("not zoomed again", func() bool { return g.zoom == low })
	u.termScr.unzoom.Click()
	wait("the mark doesn't bring them back", func() bool { return g.zoom == nil })
	x()
	wait("zoom", func() bool { return g.zoom == low })
	e.router.Queue(key.Event{Name: key.NameUpArrow, Modifiers: partKeys(), State: key.Press})
	wait("the arrow doesn't lead out", func() bool { return g.zoom == nil && right.t.Focused() })
	x()
	wait("zoom", func() bool { return g.zoom == right })
	s.shellEnded(low.t, nil) // one that is hidden ends
	wait("ended", func() bool { return len(s.Terms) == 2 })
	if g.zoom != right {
		t.Error("the end of another part brought them back")
	}
	splitOn(e, s, wait, "O")
	if g.zoom != nil {
		t.Error("still zoomed after splitting")
	}
	x()
	wait("zoom", func() bool { return g.zoom != nil })
	u.termAction(s, s.activeTerm(), term.CloseTab, "")
	if g.zoom != nil || len(s.Terms) != 2 {
		t.Error("still zoomed after closing it")
	}
	x()
	wait("zoom", func() bool { return g.zoom != nil })
	for _, tab := range g.root.parts() {
		if tab != g.zoom {
			s.shellEnded(tab.t, nil)
			break
		}
	}
	wait("ended", func() bool { return len(s.Terms) == 1 })
	if g.zoom != nil {
		t.Error("the only part counts as zoomed")
	}
}

// TestOnePlus: the panel's "+" goes while the row of tabs, which has one, shows.
func TestOnePlus(t *testing.T) {
	e, _, s, wait := criticalEnv(t, false)
	ts := &e.u.termScr
	wait("shell", func() bool { return s.opening == 0 && len(s.Terms) == 1 })
	ts.dockAdd.Click()
	wait("no second tab", func() bool { return s.opening == 0 && len(s.groups()) == 2 })
	ts.addTab.Click()
	wait("no third tab", func() bool { return s.opening == 0 && len(s.groups()) == 3 })
}

// partKeys are held with an arrow to go to another part.
func partKeys() key.Modifiers {
	if runtime.GOOS == "darwin" {
		return key.ModAlt | key.ModCommand
	}
	return key.ModAlt
}
