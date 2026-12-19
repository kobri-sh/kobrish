package ui

import (
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// pump runs posted UI work until cond holds.
func pump(t *testing.T, u *UI, d time.Duration, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		u.drain()
		if cond() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func TestAutoReconnectAfterDrop(t *testing.T) {
	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 1)
	u := e.u
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	host, _ := u.data.Host("h1")
	s := u.connect(host, nil)
	if !pump(t, u, 5*time.Second, func() bool { return s.connected() && s.Remote != nil && len(s.Remote.entries) > 0 }) {
		t.Fatalf("initial connect failed: state=%v err=%q", s.State, s.Err)
	}
	dir := s.Remote.Path
	first := s.Conn

	first.Close() // simulate a network drop (not a user disconnect)
	if !pump(t, u, 2*time.Second, func() bool { return s.State == sClosed }) {
		t.Fatalf("drop not noticed: state=%v", s.State)
	}
	if !pump(t, u, 8*time.Second, func() bool { return s.connected() && s.Conn != first && s.Remote != nil && s.Remote.Path == dir }) {
		t.Fatalf("did not reconnect: state=%v err=%q", s.State, s.Err)
	}
	if s.retries != 0 {
		t.Errorf("retries not reset: %d", s.retries)
	}

	// A user disconnect must not reconnect.
	s.close()
	time.Sleep(2500 * time.Millisecond)
	u.drain()
	if u.hasSession(s) || s.connected() {
		t.Error("session came back after user disconnect")
	}
	u.Shutdown()
}
