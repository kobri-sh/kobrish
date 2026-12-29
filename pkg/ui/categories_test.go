package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

func openEnv(t *testing.T) (*shotEnv, *UI) {
	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 1)
	v, err := store.Open(e.u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	e.u.unlocked(v)
	e.frame(360, 740)
	return e, e.u
}

func shown(groups []catGroup) string {
	var out []string
	for _, g := range groups {
		var n []string
		for _, h := range g.hosts {
			n = append(n, h.ID)
		}
		out = append(out, g.Name+":"+strings.Join(n, ","))
	}
	return strings.Join(out, " ")
}

func TestCategoriesOnPages(t *testing.T) {
	e, u := openEnv(t)
	st := ProState{}
	plain, _ := u.home.groups(u)
	if len(plain) != 1 || len(plain[0].hosts) != 4 {
		t.Fatalf("without categories: %s", shown(plain))
	}
	work := u.data.AddCategory("Work")
	u.data.AddCategory("Home")
	u.setCategory("h2", work.ID)
	u.setCategory("h1", work.ID)
	got, _ := u.home.groups(u)
	if s := shown(got); !strings.HasPrefix(s, "Work:h1,h2 Home: :") { // the star first
		t.Fatal(s)
	}
	e.frame(360, 740)

	// From one category to another, and back to the plain list.
	move := func(host, to string) {
		t.Helper()
		h, _ := u.data.Host(host)
		u.hostMenu(h)
		pick := func(label string) {
			t.Helper()
			for _, it := range u.modal.(*Menu).Items {
				if it.Label == label {
					u.modal = nil
					it.Action()
					return
				}
			}
			t.Fatalf("no %q in the menu", label)
		}
		pick(i18n.T("cat.move"))
		pick(to)
	}
	move("h2", "Home")
	move("h1", i18n.T("cat.none"))
	got, _ = u.home.groups(u)
	if s := shown(got); !strings.HasPrefix(s, "Work: Home:h2 :h1,") {
		t.Fatal(s)
	}
	move("h1", "Work")
	move("h2", "Work")

	// A search shows only categories with a match, unfolded.
	u.home.searching, u.home.search = true, newField("", true)
	u.home.search.Editor.SetText("staging")
	if got, _ = u.home.groups(u); shown(got) != "Work:h2" {
		t.Fatal(shown(got))
	}
	u.home.search.Editor.SetText("nothing like it")
	if got, _ = u.home.groups(u); len(got) != 0 {
		t.Fatal(shown(got))
	}
	e.frame(360, 740)
	u.home.searching = false

	// A phone without Pro: one plain list, also in the trial of sync, and
	// nothing is lost.
	u.plat.ProState = func() ProState { return st }
	u.plat.BuyPro = func(string, func(ProResult)) {}
	for _, end := range []time.Time{{}, time.Now().Add(time.Hour), time.Now().Add(-time.Hour)} {
		st.TrialEnd = end
		if got, _ = u.home.groups(u); len(got) != 1 || shown(got) != shown(plain) {
			t.Fatalf("without Pro: %s", shown(got))
		}
		e.frame(360, 740)
	}
	h, _ := u.data.Host("h1")
	edited := h
	edited.Name = "renamed"
	u.data.EditHost(h, edited)
	if h, _ = u.data.Host("h1"); h.Category != work.ID {
		t.Fatal("an edit without Pro lost the category")
	}
	st.Bought = true
	if got, _ = u.home.groups(u); len(got) != 3 {
		t.Fatalf("with Pro: %s", shown(got))
	}
}

func item(t *testing.T, u *UI, label string) func() {
	t.Helper()
	m, ok := u.modal.(*Menu)
	if !ok {
		t.Fatalf("no menu but %T", u.modal)
	}
	for _, it := range m.Items {
		if it.Label == label {
			return func() { u.modal = nil; it.Action() }
		}
	}
	return nil
}

