package ui

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

// TestOpenOnPhone opens a server file in another app of a phone: the app looks
// at the copy only when it is back, keeps the question through a lock, uploads
// once the server is there again, and remembers a changed copy after the system
// ended it.
func TestOpenOnPhone(t *testing.T) {
	p := newPasteEnv(t)
	u, b := p.u, p.s.Remote
	u.plat.Mobile = true
	u.adopted = true // the start is over
	u.plat.CacheDir = t.TempDir()
	opened := make(chan string, 4)
	u.plat.OpenFile = func(f string) error { opened <- f; return nil }
	entry := func(name string) sftpx.Entry {
		t.Helper()
		for _, e := range b.entries {
			if e.Name == name {
				return e
			}
		}
		t.Fatalf("no %s", name)
		return sftpx.Entry{}
	}
	open := func(name string) string {
		t.Helper()
		u.openExternal(b, entry(name))
		p.wait("the other app", func() bool { return len(opened) == 1 })
		return <-opened
	}
	change := func(f, text string) {
		t.Helper()
		if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	question := func() bool {
		d, ok := u.modal.(*Dialog)
		return ok && d.Title == i18n.T("open.changed")
	}
	server := func(name string) string { s, _ := os.ReadFile(b.Path + "/" + name); return string(s) }

	tmp := open("config.yaml")
	time.Sleep(2500 * time.Millisecond) // it has settled, and looks no more
	change(tmp, "a: 1\n")
	time.Sleep(2500 * time.Millisecond)
	p.frames()
	if question() {
		t.Fatal("asked while the other app was in front")
	}
	u.CheckSystem() // back
	p.wait("the question", question)

	// Locked before the answer: unlocking asks again.
	u.lock()
	u.unlocked(u.vault)
	p.wait("the question after unlocking", question)

	// Without a connection it waits for one.
	conn := p.s.Conn
	p.s.State = sClosed
	p.pick(i18n.T("action.upload"))
	p.frames()
	if server("config.yaml") == "a: 1\n" || !u.opened[0].send {
		t.Error("not waiting for the server")
	}
	p.s.State = sConnected
	p.s.Conn = conn
	u.sendOpened(p.s.Host.ID)
	p.wait("the upload", func() bool { return server("config.yaml") == "a: 1\n" })
	p.idle(b)

	// Ended by the system while the copy is changed; the other one wasn't.
	b.load()
	p.wait("the list", func() bool { return entry("config.yaml").Size == 5 })
	other := open("README.md")
	p.frames()
	u.leaveOpened()
	change(tmp, "a: 22\n")
	if _, err := os.Stat(other); err != nil {
		t.Fatal(err)
	}
	u.tidyCopies() // the next start
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Error("an unchanged copy stays")
	}
	u.adopted = false
	u.unlocked(u.vault)
	p.wait("the question after the restart", question)
	p.pick(i18n.T("action.upload"))
	p.wait("the upload", func() bool { return server("config.yaml") == "a: 22\n" })
	p.idle(b)

	// "Not now" is an answer too, also for the next start.
	change(tmp, "a: 333\n")
	u.CheckSystem()
	p.wait("the question", question)
	p.pick(i18n.T("open.notnow"))
	if got := u.tidyCopies(); len(got) != 0 {
		t.Errorf("would ask again about %v", got)
	}

	// Large files are asked about first, packages never opened.
	big := entry("README.md")
	big.Size = askSize + 1
	u.openExternal(b, big)
	if d, ok := u.modal.(*Dialog); !ok || d.Title != i18n.F("open.big", "README.md") {
		t.Errorf("a large file is downloaded without a word (%T)", u.modal)
	}
	u.modal = nil
	if u.canOpen(sftpx.Entry{Name: "x.APK"}) || !u.canOpen(sftpx.Entry{Name: "x.pdf"}) {
		t.Error("canOpen")
	}
	u.forgetVault()
	if l, _ := os.ReadDir(u.openDir()); len(l) != 0 {
		t.Error("copies stay without a vault")
	}
	if fi, err := os.Stat(filepath.Dir(u.openDir())); err != nil || fi.Mode()&fs.ModeDir == 0 {
		t.Error(err)
	}
}
