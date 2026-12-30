package ui

import (
	"context"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// viaEnv has a gate and three servers behind it.
func viaEnv(t *testing.T, mobile bool) (*shotEnv, *sshtest.Server, func(string, func() bool)) {
	t.Helper()
	e, gs, s, wait := criticalEnv(t, mobile)
	s.close()
	u := e.u
	u.data.Hosts = nil
	u.data.Networks = []store.Network{{ID: "net", Name: "Office", Gates: []string{"gate"}}}
	put := func(id string, srv *sshtest.Server, net string) {
		u.data.PutHost(store.Host{ID: id, Name: id, Addr: srv.Addr, Port: srv.Port, User: srv.User, Password: srv.Password, Auth: store.AuthPassword, Net: net})
	}
	put("gate", gs, "")
	for _, id := range []string{"b1", "b2", "b3"} {
		put(id, sshtest.Start(t, t.TempDir()), "net")
	}
	return e, gs, wait
}

func host(t *testing.T, u *UI, id string) store.Host {
	t.Helper()
	h, ok := u.data.Host(id)
	if !ok {
		t.Fatal("no server " + id)
	}
	return h
}

// trustAll presses the last button of the dialog of a connection, once it is there.
func trustAll(u *UI) {
	if d, ok := u.modal.(*Dialog); ok && d == u.keyAsk {
		d.Buttons[len(d.Buttons)-1].Action(d)
		u.closeModal()
	}
}

func TestVia(t *testing.T) {
	e, gs, wait := viaEnv(t, false)
	u := e.u
	before := gs.Conns.Load()
	var ss []*Session
	for _, id := range []string{"b1", "b2", "b3"} {
		ss = append(ss, u.connect(host(t, u, id), nil))
	}
	wait("three behind the gate", func() bool {
		trustAll(u)
		for _, s := range ss {
			if s.Remote == nil || !s.connected() {
				return false
			}
		}
		return true
	})
	if n := gs.Conns.Load() - before; n != 1 {
		t.Fatalf("%d connections to the gate", n)
	}
	if len(u.sessions) != 3 {
		t.Fatal("the gate has a tab")
	}
	h := host(t, u, "b1")
	if _, ok := u.data.KnownHost(h.Addr + ":" + strconv.Itoa(h.Port)); ok {
		t.Fatal("its key counts for the same address without the gate too")
	}
	found := false
	for _, k := range u.data.KnownHosts {
		found = found || k.Host == h.Addr+":"+strconv.Itoa(h.Port)+" via net"
	}
	if !found {
		t.Fatal("its key wasn't kept", u.data.KnownHosts)
	}
	for _, s := range ss {
		s.close()
	}
	if len(u.gates) != 0 || len(u.routes) != 0 {
		t.Fatal("the gate is remembered with nothing behind it")
	}

	// Without its gate a server is never connected to directly.
	u.data.DeleteHost("gate")
	s := u.connect(host(t, u, "b1"), nil)
	if s.State != sFailed || host(t, u, "b1").Net != "net" {
		t.Fatal(s.State, s.Err)
	}
}

// The gate's password is asked for once for all, and a wrong one there isn't
// taken for the server's.
func TestViaPassword(t *testing.T) {
	e, gs, wait := viaEnv(t, false)
	u := e.u
	h := host(t, u, "gate")
	h.Password = ""
	u.data.PutHost(h)
	a, b := u.connect(host(t, u, "b1"), nil), u.connect(host(t, u, "b2"), nil)
	asked := 0
	step := func() {
		if d, ok := u.modal.(*Dialog); ok && d == u.keyAsk && len(d.Fields) == 1 {
			if asked++; !strings.Contains(d.Title, "gate") {
				t.Fatal("asked for", d.Title)
			}
			d.Fields[0].Editor.SetText(gs.Password)
		}
		trustAll(u)
	}
	wait("connected", func() bool { step(); return a.connected() && b.connected() })
	if asked != 1 {
		t.Fatalf("asked %d times", asked)
	}
	a.Conn.Close()
	wait("back without asking", func() bool { step(); return a.State != sConnected || asked > 1 })
	a.retryNow()
	wait("connected again", func() bool { step(); return a.connected() })
	if asked != 1 {
		t.Fatalf("asked %d times", asked)
	}
	a.close()
	b.close()

	h.Password = "wrong"
	u.data.PutHost(h)
	u.gates, u.routes = nil, nil
	c := u.connect(host(t, u, "b3"), nil)
	wait("failed", func() bool {
		if d, ok := u.modal.(*Dialog); ok && d == u.keyAsk && len(d.Fields) == 1 {
			u.closeModal()
			d.OnDismiss()
		}
		return c.State == sFailed
	})
	if !strings.Contains(c.Err, "gate") {
		t.Fatal(c.Err)
	}
}

// On a phone one server goes through another for free.
func TestViaPro(t *testing.T) {
	e, _, wait := viaEnv(t, true)
	u := e.u
	st := ProState{}
	u.plat.ProState = func() ProState { return st }
	a := u.connect(host(t, u, "b1"), nil)
	wait("connected", func() bool { trustAll(u); return a.connected() })
	if u.connect(host(t, u, "b2"), nil) != nil || u.modal == nil {
		t.Fatal("a second one behind the gate without Pro")
	}
	u.closeModal()
	if u.connect(host(t, u, "gate"), nil) == nil {
		t.Fatal("the gate itself is a server like others")
	}
	if u.roomVia("b1") || u.modal == nil {
		t.Fatal("others are behind the gate already")
	}
	u.closeModal()
	for _, id := range []string{"b2", "b3"} {
		h := host(t, u, id)
		h.Net = ""
		u.data.PutHost(h)
	}
	if !u.roomVia("b1") {
		t.Fatal("the only one may")
	}
	// The form: a second one isn't saved, another change to the first is.
	u.editHost(host(t, u, "b2"))
	u.hostEdit.via = "net"
	if _, ok := u.hostEdit.store(u); ok || host(t, u, "b2").Net != "" {
		t.Fatal("saved without Pro")
	}
	u.closeModal()
	st.Bought = true
	if _, ok := u.hostEdit.store(u); !ok || host(t, u, "b2").Net != "net" {
		t.Fatal("not saved with Pro")
	}
	b := u.connect(host(t, u, "b2"), nil)
	if b == nil {
		t.Fatal("asked with Pro")
	}
	wait("both", func() bool { trustAll(u); return b.connected() })
}

func TestViaCategory(t *testing.T) {
	e, _, _ := viaEnv(t, false)
	u := e.u
	c := u.data.AddCategory("Office")
	for _, id := range []string{"gate", "b1", "b2", "b3"} {
		h := host(t, u, id)
		h.Category, h.Net = c.ID, ""
		u.data.PutHost(h)
	}
	u.categoryVia(c)
	if _, ok := u.modal.(*Dialog); !ok {
		t.Fatal("no choice")
	}
	e.frame(1280, 800)
	u.closeModal()
	// All but the gate go through it.
	u.pickedVia(c, "net")
	for _, id := range []string{"b1", "b2", "b3"} {
		if host(t, u, id).Net != "net" {
			t.Fatal(id)
		}
	}
	if host(t, u, "gate").Net != "" {
		t.Fatal("through itself")
	}
	if got := u.gateChoices("net", ""); len(got) != 0 { // each would be behind itself
		t.Fatal(got)
	}
	u.pickedVia(c, "")
	if host(t, u, "b1").Net != "" {
		t.Fatal("not direct again")
	}
}

// A command on several servers opens the gate once, though they take turns.
func TestViaFleet(t *testing.T) {
	e, gs, wait := viaEnv(t, false)
	u := e.u
	before := gs.Conns.Load()
	var ran atomic.Int32
	u.openSeveral(false, nil)
	f := u.newFleet([]store.Host{host(t, u, "b1"), host(t, u, "b2"), host(t, u, "b3")})
	f.parts[0].work = func(ctx context.Context, r *fleetRow, c *sshx.Conn) (fleetResult, error) {
		_, err := c.Run(ctx, "echo hi")
		ran.Add(1)
		return fleetResult{}, err
	}
	f.start()
	wait("all done", func() bool {
		if f.keys != nil {
			f.trust()
		}
		trustAll(u)
		return f.ended
	})
	if n := f.count(); n.done != 3 || ran.Load() != 3 {
		for _, r := range f.rows {
			_, res, _ := r.get()
			t.Log(r.host.Name, res.err)
		}
		t.Fatalf("%+v", n)
	}
	if n := gs.Conns.Load() - before; n != 1 {
		t.Fatalf("%d connections to the gate", n)
	}
}

// Another gateway takes over from one that is gone, for the open servers too.
func TestViaAnotherGate(t *testing.T) {
	e, gs, wait := viaEnv(t, false)
	u := e.u
	g2 := sshtest.Start(t, t.TempDir())
	u.data.PutHost(store.Host{ID: "gate2", Name: "gate2", Addr: g2.Addr, Port: g2.Port, User: g2.User, Password: g2.Password, Auth: store.AuthPassword})
	u.data.EditNetwork("net", func(n *store.Network) { n.Gates = append(n.Gates, "gate2") })
	port, cut := cutProxy(t, gs)
	h := host(t, u, "gate")
	h.Port = port
	u.data.PutHost(h)
	s := u.connect(host(t, u, "b1"), nil)
	wait("connected", func() bool { trustAll(u); return s.connected() })
	if l := u.viaLabel(s.Host); !strings.Contains(l, "gate") || strings.Contains(l, "gate2") {
		t.Fatal("through the wrong one:", l)
	}
	cut()
	wait("back through the other", func() bool {
		trustAll(u)
		if s.State != sConnected && s.State != sConnecting {
			s.retryNow()
		}
		return s.connected() && strings.Contains(u.viaLabel(s.Host), "gate2")
	})
	if u.gates["gate"].gate.State() != sshx.GateGone || u.gates["gate2"].gate.State() != sshx.GateUsed {
		t.Fatal("wrong state on the page")
	}
}

// With "Only when needed" a server whose key is known is reached directly.
func TestViaOnlyWhenNeeded(t *testing.T) {
	e, gs, wait := viaEnv(t, false)
	u := e.u
	u.setNet("", "b1")
	s := u.connect(host(t, u, "b1"), nil)
	wait("connected", func() bool { trustAll(u); return s.connected() })
	s.close()
	u.data.EditNetwork("net", func(n *store.Network) { n.Auto = true })
	u.setNet("net", "b1")
	// Its key was known without the network: neither a question nor a way around.
	n := gs.Conns.Load()
	s = u.connect(host(t, u, "b1"), nil)
	wait("through the gate", func() bool {
		if d, ok := u.modal.(*Dialog); ok && strings.Contains(d.Message, "b1") {
			t.Fatal("asked again")
		}
		trustAll(u)
		return s.connected()
	})
	s.close()
	n = gs.Conns.Load()
	u.routes = nil
	s = u.connect(host(t, u, "b1"), nil)
	wait("directly", func() bool { return s.connected() })
	if gs.Conns.Load() != n || u.viaLabel(s.Host) != i18n.T("via.short.direct") {
		t.Fatal("went through the gate", u.viaLabel(s.Host))
	}
}

// cutProxy passes connections on to s until cut, which ends them and lets no more in.
func cutProxy(t *testing.T, s *sshtest.Server) (port int, cut func()) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var open []net.Conn
	cut = func() {
		l.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range open {
			c.Close()
		}
	}
	t.Cleanup(cut)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			o, err := net.Dial("tcp", net.JoinHostPort(s.Addr, strconv.Itoa(s.Port)))
			if err != nil {
				c.Close()
				continue
			}
			mu.Lock()
			open = append(open, c, o)
			mu.Unlock()
			go func() { io.Copy(o, c); o.Close() }()
			go func() { io.Copy(c, o); c.Close() }()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, cut
}

