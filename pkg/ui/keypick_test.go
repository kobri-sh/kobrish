package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/kobri-sh/kobrish/pkg/store"
)

func manyKeys(u *UI, n int) {
	u.data.Keys = nil
	for i := n; i > 0; i-- {
		u.data.PutKey(store.Key{ID: fmt.Sprint("k", i), Name: fmt.Sprintf("Key-%03d", i), Type: "ssh-ed25519", Fingerprint: fmt.Sprintf("SHA256:%040d", i)})
	}
}

// TestPickKey: the server form shows one key, and the list behind it is searched.
func TestPickKey(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u := e.u
	manyKeys(u, 300)
	if ks := u.keysFor(""); len(ks) != 300 || ks[0].Name != "Key-001" {
		t.Fatalf("%d keys, first %s", len(ks), ks[0].Name)
	}
	if ks := u.keysFor("key-04"); len(ks) != 10 {
		t.Errorf("%d keys found", len(ks))
	}
	host := s.Host
	host.Auth, host.KeyID = store.AuthKey, "k7"
	u.data.PutHost(host)
	if n := u.keyUses(); n["k7"] != 1 || n["k8"] != 0 {
		t.Errorf("uses: %v", n)
	}
	got := ""
	u.pickKey("k7", func(id string) { got = id })
	d := u.modal.(*Dialog)
	e.frame(w, h)
	e.frame(w, h)
	if d.First == nil || !e.router.Source().Focused(&d.First.Editor) {
		t.Fatal("no search with the keyboard")
	}
	e.router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	e.frame(w, h)
	if got != "" || u.modal == nil {
		t.Error("Enter without a search chose a key")
	}
	d.First.Editor.SetText("key-042")
	e.frame(w, h)
	e.router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	e.frame(w, h)
	if got != "k42" || u.modal != nil {
		t.Errorf("chose %q, dialog open: %v", got, u.modal != nil)
	}
	manyKeys(u, 3)
	u.pickKey("", func(string) {})
	if u.modal.(*Dialog).First != nil {
		t.Error("a search for three keys")
	}
}

// TestTermToFolder: opening a saved folder takes the terminal there, but never
// types into something that runs.
func TestTermToFolder(t *testing.T) {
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
	top := t.TempDir() // the shell sees the real path, SFTP the one below its root
	one, two := filepath.Join(top, "one dir"), filepath.Join(top, "two")
	for _, d := range []string{one, two} {
		os.Mkdir(d, 0o755)
		os.MkdirAll(filepath.Join(srv.Root, d), 0o755)
	}
	w, h := int(1280*e.scale), int(820*e.scale)
	host, _ := u.data.Host("h1")
	u.browse(host, one)
	s := u.active
	wait := func(what string, cond func() bool) {
		t.Helper()
		if !settled(e, w, h, 15*time.Second, cond) {
			text := ""
			for _, x := range s.Terms {
				text += x.t.ScreenText() + "\n---\n"
			}
			t.Fatalf("%s; path %q, terminals:\n%s", what, s.Remote.Path, text)
		}
	}
	at := func(i int, dir string) func() bool {
		return func() bool {
			if len(s.Terms) <= i {
				return false
			}
			got, ok := s.Terms[i].t.Idle()
			return ok && strings.HasSuffix(got, dir)
		}
	}
	wait("the first shell isn't in the folder", at(0, one))
	u.browse(host, two)
	wait("it didn't follow", at(0, two))
	if len(s.Terms) != 1 {
		t.Fatalf("%d terminals", len(s.Terms))
	}
	tm := s.Terms[0].t
	tm.SendText("sleep 60\r")
	wait("sleep wasn't noticed", func() bool { c, _ := tm.LeftOff(); return c == "sleep 60" })
	typed := strings.Count(tm.ScreenText(), " cd ")
	u.browse(host, one)
	wait("no second terminal", at(1, one))
	if strings.Count(tm.ScreenText(), " cd ") != typed {
		t.Error("typed into a running command")
	}
	tm.SendKey('c', uv.ModCtrl)
	wait("no prompt", at(0, two))
	s.Terms[1].t.SendText("half") // the front one is busy, the other is there
	wait("not typed", func() bool { _, ok := s.Terms[1].t.Idle(); return !ok })
	u.browse(host, two)
	e.frame(w, h)
	if len(s.Terms) != 2 || s.ActiveTerm != 0 {
		t.Errorf("%d terminals, front %d", len(s.Terms), s.ActiveTerm)
	}
}