func offersConnect(u *UI) bool {
	label, _, _ := strings.Cut(i18n.T("cat.connectall"), "(")
	return slices.ContainsFunc(u.modal.(*Menu).Items, func(it MenuItem) bool { return strings.HasPrefix(it.Label, label) })
}

func TestFoldCategories(t *testing.T) {
	e, u := openEnv(t)
	u.page = PageHome
	work, home := u.data.AddCategory("Work"), u.data.AddCategory("Home")
	u.setCategory("h2", work.ID)
	count := func() int {
		groups, searching := u.home.groups(u)
		return len(u.home.cats.groupItems(u, groups, !searching, func(gtx C, h store.Host) D { return D{} }))
	}
	const heads = 1 + 3 // the row to hide all, and Work, Home, General
	if n := count(); n != heads+4 {
		t.Fatalf("%d rows", n)
	}
	u.data.Fold(true, work.ID)
	if n := count(); n != heads+3 {
		t.Fatalf("Work folded: %d rows", n)
	}
	u.data.Fold(true, work.ID, home.ID, "")
	if n := count(); n != heads || len(u.data.Settings.FoldedCats) != 3 {
		t.Fatalf("all folded: %d rows, %q", n, u.data.Settings.FoldedCats)
	}
	e.frame(1280, 800)
	e.frame(360, 740)

	// Kept in the vault; not sent to other devices.
	u.save()
	u.flushSave()
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !v.Data.Folded(work.ID) || !v.Data.Folded("") || v.Data.Shared().Settings.FoldedCats != nil {
		t.Fatalf("saved: %q", v.Data.Settings.FoldedCats)
	}
	v.Close()

	// A search shows what it finds, folded or not.
	u.home.searching, u.home.search = true, newField("", true)
	u.home.search.Editor.SetText("staging")
	if n := count(); n != 2 {
		t.Fatalf("search: %d rows", n)
	}
	u.home.searching = false
	u.data.DeleteCategory(work.ID)
	u.data.Fold(false, "")
	if f := u.data.Settings.FoldedCats; len(f) != 1 || f[0] != home.ID {
		t.Fatalf("left: %q", f)
	}
}

func TestCategoryMenuInFavorites(t *testing.T) {
	_, u := openEnv(t)
	a := u.data.AddCategory("A")
	u.data.AddCategory("B")
	c := u.data.AddCategory("C")
	u.setCategory("h1", a.ID)
	u.setCategory("h2", c.ID)
	groups := []catGroup{{Category: a}, {Category: c}, {}} // B has no favorite
	u.categoryMenu(a, groups)
	if item(t, u, i18n.T("cat.up")) != nil {
		t.Fatal("the first can move up")
	}
	item(t, u, i18n.T("cat.down"))()
	var got string
	for _, x := range u.data.SortedCategories() {
		got += x.Name
	}
	if got != "BCA" {
		t.Fatal(got)
	}
}

// "General" connects like a category, but can't be renamed, moved or deleted.
func TestGeneralMenu(t *testing.T) {
	e, u := openEnv(t)
	u.page = PageHome
	work := u.data.AddCategory("Work")
	u.setCategory("h2", work.ID)
	groups, _ := u.home.groups(u)
	e.frame(1280, 800)
	u.home.cats.rows[""].more.Click()
	e.frame(1280, 800)
	if m, ok := u.modal.(*Menu); !ok || m.Title != i18n.T("cat.none") || !offersConnect(u) {
		t.Fatalf("no menu to connect General: %#v", u.modal)
	}
	for _, l := range []string{"action.rename", "action.delete", "cat.up", "cat.down"} {
		if item(t, u, i18n.T(l)) != nil {
			t.Errorf("General offers %s", l)
		}
	}
	item(t, u, i18n.T("cat.select"))()
	if n := len(groups[len(groups)-1].hosts); len(u.chosenHosts()) != n {
		t.Errorf("%d selected, want %d", len(u.chosenHosts()), n)
	}
}

