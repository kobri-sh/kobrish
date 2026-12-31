package ui

import (
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// menuItem presses an item of the open menu by its icon.
func menuItem(t *testing.T, u *UI, ic Icon) {
	t.Helper()
	m, ok := u.modal.(*Menu)
	if !ok {
		t.Fatal("no menu")
	}
	for _, it := range m.Items {
		if it.Icon == ic {
			u.modal = nil
			it.Action()
			return
		}
	}
	t.Fatal("not in the menu")
}

func gatewayEnv(t *testing.T, mobile bool) (*shotEnv, func() string) {
	e, _, s, _ := criticalEnv(t, mobile)
	s.close()
	u := e.u
	u.data.Hosts, u.data.Networks = nil, nil
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		u.data.PutHost(store.Host{ID: id, Name: "srv-" + id, Addr: id + ".example.com", Port: 22, User: "x", Auth: store.AuthPassword})
	}
	u.navigateRoot(PageGateways)
	return e, func() (out string) { // gateways, then the servers behind them
		if len(u.data.Networks) == 0 {
			return
		}
		n := u.data.Networks[0]
		for _, g := range n.Gates {
			out += g
		}
		out += ":"
		for _, h := range u.data.Hosts {
			if h.Net == n.ID {
				out += h.ID
			}
		}
		return
	}
}

func TestGatewaysPage(t *testing.T) {
	e, state := gatewayEnv(t, false)
	u, s := e.u, &e.u.gwScr
	f := func() { e.frame(1280, 800); e.frame(1280, 800) }
	f()
	s.empty.Click()
	f()
	d, ok := u.modal.(*Dialog)
	if !ok || len(d.Fields) != 1 {
		t.Fatal("no question for the name")
	}
	d.Fields[0].Editor.SetText("Office")
	d.clicks.at(1).Click()
	f()
	f()
	if d, ok = u.modal.(*Dialog); !ok || len(d.Fields) != 0 {
		t.Fatal("no question for the gateway")
	}
	u.closeModal()
	if len(u.data.Networks) != 0 {
		t.Fatal("a network without a gateway")
	}
	n := u.data.AddNetwork("Office", "a")
	f()
	r := s.row(n.ID)
	if u.data.NetworkOpen(n.ID) {
		t.Fatal("open at first")
	}
	r.fold.Click()
	f()

	// The servers behind it, on a page of its own.
	r.choose.Click()
	f()
	if s.picker == nil || s.picker.n != 4 {
		t.Fatal("the gateway is to choose too")
	}
	s.picker.hosts["b"].Click()
	f()
	s.picker.hosts["c"].Click()
	f()
	if state() != "a:" {
		t.Fatal("before it is done", state())
	}
	s.done.Click()
	f()
	if state() != "a:bc" || s.picker != nil {
		t.Fatal(state())
	}
	r.choose.Click()
	f()
	s.picker.hosts["c"].Click()
	f()
	if !u.goBack() || u.page != PageGateways || state() != "a:b" {
		t.Fatal("back", state())
	}
	f()

	// More gateways: all are listed but one that is behind this network itself.
	if got := u.gateChoices(n.ID, "e"); len(got) != 2 || got[0].id != "c" {
		t.Fatal(got)
	}
	for _, id := range []string{"c", "d", "e"} {
		u.data.EditNetwork(n.ID, func(n *store.Network) {
			if len(n.Gates) < store.MaxGates {
				n.Gates = append(n.Gates, id)
			}
		})
	}
	f()
	r.gates["d"].Click()
	f()
	menuItem(t, u, icUp)
	if f(); state() != "dac:b" {
		t.Fatal("not the first", state())
	}
	r.gates["d"].Click()
	f()
	menuItem(t, u, icClose)
	if f(); state() != "ac:b" {
		t.Fatal("not removed", state())
	}

	// With the mouse.
	send := func(k pointer.Kind, y float32) {
		ev := pointer.Event{Kind: k, Source: pointer.Mouse, Position: f32.Pt(500, y)}
		if k != pointer.Release {
			ev.Buttons = pointer.ButtonPrimary
		}
		e.router.Queue(ev)
		e.frame(1280, 800)
	}
	top := float32(0)
	for y := float32(90); y < 700 && top == 0; y += 4 {
		send(pointer.Press, y)
		if r.drag.down {
			top = y + 15
		}
		e.router.Queue(pointer.Event{Kind: pointer.Cancel})
		e.frame(1280, 800)
	}
	if top == 0 {
		t.Fatal("no gateways to drag")
	}
	send(pointer.Press, top)
	for i := float32(1); i <= 4; i++ {
		send(pointer.Move, top+20*i)
	}
	send(pointer.Release, top+80)
	if f(); state() != "ca:b" || u.modal != nil {
		t.Fatal("not dragged", state())
	}

	// The switch, folding, and leaving while servers are being chosen.
	r.auto.Value = false
	if !u.data.Networks[0].Auto {
		t.Fatal("not only when needed at first")
	}
	r.fold.Click()
	f()
	if u.data.NetworkOpen(n.ID) {
		t.Fatal("not folded")
	}
	s.pick(u, u.data.Networks[0])
	f()
	s.picker.hosts["e"].Click()
	f()
	u.navigateRoot(PageHome)
	if f(); state() != "ca:be" || s.picker != nil {
		t.Fatal("left", state())
	}

	// Deleting keeps the servers.
	u.navigateRoot(PageGateways)
	f()
	r.more.Click()
	f()
	menuItem(t, u, icDelete)
	d = u.modal.(*Dialog)
	d.Buttons[len(d.Buttons)-1].Action(d)
	if f(); len(u.data.Networks) != 0 || len(u.data.Hosts) != 5 || host(t, u, "b").Net != "" {
		t.Fatal("not deleted")
	}
}

