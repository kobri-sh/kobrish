package term

import (
	"sync/atomic"
	"time"
	"weak"
)

// restAfter is how long a terminal has to be quiet and undrawn before it gives
// up the memory of its empty cells (cvt's pack.go). Writing to it, reading it
// or drawing it brings them back, in well under a millisecond.
const restAfter = 15 * time.Second

var restDelay atomic.Int64 // restAfter, or shorter in tests

func init() { restDelay.Store(int64(restAfter)) }

// RestAfter changes the delay, for tests.
func RestAfter(d time.Duration) { restDelay.Store(int64(d)) }

// used notes that the terminal has just been written to or drawn.
func (t *Terminal) used() {
	t.lastUse.Store(time.Now().UnixNano())
	if t.resting.CompareAndSwap(false, true) {
		restLater(t, time.Duration(restDelay.Load()))
	}
}

// restLater checks in after d. The timer doesn't keep a closed terminal alive,
// and once the terminal rests there is none.
func restLater(t *Terminal, d time.Duration) {
	w := weak.Make(t)
	time.AfterFunc(d, func() {
		if t := w.Value(); t != nil {
			t.rest()
		}
	})
}

func (t *Terminal) rest() {
	if wait := restDelay.Load() - (time.Now().UnixNano() - t.lastUse.Load()); wait > 0 {
		restLater(t, time.Duration(wait))
		return
	}
	t.resting.Store(false)
	t.emu.Pack()
}
