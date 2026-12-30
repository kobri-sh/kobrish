package ui

import (
	"net"
	"slices"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// What using the app by hand showed, and the other tests didn't.

// TestEditorTab: Tab writes in the built-in editor instead of moving to the server tabs, and indents selected lines.
func TestEditorTab(t *testing.T) {
	e, frame := openEditor(t)
	es := &e.u.editorScr
	tab := func() {
		e.router.Queue(input.SystemEvent{Event: key.Event{Name: key.NameTab, State: key.Press}}) // as app.Window does
		frame()
	}
	es.e.Name = "nginx.conf"
	es.ed.SetText("server {\n}\n")
	es.ed.SetCaret(9, 9)
	es.focus = true
	frame()
	tab()
	if got := es.ed.Text(); got != "server {\n\t}\n" {
		t.Errorf("after Tab: %q", got)
	}
	if e.u.modal != nil || e.u.page != PageEditor {
		t.Error("Tab left the editor")
	}
	es.ed.SetText("a\nb\n\nc\n")
	es.ed.SetCaret(5, 0)
	tab()
	if got := es.ed.Text(); got != "\ta\n\tb\n\nc\n" {
		t.Errorf("selected lines: %q", got)
	}
	for _, c := range []struct{ name, text, want string }{
		{"a.yaml", "a: 1\n", "  "},
		{"a.yaml", "a:\n    b: 1\n", "    "},
		{"a.py", "def f():\n    pass\n", "    "},
		{"a.go", "/*\n * x\n */\nfunc f() {\n\treturn\n", "\t"},
		{"Makefile", "", "\t"},
	} {
		if got := indentStep(c.name, c.text); got != c.want {
			t.Errorf("%s %q: a step is %q, want %q", c.name, c.text, got, c.want)
		}
	}
}

// TestPathGivesKeysBack: after a typed path the keys go to the files at once.
func TestPathGivesKeysBack(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	b := s.Remote
	e.settle(w, h, time.Second, func() bool { return false })
	for _, leave := range []func(){
		func() { b.goTo(b.Path) },
		func() { e.router.Queue(key.Event{Name: key.NameEscape, State: key.Press}) },
	} {
		b.editPath()
		e.frame(w, h)
		e.frame(w, h)
		if !e.router.Source().Focused(&b.pathEd.field.Editor) {
			t.Fatal("the path has no caret")
		}
		leave()
		if !settled(e, w, h, 3*time.Second, func() bool { return !b.pathEd.on && !b.loading && e.router.Source().Focused(&b.keys) }) {
			t.Error("the keys go nowhere after typing a path")
		}
	}
}

// TestTunnelComesBack: a tunnel that ran when the connection was lost runs again once it is back; one the user stopped doesn't.
func TestTunnelComesBack(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u := e.u
	var ids []string
	for range 2 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := l.Addr().(*net.TCPAddr).Port
		l.Close()
		tn := store.Tunnel{ID: store.NewID(), HostID: s.Host.ID, Kind: store.TunnelLocal, BindAddr: "127.0.0.1", BindPort: port, TargetHost: "127.0.0.1", TargetPort: 9}
		u.data.Tunnels = append(u.data.Tunnels, tn)
		u.startTunnel(tn)
		ids = append(ids, tn.ID)
	}
	if !settled(e, w, h, 5*time.Second, func() bool { return len(u.tunnels) == 2 }) {
		t.Fatal("not started")
	}
	u.stopTunnel(ids[1])
	s.Conn.Close()
	if !settled(e, w, h, 3*time.Second, func() bool { return !s.connected() && len(u.tunnels) == 0 }) {
		t.Fatal("still there after the drop")
	}
	if !settled(e, w, h, 10*time.Second, func() bool { return s.connected() && u.tunnels[ids[0]] != nil }) {
		t.Fatal("the tunnel didn't come back")
	}
	if u.tunnels[ids[1]] != nil {
		t.Error("the stopped one came back too")
	}
}

