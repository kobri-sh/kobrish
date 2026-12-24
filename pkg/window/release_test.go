package window

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// TestReleaser checks that memory goes back at rest, also while the stats
// redraw every few seconds, and never while the app is in use.
func TestReleaser(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var n atomic.Int32
		r := newReleaser(30*time.Second, func() { n.Add(1) })
		defer r.stop()
		draw := func(d, gap time.Duration) int32 {
			before := n.Load()
			for range d / gap {
				time.Sleep(gap)
				r.frame(time.Now())
			}
			synctest.Wait()
			return n.Load() - before
		}
		if got := draw(2*time.Minute, 16*time.Millisecond); got != 0 {
			t.Errorf("released %d times while in use", got)
		}
		// 7 s, so that no frame falls on the very moment the wait ends.
		if got := draw(2*time.Minute, 7*time.Second); got < 3 || got > 4 {
			t.Errorf("released %d times in 2 minutes of stats, want 3 or 4", got)
		}
		before := n.Load()
		time.Sleep(time.Hour)
		synctest.Wait()
		if got := n.Load() - before; got != 1 {
			t.Errorf("released %d times in an idle hour, want 1", got)
		}
	})
}
