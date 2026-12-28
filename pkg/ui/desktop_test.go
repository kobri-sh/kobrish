package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"golang.org/x/crypto/ssh"

	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// desktopEnv is a desktop window connected to the test server.
func desktopEnv(t *testing.T) (*shotEnv, *Session, int, int) {
	t.Helper()
	return deviceEnv(t, false)
}

// deviceEnv is desktopEnv, or with mobile the same on a phone or tablet. That is
// chosen before anything runs: goroutines read it.
func deviceEnv(t *testing.T, mobile bool) (*shotEnv, *Session, int, int) {
	t.Helper()
	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 1)
	u := e.u
	u.plat.Mobile = mobile
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	host, _ := u.data.Host("h1")
	s := u.connect(host, nil)
	if !pump(t, u, 5*time.Second, func() bool { return s.connected() && s.Remote != nil && len(s.Remote.view) > 0 }) {
		t.Fatal("no connection")
	}
	u.navigate(PageFiles)
	t.Cleanup(u.Shutdown)
	return e, s, int(1280 * e.scale), int(820 * e.scale)
}

// TestTabSwitchShowsAtOnce: a click on a terminal tab shows that terminal in
// the next frame, and its output redraws the window from then on.
func TestTabSwitchShowsAtOnce(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u := e.u
	for n := 1; n <= 2; n++ {
		s.openTerminal("", true)
		if !pump(t, u, 5*time.Second, func() bool { return len(s.Terms) == n }) {
			t.Fatal("no shell")
		}
	}
	e.settle(w, h, 300*time.Millisecond, nil)
	e.router.WakeupTime()
	first := s.Terms[0]
	if s.activeTerm() == first.t {
		t.Fatal("the second terminal should be in front")
	}
	first.sel.Click()
	e.frame(w, h)
	if at, ok := e.router.WakeupTime(); !ok || time.Until(at) > 0 {
		t.Fatalf("no frame follows the switch at once (%v %v)", ok, time.Until(at))
	}
	e.frame(w, h)
	if shown := *u.shownTerms.Load(); len(shown) != 1 || shown[0] != first.t {
		t.Error("the chosen terminal is not on screen after the next frame")
	}
}

func TestTypedPath(t *testing.T) {
	_, s, _, _ := desktopEnv(t)
	b, u := s.Remote, s.u
	start := b.Path
	go_ := func(p string, cond func() bool) {
		t.Helper()
		b.editPath()
		b.goTo(p)
		if !pump(t, u, 3*time.Second, func() bool { return !b.pathEd.busy && !b.loading && cond() }) {
			t.Errorf("%q: path=%s on=%v err=%q", p, b.Path, b.pathEd.on, b.pathEd.field.Err)
		}
	}
	go_("assets", func() bool { return b.Path == b.fs.Join(start, "assets") && !b.pathEd.on })
	go_("..", func() bool { return b.Path == start })
	go_("'"+start+"/assets/'", func() bool { return b.Path == b.fs.Join(start, "assets") })
	go_(start+"/config.yaml", func() bool { return b.Path == start && b.selected[start+"/config.yaml"] })
	go_("/no/such/folder", func() bool { return b.pathEd.on && b.pathEd.field.Err != "" && b.Path == start })
	if !u.cancelPathEdit() || b.pathEd.on {
		t.Error("the path field did not close")
	}
}

// TestOpenInDefaultApp opens a server file, changes the copy like an editor
// would, and uploads it after the question.
func TestOpenInDefaultApp(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u, b := e.u, s.Remote
	opened := make(chan string, 4)
	u.plat.OpenFile = func(p string) error { opened <- p; return nil }
	u.plat.CacheDir = t.TempDir()
	entry := func(name string) sftpx.Entry {
		for _, x := range b.entries {
			if x.Name == name {
				return x
			}
		}
		t.Fatalf("no %s", name)
		return sftpx.Entry{}
	}
	cfg := entry("config.yaml")
	u.openExternal(b, cfg)
	var tmp string
	if !pump(t, u, 5*time.Second, func() bool {
		select {
		case tmp = <-opened:
			return true
		default:
			return false
		}
	}) {
		t.Fatal("not opened")
	}
	if filepath.Base(tmp) != "config.yaml" {
		t.Errorf("opened %s", tmp)
	}
	if fi, err := os.Stat(tmp); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("copy: %v %v", fi, err)
	}
	if err := os.WriteFile(tmp, []byte("port: 9999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !pump(t, u, 6*time.Second, func() bool { _, ok := u.modal.(*Dialog); return ok }) {
		t.Fatal("no question after the change")
	}
	if got, _ := os.ReadFile(cfg.Path); string(got) == "port: 9999\n" {
		t.Error("uploaded before asking")
	}
	u.modal.(*Dialog).press(u, 1)
	if !pump(t, u, 5*time.Second, func() bool { got, _ := os.ReadFile(cfg.Path); return string(got) == "port: 9999\n" }) {
		t.Error("not uploaded")
	}
	e.frame(w, h)
	// Programs are never started from the list.
	for _, n := range []string{"setup.exe", "run.desktop", "tool.AppImage"} {
		if u.canOpen(sftpx.Entry{Name: n, Path: "/" + n}) {
			t.Errorf("%s would be run", n)
		}
	}
	u.clearOpened()
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Error("the copy was left behind")
	}
}