// Without Pro there is one server behind one gateway.
func TestGatewaysPro(t *testing.T) {
	e, state := gatewayEnv(t, true)
	u, s := e.u, &e.u.gwScr
	u.plat.ProState = func() ProState { return ProState{} }
	f := func() { e.frame(420, 860); e.frame(420, 860) }
	n := u.data.AddNetwork("Office", "a")
	f()
	s.pick(u, n)
	f()
	s.picker.hosts["b"].Click()
	f()
	if u.modal != nil || !s.picker.sel["b"] {
		t.Fatal("the first is free")
	}
	s.picker.hosts["c"].Click()
	f()
	if u.modal == nil || s.picker.sel["c"] {
		t.Fatal("a second one without Pro")
	}
	u.closeModal()
	s.choose(u)
	f()
	s.row(n.ID).add.Click()
	f()
	if u.modal == nil || state() != "a:b" {
		t.Fatal("a second gateway without Pro", state())
	}
	u.closeModal()
	u.hostMenu(host(t, u, "b"))
	hosts := len(u.data.Hosts)
	menuItem(t, u, icCopy)
	if u.modal == nil || len(u.data.Hosts) != hosts {
		t.Fatal("a copy behind the gateway without Pro", len(u.data.Hosts))
	}
}

// A network made from a server's form: that server can't be its gateway, and is in
// it once the form is saved. An attempt to connect under way starts again.
func TestNetworkFromForm(t *testing.T) {
	e, _ := gatewayEnv(t, true)
	u := e.u
	f := func() { e.frame(420, 860); e.frame(420, 860) }
	u.editHost(host(t, u, "b"))
	f()
	u.hostEdit.viaBtn.Click()
	f()
	if d, ok := u.modal.(*Dialog); !ok || len(d.Fields) != 0 {
		t.Fatal("nothing to choose without networks")
	}
	u.closeModal()
	u.newNetwork("b", func(id string) { u.hostEdit.via = id })
	d := u.modal.(*Dialog)
	d.Fields[0].Editor.SetText("Office")
	d.clicks.at(1).Click()
	f()
	f()
	if _, ok := u.modal.(*Dialog); !ok {
		t.Fatal("not asked for the gateway")
	}
	for _, it := range u.gateChoices("", "b") {
		if it.id == "b" {
			t.Fatal("its own gateway")
		}
	}
	u.closeModal()

	n := u.data.AddNetwork("Office", "a")
	s := &Session{u: u, ID: 99, Host: host(t, u, "b"), State: sConnecting}
	u.sessions = append(u.sessions, s)
	s.dial()
	stop, stopped := s.cancel, false
	s.cancel = func() { stopped = true; stop() }
	u.setNet(n.ID, "b")
	if !stopped || s.State != sConnecting {
		t.Fatal("goes on the old way")
	}
	s.cancel()
}