// b1 is behind "gate", which this device reaches only through "home". What fails
// is said of the gateway it failed at, and all come back after a cut.
func TestViaTwoGates(t *testing.T) {
	e, gs, wait := viaEnv(t, false)
	u := e.u
	hs := sshtest.Start(t, t.TempDir())
	port, cut := cutProxy(t, hs)
	u.data.PutHost(store.Host{ID: "home", Name: "home", Addr: hs.Addr, Port: port, User: hs.User, Password: hs.Password, Auth: store.AuthPassword})
	u.data.Networks = append(u.data.Networks, store.Network{ID: "far", Name: "Home", Gates: []string{"home"}})
	u.setNet("far", "gate")
	before := gs.Conns.Load()
	s := u.connect(host(t, u, "b1"), nil)
	wait("connected", func() bool { trustAll(u); return s.connected() })
	s2 := u.connect(host(t, u, "b2"), nil)
	wait("the second", func() bool { trustAll(u); return s2.connected() })
	if hs.Conns.Load() != 1 || gs.Conns.Load() != before+1 {
		t.Fatalf("%d and %d connections to the gateways", hs.Conns.Load(), gs.Conns.Load())
	}
	if l := u.viaLabel(s.Host); !strings.Contains(l, "gate") {
		t.Fatal(l)
	}
	u.dropGates()
	if u.gates["home"] == nil || u.gates["gate"] == nil || u.routes["far"] == nil {
		t.Fatal("dropped one in use")
	}
	cut()
	wait("lost", func() bool { return !s.connected() && s.State != sConnecting })
	s.retryNow()
	wait("failed", func() bool { return s.State != sConnecting })
	if !strings.Contains(s.Err, "home") {
		t.Fatal("not said where:", s.Err)
	}
	h := host(t, u, "home")
	h.Port = hs.Port
	u.data.PutHost(h)
	wait("back", func() bool {
		trustAll(u)
		if s.State != sConnected && s.State != sConnecting {
			s.retryNow()
		}
		return s.connected()
	})
	s.close()
	s2.close()
	if len(u.gates) != 0 {
		t.Fatal("kept", len(u.gates))
	}
}
