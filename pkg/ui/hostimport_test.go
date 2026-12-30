package ui

import (
	"context"
	"fmt"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/hostcsv"
	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/store"
)

type namedReader struct {
	io.Reader
	name string
}

func (n namedReader) Name() string { return n.name }
func (namedReader) Close() error   { return nil }

const importFile = `name,address,port,user,category
web-01,192.0.2.21,,,Production
web-02,192.0.2.22,2222,deploy,production
again,192.0.2.21,22,root,
saved,192.0.2.31,,,Databases
,,22,,
bad,root@192.0.2.9,,,
,db.example.com,,,
`

func pickFile(t *testing.T, e *shotEnv, name, text string) {
	t.Helper()
	e.u.plat.ChooseFiles = func() ([]io.ReadCloser, error) {
		return []io.ReadCloser{namedReader{strings.NewReader(text), name}}, nil
	}
	e.u.pickImport()
}

func TestImportServers(t *testing.T) {
	e, _, _, wait := criticalEnv(t, false)
	u := e.u
	u.data.PutHost(store.Host{Name: "old", Addr: "192.0.2.31", Port: 22, User: "root"})
	had := len(u.data.Hosts)
	pickFile(t, e, "servers.csv", importFile)
	s := &u.impScr
	wait("the page", func() bool { return u.page == PageHostImport })
	s.pass.Editor.SetText(" pa ss ")
	count := func() (n int) {
		for _, r := range s.rows {
			if r.chosen() {
				n++
			}
		}
		return
	}
	s.add.Click() // no user yet
	e.frame(1280, 800)
	if u.page != PageHostImport || s.user.Err == "" || len(u.data.Hosts) != had {
		t.Fatal("added without a user")
	}
	s.user.Editor.SetText("root")
	e.frame(1280, 800)
	if count() != 3 || !s.rows[2].twice || !s.rows[3].saved || s.rows[4].Problem == hostcsv.OK || s.rows[5].Problem == hostcsv.OK {
		t.Fatalf("%d chosen", count())
	}
	s.user.Editor.SetText("other") // another login, so neither is there yet
	e.frame(1280, 800)
	if count() != 5 {
		t.Fatalf("%d chosen for another user", count())
	}
	s.user.Editor.SetText("root")
	s.rows[6].click.Click()
	s.rows[3].click.Click() // saved already: does nothing
	e.frame(1280, 800)
	if count() != 2 {
		t.Fatalf("%d chosen after one was left out", count())
	}
	s.all.Click()
	e.frame(1280, 800)
	if count() != 3 {
		t.Fatal("select all")
	}
	s.all.Click()
	e.frame(1280, 800)
	if count() != 0 {
		t.Fatal("clear")
	}
	s.all.Click()
	e.frame(1280, 800)
	s.add.Click()
	e.frame(1280, 800)
	if u.page != PageHome || len(u.data.Hosts) != had+3 || u.impScr.open {
		t.Fatalf("page %d, %d servers", u.page, len(u.data.Hosts)-had)
	}
	h := u.data.Hosts[had:]
	cat, _ := u.data.CategoryNamed("Production")
	if h[0].User != "root" || h[0].Port != 22 || h[0].Password != " pa ss " || h[0].Auth != store.AuthPassword || cat.ID == "" || h[0].Category != cat.ID ||
		h[1].User != "deploy" || h[1].Port != 2222 || h[1].Category != cat.ID || h[2].Title() != "db.example.com" || len(u.data.Categories) != 1 {
		t.Fatalf("%+v %+v", h, u.data.Categories)
	}

	// With a key, and the password is forgotten with the page.
	pickFile(t, e, "b.csv", "host\n192.0.2.50\n")
	wait("the page", func() bool { return u.page == PageHostImport })
	s.user.Editor.SetText("root")
	s.auths[1].Click()
	e.frame(1280, 800)
	s.add.Click()
	e.frame(1280, 800)
	if len(u.data.Hosts) != had+3 {
		t.Fatal("added without a key")
	}
	k := u.data.PutKey(store.Key{Name: "k", Type: "ssh-ed25519"})
	s.keyID = k.ID
	s.add.Click()
	e.frame(1280, 800)
	if n := len(u.data.Hosts); n != had+4 || u.data.Hosts[n-1].KeyID != k.ID || u.data.Hosts[n-1].Auth != store.AuthKey {
		t.Fatalf("%+v", u.data.Hosts[len(u.data.Hosts)-1])
	}
	pickFile(t, e, "b.csv", "host\n192.0.2.51\n")
	wait("the page", func() bool { return u.page == PageHostImport })
	s.pass.Editor.SetText("secret")
	u.goBack()
	e.frame(1280, 800)
	if u.impScr.pass != nil {
		t.Fatal("the password is kept after leaving")
	}

	for text, want := range map[string]string{"PK\x03\x04": "csv.err.format", "a,\xff\xfe\n": "csv.err.encoding", "": "csv.err.empty"} {
		u.toast = toastState{}
		pickFile(t, e, "x", text)
		wait("a message", func() bool { return u.toast.msg != "" })
		if u.page == PageHostImport || u.toast.msg != i18n.T(want) {
			t.Errorf("%q: %q", text, u.toast.msg)
		}
	}
}

