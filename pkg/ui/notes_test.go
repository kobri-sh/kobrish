package ui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// TestTextOpensInside: a double-click opens text in the built-in editor and the
// rest in the system's app, also when a name that looks like text isn't.
func TestTextOpensInside(t *testing.T) {
	for name, want := range map[string]bool{
		"nginx.conf": true, "app.log": true, "syslog.1": true, "syslog.2.gz": false, "notes.txt": true, "README": true,
		"report.pdf": false, "table.csv": false, "sheet.xlsx": false, "photo.png": false, "a.tar.gz": false, "hosts": true,
		"site.conf.bak": true, ".bashrc": true, "Dockerfile": true, "store.p12": false, "fstab": true, "main.go": true,
	} {
		k, _ := sftpx.Classify(name, 0o777, false)
		if got := isText(sftpx.Entry{Name: name, Kind: k, Size: 10}); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	if isText(sftpx.Entry{Name: "big.log", Kind: sftpx.KindLog, Size: quickText + 1}) {
		t.Error("a file too large for the editor goes to it")
	}

	p := newPasteEnv(t)
	u, b := p.u, p.s.Remote
	opened := make(chan string, 4)
	u.plat.OpenFile = func(f string) error { opened <- filepath.Base(f); return nil }
	u.plat.CacheDir = t.TempDir()
	put(t, b.Path+"/data", "\xff\xfe\x00binary")
	put(t, b.Path+"/tool", "\x7fELF\xff\xfe")
	os.Chmod(b.Path+"/tool", 0o755)
	b.load()
	entry := func(name string) sftpx.Entry {
		i := slices.IndexFunc(b.entries, func(e sftpx.Entry) bool { return e.Name == name })
		if i < 0 {
			t.Fatalf("no %s", name)
		}
		return b.entries[i]
	}
	p.wait("the list", func() bool { return b.has(b.Path + "/data") })
	u.openEntry(b, entry("data"))
	p.wait("the other app", func() bool { return len(opened) == 1 })
	if n := <-opened; n != "data" || u.page != PageFiles {
		t.Errorf("opened %q, page %v", n, u.page)
	}
	u.openEntry(b, entry("tool")) // a program is not handed to anything
	p.wait("the editor's answer", func() bool { return u.editorScr.err != "" })
	if u.page != PageEditor || len(opened) != 0 {
		t.Error("a program left the editor")
	}
	u.goBack()
	// The menu has both, what a double-click does first.
	labels := func(name string) (out []string) {
		u.entryMenu(b, entry(name))
		for _, it := range u.modal.(*Menu).Items {
			out = append(out, it.Label)
		}
		u.modal = nil
		return out
	}
	if l := labels("config.yaml"); l[0] != i18n.T("files.edit") || l[1] != i18n.T("open.other") {
		t.Errorf("menu: %q", l)
	}
}

// TestFinishedTransfersGo: the strip leaves by itself once all went well, and
// stays while something failed.
func TestFinishedTransfersGo(t *testing.T) {
	p := newPasteEnv(t)
	u := p.u
	run := func(err error) {
		u.queue.Add("x", "h", "/x", true, func(context.Context, *sftpx.Job) error { return err })
		p.wait("the job", func() bool { n, _ := u.queue.Active(); return n == 0 })
	}
	later := func() int {
		p.ahead = finishedFor + time.Second
		p.frames()
		p.ahead = 0
		return len(u.queue.Jobs())
	}
	run(nil)
	p.frames()
	if len(u.queue.Jobs()) != 1 {
		t.Fatal("gone at once")
	}
	if later() != 0 {
		t.Error("the strip stays though all went well")
	}
	run(os.ErrPermission)
	run(nil)
	if later() != 2 {
		t.Error("a failed transfer disappeared")
	}
}

// TestHostMenuDisconnects: a server's menu on the home page can close it.
func TestHostMenuDisconnects(t *testing.T) {
	p := newPasteEnv(t)
	u, host := p.u, p.s.Host
	item := func() *MenuItem {
		u.hostMenu(host)
		m := u.modal.(*Menu)
		u.modal = nil
		for i := range m.Items {
			if m.Items[i].Label == i18n.T("hosts.disconnect") {
				return &m.Items[i]
			}
		}
		return nil
	}
	it := item()
	if it == nil {
		t.Fatal("no Disconnect for a connected server")
	}
	it.Action()
	p.wait("the end", func() bool { return !p.s.connected() })
	if item() != nil {
		t.Error("Disconnect without a connection")
	}
}

// TestPhonePasteOnce: "Paste here" goes with the paste, and comes back when it
// was called off.
func TestPhonePasteOnce(t *testing.T) {
	p := newPasteEnv(t)
	u, b := p.u, p.s.Remote
	p.w, p.h = int(400*p.scale), int(800*p.scale)
	p.frames()
	if u.class == expanded {
		t.Fatal("not a phone's layout")
	}
	i := slices.IndexFunc(b.entries, func(e sftpx.Entry) bool { return e.Name == "config.yaml" })
	b.toClip(b.entries[i:i+1], false)
	sub := b.Path + "/assets"
	put(t, sub+"/config.yaml", "other")
	b.open(sub)
	p.idle(b)
	b.paste()
	p.wait("the question", func() bool { return u.modal != nil })
	p.pick(i18n.T("action.cancel"))
	if u.clip == nil {
		t.Fatal("Cancel forgot what was copied")
	}
	b.paste()
	p.wait("the question", func() bool { return u.modal != nil })
	p.pick(i18n.T("paste.both"))
	if u.clip != nil {
		t.Error("the bar stays after pasting")
	}
	p.idle(b)
}

// TestListFollowsShell: files made in the terminal show up without F5.
func TestListFollowsShell(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil || runtime.GOOS != "linux" {
		t.Skip("the test server's bash needs python3, and these a bash as on Linux")
	}
	e, srv := newShotEnv(t, t.TempDir(), "en", "light", 1)
	srv.RealShell = true
	u := e.u
	u.plat.Mobile = false
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	t.Cleanup(u.Shutdown)
	host, _ := u.data.Host("h1")
	s := u.connect(host, func(*Session) { u.navigate(PageFiles) })
	w, h := int(1280*e.scale), int(820*e.scale)
	wait := func(what string, cond func() bool) {
		t.Helper()
		if !settled(e, w, h, 15*time.Second, cond) {
			t.Fatal(what)
		}
	}
	wait("no connection", func() bool { return s.connected() && s.Remote != nil })
	if len(s.Terms) == 0 {
		s.openTerminal("", false)
	}
	wait("no shell", func() bool { return len(s.Terms) == 1 && s.Terms[0].t.Untouched() })
	b, tm := s.Remote, s.Terms[0].t
	dir := t.TempDir()
	put(t, dir+"/kept", "x")
	b.open(dir)
	wait("no list", func() bool { return b.listed == dir })
	b.selected[dir+"/kept"] = true
	gen := b.gen
	tm.SendText("touch " + dir + "/made\r")
	wait("the new file isn't shown", func() bool { return b.has(dir + "/made") })
	if !b.selected[dir+"/kept"] || b.gen != gen {
		t.Error("the list was opened anew")
	}
	wait("no prompt", tm.Untouched)
	tm.SendText("echo longer > " + dir + "/kept\r")
	wait("the new size isn't shown", func() bool {
		return slices.ContainsFunc(b.entries, func(e sftpx.Entry) bool { return e.Name == "kept" && e.Size == 7 })
	})
	// A folder too large to list after each command.
	for i := range followSmall + 1 {
		put(t, dir+"/f"+itoa(i), "")
	}
	b.load()
	wait("no list", func() bool { return len(b.entries) > followSmall })
	os.Chtimes(dir, time.Now(), time.Now().Add(-time.Hour)) // whole seconds is all SFTP tells
	wait("no prompt", tm.Untouched)
	tm.SendText("true\r")
	wait("no look", func() bool { return b.follow.dir == dir && !b.follow.busy })
	tm.SendText("rm " + dir + "/made\r")
	wait("the removed file is still shown", func() bool { return !b.has(dir + "/made") })
}

func (b *Browser) has(path string) bool {
	for _, e := range b.entries {
		if e.Path == path {
			return true
		}
	}
	return false
}
