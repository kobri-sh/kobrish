package sshx

import (
	"fmt"
	"sync"
	"time"
)

// One goroutine schedules the keepalives of every connection, instead of a
// sleeping goroutine and timer per connection: with hundreds of sessions
// that is hundreds of fewer stacks and timers. Each connection is due at the
// next wall-clock multiple of its interval (untilAligned), so due times
// coincide and one wake-up sends them all. A ping runs in a short-lived
// goroutine, so a slow server can't hold up the others.
var hub = &kaHub{due: map[*Conn]time.Time{}, wake: make(chan struct{}, 1)}

type kaHub struct {
	mu      sync.Mutex
	due     map[*Conn]time.Time
	wake    chan struct{}
	running bool
}

// schedule sets when c pings next and starts the scheduler if needed.
func (h *kaHub) schedule(c *Conn, at time.Time) {
	h.mu.Lock()
	h.due[c] = at
	start := !h.running
	h.running = true
	h.mu.Unlock()
	if start {
		go h.loop()
	}
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

func (h *kaHub) remove(c *Conn) {
	h.mu.Lock()
	delete(h.due, c)
	h.mu.Unlock()
	select { // let the loop notice and exit when nothing is left
	case h.wake <- struct{}{}:
	default:
	}
}

// pending reports how many connections are scheduled (for tests).
func (h *kaHub) pending() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.due)
}

func (h *kaHub) loop() {
	t := time.NewTimer(time.Hour)
	defer t.Stop()
	var fire []*Conn
	for {
		h.mu.Lock()
		if len(h.due) == 0 {
			h.running = false // a later schedule starts a new loop
			h.mu.Unlock()
			return
		}
		now := time.Now()
		var next time.Time
		fire = fire[:0]
		for c, at := range h.due {
			if !at.After(now) {
				fire = append(fire, c)
				delete(h.due, c)
			} else if next.IsZero() || at.Before(next) {
				next = at
			}
		}
		h.mu.Unlock()
		for _, c := range fire {
			go c.beat()
		}
		if len(fire) > 0 {
			continue // rescan: next may need recomputing
		}
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
		t.Reset(time.Until(next))
		select {
		case <-t.C:
		case <-h.wake:
		}
	}
}

// interval is c's normal keepalive interval.
func (c *Conn) interval() time.Duration {
	if c.cfg.KeepAlive > 0 {
		return c.cfg.KeepAlive
	}
	return 20 * time.Second
}

// beat sends one keepalive and schedules the next, or closes c when the
// server stopped answering.
func (c *Conn) beat() {
	if !c.beating.CompareAndSwap(false, true) {
		return // one is in flight; it schedules the next
	}
	defer c.beating.Store(false)
	every := c.interval()
	res, err := c.ping(every)
	if err == errSilent && c.cfg.Patient {
		err = c.waitOut(res)
	}
	if err != nil {
		select {
		case <-c.done:
		default:
			c.finish(fmt.Errorf("keepalive: %w", err))
			c.Client.Close()
		}
		hub.remove(c)
		return
	}
	select {
	case <-c.done:
		return
	default:
	}
	cur := every
	if c.cfg.Idle != nil && c.cfg.Idle() && IdleKeepAlive > every {
		cur = IdleKeepAlive
	}
	hub.schedule(c, time.Now().Add(untilAligned(time.Now(), cur)))
}
