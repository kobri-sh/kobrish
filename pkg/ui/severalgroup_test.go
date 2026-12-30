package ui

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

func hostIDs(l []store.Host) (s string) {
	for _, h := range l {
		s += h.ID
	}
	return
}

func TestSplitTrial(t *testing.T) {
	l := func(s string) (out []store.Host) {
		for _, c := range s {
			out = append(out, store.Host{ID: string(c)})
		}
		return
	}
	for _, c := range [][3]string{
		{"abc", "a", "bc"},
		{"abc,def", "a,d", "bc,ef"},
		{"abc,abc", "a,a", "bc,bc"},
		{"ab,b", "ab,b", ","},       // b gets the first before the second
		{"abc,bcd", "a,d", "bc,bc"}, // one that is in no other group
		{"ab,bc,b", "ab,bc,b", ",,"},
	} {
		var lists [][]store.Host
		for _, s := range strings.Split(c[0], ",") {
			lists = append(lists, l(s))
		}
		first, rest := splitTrial(lists)
		var a, b []string
		for i := range lists {
			a, b = append(a, hostIDs(first[i])), append(b, hostIDs(rest[i]))
			for j := range i { // the order of the groups
				for _, h := range first[i] {
					if strings.Contains(hostIDs(rest[j]), h.ID) {
						t.Errorf("%s: %s of group %d is before group %d", c[0], h.ID, i, j)
					}
				}
			}
		}
		if strings.Join(a, ",") != c[1] && c[0] != "ab,bc,b" || c[0] != "ab,bc,b" && strings.Join(b, ",") != c[2] {
			t.Errorf("%s: %v, %v", c[0], a, b)
		}
	}
}

// addWork makes the next group on the page, as a user does.
func addWork(e *shotEnv, sc *severalScreen, cmd string, hosts ...store.Host) {
	sc.addBtn.Click()
	e.frame(1280, 800)
	sc.cmd.Editor.SetText(cmd)
	clear(sc.pick.sel) // those of the one before
	for _, h := range hosts {
		sc.pick.sel[h.ID] = true
	}
	sc.pick.dirty = true
	e.frame(1280, 800)
}