// TestAddServers: the choice at the top of the page, what was typed stays, and Pro.
func TestAddServers(t *testing.T) {
	e, _, _, wait := criticalEnv(t, true)
	u := e.u
	picked := 0
	u.plat.ChooseFiles = func() ([]io.ReadCloser, error) { t.Error("picked without Pro"); return nil, nil }
	u.plat.CreateFile = func(string) (io.WriteCloser, error) { t.Error("saved without Pro"); return nil, nil }
	bought := false
	u.plat.ProState = func() ProState { return ProState{Bought: bought, TrialEnd: time.Now().Add(time.Hour)} }
	u.startNewHost()
	e.frame(360, 740)
	h := &u.hostEdit
	if u.page != PageHostEdit || h.many || u.modal != nil {
		t.Fatal("one server comes first, and is free")
	}
	h.addr.Editor.SetText("192.0.2.7")
	h.howMany[1].Click()
	e.frame(360, 740)
	if !h.many || u.modal != nil {
		t.Fatal("the steps can be read without Pro")
	}
	for _, b := range []*widget.Clickable{&h.example, &h.choose} {
		b.Click()
		e.frame(360, 740)
		if offeredFor(u) != i18n.T("pro.whyseveral") {
			t.Error("no offer")
		}
		u.modal = nil
	}
	time.Sleep(50 * time.Millisecond) // for a picker that shouldn't open
	bought = true
	var out strings.Builder
	u.plat.CreateFile = func(string) (io.WriteCloser, error) { return nopWriter{&out}, nil }
	h.example.Click()
	e.settle(360, 740, 5*time.Second, func() bool { return u.toast.msg == i18n.T("csv.templatedone") })
	if !strings.Contains(out.String(), "address,port") || !strings.Contains(out.String(), "192.0.2.10") {
		t.Errorf("%q", out.String())
	}
	h.howMany[0].Click()
	e.frame(360, 740)
	if h.many || h.addr.Text() != "192.0.2.7" {
		t.Error("what was typed is gone")
	}
	h.addr.Editor.SetText("")
	h.howMany[1].Click()
	e.frame(360, 740)

	// The file as it was saved: its examples are left out.
	u.plat.ChooseFiles = func() ([]io.ReadCloser, error) {
		picked++
		return []io.ReadCloser{namedReader{strings.NewReader(out.String() + "mine,192.0.2.77,,root,\n"), "servers.csv"}}, nil
	}
	h.choose.Click()
	e.frame(360, 740)
	wait("the page", func() bool { return u.page == PageHostImport })
	r := u.impScr.rows
	if picked != 1 || len(r) != 3 || r[0].usable() || r[1].usable() || !r[2].chosen() {
		t.Fatalf("%d rows", len(r))
	}
	u.goBack()
	e.frame(360, 740)
	if u.page != PageHostEdit || !u.hostEdit.many {
		t.Error("back leads to the steps")
	}
}

