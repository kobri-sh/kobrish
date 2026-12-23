package ui

import (
	"fmt"
	"image"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

func chosen(u *UI) string {
	var out []string
	for _, h := range u.chosenHosts() {
		out = append(out, h.ID)
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

func TestSelectServers(t *testing.T) {
	e, u := openEnv(t)
	for _, size := range []image.Point{{X: 1280, Y: 800}, {X: 360, Y: 740}, {X: 800, Y: 700}, {X: 740, Y: 320}} {
		for _, p := range []Page{PageHome, PageFavorites} {
			u.page, u.home.tab = p, 1
			for _, h := range u.data.Hosts {
				u.setFavorite(h.ID, true)
			}
			e.frame(size.X, size.Y)
			order := slices.Clone(u.hostSel.order)
			if len(order) != 4 {
				t.Fatalf("%v %v: %d servers", size, p, len(order))
			}
			row := func(i int) *hostRowW {
				if p == PageFavorites {
					return u.favScr.hosts[order[i]]
				}
				return u.home.hosts[order[i]]
			}
			u.hostSel.set(true, order[0])
			u.hostSel.anchor = order[0]
			e.frame(size.X, size.Y)
			if got := u.phoneSelecting(); got != (size.X != 1280) {
				t.Fatalf("%v: phoneSelecting %v", size, got)
			}
			row(1).click.Click() // selects instead of connecting
			e.frame(size.X, size.Y)
			if n := len(u.chosenHosts()); n != 2 || len(u.sessions) != 0 {
				t.Fatalf("%v: %d selected, %d sessions", size, n, len(u.sessions))
			}
			u.hostSel.allBtn.Click()
			e.frame(size.X, size.Y)
			if n := len(u.chosenHosts()); n != 4 {
				t.Fatalf("all: %d", n)
			}
			// Back clears before it leaves the page.
			if !u.goBack() || u.selectingHosts() || u.page != p {
				t.Fatal("back")
			}
			u.hostSel.set(true, order...)
			u.page = PageKeys
			e.frame(size.X, size.Y)
			u.page = p
			e.frame(size.X, size.Y)
			if u.selectingHosts() {
				t.Fatal("a selection outlived its page")
			}
		}
	}
}

// Ctrl and Shift with the mouse, and holding a finger on a card.
func TestSelectServersByPointer(t *testing.T) {
	e, u := openEnv(t)
	u.page, u.home.tab = PageHome, 1
	w, h := 1280, 800
	press := func(y int, mod key.Modifiers, hold time.Duration) {
		e.frame(w, h)
		at := f32.Pt(float32(w)/2, float32(y))
		src, id := pointer.Mouse, pointer.ID(1)
		e.router.Queue(pointer.Event{Kind: pointer.Press, Source: src, PointerID: id, Buttons: pointer.ButtonPrimary, Position: at, Modifiers: mod})
		e.frame(w, h)
		if hold > 0 {
			time.Sleep(hold)
			e.frame(w, h)
		}
		e.router.Queue(pointer.Event{Kind: pointer.Release, Source: src, PointerID: id, Position: at, Modifiers: mod})
		e.frame(w, h)
		e.frame(w, h)
	}
	e.frame(w, h)
	// Where the cards are: ask with Ctrl down the page.
	ys := map[string]int{}
	for y := 60; y < h-60; y += 12 {
		press(y, key.ModShortcut, 0)
		if c := u.chosenHosts(); len(c) == 1 {
			if _, ok := ys[c[0].ID]; !ok {
				ys[c[0].ID] = y + 12
			}
		}
		u.hostSel.clear()
		u.modal = nil
		u.page, u.home.tab = PageHome, 1
	}
	order := slices.Clone(u.hostSel.order)
	if len(ys) != 4 || len(u.sessions) != 0 {
		t.Fatalf("cards found at %v, %d sessions", ys, len(u.sessions))
	}
	press(ys[order[0]], key.ModShortcut, 0)
	press(ys[order[2]], key.ModShift, 0)
	if n := len(u.chosenHosts()); n != 3 || u.hostSel.on[order[3]] {
		t.Fatalf("shift: %s", chosen(u))
	}
	press(ys[order[1]], key.ModShortcut, 0)
	if n := len(u.chosenHosts()); n != 2 || u.hostSel.on[order[1]] {
		t.Fatalf("ctrl again: %s", chosen(u))
	}
	u.hostSel.clear()
	w, h = 1280, 800
	press(ys[order[3]], 0, 500*time.Millisecond)
	if chosen(u) != order[3] || len(u.sessions) != 0 {
		t.Fatalf("hold: %q, %d sessions", chosen(u), len(u.sessions))
	}
	press(ys[order[3]], 0, 0) // the next click counts, and ends the selection
	if u.selectingHosts() || len(u.sessions) != 0 {
		t.Fatalf("after holding: %q", chosen(u))
	}
}

func TestDeleteServers(t *testing.T) {
	e, u := openEnv(t)
	u.page, u.home.tab = PageHome, 1
	e.frame(360, 740)
	u.hostSel.set(true, "h1", "h3")
	e.frame(360, 740)
	u.hostSel.delBtn.Click()
	e.frame(360, 740)
	d := u.modal.(*Dialog)
	h1, _ := u.data.Host("h1")
	if len(u.data.Hosts) != 4 || !strings.Contains(d.Message, h1.Title()) || strings.Contains(d.Message, i18n.T("hosts.deletesync")) || !d.NoEnter {
		t.Fatalf("asked %q", d.Message)
	}
	d.press(u, 0)
	if len(u.data.Hosts) != 4 || len(u.chosenHosts()) != 2 {
		t.Fatal("cancel deleted or deselected")
	}
	cfg, err := store.NewLANSyncConfig()
	if err != nil {
		t.Fatal(err)
	}
	u.data.Sync = &cfg
	u.deleteHosts(u.chosenHosts())
	if !strings.Contains(u.modal.(*Dialog).Message, i18n.T("hosts.deletesync")) {
		t.Fatal("sync isn't mentioned")
	}
	u.data.Sync = nil
	u.deleteHosts(u.chosenHosts())
	u.modal.(*Dialog).press(u, 1)
	_, a := u.data.Host("h1")
	_, b := u.data.Host("h3")
	if a || b || len(u.data.Hosts) != 2 || u.selectingHosts() {
		t.Fatalf("%d left", len(u.data.Hosts))
	}
	for _, tn := range u.data.Tunnels {
		if tn.HostID == "h1" {
			t.Fatal("its tunnel stayed")
		}
	}
}

func TestChosenMenu(t *testing.T) {
	e, u := openEnv(t)
	u.page, u.home.tab = PageHome, 1
	work := u.data.AddCategory("Work")
	e.frame(360, 740)
	u.hostSel.set(true, "h2", "h3")
	u.setFavorite("h2", true)
	u.setFavorite("h3", false)
	u.chosenMenu(u.chosenHosts())
	if item(t, u, i18n.T("hosts.unfavorite")) == nil {
		t.Fatal("one is a favorite")
	}
	item(t, u, i18n.T("hosts.favorite"))()
	u.hostSel.set(true, "h2", "h3")
	u.chosenMenu(u.chosenHosts())
	item(t, u, i18n.T("cat.move"))()
	item(t, u, "Work")()
	for _, id := range []string{"h2", "h3"} {
		if h, _ := u.data.Host(id); !h.Favorite || h.Category != work.ID {
			t.Fatalf("%s: %+v", id, h)
		}
	}
	u.plat.ProState = func() ProState { return ProState{TrialEnd: time.Now().Add(time.Hour)} }
	e.frame(360, 740)
	u.hostSel.set(true, "h2")
	u.chosenMenu(u.chosenHosts())
	if item(t, u, i18n.T("cat.move")) != nil {
		t.Fatal("categories without Pro")
	}
}

// Connecting and disconnecting several; without Pro one question about the limit.
func TestConnectChosen(t *testing.T) {
	e, u := openEnv(t)
	u.page, u.home.tab = PageHome, 1
	base, _ := u.data.Host("h1")
	u.data.Hosts = nil
	const n = 7
	for i := range n {
		h := base
		h.ID, h.Name = fmt.Sprintf("s%d", i), fmt.Sprintf("s%d", i)
		u.data.PutHost(h)
	}
	st := ProState{}
	u.plat.ProState = func() ProState { return st }
	u.plat.BuyPro = func(string, func(ProResult)) {}
	e.frame(360, 740)
	all := func() []store.Host {
		u.hostSel.set(true, u.hostSel.all...)
		return u.chosenHosts()
	}
	u.connectChosen(all())
	m := u.modal.(*Menu)
	if len(u.sessions) != 0 || len(m.Items) != 2 {
		t.Fatalf("%d sessions, %d items", len(u.sessions), len(m.Items))
	}
	u.modal = nil
	m.Items[1].Action()
	if len(u.sessions) != freeConns || u.modal != nil || u.page != PageHome {
		t.Fatalf("%d sessions, modal %T", len(u.sessions), u.modal)
	}
	ok := pump(t, u, 20*time.Second, func() bool {
		return !slices.ContainsFunc(u.sessions, func(s *Session) bool { return !s.connected() })
	})
	if !ok {
		t.Fatal("not connected")
	}
	e.frame(360, 740)
	if a := u.hostSelActions(all()); len(a) != 3 {
		t.Fatalf("%d actions for a mixed selection", len(a))
	}
	// Full: closing one makes room for one.
	u.connectChosen(u.offline(u.data.Hosts)[:1])
	m = u.modal.(*Menu)
	if len(m.Items) != 1+freeConns {
		t.Fatalf("full: %d items", len(m.Items))
	}
	u.modal = nil
	m.Items[1].Action()
	if len(u.otherConns("")) != freeConns || u.modal != nil {
		t.Fatalf("%d open", len(u.otherConns("")))
	}
	all()
	u.hostSel.discBtn.Click()
	e.frame(360, 740)
	if len(u.otherConns("")) != 0 || len(u.data.Hosts) != n || u.selectingHosts() {
		t.Fatalf("%d still open", len(u.otherConns("")))
	}
	st.Bought = true
	u.connectChosen(u.data.Hosts)
	if len(u.sessions) != n || u.modal != nil {
		t.Fatalf("Pro: %d sessions", len(u.sessions))
	}
	u.Shutdown()
}

// TestHostSelectShots renders the selection to $HOSTSEL_SHOTS.
func TestHostSelectShots(t *testing.T) {
	out := os.Getenv("HOSTSEL_SHOTS")
	if out == "" {
		t.Skip("HOSTSEL_SHOTS not set")
	}
	for _, lang := range []string{"en", "ar"} {
		e, _ := newShotEnv(t, out, lang, map[string]string{"en": "light", "ar": "dark"}[lang], 1)
		u := e.u
		v, err := store.Open(u.plat.DataDir, "correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		u.unlocked(v)
		h, _ := u.data.Host("h1")
		u.connect(h, nil)
		e.settle(1280, 800, 5*time.Second, func() bool { return u.active.connected() })
		u.page, u.home.tab = PageHome, 1
		e.frame(1280, 800)
		u.hostSel.set(true, "h1", "h3")
		e.shoot("sel-desk-"+lang, 1280, 800)
		for _, w := range []int{320, 400} {
			e.shoot("sel-phone-"+lang+"-"+itoa(w), w, 740)
		}
		u.deleteHosts(u.chosenHosts())
		e.shoot("sel-delete-"+lang, 400, 740)
		u.modal = nil
		u.chosenMenu(u.chosenHosts())
		e.shoot("sel-menu-"+lang, 400, 740)
		u.modal = nil
		u.plat.ProState = func() ProState { return ProState{} }
		u.plat.BuyPro = func(string, func(ProResult)) {}
		for i := range 6 {
			c := h
			c.ID, c.Name = "x"+itoa(i), "server-"+itoa(i)
			u.data.PutHost(c)
		}
		u.connectChosen(u.data.Hosts)
		e.shoot("sel-limit-"+lang, 400, 740)
		u.Shutdown()
	}
}