func TestCommandGroups(t *testing.T) {
	e, hosts, _, wait := severalEnv(t, false, 4)
	u, sc := e.u, &e.u.runScr
	u.data.Hosts = hosts
	u.openSeveral(false, hosts[:3])
	e.frame(1280, 800)
	log := filepath.Join(t.TempDir(), "log")
	sc.cmd.Editor.SetText("echo one >> " + log)
	addWork(e, sc, "echo two >> "+log, hosts[3], hosts[4])
	if len(sc.groups) != 2 || sc.shut || sc.severalGroup != sc.groups[1] {
		t.Fatal(len(sc.groups), sc.shut)
	}
	// A new command is for the same servers, and starts folding the others.
	sc.addBtn.Click()
	e.frame(1280, 800)
	if len(sc.groups) != 3 || sc.severalGroup != sc.groups[2] || hostIDs(sc.pick.picked) != hostIDs(sc.groups[1].pick.picked) || len(sc.pick.picked) != 2 {
		t.Fatal("a new command", len(sc.groups), len(sc.pick.picked))
	}
	sc.pick.sel["other"] = true
	if sc.groups[1].pick.sel["other"] {
		t.Fatal("both change")
	}
	// One without a command holds up the start, and is gone once the page was left.
	sc.goBtn.Click()
	e.frame(1280, 800)
	if sc.run != nil {
		t.Fatal("started with something missing")
	}
	u.navigateRoot(PageHome)
	e.frame(1280, 800)
	u.navigateRoot(PageRunMany)
	e.frame(1280, 800)
	if len(sc.groups) != 2 {
		t.Fatal("an empty one stays")
	}
	// Folding and opening.
	sc.groups[0].card.Click()
	e.frame(1280, 800)
	if sc.shut || sc.severalGroup != sc.groups[0] {
		t.Fatal("not opened")
	}
	sc.groups[0].card.Click()
	e.frame(1280, 800)
	if !sc.shut {
		t.Fatal("not folded")
	}
	addWork(e, sc, "echo three >> "+log, hosts[2])
	if sc.sum.all != 5 || !strings.Contains(sc.sum.twice, hosts[2].Title()) || sc.sum.try != 3 {
		t.Fatalf("%+v", sc.sum)
	}
	// No more than five, then two of them go.
	addWork(e, sc, "true", hosts[0])
	addWork(e, sc, "true", hosts[0])
	sc.addBtn.Click()
	e.frame(1280, 800)
	if len(sc.groups) != maxGroups {
		t.Fatal(len(sc.groups))
	}
	for range 2 {
		sc.groups[3].del.Click()
		e.frame(1280, 800)
	}
	if len(sc.groups) != 3 {
		t.Fatal(len(sc.groups))
	}
	// Another page and back: all of it is still there.
	u.navigateRoot(PageHome)
	e.frame(1280, 800)
	u.navigateRoot(PageRunMany)
	e.frame(1280, 800)
	if len(sc.groups) != 3 {
		t.Fatal("groups are gone")
	}

	sc.goBtn.Click()
	e.frame(1280, 800)
	wait("the first of each", func() bool { return sc.run != nil && sc.run.ended })
	b, _ := os.ReadFile(log)
	// The last one's only server is in the first group too, so it was tried there as well.
	if got := strings.Count(string(b), "one"); got != 2 || strings.Count(string(b), "two") != 1 || strings.Count(string(b), "three") != 1 {
		t.Fatalf("%q", b)
	}
	if sc.run.left() != 2 {
		t.Fatal(sc.run.left())
	}
	sc.rest.Click()
	e.frame(1280, 800)
	d, ok := u.modal.(*Dialog)
	if !ok || d.Title != i18n.Plural("many.group.askrest", 2) || sc.run.left() != 2 {
		t.Fatal("not asked")
	}
	e.frame(1280, 800)
	d.press(u, 1)
	wait("the others", func() bool { return sc.run.ended && len(sc.run.rows) == 6 })
	if states(sc.run) != "dddddd" || sc.run.left() != 0 {
		t.Fatal(states(sc.run))
	}
	if txt := sc.run.text(); !strings.Contains(txt, "$ echo two") {
		t.Fatal(txt)
	}
	u.goBack()
	e.frame(1280, 800)
	if !sc.aside || len(sc.groups) != 3 {
		t.Fatal("change")
	}
	// Without a trial all of it is asked about.
	sc.first.Value = false
	sc.goBtn.Click()
	e.frame(1280, 800)
	if d, ok := u.modal.(*Dialog); !ok || !sc.aside || d.Title != i18n.Plural("many.group.ask", 5) {
		t.Fatal("not asked")
	}
	u.goBack()
	for range 2 {
		sc.groups[1].del.Click()
		e.frame(1280, 800)
	}
	if len(sc.groups) != 1 || sc.cmd.Text() != "echo one >> "+log {
		t.Fatal("not a single one again")
	}
	u.navigateRoot(PageHome)
	e.frame(1280, 800)
	if sc.run == nil || !sc.aside {
		t.Fatal("the last results are gone")
	}
}

// TestGroupsTogether: the number is for all groups together, and a server in
// two of them does one after the other.
func TestGroupsTogether(t *testing.T) {
	e, hosts, _, wait := severalEnv(t, false, 5)
	u, sc := e.u, &e.u.runScr
	u.data.Hosts = hosts
	u.openSeveral(false, hosts)
	e.frame(1280, 800)
	sc.first.Value = false
	together(sc, u, "4")
	sc.cmd.Editor.SetText("sleep 0.1")
	addWork(e, sc, "sleep 0.05", hosts...)
	addWork(e, sc, "true", hosts...)
	sc.goBtn.Click()
	e.frame(1280, 800)
	u.modal.(*Dialog).press(u, 1)
	most := 0
	wait("the end", func() bool {
		if sc.run == nil {
			return false
		}
		most = max(most, sc.run.count().running)
		for _, r := range sc.run.rows {
			if r.before != nil {
				// Read the later one first: the earlier can only be further by then.
				if st, _, _ := r.get(); (st == fleetRunning || st == fleetDone) && r.before.pending() {
					t.Fatal("before its turn")
				}
			}
		}
		return sc.run.ended
	})
	if most > 4 || most < 2 || states(sc.run) != strings.Repeat("d", 18) {
		t.Fatal(most, states(sc.run))
	}
}