// A gateway behind another: offered wherever it doesn't lead in a circle or make
// three in a row. It stays a gateway, with the servers behind it.
func TestGatewayBehindGateway(t *testing.T) {
	e, state := gatewayEnv(t, false)
	u, s := e.u, &e.u.gwScr
	home, office := u.data.AddNetwork("Home", "a"), u.data.AddNetwork("Office", "b")
	u.setNet(office.ID, "c")
	f := func() { e.frame(1280, 800); e.frame(1280, 800) }
	s.pick(u, home)
	f()
	if s.picker.n != 4 {
		t.Fatal("the other gateway can't be chosen", s.picker.n)
	}
	s.picker.sel["b"] = true
	s.choose(u)
	f()
	if host(t, u, "b").Net != home.ID || !u.data.IsGate("b") || host(t, u, "c").Net != office.ID {
		t.Fatal(state())
	}
	for _, c := range []struct {
		host, net, gate string
		ok              bool
	}{
		{"a", office.ID, "", false}, // a circle
		{"b", office.ID, "", false},
		{"d", office.ID, "", true},
		{"d", "", "b", true},
		{"d", "", "c", false}, // three in a row
		{"c", "", "c", false},
		{"", home.ID, "c", false},
		{"", home.ID, "d", true},
		{"a", "", "d", false}, // Home would be the second, Office the third
	} {
		if got := u.data.CanPut(c.host, c.net, c.gate); got != c.ok {
			t.Errorf("%+v: %v", c, got)
		}
	}
	names := func(self string) (out string) {
		u.pickNet("", "", self, func(string) {})
		f()
		d := u.modal.(*Dialog)
		if d.Rows == nil {
			t.Fatal("no list")
		}
		for _, n := range u.data.SortedNetworks() {
			if u.data.CanPut(self, n.ID, "") {
				out += n.Name + " "
			}
		}
		u.closeModal()
		return
	}
	if names("a") != "" || names("b") != "Home " || names("d") != "Home Office " {
		t.Fatal(names("a"), names("b"), names("d"))
	}
	for _, it := range u.gateChoices("", "") {
		if it.id == "c" || it.id == "b" && !strings.Contains(it.sub, "Home") {
			t.Fatal(it)
		}
	}
	// Two devices made a circle, each its half: said, and nothing hangs.
	u.data.EditHost(host(t, u, "a"), func() store.Host { h := host(t, u, "a"); h.Net = office.ID; return h }())
	u.data.OpenNetwork(home.ID, true)
	f()
	if u.data.CanPut("", home.ID, "") {
		t.Fatal("not noticed")
	}
	if c := u.connect(host(t, u, "c"), nil); c != nil {
		for i := 0; i < 200 && c.State == sConnecting; i++ {
			time.Sleep(10 * time.Millisecond)
			f()
		}
		if c.State != sFailed || !strings.Contains(c.Err, "in a row") {
			t.Fatal(c.State, c.Err)
		}
	}
}

