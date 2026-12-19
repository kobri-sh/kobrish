package ui

import (
	"testing"
	"time"

	"gioui.org/io/key"
)

// TestPaneView: maximizing and minimizing the file panes never hides both,
// and the keyboard, Ctrl+L and search stay on a pane that is shown.
func TestPaneView(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u := e.u
	u.navigateRoot(PageFiles)
	frame := func() { e.frame(w, h); e.frame(w, h); e.frame(w, h) }
	frame()
	r, l := s.Remote, u.local
	check := func(what string, want paneView, cur *Browser) {
		t.Helper()
		frame()
		if s.panes != want || u.currentBrowser() != cur {
			t.Fatalf("%s: view %d (want %d), local in use %v", what, s.panes, want, u.currentBrowser() == l)
		}
		if !e.router.Source().Focused(&cur.keys) {
			t.Errorf("%s: the pane in use has no keyboard", what)
		}
		e.router.Queue(key.Event{Name: "L", Modifiers: key.ModShortcut, State: key.Press})
		frame()
		if !cur.pathEd.on || r.pathEd.on && l.pathEd.on {
			t.Errorf("%s: Ctrl+L: remote %v local %v", what, r.pathEd.on, l.pathEd.on)
		}
		e.router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
		frame()
	}
	l.selected = map[string]bool{"/x": true}
	l.strip.Click()
	check("bring local back", bothPanes, l)
	r.maxBtn.Click()
	check("maximize remote", maxRemote, r)
	r.maxBtn.Click()
	check("and back", bothPanes, r)
	l.maxBtn.Click()
	check("maximize local", maxLocal, l)
	l.minBtn.Click()
	check("minimize it instead", minLocal, r)
	r.minBtn.Click()
	check("minimize the other: the first comes back", minRemote, l)
	r.strip.Click()
	check("click the strip", bothPanes, r)
	if !l.selected["/x"] {
		t.Error("the selection was lost")
	}
	l.minBtn.Click()
	check("minimize local", minLocal, r)
	s.onLocal = true // as left by another server's session
	if u.currentBrowser() != r {
		t.Error("a hidden pane is in use")
	}
}

// TestFavoriteWhileConnected: the star on the session card and the server
// menu change the saved server.
func TestFavoriteWhileConnected(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u := e.u
	fav := func() bool { h, _ := u.data.Host(s.Host.ID); return h.Favorite }
	was := fav()
	u.navigateRoot(PageHome)
	e.frame(w, h)
	s.favBtn.Click()
	e.frame(w, h)
	e.frame(w, h)
	if fav() == was {
		t.Fatal("the star did nothing")
	}
	u.sessionMenu()
	m := u.modal.(*Menu)
	m.Items[len(m.Items)-2].Action()
	if fav() != was {
		t.Fatal("the menu did nothing")
	}
	u.data.DeleteHost(s.Host.ID) // in another window, say
	u.setFavorite(s.Host.ID, true)
	if _, ok := u.data.Host(s.Host.ID); ok {
		t.Error("a deleted server came back")
	}
	e.frame(w, h)
}

// TestLaunchLayout: a server opens with the local pane folded and a shell in
// the terminal panel, once; what the user closes or opens then stays so.
func TestLaunchLayout(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u := e.u
	u.shell.dockInit, u.shell.dockOpen, u.shell.dockMax = true, false, true // as left by another server
	shells := func(s *Session, n int) {
		t.Helper()
		e.settle(w, h, 400*time.Millisecond, nil)
		if !pump(t, u, 5*time.Second, func() bool { return len(s.Terms) >= n }) || len(s.Terms) != n {
			t.Fatalf("%d shells, want %d", len(s.Terms), n)
		}
	}
	shells(s, 1)
	if !u.shell.dockOpen || u.shell.dockMax || s.panes != minLocal || u.currentBrowser() != s.Remote {
		t.Fatalf("dock open %v max %v, panes %d", u.shell.dockOpen, u.shell.dockMax, s.panes)
	}
	if s.activeTerm().Focused() || !e.router.Source().Focused(&s.Remote.keys) {
		t.Error("the files don't have the keyboard")
	}
	u.local.strip.Click()
	s.closeTerm(0)
	u.shell.dockOpen = false
	shells(s, 0)
	s.Conn.Close() // dropped: the session reconnects by itself
	pump(t, u, time.Second, func() bool { return !s.connected() })
	if !pump(t, u, 15*time.Second, func() bool { return s.connected() && s.Remote != nil }) {
		t.Fatal("no reconnect")
	}
	shells(s, 0)
	if u.shell.dockOpen || s.panes != bothPanes {
		t.Error("the user's layout was lost on reconnect")
	}

	// The terminal button opens one shell, not two, and another server starts
	// with the same layout again.
	host := s.Host
	s.close()
	s2 := u.connect(host, func(s *Session) { s.openTerminal("", true) })
	if !pump(t, u, 5*time.Second, func() bool { return s2.connected() && s2.Remote != nil }) {
		t.Fatal("no connection")
	}
	shells(s2, 1)
	if !u.shell.dockOpen || s2.panes != minLocal {
		t.Error("the second server started in another layout")
	}
}

// TestNoShellOnPhones: the phone layout doesn't open a shell by itself.
func TestNoShellOnPhones(t *testing.T) {
	e, s, _, _ := desktopEnv(t)
	e.settle(int(400*e.scale), int(800*e.scale), 500*time.Millisecond, nil)
	if s.shellAsked || len(s.Terms) != 0 {
		t.Error("a shell was opened")
	}
}
