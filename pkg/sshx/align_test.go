package sshx

import (
	"testing"
	"time"
)

// TestKeepAliveAligned: connections made at different moments wake at the
// same wall-clock ticks, and never sooner than a quarter interval away.
func TestKeepAliveAligned(t *testing.T) {
	const d = 20 * time.Second
	base := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	for _, offset := range []time.Duration{0, time.Second, 7 * time.Second, 14 * time.Second, 16 * time.Second, 19*time.Second + 900*time.Millisecond} {
		now := base.Add(offset)
		wait := untilAligned(now, d)
		at := now.Add(wait)
		if at.Sub(at.Truncate(d)) != 0 {
			t.Errorf("start +%v: wakes at %v, not on a %v boundary", offset, at, d)
		}
		if wait < d/4 || wait > d+d/4 {
			t.Errorf("start +%v: waits %v", offset, wait)
		}
	}
	// The idle interval (2 min) is a multiple of the default 20 s, so idle
	// and active connections still share wake-ups.
	if IdleKeepAlive%(20*time.Second) != 0 {
		t.Errorf("IdleKeepAlive %v is not a multiple of 20s", IdleKeepAlive)
	}
}

// The shared scheduler forgets closed connections and stops when none are left.
func TestHubForgetsClosed(t *testing.T) {
	c := &Conn{done: make(chan struct{})}
	hub.schedule(c, time.Now().Add(time.Hour))
	time.Sleep(50 * time.Millisecond) // the loop is asleep until the due time
	if hub.pending() == 0 {
		t.Fatal("not scheduled")
	}
	c.finish(nil)
	if n := hub.pending(); n != 0 {
		t.Fatalf("%d still scheduled after close", n)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		hub.mu.Lock()
		r := hub.running
		hub.mu.Unlock()
		if !r {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("scheduler still running with nothing to do")
}