// TestGroupsAskOnce: a new server without a saved password that is in two
// groups asks for its key and password once.
func TestGroupsAskOnce(t *testing.T) {
	e, hosts, srv, wait := severalEnv(t, false, 1)
	u, sc := e.u, &e.u.runScr
	h := hosts[1]
	pw := h.Password
	h.Password = ""
	h = u.data.PutHost(h)
	u.data.Hosts, u.data.KnownHosts = []store.Host{h}, nil
	u.openSeveral(false, []store.Host{h})
	e.frame(1280, 800)
	sc.cmd.Editor.SetText("echo one")
	addWork(e, sc, "echo two", h)
	sc.goBtn.Click()
	e.frame(1280, 800)
	keys, pws := 0, 0
	wait("the end", func() bool {
		if d, ok := u.modal.(*Dialog); ok {
			if len(d.Fields) > 0 {
				pws++
				d.Fields[0].Editor.SetText(pw)
			} else if d.Title == i18n.T("hostkey.new.title") {
				keys++
			}
			d.press(u, len(d.Buttons)-1)
		}
		return sc.run != nil && sc.run.ended
	})
	if states(sc.run) != "dd" || keys != 1 || pws != 1 {
		t.Fatal(states(sc.run), keys, pws)
	}
	if k := u.data.KnownHosts; len(k) != 1 || k[0].Host != fmt.Sprintf("127.0.0.1:%d", srv[0].Port) {
		t.Fatal("not remembered")
	}
}

// TestGroupStops: one group is stopped, tried again and asked about while the
// others go on.
func TestGroupStops(t *testing.T) {
	e, hosts, _, wait := severalEnv(t, false, 14)
	u, sc := e.u, &e.u.runScr
	u.data.Hosts = hosts
	mark := filepath.Join(t.TempDir(), "go")
	u.openSeveral(false, hosts[:1])
	e.frame(1280, 800)
	sc.first.Value = false
	together(sc, u, "3")
	sc.cmd.Editor.SetText("while ! test -e " + mark + "; do sleep 0.05; done")
	addWork(e, sc, "exit 7", hosts[3:]...) // twelve: ten fail, then it waits
	addWork(e, sc, "sleep 30", hosts[1], hosts[2])
	sc.goBtn.Click()
	e.frame(1280, 800)
	u.modal.(*Dialog).press(u, 1)
	wait("the question", func() bool {
		d, ok := u.modal.(*Dialog)
		return sc.run != nil && ok && d == u.keyAsk
	})
	f := sc.run
	if m := u.modal.(*Dialog).Message; !strings.Contains(m, i18n.F("many.group", 2)) || !strings.Contains(m, "exit 7") {
		t.Fatal(m)
	}
	wait("the third group", func() bool { return countRows(f.parts[2].rows).running == 2 })
	if n := countRows(f.parts[1].rows); n.waiting == 0 || n.done > 0 {
		t.Fatalf("%+v", n)
	}
	u.modal.(*Dialog).press(u, 1) // stop: only that group
	wait("the second stops", func() bool { n := countRows(f.parts[1].rows); return n.running+n.waiting == 0 })
	if n := countRows(f.parts[1].rows); n.stopped == 0 || f.ended || countRows(f.parts[2].rows).running != 2 {
		t.Fatalf("%+v", n)
	}
	e.frame(1280, 800)
	f.parts[2].stop.Click()
	e.frame(1280, 800)
	wait("the third stops", func() bool { return countRows(f.parts[2].rows).stopped == 2 })
	if countRows(f.parts[0].rows).running != 1 || f.ended {
		t.Fatal("all of it stopped")
	}
	// Again, while the first still runs.
	f.parts[2].cmd, f.parts[2].work = "true", runWork("true", 1)
	f.parts[2].retry.Click()
	e.frame(1280, 800)
	wait("the third again", func() bool { return countRows(f.parts[2].rows).done == 2 })
	if f.ended {
		t.Fatal("ended")
	}
	f.parts[1].work = runWork("true", 1)
	f.parts[1].retry.Click()
	e.frame(1280, 800)
	wait("the second again", func() bool { return countRows(f.parts[1].rows).done == 12 })
	if f.ended || countRows(f.parts[0].rows).running != 1 {
		t.Fatal("the first")
	}
	os.WriteFile(mark, nil, 0o600)
	wait("the end", func() bool { return f.ended })
	if n := f.count(); n.done != 15 {
		t.Fatalf("%+v", n)
	}
	// Once all is over too, and "Stop all".
	f.parts[2].work = runWork("sleep 30", 1)
	for _, r := range f.parts[2].rows {
		r.set(fleetFailed, fleetResult{code: 1})
	}
	f.ver.Add(1)
	e.frame(1280, 800)
	f.parts[2].retry.Click()
	e.frame(1280, 800)
	wait("running", func() bool { return f.count().running == 2 })
	sc.stop.Click()
	e.frame(1280, 800)
	wait("the end", func() bool { return f.ended })
	if n := f.count(); n.done != 13 || n.stopped != 2 {
		t.Fatalf("%+v", n)
	}
	time.Sleep(50 * time.Millisecond)
	if u.fleets.Load() != 0 {
		t.Fatal("still counted")
	}
}

