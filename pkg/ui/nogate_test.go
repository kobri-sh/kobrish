package ui

import (
	"testing"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// The gateway of a network was deleted: what this device reaches by itself still
// answers a ping, and connects if that is what the network is set to.
func TestNetworkWithoutGateway(t *testing.T) {
	e, _, wait := viaEnv(t, false)
	u := e.u
	b := host(t, u, "b1")
	s := u.connect(b, nil) // its key becomes known
	wait("connected", func() bool { trustAll(u); return s.State == sConnected })
	s.close()
	u.data.DeleteHost("gate")
	if n, _ := u.data.Network("net"); len(n.Gates) != 0 {
		t.Fatal("still has a gateway")
	}

	u.pingAll("Office", u.data.Hosts)
	c := u.check
	wait("pings", func() bool { return c.done })
	for _, r := range c.many.rows {
		if r.step.state != checkGood {
			t.Errorf("%s: %v %s", r.host.ID, r.step.state, r.step.val)
		}
	}
	u.closeModal()
	for _, auto := range []bool{false, true} {
		u.data.EditNetwork("net", func(n *store.Network) { n.Auto = auto })
		u.checkHost(b)
		c = u.check
		wait("check", func() bool { return c.done })
		if len(c.steps) != 3 || c.steps[2].state != checkGood || c.good || c.tip != i18n.T("via.nogate.host") {
			t.Errorf("auto %v: %d steps, %q", auto, len(c.steps), c.tip)
		}
		u.closeModal()

		s = u.connect(b, nil)
		wait("an end", func() bool { return s.State == sConnected || s.State == sFailed })
		if (s.State == sConnected) != auto || !auto && s.Err != i18n.T("via.nogate.host") {
			t.Errorf("auto %v: %v %q", auto, s.State, s.Err)
		}
		s.close()
	}
	// One whose key isn't known never connects directly by itself.
	s = u.connect(host(t, u, "b2"), nil)
	wait("an end", func() bool { return s.State == sConnected || s.State == sFailed })
	if s.State != sFailed || s.Err != i18n.T("via.nogate.host") {
		t.Errorf("unknown key: %v %q", s.State, s.Err)
	}
	s.close()
}
