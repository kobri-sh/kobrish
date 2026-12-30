package ui

import (
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
	"github.com/kobri-sh/kobrish/pkg/store"
)

func offerFile(t *testing.T, u *UI, name, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	u.plat.ChooseFiles = func() ([]io.ReadCloser, error) {
		f, err := os.Open(p)
		return []io.ReadCloser{f}, err
	}
	return p
}

// TestUploadTab: from the Transfers page to servers that aren't open.
func TestUploadTab(t *testing.T) {
	e, hosts, srv, wait := severalEnv(t, false, 3)
	u, sc := e.u, &e.u.sendScr
	src := offerFile(t, u, "a.txt", "text")
	u.data.Transfers, u.data.Hosts = nil, hosts
	u.navigateRoot(PageTransfers)
	e.frame(1280, 800)
	if u.xferScr.tab != tabUpload || len(sc.pick.picked) != 0 || sc.pick.n != 4 {
		t.Fatal("the page")
	}
	dst := t.TempDir()
	sc.dir.Editor.SetText(dst)
	sc.taken = takenReplace
	sc.number.Editor.SetText("1")
	sc.filesBtn.Click()
	wait("files", func() bool { return len(sc.files) == 1 })
	sc.pick.hosts[hosts[2].ID].Click()
	e.frame(1280, 800)
	sc.goBtn.Click()
	wait("the end", func() bool { return sc.run != nil && sc.run.ended })
	if b, _ := os.ReadFile(filepath.Join(dst, "a.txt")); string(b) != "text" || srv[1].Conns.Load() != 1 || srv[0].Conns.Load() != 0 {
		t.Fatal("not there", srv[1].Conns.Load())
	}
	// One server: a record like any other.
	r := u.data.Transfers[0]
	if len(u.data.Transfers) != 1 || r.Servers != 0 || r.HostName != "web-02" || r.Remote != dst+"/a.txt" || !r.OK || r.Size != 4 {
		t.Fatalf("%+v", r)
	}
	e.frame(1280, 800)
	// Back goes to what was chosen, then to Home.
	u.goBack()
	e.frame(1280, 800)
	if u.page != PageTransfers || u.xferScr.tab != tabUpload || !sc.aside || len(sc.files) != 1 || len(sc.pick.picked) != 1 {
		t.Fatal("back")
	}
	u.goBack()
	if u.page != PageHome {
		t.Fatal("back to Home")
	}

	// Several, of which one fails: one record, and another try finishes it.
	e.frame(1280, 800)
	u.navigateRoot(PageTransfers)
	u.xferScr.tab = tabUpload
	e.frame(1280, 800)
	if len(sc.files) != 0 || len(sc.pick.picked) != 0 {
		t.Fatal("kept from before")
	}
	bad, _ := u.data.Host(hosts[1].ID)
	port := bad.Port
	bad.Port = 1
	u.data.PutHost(bad)
	sc.filesBtn.Click()
	wait("files", func() bool { return len(sc.files) == 1 })
	sc.taken = takenReplace
	sc.pick.all.Click()
	e.frame(1280, 800)
	if len(sc.pick.picked) != 4 {
		t.Fatal(len(sc.pick.picked))
	}
	sc.goBtn.Click()
	wait("the end", func() bool { return sc.run != nil && sc.run.ended })
	r = u.data.Transfers[0]
	if len(u.data.Transfers) != 2 || r.Servers != 4 || r.Failed != 1 || r.OK || len(r.Left) != 1 || r.Left[0] != bad.ID || len(r.Files) != 1 || r.Files[0] != src || r.Remote != dst {
		t.Fatalf("%+v", r)
	}
	bad.Port = port
	u.data.PutHost(bad)
	u.xferScr.tab = tabHistory
	e.frame(1280, 800)
	e.frame(1280, 800)
	u.showRecord(r)
	if m := u.modal.(*Dialog).Message; !strings.Contains(m, "web-01") {
		t.Fatal(m)
	}
	u.modal = nil
	u.xferScr.again.at(0).Click()
	e.frame(1280, 800)
	wait("the last one", func() bool {
		if d, ok := u.modal.(*Dialog); ok && u.keyAsk == d { // the name is taken
			d.press(u, 1)
		}
		return sc.run != nil && sc.run.ended
	})
	r = u.data.Transfers[0]
	if len(u.data.Transfers) != 2 || r.Servers != 4 || r.Failed != 0 || !r.OK || r.Left != nil || r.Files != nil {
		t.Fatalf("%+v", r)
	}
}

