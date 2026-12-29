package ui

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// TestOffscreenTerminalDoesNotRedraw checks that shell output only redraws
// the window while its terminal is on screen.
func TestOffscreenTerminalDoesNotRedraw(t *testing.T) {
	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 1)
	u := e.u
	var redraws atomic.Int64
	u.plat.Invalidate = func() { redraws.Add(1) }
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	host, _ := u.data.Host("h1")
	s := u.connect(host, nil)
	if !pump(t, u, 5*time.Second, s.connected) {
		t.Fatal("no connection")
	}
	s.openTerminal("", true)
	if !pump(t, u, 5*time.Second, func() bool { return len(s.Terms) == 1 }) {
		t.Fatal("no shell")
	}
	tt := s.Terms[0].t
	const w, h = 1080, 2340

	// Off screen: the home page is in front.
	u.navigate(PageHome)
	e.frame(w, h)
	// Let earlier output settle, and the look at the vault's file, once a second,
	// that finds the last save.
	r0 := int64(-1)
	for r0 != redraws.Load() {
		r0 = redraws.Load()
		time.Sleep(1200 * time.Millisecond)
	}
	tt.SendText("hidden")
	if !waitFor(2*time.Second, func() bool { return strings.Contains(tt.ScreenText(), "hidden") }) {
		t.Fatal("echo never arrived")
	}
	time.Sleep(50 * time.Millisecond)
	if n := redraws.Load() - r0; n != 0 {
		t.Errorf("off-screen output asked for %d redraws, want 0", n)
	}

	// On screen.
	u.showTerminal()
	e.frame(w, h)
	r1 := redraws.Load()
	tt.SendText("shown")
	if !waitFor(2*time.Second, func() bool { return redraws.Load() > r1 }) {
		t.Error("on-screen output did not ask for a redraw")
	}

	// An exit always redraws, on screen or not.
	u.navigate(PageHome)
	e.frame(w, h)
	r2 := redraws.Load()
	tt.Close()
	if !waitFor(2*time.Second, func() bool { return redraws.Load() > r2 }) {
		t.Error("shell exit did not ask for a redraw")
	}
	u.Shutdown()
}

func waitFor(d time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return cond()
}
