package ui

import (
	"errors"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/netcheck"
	"github.com/kobri-sh/kobrish/pkg/store"
)

func closedPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func checkStates(c *hostCheck) (out []checkState) {
	for _, s := range c.steps {
		out = append(out, s.state)
	}
	return out
}

// TestCheckHere: what a check from this device says, and that it leaves nothing
// behind.
func TestCheckHere(t *testing.T) {
	for _, mobile := range []bool{false, true} {
		e, srv, s, wait := criticalEnv(t, mobile)
		u := e.u
		h := s.Host
		s.close()
		var logins atomic.Int32
		srv.Change(func(c *ssh.ServerConfig) {
			c.AuthLogCallback = func(ssh.ConnMetadata, string, error) { logins.Add(1) }
		})
		u.checkHost(h)
		c := u.check
		wait("open", func() bool { return c.done })
		if !c.good || c.tip != i18n.T("ck.tip.ok") || len(c.steps) != 3 || c.steps[2].state != checkGood {
			t.Errorf("open: %v %q", checkStates(c), c.tip)
		}
		if p := c.steps[1]; p.state == checkGood && len(p.lines) != netcheck.Tries+1 {
			t.Errorf("reply %q", p.lines)
		}
		if logins.Load() != 0 {
			t.Error("it tried to sign in")
		}
		c.steps[1].copy.Click()
		e.frame(400, 700)

		// Edit and look again: another port, where nothing is.
		h.Port = closedPort(t)
		u.data.PutHost(h)
		c.d.press(u, 2)
		c = u.check
		if c == nil || u.modal != Modal(c.d) {
			t.Fatal("no second check")
		}
		wait("refused", func() bool { return c.done })
		if c.good || c.tip != i18n.T("ck.tip.refused") || c.steps[2].val != i18n.T("ck.refused") || c.steps[1].state == checkBad {
			t.Errorf("refused: %v %q", checkStates(c), c.tip)
		}
		c.d.press(u, 1)
		if u.check != nil || u.modal != nil || u.page != PageHostEdit {
			t.Errorf("Edit leads to page %v, modal %T", u.page, u.modal)
		}

		h.Addr = "no-such-host.invalid"
		u.data.PutHost(h)
		u.checkHost(h)
		c = u.check
		wait("name", func() bool { return c.done })
		if len(c.steps) != 1 || c.steps[0].state != checkBad || c.tip != i18n.T("ck.tip.name") {
			t.Errorf("name: %v %q", checkStates(c), c.tip)
		}

		// Closing and locking end one that runs.
		for _, end := range []func(){func() { u.closeModal() }, u.lock} {
			u.checkHost(h)
			c = u.check
			end()
			if u.check != nil || c.ctx.Err() == nil {
				t.Error("still runs")
			}
		}
	}
}

// TestCheckFailedPage: the button is beside Retry and Edit, for files and
// terminals.
func TestCheckFailedPage(t *testing.T) {
	e, _, s, _ := criticalEnv(t, true)
	u := e.u
	h := s.Host
	s.close()
	f := fakeSessions(u, 1, sFailed)[0]
	f.Host = h
	u.sessions, u.active = []*Session{f}, f
	for page, press := range map[Page]func(){PageFiles: u.files.check.Click, PageTerminal: u.termScr.check.Click} {
		u.navigateRoot(page)
		e.frame(360, 740)
		press()
		e.frame(360, 740)
		if u.check == nil || u.check.host.ID != h.ID {
			t.Errorf("page %v: no check", page)
		}
		u.closeModal()
	}
}

// TestCheckGates: the gateway first, then the port as it sees it. A question of
// the gateway comes in between, and the check returns after it.
func TestCheckGates(t *testing.T) {
	e, gs, wait := viaEnv(t, false)
	u := e.u
	gate := host(t, u, "gate")
	pw := gate.Password
	gate.Password = ""
	u.data.PutHost(gate)
	u.checkHost(host(t, u, "b1"))
	c := u.check
	asked := false
	wait("through the gate", func() bool {
		if d, ok := u.modal.(*Dialog); ok && d != c.d {
			if len(d.Fields) > 0 {
				asked = true
				d.Fields[0].Editor.SetText(pw)
			}
			d.press(u, len(d.Buttons)-1)
		}
		return c.done && u.modal == Modal(c.d)
	})
	if !asked || !c.good || !slices.Equal(checkStates(c), []checkState{checkGood, checkGood}) {
		t.Errorf("asked %v: %v %q", asked, checkStates(c), c.tip)
	}
	u.closeModal()
	if len(u.gates) != 0 {
		t.Error("the typed password is kept")
	}

	gate.Password = pw
	u.data.PutHost(gate)
	b := host(t, u, "b1")
	b.Port = closedPort(t)
	u.data.PutHost(b)
	u.checkHost(b)
	c = u.check
	wait("nothing behind it", func() bool { return c.done })
	if c.good || !slices.Equal(checkStates(c), []checkState{checkGood, checkBad}) || c.tip != i18n.T("ck.tip.refused") && !strings.Contains(c.tip, "gate") {
		t.Errorf("%v %q", checkStates(c), c.tip)
	}
	u.closeModal()

	gate.Port = closedPort(t)
	u.data.PutHost(gate)
	u.checkHost(b)
	c = u.check
	wait("no gate", func() bool { return c.done })
	if c.good || !slices.Equal(checkStates(c), []checkState{checkBad}) || c.tip != i18n.F("ck.tip.gate", i18n.Keep("gate")) {
		t.Errorf("%v %q", checkStates(c), c.tip)
	}
	u.closeModal()

	// "Only when needed": from here first, then the gateway.
	gate.Port = gs.Port
	u.data.PutHost(gate)
	n, _ := u.data.Network("net")
	n.Auto = true
	u.data.Networks = []store.Network{n}
	u.checkHost(b)
	c = u.check
	wait("both ways", func() bool { return c.done })
	if len(c.steps) != 5 || c.good {
		t.Errorf("%v %q", checkStates(c), c.tip)
	}
}

