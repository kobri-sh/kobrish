package ui

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/store"
	"github.com/kobri-sh/kobrish/pkg/systemd"
)

// TestRealServer drives the app against a real OpenSSH with a real systemd,
// sudo, bash and nginx, which the in-process server only imitates.
// scripts/test-server.sh starts such a server in a container and prints how to
// run this. It changes that server: never point it at one that matters.
func TestRealServer(t *testing.T) {
	addr, port, ok := strings.Cut(os.Getenv("REAL_SERVER"), ":")
	if !ok {
		t.Skip("set REAL_SERVER=host:port (scripts/test-server.sh)")
	}
	const pw = "secret pw1"
	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 1)
	u, w, h := e.u, 1280, 820
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	t.Cleanup(u.Shutdown)
	wait := func(what string, ok func() bool) {
		t.Helper()
		if !pump(t, u, 30*time.Second, func() bool { e.frame(w, h); return ok() }) {
			screen := ""
			if len(u.sessions) > 0 && len(u.sessions[0].Terms) > 0 {
				screen = u.sessions[0].activeTerm().ScreenText()
			}
			t.Fatalf("%s: modal %#v, toast %q, terminal:\n%s", what, u.modal, u.toast.msg, strings.TrimSpace(screen))
		}
	}
	p, _ := strconv.Atoi(port)
	host := store.Host{ID: "real", Name: "web1", Addr: addr, Port: p, User: "tester", Auth: store.AuthPassword, Password: pw}
	u.data.PutHost(host)
	s := u.connect(host, nil)
	u.navigateRoot(PageFiles)
	wait("host key question", func() bool { return u.modal != nil })
	if len(s.Terms) > 0 || s.connected() {
		t.Fatal("connected before the key was accepted")
	}
	d := u.modal.(*Dialog)
	d.press(u, len(d.Buttons)-1)
	wait("connected", func() bool {
		return s.connected() && s.Remote != nil && s.Remote.Path == "/home/tester" && !s.Remote.loading
	})
	b := s.Remote

	// --- files ---
	name := "مجلد الاختبار " + strconv.FormatInt(time.Now().UnixNano(), 36)
	has := func(n string) func() bool {
		return func() bool {
			return slices.ContainsFunc(b.entries, func(x sftpx.Entry) bool { return x.Name == n })
		}
	}
	entry := func(n string) sftpx.Entry {
		t.Helper()
		i := slices.IndexFunc(b.entries, func(x sftpx.Entry) bool { return x.Name == n })
		if i < 0 {
			t.Fatalf("no %s", n)
		}
		return b.entries[i]
	}
	b.mkdir(name)
	wait("new folder", has(name))
	b.open(entry(name).Path)
	wait("open folder", func() bool { return strings.HasSuffix(b.Path, name) && !b.loading })

	local := t.TempDir()
	big := make([]byte, 24<<20)
	rand.Read(big)
	os.MkdirAll(filepath.Join(local, "up", "deep", "er"), 0o755)
	os.WriteFile(filepath.Join(local, "up", "deep", "big.bin"), big, 0o644)
	os.WriteFile(filepath.Join(local, "up", "deep", "er", "run.sh"), []byte("#!/bin/sh\necho hi\n"), 0o755)
	for i := range 200 {
		os.WriteFile(filepath.Join(local, "up", fmt.Sprintf("f%03d.txt", i)), []byte(strings.Repeat("x", i)), 0o644)
	}
	idle := func() bool { n, _ := u.queue.Active(); return n == 0 }
	begin := time.Now()
	u.local.open(local)
	wait("local list", func() bool { return len(u.local.entries) == 1 && u.local.Path == local })
	u.copyBetween(u.local, u.local.entries, b)
	wait("upload queued", func() bool { return !idle() })
	wait("uploaded", idle)
	t.Logf("up: 24 MiB and 201 files in %v", time.Since(begin).Round(time.Millisecond))
	b.load()
	wait("uploaded folder", has("up"))

	b.rename(entry("up"), "renamed")
	wait("renamed", has("renamed"))
	b.chmod(entry("renamed"), 0o700)
	wait("mode", func() bool { return has("renamed")() && entry("renamed").Mode.Perm() == 0o700 })
	down := t.TempDir()
	u.local.open(down)
	wait("local folder", func() bool { return u.local.Path == down && !u.local.loading })
	begin = time.Now()
	u.copyBetween(b, []sftpx.Entry{entry("renamed")}, u.local)
	wait("download queued", func() bool { return !idle() })
	wait("downloaded", idle)
	t.Logf("down in %v", time.Since(begin).Round(time.Millisecond))
	for _, j := range u.queue.Jobs() {
		if j.Err != nil {
			t.Errorf("%s: %v", j.Name, j.Err)
		}
	}
	if got, err := os.ReadFile(filepath.Join(down, "renamed", "deep", "big.bin")); err != nil || !slices.Equal(got, big) {
		t.Fatalf("big file came back different: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(down, "renamed", "deep", "er", "run.sh")); err != nil || fi.Mode().Perm()&0o100 == 0 {
		t.Errorf("script's mode: %v %v", fi, err)
	}

	// --- copy and paste on the server ---
	top := b.Path
	odd := "it's $(touch pwned) `x` ; \"q\" *"
	b.mkdir(odd)
	wait("odd folder", has(odd))
	b.toClip([]sftpx.Entry{entry("renamed")}, false)
	b.open(entry(odd).Path)
	wait("odd folder open", func() bool { return strings.HasSuffix(b.Path, odd) && !b.loading })
	begin = time.Now()
	b.paste()
	wait("pasted", func() bool { return idle() && has("renamed")() })
	t.Logf("copied on the server in %v", time.Since(begin).Round(time.Millisecond))
	sum, err := s.Conn.Run(context.Background(), "cd "+sshx.ShellQuote(top)+" && diff -r renamed "+sshx.ShellQuote(odd+"/renamed")+" && stat -c %a "+sshx.ShellQuote(odd+"/renamed")+"; find . -name 'pwned' -o -name '.kobrish-*'")
	if err != nil || strings.TrimSpace(string(sum)) != "700" {
		t.Errorf("the copy differs: %q %v", sum, err)
	}
	b.toClip([]sftpx.Entry{entry("renamed")}, true)
	b.mkdir("moved")
	wait("moved folder", has("moved"))
	b.open(entry("moved").Path)
	wait("moved folder open", func() bool { return strings.HasSuffix(b.Path, "/moved") && !b.loading })
	b.paste()
	wait("moved", func() bool { return idle() && has("renamed")() })
	b.open(b.fs.Dir(b.Path))
	wait("back", func() bool { return strings.HasSuffix(b.Path, odd) && !b.loading })
	if has("renamed")() {
		t.Error("cut and paste left the original")
	}
	b.open(top)
	wait("top", func() bool { return b.Path == top && !b.loading })

	// --- editor ---
	es := &u.editorScr
	b.newFile("note.txt")
	wait("new file", has("note.txt"))
	es.open(u, b, entry("note.txt"))
	wait("editor", func() bool { return !es.loading })
	es.ed.SetText("سطر عربي\nline\n")
	es.save(u, false)
	wait("saved", func() bool { return !es.saving && !es.dirty() })
	u.keepEditor(func() { u.navigateRoot(PageFiles) })

	b.open("/etc/nginx")
	wait("/etc/nginx", has("nginx.conf"))
	es.open(u, b, entry("nginx.conf"))
	wait("system file", func() bool { return !es.loading && es.err == "" })
	mark := "# by kobrish " + strconv.FormatInt(time.Now().UnixNano(), 36) + "\n"
	es.ed.SetText(mark + es.ed.Text())
	es.save(u, false)
	wait("sudo offered", func() bool { return u.modal != nil })
	d = u.modal.(*Dialog)
	d.press(u, len(d.Buttons)-1)
	answerRoot(u, wait, "wrong")
	answerRoot(u, wait, pw)
	wait("saved as root", func() bool { return !es.saving && !es.dirty() })

	b.open("/etc/sudoers.d")
	wait("/etc/sudoers.d", func() bool { return b.Path == "/etc/sudoers.d" && !b.loading || b.err != "" })
	b.open("/home/tester/" + name)
	wait("back", has("note.txt"))

	// --- services ---
	sc := &u.svcScr
	u.openServices(s)
	wait("services", func() bool { return sc.loaded })
	svc := func(n string) systemd.Service {
		i := slices.IndexFunc(sc.all, func(x systemd.Service) bool { return x.Name == n })
		if i < 0 {
			t.Fatalf("no service %s: %q %+v", n, sc.err, sc.all)
		}
		return sc.all[i]
	}
	if svc("broken").State != systemd.Failed || svc("nginx").State != systemd.Running || !svc("nginx").Boot || !svc("ssh").Lifeline() {
		t.Fatalf("%+v", sc.all)
	}
	sc.show(u, "nginx")
	wait("log", func() bool { return !sc.logBusy })
	sc.readLog(u, true)
	answerRoot(u, wait, pw)
	wait("log as root", func() bool { return !sc.logBusy && len(sc.log) > 0 && !sc.hidden && sc.logErr == "" })
	sc.rootLog = false
	do := func(n, verb string, want systemd.State) {
		t.Helper()
		sc.ask(u, svc(n), verb)
		if d, ok := u.modal.(*Dialog); ok && u.rootAsk == nil {
			d.press(u, len(d.Buttons)-1)
		}
		answerRoot(u, wait, pw)
		wait(n+" "+verb, func() bool { return !sc.busy && !sc.loading && svc(n).State == want })
	}
	do("nginx", "stop", systemd.Stopped)
	do("nginx", "start", systemd.Running)
	do("nginx", "restart", systemd.Running)
	do("broken", "start", systemd.Failed)
	u.modal = nil // may say why
	conn := s.Conn
	do("ssh", "restart", systemd.Running) // sessions outlive a restart of sshd
	if s.Conn != conn || !s.connected() {
		t.Error("restarting ssh cut the connection")
	}

	// --- terminal ---
	u.navigateRoot(PageFiles)
	s.showShell("")
	wait("shell", func() bool { return len(s.Terms) > 0 && strings.Contains(s.activeTerm().ScreenText(), "$") })
	tab := s.Terms[len(s.Terms)-1]
	see := func(text string) func() bool {
		return func() bool { return strings.Contains(tab.t.ScreenText(), text) }
	}
	tab.t.SendText("systemctl is-ac\tnginx.ser\t")
	wait("completion", see("systemctl is-active nginx.service"))
	tab.t.SendText("\recho $((6*7))-done\r")
	wait("output", see("42-done"))
	tab.t.SendText("htop\r")
	wait("full screen", see("Load average"))
	tab.t.SendText("q")
	wait("screen back", see("42-done"))
	tab.t.SendText("clear; tail -f /tmp/follow.log\r")
	run := func(cmd string) {
		t.Helper()
		if out, err := s.Conn.Client.NewSession(); err == nil {
			defer out.Close()
			if b, err := out.CombinedOutput(cmd); err != nil {
				t.Logf("%s: %v %s", cmd, err, b)
			}
		}
	}
	run("echo first-line >> /tmp/follow.log")
	tab.t.SendText("\x03\rtouch /tmp/follow.log; clear\rtail -f /tmp/follow.log\r")
	wait("following", see("first-line"))
	time.Sleep(300 * time.Millisecond)

	// --- the connection dies, everything goes on ---
	relisted := relistedAfter(s)
	go run("pkill -KILL -u tester sshd")
	wait("back after the cut", func() bool { return relisted(s) })
	wait("follows again", func() bool {
		if !s.connected() {
			return false
		}
		run("echo second-line >> /tmp/follow.log")
		return see("second-line")()
	})
	tab.t.SendText("\x03")

	// --- tunnels ---
	for _, tn := range []store.Tunnel{
		{ID: "l", Name: "web", HostID: "real", Kind: store.TunnelLocal, BindAddr: "127.0.0.1", BindPort: 28080, TargetHost: "127.0.0.1", TargetPort: 80},
	} {
		u.data.PutTunnel(tn)
		u.startTunnel(tn)
		wait("tunnel", func() bool { return u.tunnels[tn.ID] != nil })
		res, err := http.Get("http://127.0.0.1:28080")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if !strings.Contains(string(body), "nginx") {
			t.Errorf("through the tunnel: %d %q", res.StatusCode, body)
		}
		u.stopTunnel(tn.ID)
	}

	// --- stats ---
	s.watchStats(time.Now())
	wait("stats", func() bool { s.watchStats(time.Now()); return s.Stats.MemTotal > 0 })

	b.open("/home/tester")
	wait("home", has(name))
	b.remove([]sftpx.Entry{entry(name)})
	wait("removed", func() bool { return !b.loading && !has(name)() })
	if u.modal != nil {
		t.Errorf("left open: %#v", u.modal)
	}
	i18n.Set(i18n.English)
}
