package ui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// relistedAfter returns whether s has a new connection and its files were listed over it.
func relistedAfter(s *Session) func(*Session) bool {
	old := s.Conn
	gen := 0
	return func(s *Session) bool {
		if s.Conn == old || !s.connected() {
			gen = s.Remote.gen
			return false
		}
		return s.Remote.gen > gen && !s.Remote.loading
	}
}

// TestDropKeepsWork: when the connection drops, the files, what is selected,
// an open editor and the terminals stay, and go on once it is back.
func TestDropKeepsWork(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	b := s.Remote
	var file string
	for _, x := range b.entries {
		if !x.IsDir {
			file = x.Path
		}
	}
	s.openTerminal("", false)
	if !settled(e, w, h, 5*time.Second, func() bool {
		return len(s.Terms) == 1 && strings.Contains(s.Terms[0].t.ScreenText(), "$")
	}) {
		t.Fatal("no shell")
	}
	tab := s.Terms[0]
	tab.name = "logs"
	tab.t.SendText("before-the-drop")
	// A program that took the screen, the mouse and the cursor.
	tab.t.SendText("\x1b[?1000h\x1b[?25l")
	if !settled(e, w, h, 5*time.Second, func() bool { return tab.t.MouseReporting() }) {
		t.Fatal("the program's modes didn't arrive")
	}
	b.selected = map[string]bool{file: true}

	relisted := relistedAfter(s)
	s.Conn.Close()
	if !settled(e, w, h, 2*time.Second, func() bool { return s.State == sClosed }) {
		t.Fatal("drop not noticed")
	}
	if s.Remote != b || len(b.view) == 0 || !b.selected[file] || len(s.Terms) != 1 {
		t.Fatal("the drop emptied the page")
	}
	if got := terminalNote(s); got != i18n.F("conn.lost", s.Host.Title()) {
		t.Errorf("the page says %q", got)
	}
	b.load() // offline: what is there stays
	settled(e, w, h, 300*time.Millisecond, func() bool { return false })
	if len(b.view) == 0 || b.err != "" {
		t.Errorf("a refresh while offline emptied the list: %q", b.err)
	}

	if !settled(e, w, h, 8*time.Second, func() bool { return tab.t.Alive() && relisted(s) }) {
		t.Fatalf("not back: %v %q", s.State, s.Err)
	}
	if s.Remote != b || len(b.view) == 0 || b.err != "" || !b.selected[file] {
		t.Errorf("files after the reconnect: %d shown, error %q, selected %v", len(b.view), b.err, b.selected)
	}
	if len(s.Terms) != 1 || s.Terms[0] != tab || s.tabLabel(tab) != "logs" {
		t.Error("the terminal is another one")
	}
	if tab.t.MouseReporting() {
		t.Error("the mouse still goes to a program that is gone")
	}
	tab.t.SendText("after-the-drop")
	if !settled(e, w, h, 5*time.Second, func() bool { return strings.Contains(tab.t.ScreenText(), "after-the-drop") }) {
		t.Fatal("typing does nothing after the reconnect")
	}
	if !strings.Contains(tab.t.ScreenText(), "before-the-drop") {
		t.Errorf("the output is gone:\n%s", tab.t.ScreenText())
	}
}

// TestEditorSavesAfterDrop: a file opened before a drop can be saved after it.
func TestEditorSavesAfterDrop(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u := e.u
	s.Remote.newFile("note.txt")
	var es = &u.editorScr
	if !settled(e, w, h, 5*time.Second, func() bool {
		for _, x := range s.Remote.entries {
			if x.Name == "note.txt" {
				es.open(u, s.Remote, x)
				return true
			}
		}
		return false
	}) {
		t.Fatal("no file")
	}
	settled(e, w, h, 5*time.Second, func() bool { return !es.loading })
	es.ed.SetText("typed before the drop")
	relisted := relistedAfter(s)
	s.Conn.Close()
	if !settled(e, w, h, 10*time.Second, func() bool { return relisted(s) }) {
		t.Fatal("not back")
	}
	if u.page != PageEditor || es.ed.Text() != "typed before the drop" {
		t.Fatal("the editor lost its text")
	}
	es.save(u, false)
	if !settled(e, w, h, 5*time.Second, func() bool { return !es.saving }) || es.dirty() {
		t.Fatalf("not saved: %q", u.toast.msg)
	}
}