func TestCheckTip(t *testing.T) {
	refused, timeout := errors.New("connect: connection refused"), errors.New("i/o timeout")
	from := netip.MustParseAddr("192.0.2.1")
	for _, c := range []struct {
		sum  netcheck.Summary
		p    netcheck.Port
		want string
	}{
		{netcheck.Summary{}, netcheck.Port{SSH: true}, "ck.tip.ok"},
		{netcheck.Summary{}, netcheck.Port{}, "ck.tip.notssh"},
		{netcheck.Summary{Answered: 4}, netcheck.Port{Err: refused}, "ck.tip.refused"},
		{netcheck.Summary{}, netcheck.Port{Err: refused}, "ck.tip.refused"},
		{netcheck.Summary{Answered: 1}, netcheck.Port{Err: timeout}, "ck.tip.firewall"},
		{netcheck.Summary{Unreachable: 1}, netcheck.Port{Err: timeout}, "ck.tip.nothing"},
		{netcheck.Summary{Unreachable: 4}, netcheck.Port{Err: errors.New("connect: network is unreachable")}, "ck.tip.offline"},
		{netcheck.Summary{}, netcheck.Port{Err: timeout}, "ck.tip.silent"},
	} {
		if tip, good := checkTip(c.sum, c.p); tip != i18n.T(c.want) || good != (c.want == "ck.tip.ok") {
			t.Errorf("%s: %q", c.want, tip)
		}
	}
	if tip, _ := checkTip(netcheck.Summary{Unreachable: 1, From: from}, netcheck.Port{Err: timeout}); !strings.Contains(tip, "192.0.2.1") {
		t.Error(tip)
	}
}

// TestCheckShots renders it with CHECK_SHOTS=<abs dir>.
func TestCheckShots(t *testing.T) {
	dir := os.Getenv("CHECK_SHOTS")
	if dir == "" {
		t.Skip("set CHECK_SHOTS")
	}
	for _, mobile := range []bool{true, false} {
		e, _, s, _ := criticalEnv(t, mobile)
		u, w, h, tag := e.u, 1100, 740, "d"
		if mobile {
			w, h, tag = 360, 740, "p"
			u.plat.ProState = func() ProState { return ProState{Bought: true} }
		}
		e.out = dir
		s.close()
		web := store.Host{ID: "w1", Name: "web-1", Addr: "192.0.2.10", Port: 22, User: "deploy"}
		u.data.PutHost(web)
		for _, l := range []string{"en", "ar"} {
			u.prefs.Language = l
			u.applyPrefs()
			f := fakeSessions(u, 1, sFailed)[0]
			f.Host, f.Err = web, i18n.T("err.timeout")
			u.sessions, u.active = []*Session{f}, f
			u.navigateRoot(PageFiles)
			e.shoot(tag+"-"+l+"-1fail", w, h)
			show := func(name string, fill func(c *hostCheck)) {
				u.checkHost(web)
				c := u.check
				c.cancel()
				c.steps = nil
				fill(c)
				e.shoot(tag+"-"+l+"-"+name, w, h)
				u.closeModal()
			}
			here := func(c *hostCheck, sum netcheck.Summary, p netcheck.Port, reply func(n int) netcheck.Reply) {
				a := c.step(checkGood, i18n.T("ck.addr"))
				a.val = web.Addr
				ping, port := c.step(checkRuns, "Ping"), c.portStep(checkRuns)
				for n := 1; n <= sum.Sent; n++ {
					ping.lines = append(ping.lines, reply(n).String())
				}
				ping.showPing(sum)
				port.showPort(p)
				if p.Err == nil && sum.Answered == 0 {
					ping.state, ping.val = checkUnsure, i18n.T("ck.ping.blocked")
				}
				c.finish(checkTip(sum, p))
			}
			show("2refused", func(c *hostCheck) {
				here(c, netcheck.Summary{Sent: 4, Answered: 4, Average: 23e6}, netcheck.Port{Err: errors.New("connection refused")},
					func(n int) netcheck.Reply {
						return netcheck.Reply{Seq: n, Kind: netcheck.Answered, TTL: 54, Time: 224e5}
					})
			})
			from := netip.MustParseAddr("192.0.2.1")
			show("3router", func(c *hostCheck) {
				here(c, netcheck.Summary{Sent: 4, Unreachable: 4, From: from}, netcheck.Port{Err: errors.New("i/o timeout")},
					func(n int) netcheck.Reply {
						return netcheck.Reply{Seq: n, Kind: netcheck.Unreachable, From: from}
					})
			})
			show("4open", func(c *hostCheck) {
				here(c, netcheck.Summary{Sent: 4}, netcheck.Port{SSH: true, Took: 24e6}, func(n int) netcheck.Reply { return netcheck.Reply{Seq: n} })
			})
			show("5gate", func(c *hostCheck) {
				g := c.step(checkGood, i18n.F("ck.gate", i18n.Keep("office-gateway")))
				g.val = i18n.F("ck.gate.ok", 18)
				c.portStep(checkBad).val = i18n.T("ck.noanswer")
				c.finish(i18n.F("ck.tip.beyond", i18n.Keep("office-gateway")), false)
			})
			u.navigateRoot(PageHome)
			u.hostMenu(web)
			e.shoot(tag+"-"+l+"-6menu", w, h)
			u.modal = nil
		}
	}
}
