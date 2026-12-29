package ui

import (
	"fmt"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// offeredFor returns what the open Pro offer says first, and closes it.
func offeredFor(u *UI) string {
	m, ok := u.modal.(*Menu)
	u.modal = nil
	if !ok || m.Title != i18n.T("pro.title") {
		return ""
	}
	return m.Subtitle
}

// TestSavedServersLimit: without Pro a phone adds up to freeHosts servers. More that are
// there stay, work and can be edited; the trial of sync doesn't lift it.
func TestSavedServersLimit(t *testing.T) {
	u := lanUI(t, "password h")
	add := func(n int) {
		for range n {
			i := len(u.data.Hosts)
			u.data.PutHost(store.Host{Name: fmt.Sprint("s", i), Addr: fmt.Sprint("10.0.0.", i), Port: 22, User: "x"})
		}
	}
	u.data.Hosts = nil
	form := func() bool {
		u.page, u.hostEdit = PageHome, hostEditScreen{}
		u.startNewHost()
		ok := u.page == PageHostEdit
		u.page = PageHome
		return ok
	}
	duplicate := func() int {
		u.modal = nil
		u.hostMenu(u.data.Hosts[0])
		m := u.modal.(*Menu)
		u.modal = nil
		for _, it := range m.Items {
			if it.Label == i18n.T("hosts.duplicate") {
				it.Action()
			}
		}
		return len(u.data.Hosts)
	}

	add(freeHosts + 3)
	if !form() || duplicate() != freeHosts+4 {
		t.Fatal("a limit on a computer")
	}

	st := ProState{TrialDays: 30, TrialEnd: time.Now().Add(time.Hour)}
	u.plat.ProState = func() ProState { return st }
	u.plat.BuyPro = func(string, func(ProResult)) {}
	why := i18n.F("limit.hosts", freeHosts)
	if form() || offeredFor(u) != why {
		t.Error("added beyond the limit")
	}
	if n := duplicate(); n != freeHosts+4 || offeredFor(u) != why {
		t.Errorf("duplicated beyond the limit: %d", n)
	}
	// All of them are shown and can be edited.
	n := 0
	for _, g := range u.groupHosts(append([]store.Host(nil), u.data.Hosts...), false) {
		n += len(g.hosts)
	}
	if n != freeHosts+4 {
		t.Errorf("%d servers shown", n)
	}
	u.editHost(u.data.Hosts[freeHosts+1])
	if u.page != PageHostEdit || u.modal != nil {
		t.Error("one over the limit can't be edited")
	}
	u.hostEdit.name.Editor.SetText("renamed")
	if h, ok := u.hostEdit.store(u); !ok || h.Name != "renamed" || len(u.data.Hosts) != freeHosts+4 {
		t.Error("one over the limit can't be saved")
	}
	u.modal = nil

	// Below it there is room again, for the seventh too.
	u.data.Hosts = u.data.Hosts[:freeHosts-1]
	if !form() || duplicate() != freeHosts {
		t.Error("no room for the last free one")
	}
	if form() || offeredFor(u) != why {
		t.Error("one more than the free ones")
	}
	st.Bought = true
	if !form() || duplicate() != freeHosts+1 {
		t.Error("a limit with Pro")
	}
}

// TestCopyBetweenPro: on phones pasting from one server into another needs Pro; on one
// server, to it and from it doesn't. What was copied is kept.
func TestCopyBetweenPro(t *testing.T) {
	p := newPasteEnv(t)
	u, a := p.u, p.s
	h := a.Host
	h.ID, h.Name, h.Addr = "", "other", "localhost" // the same machine under another name
	h = u.data.PutHost(h)
	kh := u.data.KnownHosts
	for _, k := range kh { // no question about its key
		k.Host = "localhost"
		u.data.KnownHosts = append(u.data.KnownHosts, k)
	}
	o := u.connect(h, nil)
	p.wait("the second server", func() bool {
		if d, ok := u.modal.(*Dialog); ok {
			d.press(u, len(d.Buttons)-1)
		}
		return o.connected() && o.Remote != nil && !o.Remote.loading && o.Remote.Path != ""
	})
	u.modal = nil
	from, to, here := t.TempDir(), t.TempDir(), t.TempDir()
	put(t, from+"/f", "text")
	put(t, here+"/l", "local")
	a.Remote.open(from)
	o.Remote.open(to)
	u.local.open(here)
	p.wait("the folders", func() bool {
		return len(a.Remote.view) == 1 && a.Remote.Path == from && o.Remote.Path == to && !o.Remote.loading && len(u.local.view) == 1 && u.local.Path == here
	})

	st := ProState{TrialDays: 30, TrialEnd: time.Now().Add(time.Hour)}
	u.plat.ProState = func() ProState { return st }
	u.plat.BuyPro = func(string, func(ProResult)) {}
	for _, cut := range []bool{false, true} {
		a.Remote.selectOnly(from + "/f")
		a.Remote.toClip(a.Remote.selection(), cut)
		o.Remote.paste()
		if offeredFor(u) != i18n.T("pro.whycopy") || u.clip == nil {
			t.Fatalf("cut %v: not offered, or what was copied is lost", cut)
		}
		if n, _ := u.queue.Active(); n != 0 || get(to+"/f") != "" {
			t.Fatal("copied without Pro")
		}
	}
	// The same account saved twice is one server.
	addr := o.Host.Addr
	o.Host.Addr = a.Host.Addr
	a.Remote.toClip(a.Remote.selection(), false)
	o.Remote.paste()
	p.wait("the copy to the same server", func() bool { return get(to+"/f") == "text" })
	p.idle(o.Remote)
	o.Host.Addr = addr

	// Down, up and within a server.
	u.local.paste()
	p.wait("the download", func() bool { return get(here+"/f") == "text" })
	p.idle(u.local)
	u.local.selectOnly(here + "/l")
	u.local.toClip(u.local.selection(), false)
	o.Remote.paste()
	p.wait("the upload", func() bool { return get(to+"/l") == "local" })
	p.idle(o.Remote)
	a.Remote.selectOnly(from + "/f")
	a.Remote.toClip(a.Remote.selection(), false)
	a.Remote.paste()
	p.wait("the copy beside it", func() bool { return get(from+"/f (2)") == "text" })
	p.idle(a.Remote)
	if u.modal != nil {
		t.Fatalf("a question: %T", u.modal)
	}

	st.Bought = true
	put(t, from+"/g", "pro")
	a.Remote.refreshSoon()
	p.wait("the list", func() bool { return len(a.Remote.view) == 3 })
	a.Remote.selectOnly(from + "/g")
	a.Remote.toClip(a.Remote.selection(), false)
	o.Remote.paste()
	p.wait("the copy with Pro", func() bool { return get(to+"/g") == "pro" })
	p.idle(o.Remote)
}