// TestTransferRetryAfterDrop: a transfer that failed with the connection can be
// tried again once it is back.
func TestTransferRetryAfterDrop(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u := e.u
	src := s.Remote.fs
	var file string
	for _, x := range s.Remote.entries {
		if !x.IsDir {
			file = x.Path
		}
	}
	relisted := relistedAfter(s)
	s.Conn.Close()
	id := u.queue.Add("f", s.Host.Title(), file, false, func(ctx context.Context, j *sftpx.Job) error {
		r, err := src.Open(file)
		if err == nil {
			r.Close()
		}
		return err
	})
	state := func() sftpx.State {
		for _, j := range u.queue.Jobs() {
			if j.ID == id {
				return j.State
			}
		}
		return -1
	}
	if !settled(e, w, h, 5*time.Second, func() bool { return state() == sftpx.Failed }) {
		t.Fatalf("state %v without a connection", state())
	}
	if !settled(e, w, h, 10*time.Second, func() bool { return relisted(s) }) {
		t.Fatal("not back")
	}
	u.queue.Retry(id)
	if !settled(e, w, h, 5*time.Second, func() bool { return state() == sftpx.Done }) {
		t.Fatalf("retried: state %v", state())
	}
}

// TestLostShots renders the files and terminals of a dropped server to LOST_SHOTS.
func TestLostShots(t *testing.T) {
	dir := os.Getenv("LOST_SHOTS")
	if dir == "" {
		t.Skip("LOST_SHOTS not set")
	}
	e, s, w, h := desktopEnv(t)
	s.openTerminal("", false)
	settled(e, w, h, 3*time.Second, func() bool { return len(s.Terms) == 1 && s.Terms[0].t.Alive() })
	s.Terms[0].t.SendText("make deploy")
	shot := func(name string, w, h int) {
		e.settle(int(float32(w)*e.scale), int(float32(h)*e.scale), 200*time.Millisecond, nil)
		e.out = dir
		e.shoot(name, w, h)
	}
	first := s.Conn
	s.Conn.Close()
	settled(e, w, h, 2*time.Second, func() bool { return s.State == sClosed })
	s.retryGen++ // no reconnect while drawing
	shot("desktop-lost", 1280, 820)
	shot("phone-lost", 400, 800)
	settled(e, w, h, 5*time.Second, func() bool { return s.connected() && s.Conn != first && s.Terms[0].t.Alive() })
	first = s.Conn
	first.Close()
	settled(e, w, h, 2*time.Second, func() bool { return s.State == sClosed })
	s.State, s.retrying, s.Err = sFailed, false, "The server didn't answer in time"
	shot("phone-failed", 400, 800)
	s.reconnect()
	settled(e, w, h, 5*time.Second, func() bool { return s.connected() && s.Conn != first && s.Terms[0].t.Alive() })
	shot("desktop-back", 1280, 820)
}

