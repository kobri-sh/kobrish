package ui

import "testing"

// TestPhoneServerTabs: the open servers are on every main page of a phone, but
// not over a terminal that has little room.
func TestPhoneServerTabs(t *testing.T) {
	e, _, s, _ := criticalEnv(t, true)
	u := e.u
	const w, h = 360, 740
	drawn := func(h int) bool {
		u.tabs.strip.Position.Count = 0
		e.frame(w, h)
		return u.tabs.strip.Position.Count > 0
	}
	u.navigateRoot(PageHome)
	if !drawn(h) {
		t.Error("home: no tab for a single server")
	}
	u.navigateRoot(PageFiles)
	if drawn(h) {
		t.Error("files: a tab for the server in the title")
	}
	f := fakeSessions(u, 2, sFailed)
	for _, p := range []Page{PageHome, PageFiles, PageTerminal} {
		u.navigateRoot(p)
		if !drawn(h) {
			t.Errorf("page %v has no tabs", p)
		}
	}
	if drawn(440) { // the keyboard is open
		t.Error("tabs over a low terminal")
	}
	f[0].tabSel.Click()
	e.frame(w, h)
	e.frame(w, h)
	if u.active != f[0] || u.page != PageTerminal {
		t.Error("a tab on the terminal page leaves it")
	}
	u.navigateRoot(PageHome)
	e.frame(w, h)
	s.tabSel.Click()
	e.frame(w, h)
	e.frame(w, h)
	if u.active != s || u.page != PageFiles {
		t.Error("a tab on the home page doesn't open the server")
	}
}

// TestDesktopHome: the page is the servers, nothing before them but
// their title.
func TestDesktopHome(t *testing.T) {
	e, _, _, _ := criticalEnv(t, false)
	u := e.u
	u.navigateRoot(PageHome)
	e.frame(1280, 800)
	if n, want := len(u.home.items(u)), len(u.home.serverItems(u)); n != want {
		t.Errorf("%d items, want %d", n, want)
	}
	if !u.hostsSelectable() {
		t.Error("the servers can't be selected")
	}
}
