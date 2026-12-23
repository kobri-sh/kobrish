package ui

import (
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// A connection left idle in the background is closed without an automatic
// reconnect, then reconnected (same folder) on the first frame after.
func TestParkInBackground(t *testing.T) {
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
		t.Fatalf("connect failed: state=%v err=%q", s.State, s.Err)
	}
	dir := s.Remote.Path
	s.openTerminal(dir, false)
	pump(t, u, 2*time.Second, func() bool { return len(s.Terms) > 0 })
	first := s.Conn
	backgrounded := func() { u.lastFrame.Store(time.Now().Add(-20 * time.Minute).UnixNano()) }

	// Never: nothing happens.
	u.data.Settings.BgCloseMin = -1
	e.frame(800, 600)
	backgrounded()
	u.parkIdle()
	time.Sleep(200 * time.Millisecond)
	u.drain()
	if !s.connected() || s.Conn != first {
		t.Fatal("closed although the setting is Never")
	}

	u.data.Settings.BgCloseMin = 5
	e.frame(800, 600) // snapshot
	backgrounded()
	u.parkIdle()
	if !pump(t, u, 2*time.Second, func() bool { return s.State == sClosed }) {
		t.Fatalf("not closed in the background: state=%v", s.State)
	}
	time.Sleep(2500 * time.Millisecond) // past the first automatic retry (2 s)
	u.drain()
	if s.State != sClosed {
		t.Fatalf("reconnected while still in the background: state=%v", s.State)
	}

	// Back in front: the first frame reconnects to the same folder.
	backgrounded()
	e.frame(800, 600)
	if !pump(t, u, 5*time.Second, func() bool { return s.connected() && s.Conn != first && s.Remote != nil && s.Remote.Path == dir }) {
		t.Fatalf("not reconnected on return: state=%v err=%q", s.State, s.Err)
	}
	if !pump(t, u, 5*time.Second, func() bool { return len(s.Terms) == 1 && s.Terms[0].t.Alive() }) {
		t.Errorf("the terminal didn't come back: %d", len(s.Terms))
	}
	if s.parked.Load() {
		t.Error("still marked parked")
	}
	u.Shutdown()
}

func TestBgCloseDefault(t *testing.T) {
	u := &UI{data: store.NewData()}
	u.plat.Mobile = true
	if got := u.bgCloseMin(); got != 10 {
		t.Errorf("phone default = %d, want 10", got)
	}
	u.data.Settings.BgCloseMin = -1
	if got := u.bgCloseMin(); got != 0 {
		t.Errorf("never = %d, want 0", got)
	}
	u.plat.Mobile = false
	u.data.Settings.BgCloseMin = 0
	if got := u.bgCloseMin(); got != 0 && !u.mobile() {
		t.Errorf("desktop default = %d, want 0", got)
	}
}

// The watcher's snapshot must not keep a closed session alive: its array is
// reused from frame to frame, and an entry past the new length still counts
// for the garbage collector.
func TestParkSnapshotForgetsClosed(t *testing.T) {
	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 1)
	u := e.u
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	host, _ := u.data.Host("h1")
	s := u.connect(host, nil)
	if !pump(t, u, 5*time.Second, func() bool { return s.connected() }) {
		t.Fatalf("connect failed: state=%v err=%q", s.State, s.Err)
	}
	e.frame(800, 600)
	if len(u.park.list) != 1 {
		t.Fatalf("snapshot has %d entries, want 1", len(u.park.list))
	}
	s.close()
	e.frame(800, 600)
	for i, p := range u.park.list[:cap(u.park.list)] {
		if p.s != nil || p.conn != nil {
			t.Errorf("entry %d still holds a closed session", i)
		}
	}
}