// TestEnterConnects: Enter in the password of the server form saves and connects on a desktop; on a phone it goes on to the next field.
func TestEnterConnects(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u := e.u
	for _, mobile := range []bool{true, false} {
		u.plat.Mobile = mobile
		u.editHost(s.Host)
		e.frame(w, h)
		e.frame(w, h)
		e.router.Source().Execute(key.FocusCmd{Tag: &u.hostEdit.pass.Editor})
		e.frame(w, h)
		e.router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
		e.frame(w, h)
		e.frame(w, h)
		if open := u.page == PageHostEdit; open != mobile {
			t.Errorf("mobile %v: form open %v", mobile, open)
		}
	}
}

// TestLineOpensUnderRedBar: the red bar of an important server must not take the click away that opens the card.
func TestLineOpensUnderRedBar(t *testing.T) {
	e, _, s, wait := criticalEnv(t, false)
	wait("stats", func() bool { return s.Stats.Valid })
	s.Host.Critical = true
	e.frame(1366, 740)
	e.u.files.stats.Click()
	e.frame(1366, 740)
	if !e.u.data.Settings.StatsOpen {
		t.Error("the card can't be opened on a laptop")
	}
}

// TestEditedLoginReconnects: "Save & connect" with another login asks and connects again, instead of going on with the open connection.
func TestEditedLoginReconnects(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u, old := e.u, s.Conn
	save := func(change func(*hostEditScreen)) {
		now, _ := u.data.Host(s.Host.ID)
		u.editHost(now)
		e.frame(w, h)
		change(&u.hostEdit)
		u.hostEdit.saveConnect.Click()
		e.frame(w, h)
		e.frame(w, h)
	}
	save(func(he *hostEditScreen) { he.name.Editor.SetText("other name") })
	if u.modal != nil || s.Conn != old {
		t.Fatal("another name needs no new connection")
	}
	if s.Host.Title() != "other name" {
		t.Errorf("the open server is still called %q", s.Host.Title())
	}
	save(func(he *hostEditScreen) { he.pass.Editor.SetText("wrong") })
	d, ok := u.modal.(*Dialog)
	if !ok || s.Conn != old {
		t.Fatal("not asked about the new login")
	}
	remote := s.Remote
	d.Buttons[1].Action(d)
	if !settled(e, w, h, 5*time.Second, func() bool { return u.modal != nil && u.modal == Modal(u.keyAsk) }) {
		t.Fatalf("the wrong password wasn't tried: state %v", s.State)
	}
	u.closeModal()
	if !settled(e, w, h, 5*time.Second, func() bool { return s.State == sFailed }) {
		t.Fatalf("the wrong password wasn't tried: state %v", s.State)
	}
	save(func(he *hostEditScreen) { he.pass.Editor.SetText("secret") })
	if !settled(e, w, h, 5*time.Second, func() bool { return s.connected() && !s.Remote.loading }) {
		t.Fatal("not connected with the right one")
	}
	if len(u.sessions) != 1 || s.Remote != remote {
		t.Error("the files didn't stay")
	}
}

// TestSessionFollowsHost: an open server takes over a new name and, on a device that joined a sync, the new ID. Its login stays.
func TestSessionFollowsHost(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u := e.u
	i := slices.IndexFunc(u.data.Hosts, func(h store.Host) bool { return h.ID == s.Host.ID })
	u.data.Hosts[i].ID, u.data.Hosts[i].Name, u.data.Hosts[i].Password = "from-the-other", "renamed", "changed there"
	u.dataChanged()
	if s.Host.ID != "from-the-other" || s.Host.Title() != "renamed" || s.Host.Password != "secret" {
		t.Errorf("after the sync: %q %q %q", s.Host.ID, s.Host.Title(), s.Host.Password)
	}
	u.data.Hosts[i].Password = "secret"
	u.browse(u.data.Hosts[i], "")
	e.frame(w, h)
	if len(u.sessions) != 1 {
		t.Errorf("%d sessions of one server", len(u.sessions))
	}

	// Saved twice and both open: when one is deleted elsewhere, its session doesn't become the other.
	twin := u.data.Hosts[i]
	twin.ID = "twin"
	u.data.PutHost(twin)
	u.connect(twin, nil)
	u.data.DeleteHost("twin")
	u.dataChanged()
	if len(u.sessions) != 2 || u.sessions[0].Host.ID == u.sessions[1].Host.ID {
		t.Errorf("%d sessions, IDs %q", len(u.sessions), u.sessions[len(u.sessions)-1].Host.ID)
	}
}

