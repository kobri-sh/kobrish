package sshx

import (
	"context"
	"errors"
	"io"
	"net"
	"time"
)

// A connection that got no answer isn't always lost: when a VPN or the Wi-Fi
// comes back with the same address, TCP sends what is missing and the shells and
// what runs in them go on as if nothing happened. So with Config.Patient a silent
// connection is kept until the server can be reached again and still doesn't
// answer on it. Meanwhile one small connection attempt every probeEvery finds out
// when that is.

var (
	probeEvery = 15 * time.Second
	graceMin   = 15 * time.Second
	graceMax   = time.Minute
)

var errSilent = errors.New("server not responding")

// Silent reports that the server hasn't answered for a while and that the
// connection is being kept in case it does (Config.Patient).
func (c *Conn) Silent() bool { return c.silent.Load() }

func (c *Conn) setSilent(on bool) {
	if c.silent.Swap(on) != on && c.cfg.OnSilent != nil {
		c.cfg.OnSilent()
	}
}

// waitOut waits for the answer to a ping that is overdue. It returns nil once it
// is there, or why the connection has no future.
func (c *Conn) waitOut(res <-chan error) error {
	c.setSilent(true)
	defer c.setSilent(false)
	since := time.Now()
	var giveUp <-chan time.Time // set once the server can be reached
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	probe := time.NewTimer(0)
	defer probe.Stop()
	reached := make(chan net.Addr, 1)
	for {
		select {
		case err := <-res:
			return err
		case <-c.done:
			return io.EOF
		case <-giveUp:
			return errSilent
		case <-probe.C:
			go func() {
				if g := c.gated; g != nil {
					var there net.Addr
					if g.reach(ctx, c.cfg.HostPort(), probeEvery) || c.cfg.Via.elsewhere(ctx, c.cfg, g, nil) {
						there = c.Client.LocalAddr()
					}
					reached <- there
					return
				}
				d := net.Dialer{Timeout: probeEvery, KeepAlive: -1}
				var from net.Addr
				if raw, err := d.DialContext(ctx, "tcp", c.cfg.HostPort()); err == nil {
					from = raw.LocalAddr()
					raw.Close()
				} else if r := c.cfg.Via; r != nil && r.elsewhere(ctx, c.cfg, nil, c.Client.LocalAddr()) {
					from = c.Client.LocalAddr()
				}
				reached <- from
			}()
		case from := <-reached:
			if from == nil {
				probe.Reset(probeEvery)
				continue
			}
			if !sameIP(from, c.Client.LocalAddr()) {
				return errSilent // this device has another address now: nothing can arrive
			}
			// TCP tries again after longer and longer pauses, so the wait is
			// longer after a long silence.
			t := time.NewTimer(min(max(time.Since(since)/2, graceMin), graceMax))
			defer t.Stop()
			giveUp = t.C
		}
	}
}

func sameIP(a, b net.Addr) bool {
	x, ok1 := a.(*net.TCPAddr)
	y, ok2 := b.(*net.TCPAddr)
	return !ok1 || !ok2 || x.IP.Equal(y.IP)
}
