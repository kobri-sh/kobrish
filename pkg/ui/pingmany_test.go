package ui

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/netcheck"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// TestPingHost: the menu's ping looks at nothing but the ping, and offers the whole
// check if nothing answers.
func TestPingHost(t *testing.T) {
	e, _, s, wait := criticalEnv(t, true)
	u := e.u
	h := s.Host
	s.close()
	u.hostMenu(h)
	m := u.modal.(*Menu)
	m.Items[slices.IndexFunc(m.Items, func(it MenuItem) bool { return it.Label == i18n.T("ping.title") })].Action()
	c := u.check
	wait("the replies", func() bool { return c.done })
	if len(c.steps) != 1 || c.tip != "" || c.steps[0].state == checkBad || len(c.d.Buttons) != 2 {
		t.Errorf("%v %q, %d buttons", checkStates(c), c.tip, len(c.d.Buttons))
	}
	c.d.press(u, 1)
	if u.check == c || !u.check.ping || c.ctx.Err() == nil {
		t.Error("Again starts no other ping")
	}
	u.closeModal()

	h.Addr = "no-such-host.invalid"
	u.data.PutHost(h)
	u.pingHost(h)
	c = u.check
	wait("no such name", func() bool { return c.done })
	c.check.Click()
	wait("the whole check", func() bool { return u.check != nil && !u.check.ping && u.check.done })
	u.closeModal()
	if u.check != nil || u.modal != nil {
		t.Error("something is still open")
	}
}

// TestPingAll: every server gets its line, those without an answer come first, and
// one that is opened leads back to the list.
func TestPingAll(t *testing.T) {
	e, _, wait := viaEnv(t, true)
	u := e.u
	b := host(t, u, "b2")
	b.Port = closedPort(t)
	u.data.PutHost(b)
	u.data.PutHost(store.Host{ID: "x", Name: "x", Addr: "no-such-host.invalid"})
	u.pingAll("General", u.data.Hosts)
	c := u.check
	wait("all lines", func() bool {
		trustAll(u)
		return c.done && u.modal == Modal(c.d)
	})
	var bad []string
	for _, r := range c.many.rows {
		if r.step.state == checkBad {
			bad = append(bad, r.host.ID)
		}
	}
	slices.Sort(bad)
	if !slices.Equal(bad, []string{"b2", "x"}) || c.many.ended != 5 {
		t.Errorf("without an answer: %v, %d ended", bad, c.many.ended)
	}
	for i, r := range c.many.rows {
		if (r.step.state == checkBad) != (i < 2) {
			t.Errorf("line %d is %s: %v %s", i, r.host.ID, r.step.state, r.step.val)
		}
	}
	e.frame(360, 740)
	c.many.rows[0].click.Click()
	wait("one of them", func() bool { return u.check != c })
	one := u.check
	if one.host.ID != c.many.rows[0].host.ID || !one.ping {
		t.Errorf("opened %s", one.host.ID)
	}
	u.closeModal()
	if u.check != c || u.modal != Modal(c.d) || one.ctx.Err() == nil {
		t.Error("closing it doesn't lead back")
	}
	e.frame(360, 740)
	u.closeModal()
	if u.check != nil || c.ctx.Err() == nil || len(u.gates) != 0 {
		t.Error("still runs")
	}

	// Locking ends both.
	u.pingAll("General", u.data.Hosts)
	c = u.check
	u.openCheck(host(t, u, "gate"), true, c)
	one = u.check
	u.lock()
	if u.check != nil || c.ctx.Err() == nil || one.ctx.Err() == nil {
		t.Error("runs while locked")
	}
}

// TestPingThousand: a category of 1000 stays a short list on screen.
func TestPingThousand(t *testing.T) {
	e, _, s, wait := criticalEnv(t, true)
	u := e.u
	s.close()
	var hosts []store.Host
	for i := range 1000 {
		h := store.Host{ID: fmt.Sprint("h", i), Name: fmt.Sprint("server-", i), Addr: "127.0.0.1", Port: 22}
		hosts = append(hosts, h)
	}
	u.data.Hosts = hosts
	u.pingAll("Many", hosts)
	c := u.check
	wait("the first ones", func() bool { return c.many.ended >= 40 })
	e.frame(360, 740)
	if n := c.many.list.Position.Count; n > 15 {
		t.Errorf("%d lines drawn", n)
	}
	u.closeModal()
	was := c.many.ended
	wait("nothing more", func() bool { return true })
	if c.many.ended != was {
		t.Error("goes on after closing")
	}
}

func TestPingShots(t *testing.T) {
	dir := os.Getenv("CHECK_SHOTS")
	if dir == "" {
		t.Skip("set CHECK_SHOTS")
	}
	for _, mobile := range []bool{true, false} {
		e, _, s, _ := criticalEnv(t, mobile)
		u, w, h, tag := e.u, 1100, 740, "d"
		if mobile {
			w, h, tag = 360, 800, "p"
			u.plat.ProState = func() ProState { return ProState{Bought: true} }
		}
		e.out = dir
		s.close()
		u.sessions, u.active = nil, nil
		u.data.Categories = []store.Category{{ID: "c1", Name: "Production"}}
		u.data.Networks = []store.Network{{ID: "net", Name: "Office", Gates: []string{"web-1"}}}
		u.data.Hosts = nil
		for i, n := range []string{"web-1", "web-2", "db-1", "db-2", "cache-1", "backup"} {
			x := store.Host{ID: n, Name: n, Addr: fmt.Sprintf("192.0.2.%d", 10+i), Port: 22, User: "deploy", Category: "c1"}
			if n == "backup" {
				x.Net = "net"
			}
			u.data.PutHost(x)
		}
		web := host(t, u, "web-1")
		for _, l := range []string{"en", "ar"} {
			u.prefs.Language = l
			u.applyPrefs()
			u.navigateRoot(PageHome)
			shoot := func(n string) { e.shoot(tag+"-"+l+"-"+n, w, h); u.closeModal() }
			u.hostMenu(web)
			shoot("1menu")
			for n, kind := range map[string]netcheck.Kind{"2ok": netcheck.Answered, "3bad": netcheck.Silent} {
				u.pingHost(web)
				c := u.check
				c.cancel()
				sum := netcheck.Summary{Sent: 4}
				if kind == netcheck.Answered {
					sum.Answered, sum.Average = 4, 23e6
				}
				p := c.steps[0]
				p.lines = nil
				for i := range 4 {
					p.lines = append(p.lines, netcheck.Reply{Seq: i + 1, Kind: kind, TTL: 54, Time: 224e5}.String())
				}
				p.showPing(sum)
				c.finish("", sum.Answered > 0)
				shoot(n)
			}
			groups, _ := u.home.groups(u)
			u.categoryMenu(store.Category{ID: "c1"}, groups)
			shoot("4cat")
			u.pingAll("Production", u.data.Hosts)
			c := u.check
			c.cancel()
			for i, r := range c.many.rows[:4] {
				if r.host.ID == "db-2" {
					c.pinged(r, checkBad, i18n.T("ck.noanswer"))
					continue
				}
				c.pinged(r, checkGood, i18n.F("ping.ms", 21+3*i))
			}
			c.many.rows[4].step.state, c.many.rows[5].step.state = checkRuns, checkRuns
			e.shoot(tag+"-"+l+"-5run", w, h)
			c.pinged(c.many.rows[4], checkGood, i18n.F("ping.ms", 33))
			c.pinged(c.many.rows[5], checkBad, i18n.T("ping.gate"))
			c.done = true
			c.sortRows()
			shoot("6done")
		}
	}
}