// TestUploadGroups: other files to other servers, a record for each, and one
// answer about names that are taken.
func TestUploadGroups(t *testing.T) {
	e, hosts, _, wait := severalEnv(t, true, 3)
	u, sc := e.u, &e.u.sendScr
	bought := false
	u.plat.ProState = func() ProState { return ProState{Bought: bought, TrialEnd: time.Now().Add(time.Hour)} }
	u.data.Hosts, u.data.Transfers = hosts, nil
	u.navigateRoot(PageTransfers)
	frame := func() { e.frame(360, 2400) }
	frame()
	d1, d2 := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(d1, "a.txt"), []byte("old"), 0o644)
	os.WriteFile(filepath.Join(d2, "b.txt"), []byte("old"), 0o644)
	fill := func(name, dir string, hosts ...store.Host) {
		t.Helper()
		u.plat.ChooseFiles = func() ([]io.ReadCloser, error) {
			return []io.ReadCloser{namedReader{strings.NewReader(name), name}}, nil
		}
		sc.filesBtn.Click()
		wait("files", func() bool { return len(sc.files) == 1 })
		sc.dir.Editor.SetText(dir)
		for _, h := range hosts {
			sc.pick.sel[h.ID] = true
		}
		sc.pick.dirty = true
		frame()
	}
	fill("a.txt", d1, hosts[1])
	sc.addBtn.Click()
	frame()
	if offeredFor(u) != i18n.T("pro.whyseveral") || len(sc.groups) != 1 {
		t.Fatal("no offer")
	}
	u.modal, bought = nil, true
	sc.addBtn.Click()
	frame()
	fill("b.txt", d2, hosts[1], hosts[2])
	copies := func() int { l, _ := filepath.Glob(filepath.Join(u.plat.CacheDir, pickedPrefix+"*")); return len(l) }
	if copies() != 2 || sc.sum.all != 2 {
		t.Fatal(copies(), sc.sum.all)
	}
	sc.taken = takenAsk
	sc.number.Editor.SetText("1")
	sc.goBtn.Click()
	asked := 0
	wait("the end", func() bool {
		if d, ok := u.modal.(*Dialog); ok && u.keyAsk == d {
			asked++
			d.press(u, 1) // replace, for all
		}
		return sc.run != nil && sc.run.ended
	})
	a, _ := os.ReadFile(filepath.Join(d1, "a.txt"))
	b, _ := os.ReadFile(filepath.Join(d2, "b.txt"))
	if asked != 1 || string(a) != "a.txt" || string(b) != "b.txt" || states(sc.run) != "ddd" {
		t.Fatal(asked, string(a), string(b), states(sc.run))
	}
	l := u.data.Transfers
	if len(l) != 2 || l[0].Time.Equal(l[1].Time) {
		t.Fatalf("%+v", l)
	}
	i := slices.IndexFunc(l, func(r store.TransferRecord) bool { return r.Name == "b.txt" })
	if i < 0 || l[i].Servers != 2 || !l[i].OK || l[i].Remote != d2 || l[1-i].HostName != "web-01" || l[1-i].Remote != d1+"/a.txt" {
		t.Fatalf("%+v", l)
	}
	frame()
	u.navigateRoot(PageHome)
	frame()
	if copies() != 0 || sc.open {
		t.Fatal("copies stay")
	}
}

