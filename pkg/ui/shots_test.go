package ui

// Screenshot harness for visual review. It renders real screens against an
// in-process SSH server and writes PNGs. Run with:
//
//	SHOTS=/tmp/shots go test ./pkg/ui -run TestShots -v
//
// It is skipped unless SHOTS is set.

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/kobri-sh/kobrish/pkg/assets"
	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
	"github.com/kobri-sh/kobrish/pkg/store"
	"github.com/kobri-sh/kobrish/pkg/update"
)

type shotEnv struct {
	t      *testing.T
	u      *UI
	router input.Router
	out    string
	scale  float32
	ahead  time.Duration // what the app takes the time to be, past now
}

func (e *shotEnv) frame(w, h int) *op.Ops {
	ops := new(op.Ops)
	gtx := layout.Context{
		Ops:         ops,
		Now:         time.Now().Add(e.ahead),
		Metric:      unit.Metric{PxPerDp: e.scale, PxPerSp: e.scale},
		Constraints: layout.Exact(image.Pt(w, h)),
		Source:      e.router.Source(),
	}
	e.u.Layout(gtx)
	e.router.Frame(ops)
	return ops
}

// settle renders frames until cond holds (or a timeout), so posted
// background results are applied.
func (e *shotEnv) settle(w, h int, d time.Duration, cond func() bool) {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		e.frame(w, h)
		if cond != nil && cond() {
			for i := 0; i < 3; i++ {
				e.frame(w, h)
			}
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	if cond != nil {
		e.t.Logf("settle: condition not met after %v", d)
	}
}

func (e *shotEnv) shoot(name string, dpW, dpH int) {
	w, h := int(float32(dpW)*e.scale), int(float32(dpH)*e.scale)
	e.settle(w, h, 400*time.Millisecond, nil)
	win, err := headless.NewWindow(w, h)
	if err != nil {
		e.t.Skipf("headless GPU unavailable: %v", err)
	}
	defer win.Release()
	if err := win.Frame(e.frame(w, h)); err != nil {
		e.t.Fatal(err)
	}
	img := image.NewRGBA(image.Rectangle{Max: image.Pt(w, h)})
	if err := win.Screenshot(img); err != nil {
		e.t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(e.out, name+".png"))
	if err != nil {
		e.t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		e.t.Fatal(err)
	}
	e.t.Logf("wrote %s", f.Name())
}

func writeTree(t *testing.T, root string) {
	files := map[string]string{
		"var/www/my-website/index.php":          "<?php echo 'hi'; ?>\n",
		"var/www/my-website/config.yaml":        "server:\n  port: 8080\n",
		"var/www/my-website/.env":               "SECRET=1\n",
		"var/www/my-website/deploy.sh":          "#!/bin/sh\necho deploy\n",
		"var/www/my-website/error.log":          strings.Repeat("error line\n", 4000),
		"var/www/my-website/backup-2026.tar.gz": strings.Repeat("x", 3<<20),
		"var/www/my-website/logo.png":           strings.Repeat("p", 48000),
		"var/www/my-website/README.md":          "# My website\n",
		"var/www/my-website/assets/app.js":      "console.log(1)\n",
		"var/www/my-website/storage/x.txt":      "x\n",
		"var/www/my-website/vendor/a.txt":       "a\n",
		"var/www/my-website/public/a.txt":       "a\n",
		"var/www/my-website/notes-ملاحظات.txt":  "مرحبا\n",
	}
	for p, c := range files {
		full := filepath.Join(root, p)
		os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	os.Chmod(filepath.Join(root, "var/www/my-website/deploy.sh"), 0o755)
	os.Chmod(filepath.Join(root, "var/www/my-website/.env"), 0o600)
}

func newShotEnv(t *testing.T, out, lang, theme string, scale float32) (*shotEnv, *sshtest.Server) {
	return newShotEnvAt(t, out, lang, theme, scale, t.TempDir())
}

// newShotEnvAt serves the demo files under root.
func newShotEnvAt(t *testing.T, out, lang, theme string, scale float32, root string) (*shotEnv, *sshtest.Server) {
	writeTree(t, root)
	srv := sshtest.Start(t, root)

	dataDir := t.TempDir()
	store.SavePrefs(dataDir, store.Prefs{}, store.Prefs{Language: lang, Theme: theme})
	v, err := store.Create(dataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	d := v.Data
	now := time.Now()
	host := store.Host{ID: "h1", Name: "prod-api", Addr: srv.Addr, Port: srv.Port, User: srv.User,
		Auth: store.AuthPassword, Password: srv.Password, StartDir: filepath.Join(root, "var/www/my-website"), Favorite: true, LastUsed: now}
	d.PutHost(host)
	d.PutHost(store.Host{ID: "h2", Name: "staging-db", Addr: "10.0.4.12", Port: 22, User: "postgres", Auth: store.AuthKey, LastUsed: now.Add(-3 * time.Hour)})
	d.PutHost(store.Host{ID: "h3", Name: "خادم النسخ الاحتياطي", Addr: "backup.example.net", Port: 2222, User: "backup", Auth: store.AuthAgent, LastUsed: now.Add(-50 * time.Hour)})
	d.PutHost(store.Host{ID: "h4", Addr: "pi.local", Port: 22, User: "pi", Auth: store.AuthPassword})
	d.PutKey(store.Key{ID: "k1", Name: "laptop-ed25519", Type: "ssh-ed25519", Public: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample laptop", Fingerprint: "SHA256:3b1c9Zr0Yk1ExampleFingerprintxQ", Created: now.Add(-400 * time.Hour)})
	d.PutTunnel(store.Tunnel{ID: "t1", Name: "Postgres", HostID: "h1", Kind: store.TunnelLocal, BindAddr: "127.0.0.1", BindPort: 0, TargetHost: "127.0.0.1", TargetPort: 5432})
	d.PutTunnel(store.Tunnel{ID: "t2", Name: "SOCKS", HostID: "h2", Kind: store.TunnelDynamic, BindAddr: "127.0.0.1", BindPort: 1080})
	for i, r := range []store.TransferRecord{
		{Name: "backup-2026.tar.gz", HostName: "prod-api", Remote: "/var/backups", Size: 734 << 20, OK: true},
		{Name: "nginx.conf", HostName: "prod-api", Remote: "/etc/nginx", Size: 4210, Upload: true, OK: true},
		{Name: "dump.sql", HostName: "staging-db", Remote: "/tmp", Size: 92 << 20, Error: "connection lost"},
	} {
		r.Time = now.Add(-time.Duration(i*37+2) * time.Minute)
		d.AddTransfer(r)
	}
	pub := srv.HostKey.PublicKey()
	sum := sha256.Sum256(pub.Marshal())
	d.PutKnownHost(store.KnownHost{Host: net.JoinHostPort(srv.Addr, strconv.Itoa(srv.Port)), Type: pub.Type(),
		Key: base64.StdEncoding.EncodeToString(pub.Marshal()), Fingerprint: "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:]), Added: now})
	d.ToggleBookmark("h1", filepath.Join(root, "var/www/my-website"), "my-website")
	if err := v.Save(); err != nil {
		t.Fatal(err)
	}

	coll, err := assets.Collection()
	if err != nil {
		t.Fatal(err)
	}
	u := New(Platform{DataDir: dataDir, SystemLanguage: func() string { return "en" }}, coll)
	t.Cleanup(func() { u.resume.release() }) // Windows can't delete a file that is open
	return &shotEnv{t: t, u: u, out: out, scale: scale}, srv
}

func TestShots(t *testing.T) {
	out := os.Getenv("SHOTS")
	if out == "" {
		t.Skip("set SHOTS=dir to render screenshots")
	}
	os.MkdirAll(out, 0o755)
	only := os.Getenv("SHOTS_ONLY")
	for _, c := range []struct{ lang, theme string }{{"en", "light"}, {"ar", "light"}, {"en", "dark"}, {"ar", "dark"}} {
		tag := c.lang + "-" + c.theme
		if only != "" && !strings.Contains(tag, only) {
			continue
		}
		t.Run(tag, func(t *testing.T) { runShots(t, out, c.lang, c.theme) })
	}
	i18n.Set(i18n.English)
}

func runShots(t *testing.T, out, lang, theme string) {
	tag := lang + "-" + theme
	e, _ := newShotEnv(t, out, lang, theme, 2)
	u := e.u
	const pw, ph = 400, 860 // phone (dp)
	const dw, dh = 1440, 900

	e.shoot(tag+"-00-lock-phone", pw, ph)

	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	e.shoot(tag+"-01-home-phone", pw, ph)

	host := u.data.Hosts[0]
	for _, h := range u.data.Hosts {
		if h.ID == "h1" {
			host = h
		}
	}
	u.connect(host, nil)
	W, H := int(pw*e.scale), int(ph*e.scale)
	e.settle(W, H, 8*time.Second, func() bool {
		s := u.active
		return s != nil && s.connected() && s.Remote != nil && len(s.Remote.entries) > 0 && s.Stats.CPUPercent >= 0
	})
	if s := u.active; s == nil || !s.connected() {
		t.Fatalf("not connected: %+v", s)
	}
	e.shoot(tag+"-02-home-session-phone", pw, ph)

	u.navigateRoot(PageFiles)
	e.shoot(tag+"-03-files-phone", pw, ph)

	b := u.active.Remote
	n := 0
	for _, en := range b.view {
		if !en.IsDir && n < 3 {
			b.selected[en.Path] = true
			n++
		}
	}
	e.shoot(tag+"-04-files-select-phone", pw, ph)
	b.selected = map[string]bool{}
	b.desc = true
	u.sortMenu(b)
	e.shoot(tag+"-04b-sort-menu-phone", pw, ph)
	u.closeModal()
	b.desc = false

	u.active.openTerminal(b.Path, true)
	e.settle(W, H, 3*time.Second, func() bool { return len(u.active.Terms) > 0 })
	if tt := u.active.activeTerm(); tt != nil {
		tt.SendText("ls -la --color\n")
	}
	e.shoot(tag+"-05-terminal-phone", pw, ph)

	u.navigateRoot(PageSettings)
	e.shoot(tag+"-06-settings-phone", pw, ph)
	// Lower half: connection and security (the auto-lock stepper).
	u.setScr.list.Position.First, u.setScr.list.Position.Offset = 9, 0
	u.data.Settings.AutoLockMin = 15
	e.shoot(tag+"-06b-settings-security-phone", pw, ph)
	u.data.Settings.AutoLockMin = 0
	// Desktop update notice: the About rows and the dialog.
	u.plat.UpdateURL = "test"
	u.plat.OpenURL = func(string) error { return nil }
	rel := update.Release{Version: "1.0.1", Build: 5, URL: "https://example.com"}
	u.upd.release = &rel
	u.setScr.list.Position.First = 15
	e.shoot(tag+"-06c-settings-update-phone", pw, ph)
	u.updateDialog(rel)
	e.shoot(tag+"-06d-update-dialog-phone", pw, ph)
	u.closeModal()
	u.upd.release, u.plat.UpdateURL, u.plat.OpenURL = nil, "", nil
	u.setScr.list.Position.First = 0
	u.navigateRoot(PageKeys)
	e.shoot(tag+"-07-keys-phone", pw, ph)
	u.navigateRoot(PageTunnels)
	e.shoot(tag+"-08-tunnels-phone", pw, ph)
	u.startNewHost()
	e.shoot(tag+"-09-hostedit-phone", pw, ph)
	u.hostEdit.auth = store.AuthKey
	e.shoot(tag+"-09b-hostedit-key-phone", pw, ph)
	// Import dialog with keys found in a fake ~/.ssh.
	sshDir := t.TempDir()
	priv, info, _ := sshx.GenerateKey(sshx.KeyEd25519, "")
	os.WriteFile(filepath.Join(sshDir, "id_ed25519"), []byte(priv), 0o600)
	os.WriteFile(filepath.Join(sshDir, "id_ed25519.pub"), []byte(info.Authorized), 0o600)
	os.WriteFile(filepath.Join(sshDir, "work_rsa"), []byte(priv), 0o600)
	u.plat.SSHDir = sshDir
	u.importKeyDialog(nil)
	e.settle(W, H, 2*time.Second, func() bool { return false })
	e.shoot(tag+"-09c-import-key-phone", pw, ph)
	u.closeModal()
	u.plat.SSHDir = ""

	u.navigateRoot(PageFiles)
	e.scale = 1
	e.shoot(tag+"-10-desktop-files", dw, dh)
	u.data.Settings.TermDock = "bottom"
	e.shoot(tag+"-10b-desktop-dock-bottom", dw, dh)
	u.shell.dockMax = true
	e.shoot(tag+"-10c-desktop-dock-max", dw, dh)
	u.shell.dockMax, u.data.Settings.TermDock = false, ""
	u.navigateRoot(PageHome)
	e.shoot(tag+"-11-desktop-home", dw, dh)
	u.navigateRoot(PageFiles)
	e.shoot(tag+"-12-tablet-files", 900, 1200)

	u.Shutdown()
	fmt.Fprintln(os.Stderr, "shots done:", tag)
}
