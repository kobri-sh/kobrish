package ui

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sshx"
)

// Closing idle connections in the background ("parking"). Phones stop
// drawing frames while the app is in the background, so a session with no
// frames for Settings.BgCloseMin minutes is closed to save battery and
// radio, and reconnected (back to the same folder) on the first frame after.
// What runs in a terminal doesn't survive this; sessions with a running tunnel, and any
// time a transfer is queued or running, are left alone.
//
// The frame goroutine is asleep then, so the watcher works from a snapshot
// taken at the end of each frame and only closes connections; the rest
// happens on the next frame (onClosed, unpark).

type parkEntry struct {
	s    *Session
	conn *sshx.Conn
}

type parkState struct {
	mu    sync.Mutex
	list  []parkEntry
	after atomic.Int64 // nanoseconds without frames before closing; 0 = never
	stop  chan struct{}
}

// Choices for Settings.BgCloseMin (minutes); -1 is Never.
var bgCloseChoices = []int{-1, 5, 10, 30}

// bgCloseMin is the effective setting: 0 means the default, 10 minutes on
// phones and never on desktop.
func (u *UI) bgCloseMin() int {
	switch m := u.data.Settings.BgCloseMin; {
	case m > 0:
		return m
	case m < 0:
		return 0
	case u.mobile():
		return 10
	}
	return 0
}

// parkCheckEvery is how often the watcher looks (a var for tests).
var parkCheckEvery = 30 * time.Second

func (u *UI) startParkWatcher() {
	stop := make(chan struct{})
	u.park.stop = stop
	go func() {
		t := time.NewTicker(parkCheckEvery)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				u.parkIdle()
			}
		}
	}()
}

// parkIdle closes the snapshot's connections once no frame was drawn for the
// configured time. Safe from any goroutine.
func (u *UI) parkIdle() {
	after := time.Duration(u.park.after.Load())
	last := u.lastFrame.Load()
	if after <= 0 || last == 0 || time.Since(time.Unix(0, last)) < after {
		return
	}
	if n, _ := u.queue.Active(); n > 0 || u.fleets.Load() > 0 {
		return
	}
	u.park.mu.Lock()
	list := u.park.list
	u.park.list = nil
	u.park.mu.Unlock()
	for _, e := range list {
		if e.s.parked.CompareAndSwap(false, true) {
			e.conn.Close() // OnClose posts onClosed, which sees parked
		}
	}
}

// snapshotPark records, at the end of a frame, which connections the
// watcher may close, and the current setting.
func (u *UI) snapshotPark() {
	if u.locked || u.data == nil {
		return
	}
	u.park.after.Store(int64(time.Duration(u.bgCloseMin()) * time.Minute))
	hasTunnel := func(s *Session) bool {
		for _, rt := range u.tunnels {
			if rt.sess == s {
				return true
			}
		}
		return false
	}
	u.park.mu.Lock()
	// Reuse the array, but not what it held: a stale entry past the new
	// length would keep a closed session and its connection alive.
	clear(u.park.list)
	u.park.list = u.park.list[:0]
	if cap(u.park.list) > 2*len(u.sessions)+16 {
		u.park.list = nil
	}
	for _, s := range u.sessions {
		if s.connected() && !hasTunnel(s) {
			u.park.list = append(u.park.list, parkEntry{s, s.Conn})
		}
	}
	u.park.mu.Unlock()
}

// unpark reconnects the sessions closed while in the background. Runs on the
// first frame after an idle spell, after drain (so onClosed has run).
func (u *UI) unpark() {
	n := 0
	for _, s := range u.sessions {
		if !s.parked.Swap(false) {
			continue
		}
		n++
		if s.State == sConnected { // the close is still on its way
			s.State = sClosed
		}
		s.reconnect()
	}
	if n > 0 {
		u.toastMsg(i18n.T("conn.resumed"))
	}
}