// What is folded or not on the Gateways page and where its servers are chosen
// stays so, also after the app was closed.
func TestGatewayFoldsKept(t *testing.T) {
	e, _ := gatewayEnv(t, false)
	u, s := e.u, &e.u.gwScr
	f := func() { e.frame(1280, 800); e.frame(1280, 800) }
	n := u.data.AddNetwork("Office", "a")
	work := u.data.AddCategory("Work")
	u.setCategory("b", work.ID)
	s.pick(u, n)
	f()
	if !s.picker.folded(u, work.ID) || !s.picker.folded(u, "") {
		t.Fatal("not folded at first")
	}
	s.picker.foldAll.Click()
	f()
	s.picker.cats[""].fold.Click()
	f()
	s.choose(u)
	f()
	s.pick(u, n)
	f()
	if s.picker.folded(u, work.ID) || !s.picker.folded(u, "") {
		t.Fatal("forgotten")
	}
	if !u.data.Folded(work.ID) || u.data.Settings.UploadFolds != nil || u.data.Shared().Settings.GatewayFolds != nil {
		t.Fatal("another page or device follows")
	}
}

// The gateway is deleted: it is said how many lose their way, and nothing
// connects around it.
func TestGatewayDeleted(t *testing.T) {
	e, _ := gatewayEnv(t, false)
	u := e.u
	n := u.data.AddNetwork("Office", "a")
	u.setNet(n.ID, "b", "c")
	is := func(ids string) func(string) bool {
		return func(id string) bool {
			for _, c := range ids {
				if string(c) == id {
					return true
				}
			}
			return false
		}
	}
	if u.cutOff(is("a")) != 2 || u.cutOff(is("ab")) != 1 || u.cutOff(is("b")) != 0 {
		t.Fatal("wrong count")
	}
	u.data.EditNetwork(n.ID, func(n *store.Network) { n.Gates = append(n.Gates, "d") })
	if u.cutOff(is("a")) != 0 || u.cutOff(is("ad")) != 2 {
		t.Fatal("wrong count with two")
	}
	u.data.DeleteHost("a")
	u.data.DeleteHost("d")
	e.frame(1280, 800)
	s := u.connect(host(t, u, "b"), nil)
	for end := time.Now().Add(5 * time.Second); s.State == sConnecting && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		e.frame(1280, 800)
	}
	if s.State != sFailed || s.Err != i18n.T("via.nogate.host") {
		t.Fatalf("without its gateway: %v %q", s.State, s.Err)
	}
}

// The way to a server is chosen from its menu too, on phones and computers.
func TestHostMenuVia(t *testing.T) {
	for _, mobile := range []bool{false, true} {
		e, _ := gatewayEnv(t, mobile)
		u, w, h := e.u, 1280, 800
		if mobile {
			w, h = 420, 860
		}
		n := u.data.AddNetwork("Office", "a")
		pick := func(id string) {
			t.Helper()
			u.hostMenu(host(t, u, "b"))
			e.frame(w, h)
			menuItem(t, u, icVia)
			e.frame(w, h)
			d, ok := u.modal.(*Dialog)
			if !ok || d.Rows == nil {
				t.Fatal("no choice")
			}
			u.closeModal()
			u.pickedHostVia("b", id)
			e.frame(w, h)
			if got := host(t, u, "b").Net; got != id || u.modal != nil {
				t.Fatalf("%q instead of %q", got, id)
			}
		}
		pick(n.ID)
		pick("")
	}
}

// Who can't reach the gateway is told how to go through another; one that is
// behind another already, or refuses, is another matter.
func TestGatewayAwaySaysHow(t *testing.T) {
	late := plainErr("dial tcp 192.0.2.1:22: i/o timeout")
	hint := "Connect through"
	if got := friendlyErr(&sshx.GateError{Name: "office", Err: late, Direct: true}); !strings.Contains(got, hint) || !strings.Contains(got, "office") || strings.Contains(got, "%!") {
		t.Fatal(got)
	}
	for _, e := range []error{&sshx.GateError{Name: "office", Err: late}, &sshx.GateError{Name: "office", Err: plainErr("connection refused"), Direct: true}} {
		if got := friendlyErr(e); strings.Contains(got, hint) {
			t.Fatal(got)
		}
	}
}
