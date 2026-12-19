package sshx_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
)

// TestKeepAliveSlowsWhenIdle checks that keepalives go out at the normal
// pace while the app is in use, slow to IdleKeepAlive when it is idle, and
// that Poke sends one at once.
func TestKeepAliveSlowsWhenIdle(t *testing.T) {
	old := sshx.IdleKeepAlive
	sshx.IdleKeepAlive = time.Hour
	defer func() { sshx.IdleKeepAlive = old }()

	s := sshtest.Start(t, t.TempDir())
	var idle atomic.Bool
	confirms := 0
	cfg := cfgFor(s, &memKnown{m: map[string][2]string{}}, &confirms)
	cfg.KeepAlive = 50 * time.Millisecond
	cfg.Idle = idle.Load
	c, err := sshx.Dial(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	r0 := s.GlobalReqs.Load()
	time.Sleep(500 * time.Millisecond)
	active := s.GlobalReqs.Load() - r0
	if active < 6 {
		t.Fatalf("%d keepalives in 500ms at 50ms, want about 10", active)
	}

	idle.Store(true)
	time.Sleep(150 * time.Millisecond) // the next tick switches to the idle pace
	r1 := s.GlobalReqs.Load()
	time.Sleep(500 * time.Millisecond)
	if n := s.GlobalReqs.Load() - r1; n != 0 {
		t.Errorf("%d keepalives in 500ms while idle, want 0", n)
	}

	idle.Store(false)
	r2 := s.GlobalReqs.Load()
	c.Poke()
	// Shorter than the minimum gap to the next aligned tick (a quarter of the
	// interval, 12.5ms here), so only the Poke's own keepalive counts.
	time.Sleep(10 * time.Millisecond)
	if n := s.GlobalReqs.Load() - r2; n != 1 {
		t.Errorf("Poke sent %d keepalives, want 1", n)
	}
	time.Sleep(300 * time.Millisecond)
	if n := s.GlobalReqs.Load() - r2; n < 4 {
		t.Errorf("%d keepalives in 300ms after Poke, want the normal pace back", n)
	}
}

// TestKeepAlivesBunched: connections opened at scattered moments send their
// keepalives in the same short bursts, so a phone's radio wakes once per
// interval for all of them instead of once per connection.
func TestKeepAlivesBunched(t *testing.T) {
	s := sshtest.Start(t, t.TempDir())
	const n, every = 12, 400 * time.Millisecond
	for i := 0; i < n; i++ {
		confirms := 0
		cfg := cfgFor(s, &memKnown{m: map[string][2]string{}}, &confirms)
		cfg.KeepAlive = every
		c, err := sshx.Dial(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		time.Sleep(every / n) // spread the connects over one interval
	}
	// Sample the server's request counter every 10 ms over three intervals
	// and count the 10 ms slots in which keepalives arrived.
	time.Sleep(every)
	slots, total := 0, int64(0)
	last := s.GlobalReqs.Load()
	end := time.Now().Add(3 * every)
	for time.Now().Before(end) {
		time.Sleep(10 * time.Millisecond)
		if cur := s.GlobalReqs.Load(); cur != last {
			slots++
			total += cur - last
			last = cur
		}
	}
	if total < 2*n {
		t.Fatalf("only %d keepalives in 3 intervals from %d connections", total, n)
	}
	// Unaligned, n connections would hit about 3n different slots.
	if slots > 3*3 {
		t.Errorf("%d keepalives arrived in %d separate 10 ms slots, want about 3 bursts", total, slots)
	}
	t.Logf("%d keepalives in %d bursts", total, slots)
}
