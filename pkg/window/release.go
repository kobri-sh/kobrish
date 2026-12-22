package window

import (
	"sync/atomic"
	"time"
)

// idleRelease is how long the app is at rest before freed memory goes back to
// the system.
const idleRelease = 30 * time.Second

// restGap tells use from rest: someone scrolling, typing or watching a
// transfer gets many frames a second. Server stats alone redraw every few
// seconds, for as long as the terminal is open.
const restGap = time.Second

// releaser hands the memory the garbage collector freed back to the system
// once the app has been at rest for a while (idle, in the background, or only
// refreshing its stats). Go keeps that memory otherwise, in case the program
// grows again.
type releaser struct {
	after   time.Duration
	timer   *time.Timer
	pending atomic.Bool // the timer runs
	last    time.Time   // last frame
}

func newReleaser(after time.Duration, release func()) *releaser {
	r := &releaser{after: after}
	r.pending.Store(true)
	r.timer = time.AfterFunc(after, func() {
		r.pending.Store(false)
		release()
	})
	return r
}

// frame notes a frame drawn at now. It is called by the window loop only.
func (r *releaser) frame(now time.Time) {
	busy := now.Sub(r.last) < restGap
	r.last = now
	// After a release, a lone frame starts the next wait: it made garbage.
	if busy || !r.pending.Load() {
		r.pending.Store(true)
		r.timer.Reset(r.after)
	}
}

func (r *releaser) stop() { r.timer.Stop() }