// TestCommandGoesOn: after a drop a "tail -f" runs again by itself, in the folder
// it was started in, and any other command waits for Enter. With a real bash.
func TestCommandGoesOn(t *testing.T) {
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
	s := u.connect(host, nil)
	w, h := int(1280*e.scale), int(820*e.scale)
	wait := func(what string, cond func() bool) {
		t.Helper()
		if !settled(e, w, h, 15*time.Second, cond) {
			text := ""
			if len(s.Terms) > 0 {
				text = s.Terms[0].t.ScreenText()
			}
			t.Fatalf("%s; state %v, terminal:\n%s", what, s.State, text)
		}
	}
	wait("no connection", func() bool { return s.connected() && s.Remote != nil })
	logs := filepath.Join(srv.Root, "logs dir")
	os.Mkdir(logs, 0o755)
	log := filepath.Join(logs, "app.log")
	os.WriteFile(log, []byte("first line\n"), 0o644)
	s.openTerminal("", false)
	wait("no shell", func() bool { return len(s.Terms) == 1 && s.Terms[0].t.Untouched() })
	tm := s.Terms[0].t
	run := func(cmd string) {
		t.Helper()
		wait("no prompt", tm.Untouched)
		tm.SendText(cmd + "\r")
		wait(cmd+" wasn't noticed", func() bool { c, _ := tm.LeftOff(); return c == cmd })
	}
	drop := func() {
		t.Helper()
		first := s.Conn
		first.Abort()
		wait("not back", func() bool { return s.connected() && s.Conn != first && tm.Alive() })
	}
	count := func(what string) int { return strings.Count(tm.ScreenText(), what) }

	tm.SendText("cd 'logs dir'\r")
	run("tail -f app.log")
	wait("no output", func() bool { return count("first line") == 1 })
	drop()
	wait("tail doesn't run again", func() bool { return count("first line") == 2 })
	f, _ := os.OpenFile(log, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("after the drop\n")
	f.Close()
	wait("tail doesn't follow", func() bool { return count("after the drop") == 1 })
	drop() // a second time, from the command the app typed itself
	wait("not after the second drop", func() bool { return count("after the drop") == 2 })

	tm.SendKey('c', uv.ModCtrl)
	run("sleep 77; touch ran")
	drop()
	wait("the command isn't there again", func() bool { return count("$ sleep 77; touch ran") == 2 })
	time.Sleep(300 * time.Millisecond)
	if c, _ := tm.LeftOff(); c != "" {
		t.Errorf("%q was started without asking", c)
	}
}

func TestRetryDelay(t *testing.T) {
	for n, want := range map[int]time.Duration{1: 2 * time.Second, 3: 8 * time.Second, 4: 15 * time.Second, 40: 15 * time.Second, 60: time.Minute} {
		if got := retryDelay(n); got != want {
			t.Errorf("retry %d after %v, want %v", n, got, want)
		}
	}
}

// TestKeepsRetrying: reconnecting goes on while the server is away, holds while
// the app is locked and goes on when it is opened.
func TestKeepsRetrying(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u := e.u
	good := s.Host
	bad := good
	bad.Port = 1 // nobody listens
	u.data.PutHost(bad)
	s.retries = 6 // as after some failed attempts
	first := s.Conn
	first.Abort()
	settled(e, w, h, 2*time.Second, func() bool { return s.State == sClosed })
	s.retries = 6
	s.reconnect()
	if !settled(e, w, h, 5*time.Second, func() bool { return s.State == sFailed }) || !s.retrying {
		t.Fatalf("gave up: %v, retrying %v", s.State, s.retrying)
	}
	if terminalNote(s) != i18n.F("conn.lost", s.Host.Title()) {
		t.Errorf("the page says %q", terminalNote(s))
	}
	u.data.PutHost(good)
	u.lock()
	u.unlocked(u.vault)
	if s.State != sConnecting {
		t.Fatalf("unlocking didn't go on: %v", s.State)
	}
	if !settled(e, w, h, 5*time.Second, s.connected) || s.retrying {
		t.Error("not connected")
	}
}

// TestGiveUp: Retry replaces a connection that doesn't answer, and the end of the
// old one changes nothing.
func TestGiveUp(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	first := s.Conn
	s.giveUp()
	if s.State != sConnecting {
		t.Fatalf("state %v", s.State)
	}
	if !settled(e, w, h, 5*time.Second, func() bool { return s.connected() && s.Conn != first }) {
		t.Fatal("not back")
	}
	settled(e, w, h, 300*time.Millisecond, func() bool { return false })
	if !s.connected() || s.retrying {
		t.Errorf("state %v, retrying %v", s.State, s.retrying)
	}
}

// TestNetworkCut takes the network away and gives it back while "tail -f" runs:
// it must go on in the same shell. It needs a network of its own:
//
//	go test -c -o /tmp/ui.test ./pkg/ui && NETCUT=1 unshare -rn sh -c 'ip link set lo up; /tmp/ui.test -test.run TestNetworkCut -test.v'
func TestNetworkCut(t *testing.T) {
	if os.Getenv("NETCUT") == "" {
		t.Skip("NETCUT not set")
	}
	lo := func(state string) {
		if out, err := exec.Command("ip", "link", "set", "lo", state).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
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
	u.data.Settings.KeepAliveSec = 5
	host, _ := u.data.Host("h1")
	s := u.connect(host, nil)
	w, h := int(1280*e.scale), int(820*e.scale)
	settled(e, w, h, 5*time.Second, func() bool { return s.connected() && s.Remote != nil })
	log := filepath.Join(srv.Root, "app.log")
	os.WriteFile(log, []byte("first\n"), 0o644)
	s.openTerminal("", false)
	settled(e, w, h, 5*time.Second, func() bool { return len(s.Terms) == 1 && s.Terms[0].t.Untouched() })
	tm := s.Terms[0].t
	tm.SendText("tail -f app.log\r")
	settled(e, w, h, 5*time.Second, func() bool { return strings.Contains(tm.ScreenText(), "\nfirst") })
	conn := s.Conn

	lo("down")
	cut := time.Now()
	if !settled(e, w, h, 25*time.Second, s.waiting) {
		t.Fatal("the silence wasn't noticed")
	}
	t.Logf("noticed after %v: %s", time.Since(cut).Round(time.Second), terminalNote(s))
	f, _ := os.OpenFile(log, os.O_APPEND|os.O_WRONLY, 0)
	defer f.Close()
	f.WriteString("while away\n")
	settled(e, w, h, 15*time.Second, func() bool { return s.Conn != conn })
	lo("up")
	up := time.Now()
	ok := settled(e, w, h, 40*time.Second, func() bool { return strings.Contains(tm.ScreenText(), "while away") })
	t.Logf("back after %v, same connection: %v\n%s", time.Since(up).Round(time.Second), s.Conn == conn, tm.ScreenText())
	if !ok || s.Conn != conn {
		t.Error("the shell didn't go on")
	}
}