type nopWriter struct{ io.Writer }

func (nopWriter) Close() error { return nil }

// TestSeveralShots renders these pages: FEATURE_SHOTS=dir.
func TestSeveralShots(t *testing.T) {
	out := os.Getenv("FEATURE_SHOTS")
	if out == "" {
		t.Skip("set FEATURE_SHOTS=dir")
	}
	for _, mobile := range []bool{false, true} {
		for _, lang := range []string{"en", "ar"} {
			e, _, _, wait := criticalEnv(t, mobile)
			u, w, h, tag := e.u, 1280, 764, "d-"+lang+"-"
			if mobile {
				w, h, tag, e.scale = 360, 780, "p-"+lang+"-", 2
				u.plat.ProState = func() ProState { return ProState{Bought: true} }
			}
			e.out = out
			u.prefs.Language = lang
			u.applyPrefs()
			u.data.PutHost(store.Host{Name: "old", Addr: "192.0.2.31", Port: 22, User: "root"})
			u.plat.CreateFile = func(string) (io.WriteCloser, error) { return nil, nil }
			pickFile(t, e, "servers.csv", importFile)
			wait("the page", func() bool { return u.page == PageHostImport })
			u.impScr.user.Editor.SetText("root")
			u.impScr.pass.Editor.SetText("secret-word")
			e.shoot(tag+"csv", w, h)
			u.impScr.auths[1].Click()
			e.shoot(tag+"csvkey", w, h)
			u.navigateRoot(PageHome)
			u.startNewHost()
			e.shoot(tag+"add1", w, h)
			u.hostEdit.many = true
			e.shoot(tag+"add2", w, h)
			u.data.Hosts = nil
			pickFile(t, e, "servers.csv", string(hostcsv.Template(lang == "ar"))+"web-07,192.0.2.77,,,\nweb-08,192.0.2.78,,,\n")
			wait("the page", func() bool { return u.page == PageHostImport })
			u.impScr.user.Editor.SetText("root")
			e.shoot(tag+"add3", w, h)
			u.navigateRoot(PageHome)
			u.severalShots(e, tag, w, h)
			u.groupShots(e, tag, w, h)
		}
	}
}