// TestUploadFree: one server is free on phones, more are part of Pro.
func TestUploadFree(t *testing.T) {
	e, hosts, _, wait := severalEnv(t, true, 2)
	u, sc := e.u, &e.u.sendScr
	u.data.Hosts = hosts
	u.plat.ProState = func() ProState { return ProState{TrialEnd: time.Now().Add(time.Hour)} }
	offerFile(t, u, "a.txt", "text")
	u.navigate(PageTransfers)
	e.frame(360, 2000)
	sc.pick.hosts[hosts[1].ID].Click()
	e.frame(360, 2000)
	sc.pick.hosts[hosts[2].ID].Click()
	e.frame(360, 2000)
	if offeredFor(u) != i18n.T("pro.whyseveral") || len(sc.pick.picked) != 1 {
		t.Fatal("no offer", len(sc.pick.picked))
	}
	u.modal = nil
	sc.pick.all.Click()
	e.frame(360, 2000)
	if u.modal == nil || len(sc.pick.picked) != 1 {
		t.Fatal("no offer for all")
	}
	u.modal = nil
	sc.dir.Editor.SetText(t.TempDir())
	sc.filesBtn.Click()
	wait("files", func() bool { return len(sc.files) == 1 })
	sc.goBtn.Click()
	wait("the end", func() bool { return sc.run != nil && sc.run.ended })
	if states(sc.run) != "d" || u.modal != nil {
		t.Fatal(states(sc.run))
	}
}

// TestNewKeysTogether: the keys of new servers are looked at on one page, a
// changed one is refused, and what isn't trusted gets nothing.
func TestNewKeysTogether(t *testing.T) {
	e, hosts, srv, wait := severalEnv(t, false, 5)
	u, sc := e.u, &e.u.runScr
	addr := func(i int) string { return fmt.Sprintf("127.0.0.1:%d", srv[i].Port) }
	known := u.data.KnownHosts
	u.data.KnownHosts = nil
	for _, k := range known {
		switch k.Host {
		case addr(0), addr(1), addr(2):
			continue // new
		case addr(3): // changed
			k.Key = base64.StdEncoding.EncodeToString(srv[4].HostKey.PublicKey().Marshal())
		}
		u.data.PutKnownHost(k)
	}
	u.openSeveral(false, hosts)
	sc.first.Value = false
	sc.cmd.Editor.SetText("true")
	e.frame(1280, 800)
	sc.goBtn.Click()
	wait("the keys", func() bool { return sc.run != nil && sc.run.keys != nil })
	if n := len(sc.run.keys); n != 3 || u.modal != nil {
		t.Fatal(n)
	}
	for i, k := range sc.run.keys {
		if k.req.Fingerprint != ssh.FingerprintSHA256(srv[i].HostKey.PublicKey()) || srv[i].Execs.Load() != 0 {
			t.Fatal("fingerprint", i)
		}
	}
	sc.run.keys[1].click.Click()
	e.frame(1280, 800)
	sc.trustBtn.Click()
	wait("the end", func() bool { return sc.run.ended })
	if s := states(sc.run); s != "ddfdfd" {
		t.Fatal(s)
	}
	if _, res, _ := sc.run.rows[4].get(); severalErr(res.err) != i18n.T("many.keychanged") {
		t.Fatal(res.err)
	}
	n := 0
	for _, k := range u.data.KnownHosts {
		if k.Host == addr(1) {
			t.Fatal("pinned a key that isn't trusted")
		}
		if k.Host == addr(0) || k.Host == addr(2) {
			n++
		}
	}
	if n != 2 {
		t.Fatal("not remembered")
	}
}

