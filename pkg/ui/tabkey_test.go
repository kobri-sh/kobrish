package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// TestTabCompletes: Tab in a terminal goes to the shell, which completes what is
// typed (a second Tab lists the choices), and doesn't move the keyboard focus.
// With a real bash, and keys as the window sends them.
func TestTabCompletes(t *testing.T) {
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
	for _, f := range []string{"reports-january.txt", "reports-june.txt", "unique-name.log"} {
		os.WriteFile(filepath.Join(srv.Root, f), []byte("x\n"), 0o644)
	}
	host, _ := u.data.Host("h1")
	s := u.connect(host, nil)
	for _, size := range [][2]int{{1280, 820}, {400, 800}} {
		w, h := int(float32(size[0])*e.scale), int(float32(size[1])*e.scale)
		if !settled(e, w, h, 10*time.Second, func() bool { return s.connected() && s.Remote != nil }) {
			t.Fatal("no connection")
		}
		n := len(s.Terms)
		s.openTerminal("", true)
		if !settled(e, w, h, 10*time.Second, func() bool {
			return len(s.Terms) == n+1 && s.Terms[n].t.Untouched() && s.Terms[n].t.Focused()
		}) {
			t.Fatal("no terminal with the keyboard")
		}
		tm := s.Terms[n].t
		tab := func() {
			e.router.Queue(input.SystemEvent{Event: key.Event{Name: key.NameTab, State: key.Press}}) // as app.Window does
			e.frame(w, h)
			e.router.Queue(key.Event{Name: key.NameTab, State: key.Release})
			e.frame(w, h)
		}
		shows := func(what string) {
			t.Helper()
			if !settled(e, w, h, 5*time.Second, func() bool { return strings.Contains(tm.ScreenText(), what) }) {
				t.Fatalf("%v: no %q on the screen:\n%s", size, what, tm.ScreenText())
			}
		}
		tm.SendText("cat uni")
		shows("cat uni")
		tab()
		shows("cat unique-name.log")
		tm.SendText("\rcat rep")
		shows("cat rep")
		tab()
		shows("cat reports-j")
		tab()
		tab()
		shows("reports-january.txt")
		shows("reports-june.txt")
		if !tm.Focused() {
			t.Error("Tab took the keyboard away from the terminal")
		}
	}
}