// severalShots draws the pages for uploads and commands, with invented results.
func (u *UI) severalShots(e *shotEnv, tag string, w, h int) {
	u.data.Hosts = nil
	cat := u.data.AddCategory(map[bool]string{false: "Web servers", true: "خوادم الويب"}[i18n.RTL()]).ID
	showAll(u)
	u.data.Transfers = nil
	hosts := []store.Host{
		{Name: "prod-api", Addr: "192.0.2.20", User: "root", Port: 22, Category: cat, Critical: true}, {Name: "web-01", Addr: "192.0.2.21", User: "root", Port: 22, Category: cat},
		{Name: "web-02", Addr: "192.0.2.22", User: "deploy", Port: 2222, Category: cat}, {Name: "web-03", Addr: "192.0.2.23", User: "root", Port: 22},
		{Name: "db-main", Addr: "192.0.2.31", User: "root", Port: 22}, {Name: "backup", Addr: "192.0.2.40", User: "root", Port: 22},
	}
	row := func(i int, st fleetState, res fleetResult) *fleetRow {
		return &fleetRow{host: hosts[i], state: st, res: res}
	}
	for i := range hosts {
		hosts[i] = u.data.PutHost(hosts[i])
	}
	u.openSeveral(true, nil)
	sc := &u.sendScr
	e.shoot(tag+"send0", w, h)
	sc.files = []pickedFile{{name: "index.html", size: 5000}, {name: "app.js", size: 2400000}}
	sc.dir.Editor.SetText("/var/www/my-website")
	for _, h := range hosts[:4] {
		sc.pick.sel[h.ID] = true
	}
	sc.pick.dirty = true
	e.shoot(tag+"send1", w, h)
	job := &sftpx.Job{}
	job.AddTotal(100)
	job.Progress(62)
	busy := row(2, fleetRunning, fleetResult{})
	busy.job = job
	fake := func(p *fleetPart) *fleet {
		return &fleet{u: u, ended: true, cancel: func() {}, parts: []*fleetPart{p}, rows: p.rows}
	}
	sc.run = fake(&fleetPart{files: sc.files, dir: sc.dir.Text(), rows: []*fleetRow{row(0, fleetDone, fleetResult{files: 2}), row(1, fleetDone, fleetResult{files: 1, skip: 1}), busy,
		row(3, fleetFailed, fleetResult{err: plainErr(i18n.F("many.nodir", i18n.Keep("/var/www/my-website")))}), row(4, fleetWaiting, fleetResult{})}})
	sc.run.ended = false
	e.shoot(tag+"send2", w, h)
	u.xferScr.tab = tabHistory
	e.shoot(tag+"xfer", w, h)
	u.xferScr.tab = tabUpload
	busy.state, busy.res, sc.run.rows[4].state, sc.run.ended = fleetDone, fleetResult{files: 2}, fleetStopped, true
	sc.run.ver.Add(1)
	e.shoot(tag+"send3", w, h)
	u.manyShots(e, tag, w, h)

	u.openSeveral(false, hosts)
	sc = &u.runScr
	sc.cmd.Editor.SetText("systemctl is-active nginx")
	e.shoot(tag+"run1", w, h)
	long := strings.Repeat("Dec 29 15:04:05 web-02 nginx[812]: a line of the log\n", 30)
	sc.run = fake(&fleetPart{cmd: sc.cmd.Text(), rest: hosts[4:], rows: []*fleetRow{row(1, fleetDone, fleetResult{out: "active", hasOut: true}), row(2, fleetDone, fleetResult{out: long, hasOut: true, cut: true}),
		row(3, fleetFailed, fleetResult{out: "inactive", hasOut: true, code: 3})}})
	e.shoot(tag+"run2", w, h)
	sc.run.parts[0].rest = nil
	e.shoot(tag+"run3", w, h)
	go u.askTaken(context.Background(), &takenAnswer{}, "web-01", []string{"index.html", "app.js"})
	e.settle(w, h, 5*time.Second, func() bool { return u.modal != nil })
	e.shoot(tag+"ask", w, h)
	u.modal = nil
}