func TestAddServersToCategory(t *testing.T) {
	e, u := openEnv(t)
	work, home := u.data.AddCategory("Work"), u.data.AddCategory("Home")
	u.setCategory("h2", home.ID)
	groups, _ := u.home.groups(u)
	u.categoryMenu(work, groups)
	if offersConnect(u) {
		t.Fatal("an empty category can be connected")
	}
	item(t, u, i18n.T("cat.addservers"))()
	for _, s := range [][2]int{{360, 740}, {740, 320}, {1280, 800}} {
		e.frame(s[0], s[1])
	}
	d := u.modal.(*Dialog)
	d.press(u, 1) // nothing chosen
	if h, _ := u.data.Host("h2"); u.modal != nil || h.Category != home.ID {
		t.Fatalf("moved %q", h.Category)
	}
}

// Connecting a whole category asks about each new server's key in turn.
func TestConnectAll(t *testing.T) {
	_, u := openEnv(t)
	work := u.data.AddCategory("Work")
	base, _ := u.data.Host("h1")
	u.data.KnownHosts = nil
	const n = 7 // more than the free ones
	for i := range n {
		h := base
		h.ID, h.Name, h.Category = fmt.Sprintf("s%d", i), fmt.Sprintf("s%d", i), work.ID
		u.data.PutHost(h)
	}
	u.categoryMenu(work, []catGroup{{Category: work}})
	page := u.page
	item(t, u, i18n.F("cat.connectall", n))()
	if len(u.sessions) != n || u.page != page || u.active != u.sessions[0] {
		t.Fatalf("%d sessions, page %v", len(u.sessions), u.page)
	}
	asked, waited := 0, 0
	ok := pump(t, u, 20*time.Second, func() bool {
		waited = max(waited, len(u.keyWait))
		if d, ok := u.modal.(*Dialog); ok && len(u.keyWait) == n-1-asked {
			asked++
			d.press(u, 1)
		}
		return !slices.ContainsFunc(u.sessions, func(s *Session) bool { return !s.connected() })
	})
	if !ok || asked != n || waited != n-1 {
		t.Fatalf("connected %v, asked %d, waited %d", ok, asked, waited)
	}
	for _, s := range u.sessions {
		if len(s.Terms) != 0 {
			t.Fatal("a terminal was opened")
		}
	}
	u.categoryMenu(work, []catGroup{{Category: work}})
	if offersConnect(u) {
		t.Fatal("offered again")
	}
	u.modal = nil

	// Without Pro on a phone nothing connects this way.
	u.disconnectAll()
	u.plat.ProState = func() ProState { return ProState{} }
	if u.connectAll(u.data.Hosts); len(u.sessions) != 0 {
		t.Fatal("connected without Pro")
	}
	u.Shutdown()
}

