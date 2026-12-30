package ui

import (
	"io"
	"net"

	"gioui.org/f32"

	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/assets"
	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/lan"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// TestGuideShots renders the pictures of docs/user-guide*.md. Run it only
// through `make guide-shots`, which starts it in a sandbox (bwrap) with an
// invented home folder, computer name and server folder, so no picture shows
// the real ones. GUIDE=<dir> is where the PNGs go; GUIDE_SRV the folder the
// test server serves (inside the sandbox: /var/www/my-website).
func TestGuideShots(t *testing.T) {
	out := os.Getenv("GUIDE")
	if out == "" {
		t.Skip("set GUIDE=dir (use make guide-shots)")
	}
	os.MkdirAll(out, 0o755)
	for _, lang := range []string{"en", "ar"} {
		if only := os.Getenv("GUIDE_ONLY"); only != "" && only != lang {
			continue
		}
		t.Run(lang, func(t *testing.T) { guideShots(t, out, lang) })
	}
	i18n.Set(i18n.English)
}

func guideShots(t *testing.T, out, lang string) {
	const dw, dh = 1280, 800 // desktop (dp, scale 1)
	const pw, ph = 400, 860  // phone (dp, scale 2)
	name := func(s string) string { return lang + "-" + s }

	// 1. First start: no vault yet.
	{
		dir := t.TempDir()
		store.SavePrefs(dir, store.Prefs{}, store.Prefs{Language: lang, Theme: "light"})
		coll, err := assets.Collection()
		if err != nil {
			t.Fatal(err)
		}
		e := &shotEnv{t: t, u: New(Platform{DataDir: dir, SystemLanguage: func() string { return lang }}, coll), out: out, scale: 1}
		e.shoot(name("01-create"), dw, dh)
		e.u.Shutdown()
	}

	e, srv := newGuideEnv(t, out, lang)
	u := e.u
	// What needs a picker isn't shown without one.
	u.plat.ChooseFiles = func() ([]io.ReadCloser, error) { return nil, nil }
	u.plat.CreateFile = func(string) (io.WriteCloser, error) { return nil, os.ErrInvalid }
	e.shoot(name("02-unlock"), dw, dh)
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if name := os.Getenv("GUIDE_HOST"); name != "" {
		// The sandbox's /etc/hosts points this name to 127.0.0.1.
		srv.User = "deploy"
		h, _ := v.Data.Host("h1")
		h.Addr, h.User = name, "deploy"
		v.Data.PutHost(h)
		for _, k := range v.Data.KnownHosts {
			k.Host = net.JoinHostPort(name, strconv.Itoa(srv.Port))
			v.Data.PutKnownHost(k)
			break
		}
	}
	u.unlocked(v)

	// 2. Adding a server, and the question on the first connection.
	u.startNewHost()
	u.hostEdit.name.Editor.SetText("prod-api")
	u.hostEdit.addr.Editor.SetText("203.0.113.10")
	u.hostEdit.user.Editor.SetText("deploy")
	e.shoot(name("03-add-server"), dw, dh)
	u.hostEdit.was = u.hostEdit.form() // leave without a question
	u.hostEdit.many = true
	e.shoot(name("03b-several-servers"), dw, dh)
	u.hostEdit.many = false
	u.navigateRoot(PageHome)
	reply := make(chan bool, 1)
	u.showHostKeyDialog(sshx.HostKeyRequest{Host: "203.0.113.10:22", KeyType: "ssh-ed25519",
		Fingerprint: "SHA256:7rQ2mX0n4cVf1YbK3sHdL9aTqE8uWjZpNgR5oC6iByM"}, reply)
	e.shoot(name("04-host-key"), dw, dh)
	u.closeModal()

	// 3. Home, connected.
	var host store.Host
	for _, h := range u.data.Hosts {
		if h.ID == "h1" {
			host = h
		}
	}
	u.connect(host, nil)
	e.settle(dw, dh, 8*time.Second, func() bool {
		s := u.active
		return s != nil && s.connected() && s.Remote != nil && len(s.Remote.entries) > 0 && s.Stats.CPUPercent >= 0
	})
	if s := u.active; s == nil || !s.connected() {
		t.Fatalf("not connected: %+v", s)
	}
	u.navigateRoot(PageHome)
	e.shoot(name("05-home"), dw, dh)

	// The Servers tab with categories.
	names := []string{"Clients", "Work"}
	if lang == "ar" {
		names = []string{"العملاء", "العمل"}
	}
	clients, work := u.data.AddCategory(names[0]), u.data.AddCategory(names[1])
	u.setCategory("h1", clients.ID)
	u.setCategory("h3", clients.ID)
	u.setCategory("h2", work.ID)
	showAll(u)
	e.shoot(name("05b-categories"), dw, dh)
	u.data.DeleteCategory(clients.ID)
	u.data.DeleteCategory(work.ID)

	// 4. Files.
	u.navigateRoot(PageFiles)
	sess := u.active
	e.settle(dw, dh, 3*time.Second, func() bool { return len(sess.Terms) > 0 })
	e.fakeLs(sess, dw, dh)
	e.shoot(name("06-files"), dw, dh)
	e.shoot(name("readme-desktop"), 1440, 900) // README picture
	b := sess.Remote
	n := 0
	for _, en := range b.view {
		if !en.IsDir && n < 3 {
			b.selected[en.Path] = true
			n++
		}
	}
	e.shoot(name("07-select"), dw, dh)
	// Where a click would have opened a menu (start edge: right in Arabic).
	at := func(x, y float32) {
		if lang == "ar" {
			x = dw - x
		}
		u.pointerAt = f32.Pt(x, y)
	}
	b.selected = map[string]bool{}
	for _, en := range b.view {
		if en.Name == "config.yaml" {
			at(300, 605)
			u.entryMenu(b, en)
			e.shoot(name("08-file-menu"), dw, dh)
			u.closeModal()
			u.editorScr.open(u, b, en)
			e.settle(dw, dh, 3*time.Second, func() bool { return !u.editorScr.loading })
			e.shoot(name("09-editor"), dw, dh)
			u.navigateRoot(PageFiles)
		}
	}

	// 5. Terminal: at the bottom, with two tabs.
	u.data.Settings.TermDock = "bottom"
	sess.openTerminal(b.Path, true)
	e.settle(dw, dh, 3*time.Second, func() bool { return len(sess.Terms) > 1 })
	sess.Terms[len(sess.Terms)-1].name = "logs"
	e.fakeLs(sess, dw, dh)
	e.shoot(name("10-terminal"), dw, dh)
	u.data.Settings.TermDock = ""
	sess.panes = bothPanes
	e.settle(dw, dh, 3*time.Second, func() bool { return u.local != nil && len(u.local.entries) > 0 })
	e.shoot(name("06b-local"), dw, dh)
	sess.panes = minLocal

	// Several servers: the tabs, and the list over them.
	more := fakeSessions(u, 9, sConnected)
	more[3].State = sFailed
	for _, i := range []int{5, 1} {
		u.switchTo(more[i])
		e.frame(dw, dh)
	}
	u.switchTo(sess)
	u.openSwitcher(swAll)
	e.shoot(name("10b-servers"), dw, dh)
	u.closeModal()
	for _, s := range more {
		s.close()
		u.data.DeleteHost(s.Host.ID)
	}

	// 6–9. Keys, tunnels, transfers, settings.
	u.navigateRoot(PageKeys)
	e.shoot(name("11-keys"), dw, dh)
	sshDir := t.TempDir()
	priv, info, _ := sshx.GenerateKey(sshx.KeyEd25519, "")
	os.WriteFile(filepath.Join(sshDir, "id_ed25519"), []byte(priv), 0o600)
	os.WriteFile(filepath.Join(sshDir, "id_ed25519.pub"), []byte(info.Authorized), 0o600)
	u.plat.SSHDir = sshDir
	u.importKeyDialog(nil)
	e.settle(dw, dh, 2*time.Second, func() bool { return false })
	e.shoot(name("12-import-key"), dw, dh)
	u.closeModal()
	u.navigateRoot(PageTunnels)
	e.shoot(name("13-tunnels"), dw, dh)
	u.guideSeveral(e, name, dw, dh)
	u.navigateRoot(PageSettings)
	e.shoot(name("16-settings"), dw, dh)

	// 10. Sync: the menu, the code, pairing over Wi-Fi; Settings shows its Sync row.
	u.setScr.list.Position.First, u.setScr.list.Position.Offset = 13, 0
	at(300, 545)
	u.syncMenu()
	e.shoot(name("17-sync-menu"), dw, dh)
	u.closeModal()
	cfg, err := store.NewSyncConfig("h1", ".kobrish/sync.bin")
	if err != nil {
		t.Fatal(err)
	}
	u.data.Sync = &cfg
	u.syncCodeDialog()
	e.shoot(name("18-sync-code"), dw, dh)
	u.closeModal()
	u.data.Sync = nil

	lanPort = 0
	defer func() { lanPort = lan.Port }()
	other := lanUI(t, "password g")
	i18n.Set(lang) // the second device switched the shared language
	u.lanOffer()
	sa := u.lan
	e.shoot(name("19-wifi-offer"), dw, dh)
	other.lanJoin()
	other.lan.connect("127.0.0.1:" + strconv.Itoa(sa.port))
	if !pump2(t, u, other, 10*time.Second, func() bool { return sa.number != "" }) {
		t.Fatal("no number")
	}
	e.shoot(name("20-wifi-number"), dw, dh)
	other.Shutdown()
	u.closeModal()
	u.lan = nil

	// Pro on phones: the trial and, once it is over, the amounts.
	e.scale = 2
	tiers := []ProTier{{"pro_unlock_299", "$2.99"}, {"pro_unlock_499", "$4.99"}, {"pro_unlock_999", "$9.99"},
		{"pro_unlock_1999", "$19.99"}, {"pro_unlock_4999", "$49.99"}, {"pro_unlock_9999", "$99.99"},
		{"pro_unlock_19999", "$199.99"}, {"pro_unlock_49999", "$499.99"}, {"pro_unlock_99999", "$999.99"}}
	st := ProState{TrialDays: 30} // as in kobrish-mobile
	u.plat.ProState = func() ProState { return st }
	u.plat.ProTiers = func() []ProTier { return tiers }
	u.plat.BuyPro = func(string, func(ProResult)) {}
	u.syncMenu()
	e.shoot(name("21-phone-sync"), pw, ph)
	u.closeModal()
	st.TrialEnd = time.Now().Add(-time.Minute)
	u.syncMenu()
	e.shoot(name("22-phone-pro"), pw, ph)
	u.closeModal()
	u.plat.ProState, u.plat.ProTiers, u.plat.BuyPro = nil, nil, nil

	// Phones: files and terminal.
	u.navigateRoot(PageFiles)
	e.shoot(name("23-phone-files"), pw, ph)
	e.shoot(name("readme-mobile-files"), pw, ph) // README picture, full size
	u.navigateRoot(PageTerminal)
	e.fakeLs(sess, pw*2, ph*2) // the phone width rewrapped the screen
	e.shoot(name("24-phone-terminal"), pw, ph)
	e.shoot(name("readme-mobile-terminal"), pw, ph)

	// Google Play's pictures (kobrish-mobile/scripts/store-pictures.py frames them).
	e.scale = 2.5
	const sw, sh = pw * 5 / 2, ph * 5 / 2
	u.plat.Mobile = true
	e.fakeLs(sess, sw, sh)
	e.shoot(name("store-terminal"), pw, ph)
	u.navigateRoot(PageFiles)
	e.shoot(name("store-files"), pw, ph)
	u.navigateRoot(PageHome)
	e.shoot(name("store-home"), pw, ph)
	u.navigateRoot(PageTunnels)
	e.shoot(name("store-tunnels"), pw, ph)
	u.guideCommand(e, name("store-several"), pw, ph)
	u.navigateRoot(PageFiles)
	u.plat.LocalHome = func() string { return "/home/demo" }
	sess.onLocal = true
	e.settle(sw, sh, 3*time.Second, func() bool { return u.local != nil && len(u.local.entries) > 0 })
	e.shoot(name("store-local"), pw, ph)
	sess.onLocal = false

	u.Shutdown()
}

// guideSeveral draws the work on several servers, with invented servers and
// results.
func (u *UI) guideSeveral(e *shotEnv, name func(string) string, w, h int) {
	all, back := u.guideHosts()
	defer back()
	files := []pickedFile{{name: "index.html", size: 18 << 10}, {name: "app.js", size: 240 << 10}}
	const dir = "/var/www/my-website"

	u.openSeveral(true, all[:3])
	sc := &u.sendScr
	sc.files = files
	sc.dir.Editor.SetText(dir)
	e.shoot(name("15-transfers"), w, h)
	sc.addGroup(u)
	sc.files = []pickedFile{{name: "my.cnf", size: 2 << 10}}
	sc.dir.Editor.SetText("/etc/mysql")
	sc.pick.sel["db-main"], sc.pick.sel["db-copy"], sc.pick.dirty = true, true, true
	e.frame(w, h)
	sc.shut = false
	e.shoot(name("15d-groups"), w, h)
	sc.drop()

	ago := func(m int) time.Time { return u.now.Add(-time.Duration(m) * time.Minute) }
	u.data.Transfers = []store.TransferRecord{
		{Name: "index.html", HostName: "web-01", Upload: true, OK: true, Remote: dir, Size: 258 << 10, Items: 2, Servers: 3, Time: ago(4)},
		{Name: "my.cnf", HostName: "db-main", Upload: true, Remote: "/etc/mysql", Size: 2 << 10, Servers: 2, Failed: 1, Left: []string{"db-copy"}, Time: ago(12)},
		{Name: "backup-2026.tar.gz", HostName: "db-main", OK: true, Remote: "/srv/backup-2026.tar.gz", Size: 3 << 20, Time: ago(50)},
	}
	u.xferScr.tab = tabHistory
	e.shoot(name("15b-history"), w, h)
	u.xferScr.tab = tabUpload

	u.guideCommand(e, name("15c-commands"), w, h)
}

// guideHosts puts invented servers in place of the others until back is called.
func (u *UI) guideHosts() (all []store.Host, back func()) {
	hosts, cats, history := u.data.Hosts, u.data.Categories, u.data.Transfers
	names := []string{"Web servers", "Databases"}
	if i18n.RTL() {
		names = []string{"خوادم الويب", "قواعد البيانات"}
	}
	u.data.Hosts, u.data.Categories = nil, nil
	web, db := u.data.AddCategory(names[0]).ID, u.data.AddCategory(names[1]).ID
	for i, n := range []string{"web-01", "web-02", "web-03", "db-main", "db-copy"} {
		c := web
		if i > 2 {
			c = db
		}
		all = append(all, u.data.PutHost(store.Host{ID: n, Name: n, Addr: "192.0.2." + strconv.Itoa(20+i), User: "deploy", Port: 22, Category: c}))
	}
	showAll(u)
	return all, func() { u.data.Hosts, u.data.Categories, u.data.Transfers = hosts, cats, history }
}

// guideCommand draws the results of a command, invented too.
func (u *UI) guideCommand(e *shotEnv, name string, w, h int) {
	all, back := u.guideHosts()
	defer back()
	u.openSeveral(false, all[:3])
	sc := &u.runScr
	const cmd = "systemctl is-active nginx"
	sc.cmd.Editor.SetText(cmd)
	p := &fleetPart{cmd: cmd}
	for i, host := range all[:3] {
		r := &fleetRow{host: host, part: p, state: fleetDone, res: fleetResult{out: "active", hasOut: true}}
		if i == 2 {
			r.state, r.res = fleetFailed, fleetResult{out: "inactive", hasOut: true, code: 3}
		}
		p.rows = append(p.rows, r)
	}
	sc.run = &fleet{u: u, ended: true, cancel: func() {}, parts: []*fleetPart{p}, rows: p.rows}
	e.shoot(name, w, h)
	sc.drop()
}

// fakeLs makes the echo shell of the test server look like a real one: what is
// sent comes straight back, colours included. It waits for the cd that a new
// terminal types first, then clears the screen.
func (e *shotEnv) fakeLs(s *Session, w, h int) {
	t := s.activeTerm()
	if t == nil {
		return
	}
	e.settle(w, h, 3*time.Second, func() bool { return strings.Contains(t.ScreenText(), "cd ") })
	const g, bl, c, r0 = "\x1b[1;32m", "\x1b[1;34m", "\x1b[1;36m", "\x1b[0m"
	prompt := g + "deploy@prod-api" + r0 + ":" + bl + "/var/www/my-website" + r0 + "$ "
	lines := []string{ // narrow enough for a phone
		"\x1b[2J\x1b[H" + prompt + "ls",
		bl + "assets" + r0 + "   config.yaml  index.php",
		bl + "public" + r0 + "   " + g + "deploy.sh" + r0 + "    " + c + "logo.png" + r0,
		bl + "storage" + r0 + "  error.log    README.md",
		bl + "vendor" + r0 + "   backup-2026.tar.gz",
		prompt + "uptime",
		" 10:42:17 up 23 days, load: 0.08",
		prompt,
	}
	t.SendText(strings.Join(lines, "\x1b[1E")) // CSI E: the start of the next line (a newline is sent as Enter)
	e.settle(w, h, 2*time.Second, func() bool { return strings.Contains(t.ScreenText(), "load average") })
}

// newGuideEnv is newShotEnv with the server's files under GUIDE_ROOT (in the
// sandbox "/", so they are at /var/www/my-website).
func newGuideEnv(t *testing.T, out, lang string) (*shotEnv, *sshtest.Server) {
	root := os.Getenv("GUIDE_ROOT")
	if root == "" {
		root = t.TempDir()
	}
	if os.Getenv("GUIDE_HOST") != "" {
		sshtest.ListenAddr = "127.0.0.1:2222"
		defer func() { sshtest.ListenAddr = "127.0.0.1:0" }()
	}
	return newShotEnvAt(t, out, lang, "light", 1, root)
}