// TestStopsAfterTen: when nothing works, the user is asked before it goes on.
func TestStopsAfterTen(t *testing.T) {
	e, hosts, _, wait := severalEnv(t, false, 24)
	u, sc := e.u, &e.u.runScr
	for _, goOn := range []bool{false, true} {
		u.openSeveral(false, hosts)
		sc.first.Value = false
		together(sc, u, "3")
		sc.cmd.Editor.SetText("exit 7")
		e.frame(1280, 800)
		sc.goBtn.Click()
		wait("the question", func() bool { _, ok := u.modal.(*Dialog); return ok })
		time.Sleep(200 * time.Millisecond)
		if n := sc.run.count(); n.failed < failStop || n.failed > failStop+2 || n.failed+n.waiting != 25 {
			t.Fatalf("%+v", n)
		}
		if goOn {
			u.modal.(*Dialog).press(u, 0)
		} else {
			u.modal.(*Dialog).press(u, 1)
		}
		wait("the end", func() bool { return sc.run.ended })
		n := sc.run.count()
		if goOn && n.failed != 25 || !goOn && (n.failed > failStop+2 || n.stopped+n.failed != 25) || u.modal != nil {
			t.Fatalf("%v: %+v", goOn, n)
		}
	}
}

// TestUploadToThousand: new servers, all at the same time.
func TestUploadToThousand(t *testing.T) {
	if testing.Short() {
		t.Skip("long")
	}
	N := 1000
	e, _, _, wait := severalEnv(t, false, 0)
	u, sc := e.u, &e.u.sendScr
	u.data.Hosts, u.data.Transfers = nil, nil
	down := map[string]bool{}
	for i := range N {
		s := sshtest.Start(t, t.TempDir())
		h := u.data.PutHost(store.Host{Name: fmt.Sprintf("web-%04d", i+1), Addr: "127.0.0.1", Port: s.Port, User: s.User, Auth: store.AuthPassword, Password: s.Password})
		if i%100 == 50 {
			h.Port = 1 + i/100 // nobody listens there
			u.data.PutHost(h)
			down[h.ID] = true
		}
	}
	offerFile(t, u, "a.txt", strings.Repeat("0123456789", 20000))
	u.navigateRoot(PageTransfers)
	e.frame(1280, 800)
	dst := t.TempDir()
	sc.dir.Editor.SetText(dst)
	sc.taken = takenReplace
	sc.filesBtn.Click()
	wait("files", func() bool { return len(sc.files) == 1 })
	together(sc, u, itoa(N))
	sc.pick.all.Click()
	e.frame(1280, 800)
	start := time.Now()
	sc.goBtn.Click()
	e.frame(1280, 800)
	d, ok := u.modal.(*Dialog)
	if !ok || sc.run != nil {
		t.Fatal("not asked")
	}
	d.press(u, 1)
	until := func(what string, ok func() bool) {
		t.Helper()
		if !pump(t, u, 3*time.Minute, func() bool { e.frame(1280, 800); return ok() }) {
			t.Fatalf("%s: %+v, modal %#v", what, sc.run.count(), u.modal)
		}
	}
	until("the keys", func() bool { return sc.run != nil && sc.run.keys != nil })
	t.Logf("%d keys after %v", len(sc.run.keys), time.Since(start).Round(time.Millisecond))
	if len(sc.run.keys) != N-len(down) {
		t.Fatal(len(sc.run.keys))
	}
	e.frame(1280, 800)
	start = time.Now()
	sc.trustBtn.Click()
	most, gor := 0, 0
	var peak, ms runtime.MemStats
	until("the end", func() bool {
		most, gor = max(most, sc.run.count().running), max(gor, runtime.NumGoroutine())
		if runtime.ReadMemStats(&ms); ms.HeapInuse > peak.HeapInuse {
			peak = ms
		}
		return sc.run.ended
	})
	n := sc.run.count()
	t.Logf("uploaded after %v, %d together, %d goroutines, heap up to %d MiB, both ends", time.Since(start).Round(time.Millisecond), most, gor, peak.HeapInuse>>20)
	for i, r := range sc.run.rows {
		if st, res, _ := r.get(); st == fleetFailed && !down[r.host.ID] {
			t.Errorf("%d: %v", i, res.err)
			break
		}
	}
	if n.done != N-len(down) || n.failed != len(down) {
		t.Fatalf("%+v", n)
	}
	if l := len(u.data.Transfers); l != 1 || u.data.Transfers[0].Servers != N || len(u.data.Transfers[0].Left) != len(down) {
		t.Fatal("history", l)
	}
	if g := len(sc.view.groups); g != 2 {
		e.frame(1280, 800)
		if g = len(sc.view.groups); g != 2 {
			t.Fatal(g, "rows")
		}
	}
	start = time.Now()
	for range 50 {
		e.frame(1280, 800)
	}
	t.Logf("a frame of the results: %v", time.Since(start)/50)
	u.goBack()
	u.xferScr.tab = tabUpload
	e.frame(1280, 800)
	start = time.Now()
	for range 50 {
		e.frame(1280, 800)
	}
	t.Logf("a frame of the form: %v", time.Since(start)/50)
}