func TestConnectionLimit(t *testing.T) {
	_, u := openEnv(t)
	base, _ := u.data.Host("h1")
	host := func(i int) store.Host {
		h := base
		h.ID, h.Name = fmt.Sprintf("s%d", i), fmt.Sprintf("s%d", i)
		u.data.PutHost(h)
		return h
	}
	wait := func(what string, ok func() bool) {
		t.Helper()
		if !pump(t, u, 10*time.Second, ok) {
			t.Fatal(what)
		}
	}
	conns := func() int { return len(u.otherConns("")) }

	// Desktop and Pro have no limit.
	for i := range freeConns + 1 {
		if u.connect(host(i), nil) == nil {
			t.Fatalf("desktop: server %d refused", i+1)
		}
	}
	st := ProState{Bought: true}
	u.plat.ProState = func() ProState { return st }
	u.plat.BuyPro = func(string, func(ProResult)) {}
	if u.connect(host(90), nil) == nil {
		t.Fatal("Pro: refused")
	}
	wait("connected", func() bool { return !slices.ContainsFunc(u.sessions, func(s *Session) bool { return !s.connected() }) })

	// Pro is gone (refunded): nothing open is closed, and all of it can be used.
	st = ProState{TrialEnd: time.Now().Add(time.Hour)} // the trial is for sync only
	if conns() != freeConns+2 || u.connect(host(0), nil) == nil || u.modal != nil {
		t.Fatalf("open servers: %d, modal %T", conns(), u.modal)
	}
	for conns() > freeConns-1 {
		u.sessions[0].close()
	}

	// The fifth is free, with any number of terminals; the sixth asks.
	if u.connect(host(10), func(s *Session) { s.openTerminal("", false); s.openTerminal("", false) }) == nil {
		t.Fatal("the fifth was refused")
	}
	wait("fifth", func() bool { s := u.active; return s.connected() && len(s.Terms) == 2 })
	u.page = PageHome
	u.browse(host(11), "")
	m, ok := u.modal.(*Menu)
	if !ok || conns() != freeConns || u.page != PageHome || m.Title != i18n.F("limit.title", freeConns) {
		t.Fatalf("the sixth: %d open, page %v, modal %T", conns(), u.page, u.modal)
	}
	if len(m.Items) != 1+freeConns || m.Items[0].Label != i18n.T("pro.get") {
		t.Fatalf("offered: %+v", m.Items)
	}
	first := u.sessions[0]
	u.modal = nil
	m.Items[1].Action() // disconnects one and goes on
	if first.State != sClosed || conns() != freeConns || u.active.Host.ID != "s11" || u.page != PageFiles {
		t.Fatalf("after making room: %d open, active %s, page %v", conns(), u.active.Host.ID, u.page)
	}
	wait("sixth", func() bool { return u.active.connected() })

	// One that dropped is reopened by hand only when there is room, but comes
	// back by itself.
	s := u.active
	s.State = sFailed
	u.connect(host(12), nil)
	u.modal = nil
	s.reopen()
	if s.State != sFailed || u.modal == nil {
		t.Fatalf("reopened over the limit: %v", s.State)
	}
	u.modal = nil
	s.reconnect()
	if s.State != sConnecting || u.modal != nil {
		t.Fatalf("an automatic reconnect was stopped: %v", s.State)
	}
	u.Shutdown()
}

// TestDisconnectAll closes the tabs of one category only, and asks if something
// runs in one of them.
func TestDisconnectAll(t *testing.T) {
	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 1)
	u := e.u
	u.plat.Mobile = false
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	t.Cleanup(u.Shutdown)
	work := u.data.AddCategory("Work")
	u.setCategory("h1", work.ID)
	host, _ := u.data.Host("h1")
	s := u.connect(host, nil)
	if !pump(t, u, 5*time.Second, func() bool { return s.connected() && s.Remote != nil }) {
		t.Fatal("no connection")
	}
	other, _ := u.data.Host("h2")
	x := &Session{u: u, ID: 77, Host: other, State: sFailed}
	u.sessions = append(u.sessions, x)
	menu := func(c store.Category) {
		groups, _ := u.home.groups(u)
		u.categoryMenu(c, groups)
	}
	label := i18n.F("cat.disconnectall", 1)

	rt := &runningTunnel{sess: s}
	u.tunnels["t"] = rt
	menu(work)
	item(t, u, label)()
	d, ok := u.modal.(*Dialog)
	if !ok || !strings.Contains(d.Message, s.Host.Title()) || !strings.Contains(d.Message, i18n.T("close.tunnel")) || len(u.sessions) != 2 {
		t.Fatalf("closed without asking: %#v, %d open", u.modal, len(u.sessions))
	}
	u.modal = nil
	delete(u.tunnels, "t")
	menu(work)
	item(t, u, label)()
	if u.modal != nil || len(u.sessions) != 1 || u.sessions[0] != x {
		t.Fatalf("%d open", len(u.sessions))
	}
	menu(work)
	if item(t, u, label) != nil {
		t.Error("offered with nothing open")
	}
	menu(store.Category{})
	item(t, u, label)() // one that failed has a tab too
	if len(u.sessions) != 0 {
		t.Error("the tab of a failed server stays")
	}
}