// manyShots has more than a thousand servers on the Transfers page.
func (u *UI) manyShots(e *shotEnv, tag string, w, h int) {
	ar := i18n.RTL()
	name := func(en, a string) string {
		if ar {
			return a
		}
		return en
	}
	keep, cats, hist := u.data.Hosts, u.data.Categories, u.data.Transfers
	defer func() { u.data.Hosts, u.data.Categories, u.data.Transfers = keep, cats, hist }()
	u.data.Hosts, u.data.Categories = nil, nil
	var all []store.Host
	add := func(cat, pre string, n int) {
		id := ""
		if cat != "" {
			id = u.data.AddCategory(cat).ID
		}
		for i := range n {
			all = append(all, store.Host{ID: pre + itoa(i), Name: fmt.Sprintf("%s-%03d", pre, i+1), Addr: fmt.Sprintf("10.0.%d.%d", i/250, i%250+1), User: "root", Port: 22, Category: id})
		}
	}
	add(name("Web servers", "خوادم الويب"), "web", 780)
	add(name("Databases", "قواعد البيانات"), "db", 220)
	add(name("Clients", "عملاء"), "client", 260)
	add("", "test", 50)
	u.data.Hosts = all
	sc := &u.sendScr
	sc.reset(u, true, all[:1000])
	sc.files = []pickedFile{{name: "index.html", size: 18 << 10}}
	sc.dir.Editor.SetText("/var/www/my-website")
	e.shoot(tag+"many1", w, h)
	sc.pick.find.Editor.SetText("db-01")
	e.shoot(tag+"many1s", w, h)
	f := u.newFleet(all[:1000])
	f.cancel, f.ended = func() {}, false
	f.parts[0].files, f.parts[0].dir = sc.files, sc.dir.Text()
	for i, r := range f.rows {
		switch {
		case i%113 == 0:
			r.set(fleetFailed, fleetResult{err: plainErr(i18n.T("err.timeout"))})
		case i > 990:
			r.set(fleetFailed, fleetResult{err: plainErr(i18n.F("many.nodir", "/var/www/my-website"))})
		case i < 700:
			r.set(fleetDone, fleetResult{files: 1})
		case i < 720:
			r.set(fleetRunning, fleetResult{})
		}
	}
	sc.run = f
	e.shoot(tag+"many2", w, h)
	for i, a := range all[:3] {
		f.keys = append(f.keys, &newKey{rows: []*fleetRow{f.rows[i]}, req: sshx.HostKeyRequest{Host: a.Addr, KeyType: "ssh-ed25519", Fingerprint: "SHA256:YAYBE6RYV/2FrIyO3pdrf0LX43FUz+DWZZtZVvDD1t" + itoa(i)}})
	}
	u.fleetWaits(f)
	e.shoot(tag+"many3", w, h)
	f.keys = nil
	f.askGoOn(f.parts[0], i18n.T("err.timeout"), 990)
	e.shoot(tag+"many4", w, h)
	u.modal, u.keyAsk = nil, nil
	sc.run = nil
	now := u.now
	u.data.Transfers = []store.TransferRecord{
		{Name: "index.html", Upload: true, Servers: 1000, Failed: 14, Left: make([]string, 14), Remote: "/var/www/my-website", Time: now.Add(-2 * time.Minute)},
		{Name: "backup.tar.gz", HostName: "db-main", Size: 240 << 20, OK: true, Time: now.Add(-time.Hour)},
		{Name: "nginx.conf", Items: 3, Upload: true, Servers: 3, OK: true, Time: now.Add(-3 * time.Hour)},
		{Name: "logo.png", HostName: "web-01", Size: 18 << 10, Upload: true, OK: true, Time: now.Add(-30 * time.Hour)},
	}
	u.xferScr.tab = tabHistory
	e.shoot(tag+"many5", w, h)
	u.xferScr.tab = tabUpload

	// The same for commands.
	u.navigateRoot(PageHome)
	e.shoot(tag+"cmd0", w, h)
	u.navigateRoot(PageRunMany)
	sc = &u.runScr
	sc.drop()
	e.frame(w, h)
	e.shoot(tag+"cmd1", w, h)
	sc.reset(u, false, all[:1000])
	sc.cmd.Editor.SetText("systemctl is-active nginx")
	e.shoot(tag+"cmd2", w, h)
	f = u.newFleet(all[:1000])
	f.cancel, f.ended, f.parts[0].cmd = func() {}, false, sc.cmd.Text()
	for i, r := range f.rows {
		switch {
		case i%113 == 0:
			r.set(fleetFailed, fleetResult{err: plainErr(i18n.T("err.timeout"))})
		case i%97 == 5:
			r.set(fleetFailed, fleetResult{out: "inactive", hasOut: true, code: 3})
		case i < 940:
			r.set(fleetDone, fleetResult{out: "active", hasOut: true})
		}
	}
	sc.run = f
	e.shoot(tag+"cmd3", w, h)
	sc.run = nil
	sc.askMany(u, 1000, func() {})
	u.data.Settings.CommandTogether, u.data.Settings.CommandAtOnce = true, 1000
	sc.askMany(u, 1000, func() {})
	e.shoot(tag+"cmd4", w, h)
	u.data.Settings.CommandTogether = false
	u.modal = nil
	sc.drop()
	u.navigateRoot(PageTransfers)
}
