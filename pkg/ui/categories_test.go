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
	u.home.tab = 1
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

func TestConnectionLimit(t *testing.T) {
	_, u := openEnv(t)
	base, _ := u.data.Host("h1")
	host := func(i int) store.Host {
		h := base
		h.ID, h.Name = fmt.Sprintf("s%d", i), fmt.Sprintf("s%d", i)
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
