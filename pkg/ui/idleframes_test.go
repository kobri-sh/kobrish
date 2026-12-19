package ui

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// TestIdleScreensDontAnimate checks that no screen keeps asking for frames
// once it has settled. A screen that redraws on its own (a spinner, a
// blinking caret, a polling animation) keeps the GPU and CPU busy and
// drains a phone's battery while the user just looks at it.
func TestIdleScreensDontAnimate(t *testing.T) {
	if testing.Short() {
		t.Skip("takes 35 s")
	}
	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 1)
	u := e.u
	var invalidates atomic.Int64 // Invalidate is called from background goroutines
	u.plat.Invalidate = func() { invalidates.Add(1) }
	const w, h = 1080, 2340

	check := func(name string, settle time.Duration, allowed int) {
		t.Helper()
		// Let background results arrive and one-off animations finish.
		deadline := time.Now().Add(settle)
		for time.Now().Before(deadline) {
			e.frame(w, h)
			e.router.WakeupTime() // the window reads (and clears) it after each frame
			u.drain()
			time.Sleep(50 * time.Millisecond)
		}
		e.frame(w, h)
		invalidates.Store(0)
		if at, ok := e.router.WakeupTime(); ok {
			t.Errorf("%s: asks for another frame in %v while idle", name, time.Until(at).Round(time.Millisecond))
		}
		time.Sleep(time.Second)
		u.drain()
		if n := invalidates.Load(); n > int64(allowed) {
			t.Errorf("%s: %d redraw requests in 1 s while idle", name, n)
		}
	}

	// The password field has focus; Gio blinks its caret for 10 s after the
	// last key, then stops.
	check("lock screen", 11*time.Second, 0)
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	check("home", 6*time.Second, 0)
	host, _ := u.data.Host("h1")
	s := u.connect(host, nil)
	if !pump(t, u, 5*time.Second, s.connected) {
		t.Fatal("no connection")
	}
	u.navigate(PageFiles)
	// The usage ring shows live stats: one redraw per sample (3 s) is the
	// point, anything more is not.
	check("files", 6*time.Second, 1)
	// A shell that prints nothing: only the stats strip refreshes.
	s.openTerminal("", true)
	if !pump(t, u, 5*time.Second, func() bool { return len(s.Terms) == 1 }) {
		t.Fatal("no shell")
	}
	u.navigate(PageTerminal)
	// Its cursor blinks for 10 s after the last key, then rests.
	check("terminal", 11*time.Second, 1)
	u.navigateRoot(PageSettings)
	check("settings", 6*time.Second, 0)
	u.navigateRoot(PageTransfers)
	check("transfers", 6*time.Second, 0)
}