// TestCommandsPage: from the bar at the side, nothing ticked; on phones Pro is
// offered when it is to run.
func TestCommandsPage(t *testing.T) {
	e, hosts, srv, wait := severalEnv(t, true, 2)
	u, sc := e.u, &e.u.runScr
	u.data.Hosts = hosts
	bought := false
	u.plat.ProState = func() ProState { return ProState{Bought: bought, TrialEnd: time.Now().Add(time.Hour)} }
	u.navigateRoot(PageHome)
	e.frame(360, 740)
	u.drawerMenu()
	items := u.modal.(*Menu).Items
	items[slices.IndexFunc(items, func(it MenuItem) bool { return it.Label == i18n.T("nav.commands") })].Action()
	u.closeModal()
	e.frame(360, 1600)
	e.frame(360, 1600)
	if u.page != PageRunMany || len(sc.pick.picked) != 0 || u.modal != nil || sc.cmd.Text() != "" {
		t.Fatal("the page")
	}
	sc.pick.all.Click()
	sc.cmd.Editor.SetText("echo same")
	sc.first.Value = false
	e.frame(360, 1600)
	sc.goBtn.Click()
	e.frame(360, 1600)
	if offeredFor(u) != i18n.T("pro.whyseveral") || sc.run != nil {
		t.Fatal("no offer")
	}
	u.modal, bought = nil, true
	sc.goBtn.Click()
	e.frame(360, 1600)
	wait("the end", func() bool { return sc.run != nil && sc.run.ended })
	if states(sc.run) != "ddd" || srv[0].Execs.Load() == 0 {
		t.Fatal(states(sc.run))
	}
	for _, r := range u.data.Transfers {
		if strings.Contains(r.Name, "echo") {
			t.Fatal("a command was stored")
		}
	}
}

func TestCommandOnThousand(t *testing.T) {
	if testing.Short() {
		t.Skip("long")
	}
	e, _, _, _ := severalEnv(t, false, 0)
	u, sc := e.u, &e.u.runScr
	u.data.Hosts, u.data.KnownHosts = nil, nil
	for i := range 1000 {
		s := sshtest.Start(t, t.TempDir())
		u.data.PutHost(store.Host{Name: fmt.Sprintf("web-%04d", i+1), Addr: "127.0.0.1", Port: s.Port, User: s.User, Auth: store.AuthPassword, Password: s.Password})
	}
	u.navigateRoot(PageRunMany)
	e.frame(1280, 800)
	sc.pick.all.Click()
	sc.cmd.Editor.SetText("echo active")
	sc.first.Value = false
	together(sc, u, "1000")
	e.frame(1280, 800)
	sc.goBtn.Click()
	e.frame(1280, 800)
	u.modal.(*Dialog).press(u, 1)
	start := time.Now()
	ok := pump(t, u, 3*time.Minute, func() bool {
		e.frame(1280, 800)
		if sc.run != nil && sc.run.keys != nil {
			sc.trustBtn.Click()
		}
		return sc.run != nil && sc.run.ended
	})
	if n := sc.run.count(); !ok || n.done != 1000 {
		t.Fatalf("%+v", n)
	}
	e.frame(1280, 800)
	t.Logf("after %v", time.Since(start).Round(time.Millisecond))
	if n := len(sc.view.groups); n != 1 { // all wrote the same
		t.Fatal(n, "rows")
	}
}