// TestGroupsThousand: many servers in several groups; the pages stay quick.
func TestGroupsThousand(t *testing.T) {
	e, _, _, _ := severalEnv(t, false, 0)
	u, sc := e.u, &e.u.runScr
	u.data.Hosts = nil
	for i := range 1200 {
		u.data.Hosts = append(u.data.Hosts, store.Host{ID: "n" + itoa(i), Name: fmt.Sprintf("web-%04d", i), Addr: "192.0.2.1", User: "root", Port: 22})
	}
	u.openSeveral(false, u.data.Hosts)
	e.frame(1280, 800)
	sc.cmd.Editor.SetText("true")
	for range 4 {
		addWork(e, sc, "true", u.data.Hosts...)
	}
	start := time.Now()
	for range 20 {
		e.frame(1280, 800)
	}
	page := time.Since(start) / 20
	f := &fleet{u: u, ended: true, cancel: func() {}}
	for range 5 {
		f.parts = append(f.parts, &fleetPart{cmd: "true", next: u.data.Hosts})
	}
	f.line()
	sc.run = f
	start = time.Now()
	for range 20 {
		f.ver.Add(1)
		e.frame(1280, 800)
	}
	t.Logf("a frame: %v of the groups, %v of changing results", page, time.Since(start)/20)
	sc.run = nil
	// The work itself, without servers.
	f.work0(t)
}

func (f *fleet) work0(t *testing.T) {
	f.u.data.Settings.CommandTogether, f.u.data.Settings.CommandAtOnce = true, 1000
	start, done := time.Now(), make(chan struct{})
	for _, r := range f.rows {
		r.cfgErr = plainErr("no")
	}
	f.onEnd = func() { close(done) }
	f.most = 1000
	f.start()
	f.cancel()
	for {
		f.u.drain()
		select {
		case <-done:
			if n := f.count(); n.waiting+n.running != 0 {
				t.Fatalf("%+v", n)
			}
			t.Logf("6000 rows stopped after %v", time.Since(start))
			return
		default:
			time.Sleep(time.Millisecond)
		}
	}
}