// TestDoubleClickOpens clicks like a person: one click selects, two open a
// file or folder, and a third falls on nothing in the new folder.
func TestDoubleClickOpens(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u, b := e.u, s.Remote
	opened := make(chan string, 4)
	u.plat.OpenFile = func(p string) error { opened <- p; return nil }
	u.plat.CacheDir = t.TempDir()
	e.settle(w, h, 300*time.Millisecond, nil)
	click := func(y float32) {
		pt := f32.Pt(225*e.scale, y)
		e.router.Queue(
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: pt, Buttons: pointer.ButtonPrimary},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pt},
		)
		e.frame(w, h)
		e.frame(w, h)
	}
	start := b.Path
	cfg, dir := start+"/config.yaml", start+"/assets"
	var fileY, dirY float32
	for y := 150 * e.scale; y < float32(h)*.9 && fileY == 0; y += 10 * e.scale {
		click(y)
		switch {
		case b.selected[dir] && dirY == 0:
			dirY = y
		case b.selected[cfg]:
			fileY = y
		}
		if b.Path != start { // the path above the files
			b.open(start)
			e.settle(w, h, 300*time.Millisecond, nil)
		}
		u.modal = nil
		b.selected, b.enteredAt = map[string]bool{}, time.Time{}
		for _, r := range b.rows {
			r.clickedAt = time.Time{}
		}
	}
	if fileY == 0 || dirY == 0 {
		t.Fatalf("rows not found: file %v, folder %v", fileY, dirY)
	}
	click(fileY)
	click(fileY)
	if !pump(t, u, 5*time.Second, func() bool { return u.page == PageEditor && u.editorScr.orig != "" }) {
		t.Fatal("a double-click did not open the file in the editor")
	}
	u.goBack()
	e.settle(w, h, 100*time.Millisecond, nil)
	if len(b.selected) != 1 || !b.selected[cfg] {
		t.Errorf("selected: %v", b.selected)
	}
	click(dirY)
	if b.Path != start || !b.selected[dir] {
		t.Fatalf("one click on a folder: path=%s selected=%v", b.Path, b.selected)
	}
	click(dirY)
	e.settle(w, h, 100*time.Millisecond, nil)
	click(dirY)
	if b.Path != dir || len(b.selected) != 0 || len(opened) != 0 {
		t.Errorf("folder double-click: path=%s selected=%v", b.Path, b.selected)
	}
}

// TestShellExitClosesTab: "exit" closes the tab, a lost connection keeps it.
func TestShellExitClosesTab(t *testing.T) {
	_, s, _, _ := desktopEnv(t)
	u := s.u
	for n := 1; n <= 2; n++ {
		s.openTerminal("", true)
		if !pump(t, u, 5*time.Second, func() bool { return len(s.Terms) == n }) {
			t.Fatal("no shell")
		}
	}
	first, second := s.Terms[0].t, s.Terms[1].t
	s.shellEnded(second, &ssh.ExitMissingError{})
	pump(t, u, 100*time.Millisecond, func() bool { return false })
	if len(s.Terms) != 2 {
		t.Fatal("a lost connection closed the tab")
	}
	s.shellEnded(first, nil)
	if !pump(t, u, time.Second, func() bool { return len(s.Terms) == 1 }) || s.activeTerm() != second {
		t.Error("the finished shell's tab is still there, or the other one isn't shown")
	}
}

// TestNewTabDir: a new tab starts in the folder shown beside the terminal on a
// desktop, and on phones in that of the tab it came from, not in the home folder.
func TestNewTabDir(t *testing.T) {
	_, s, _, _ := desktopEnv(t)
	u := s.u
	s.openTerminal("/srv/start", true)
	if !pump(t, u, 5*time.Second, func() bool { return len(s.Terms) == 1 }) {
		t.Fatal("no shell")
	}
	tm := s.Terms[0].t
	if got := s.termDir(tm); got != "/srv/start" {
		t.Errorf("termDir = %q, want the folder the tab started in", got)
	}
	u.class = expanded
	if got := u.newTabDir(s, tm); got != s.Remote.Path {
		t.Errorf("desktop: new tab in %q, want the file pane's %q", got, s.Remote.Path)
	}
	u.class = compact
	if got := u.newTabDir(s, tm); got != "/srv/start" {
		t.Errorf("phone: new tab in %q, want /srv/start", got)
	}
}