// TestTabInReadingOrder: Tab goes from the host to its port in Arabic too.
func TestTabInReadingOrder(t *testing.T) {
	for _, lang := range []string{"en", "ar"} {
		e, _ := newShotEnv(t, "", lang, "light", 1)
		v, err := store.Open(e.u.plat.DataDir, "correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		e.u.unlocked(v)
		e.u.startNewHost()
		e.frame(1366, 768)
		he := &e.u.hostEdit
		e.router.Source().Execute(key.FocusCmd{Tag: &he.name.Editor})
		e.frame(1366, 768)
		for _, f := range []*Field{he.addr, he.port, he.user} {
			if f == he.user { // "Connect through" is between the two
				e.router.MoveFocus(key.FocusForward)
				e.frame(1366, 768)
			}
			e.router.MoveFocus(key.FocusForward) // what app.Window does with a Tab nobody wants
			e.frame(1366, 768)
			e.frame(1366, 768)
			if !e.router.Source().Focused(&f.Editor) {
				t.Errorf("%s: Tab doesn't reach %q next", lang, f.Label)
			}
		}
	}
}

// TestLockErrorGoes: what was wrong with a password isn't said about the one typed after it.
func TestLockErrorGoes(t *testing.T) {
	e, _ := newShotEnv(t, "", "en", "light", 1)
	l := &e.u.lockScr
	e.frame(1366, 768)
	l.pw.Editor.SetText("wrong one")
	l.submit.Click()
	if !settled(e, 1366, 768, 10*time.Second, func() bool { return !l.busy && l.err != "" }) {
		t.Fatal("nothing said about the wrong password")
	}
	for range 5 {
		e.frame(1366, 768)
	}
	if l.err == "" {
		t.Fatal("gone before anything was typed")
	}
	e.router.Queue(key.EditEvent{Text: "x"})
	e.frame(1366, 768)
	if l.err != "" {
		t.Error("still there while typing")
	}
}

// TestCardsRightClick: a right-click on a server, a key or a tunnel opens the menu of its ⋮ button.
func TestCardsRightClick(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u := e.u
	u.data.Keys = []store.Key{{ID: "k", Name: "work key", Type: "ssh-ed25519"}}
	u.data.Tunnels = []store.Tunnel{{ID: "t", Name: "db", HostID: s.Host.ID, Kind: store.TunnelLocal, BindAddr: "127.0.0.1", BindPort: 1, TargetHost: "127.0.0.1", TargetPort: 2}}
	for _, c := range []struct {
		page Page
		want string
	}{
		{PageKeys, "work key"},
		{PageTunnels, "db"},
		{PageHome, s.Host.Title()},
	} {
		u.navigateRoot(c.page)
		found := false
		for y := float32(120); y < 420 && !found; y += 25 { // somewhere here is the card
			e.frame(w, h)
			e.frame(w, h)
			at := f32.Pt(float32(w)/2, y)
			e.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: at, Buttons: pointer.ButtonSecondary},
				pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at})
			e.frame(w, h)
			if m, ok := u.modal.(*Menu); ok && m.Title == c.want {
				found = true
			}
			u.modal = nil
		}
		if !found {
			t.Errorf("page %v: no menu for %q", c.page, c.want)
		}
	}
}