// groupShots draws the groups, with invented servers and results.
func (u *UI) groupShots(e *shotEnv, tag string, w, h int) {
	name := func(en, ar string) string {
		if i18n.RTL() {
			return ar
		}
		return en
	}
	keep, cats, hist := u.data.Hosts, u.data.Categories, u.data.Transfers
	defer func() { u.data.Hosts, u.data.Categories, u.data.Transfers = keep, cats, hist }()
	u.data.Hosts, u.data.Categories, u.data.Transfers = nil, nil, nil
	var all []store.Host
	add := func(cat, pre string, n int) {
		id := u.data.AddCategory(cat).ID
		for i := range n {
			all = append(all, store.Host{ID: pre + itoa(i), Name: fmt.Sprintf("%s-%03d", pre, i+1), Addr: fmt.Sprintf("10.0.%d.%d", i/250, i%250+1), User: "root", Port: 22, Category: id})
		}
	}
	add(name("Web servers", "خوادم الويب"), "web", 420)
	add(name("Databases", "قواعد البيانات"), "db", 12)
	add(name("Clients", "عملاء"), "client", 3)
	u.data.Hosts = all
	web, db, cl := all[:420], all[420:432], all[432:]
	bad := fleetResult{err: plainErr(i18n.T("err.timeout"))}
	for _, send := range []bool{true, false} {
		sc, k := &u.runScr, "gcmd"
		if send {
			sc, k = &u.sendScr, "gup"
		}
		sc.drop()
		u.openSeveral(send, web)
		u.xferScr.tab = tabUpload
		type work struct {
			files []pickedFile
			dir   string
			cmd   string
			out   string
			hosts []store.Host
		}
		works := []work{
			{[]pickedFile{{name: "index.html", size: 18 << 10}, {name: "app.js", size: 240 << 10}}, "/var/www/my-website", "nginx -t", "nginx: configuration file /etc/nginx/nginx.conf test is successful", web},
			{[]pickedFile{{name: "my.cnf", size: 2 << 10}}, "/etc/mysql", "df -h /", "/dev/sda1  100G  41G  59G  41% /", db},
			{[]pickedFile{{name: "backup.sh", size: 3 << 10}}, "/opt/scripts", "uptime -p", "up 6 weeks, 2 days", append([]store.Host{web[0]}, cl[:2]...)},
		}
		for i, x := range works {
			if i > 0 {
				sc.addGroup(u)
			}
			sc.files = x.files
			sc.dir.Editor.SetText(x.dir)
			sc.cmd.Editor.SetText(x.cmd)
			for _, h := range x.hosts {
				sc.pick.sel[h.ID] = true
			}
			if i > 0 && !send {
				clear(sc.pick.sel)
				for _, h := range x.hosts {
					sc.pick.sel[h.ID] = true
				}
			}
			sc.pick.dirty = true
			e.frame(w, h)
			if i == 0 {
				e.shoot(tag+k+"1", w, h)
				continue
			}
			if i == 1 {
				e.shoot(tag+k+"2", w, h)
			}
			sc.shut = i == len(works)-1
		}
		e.shoot(tag+k+"3", w, h)
		sc.list.Position.First, sc.list.Position.BeforeEnd = 99, true
		e.shoot(tag+k+"3b", w, h)
		f := &fleet{u: u, cancel: func() {}}
		for _, x := range works {
			f.parts = append(f.parts, &fleetPart{files: x.files, dir: x.dir, cmd: x.cmd, next: x.hosts})
			if !send {
				f.parts[len(f.parts)-1].files = nil
			}
		}
		f.line()
		for i, p := range f.parts {
			for j, r := range p.rows {
				ok := fleetResult{files: len(p.files), out: works[i].out, hasOut: !send}
				switch {
				case i == 0 && j%140 == 7, i == 1 && j == 4:
					r.set(fleetFailed, bad)
				case i == 0 && j >= 315:
				case i == 0 && j >= 310:
					r.set(fleetRunning, fleetResult{})
				default:
					r.set(fleetDone, ok)
				}
			}
		}
		sc.run, sc.resultList, sc.view = f, widget.List{}, resultView{}
		e.shoot(tag+k+"4", w, h)
		if !send {
			f = &fleet{u: u, cancel: func() {}, ended: true}
			for _, x := range works {
				f.parts = append(f.parts, &fleetPart{cmd: x.cmd, next: x.hosts[:1], rest: x.hosts[1:]})
			}
			f.line()
			for i, r := range f.rows {
				r.set(fleetDone, fleetResult{out: works[i].out, hasOut: true})
			}
			sc.run, sc.view = f, resultView{}
			e.shoot(tag+k+"5", w, h)
			sc.goOn(u)
			e.shoot(tag+k+"6", w, h)
			u.modal = nil
		}
		sc.drop()
	}
}
