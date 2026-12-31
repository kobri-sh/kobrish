package sshx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Gate is a server that others are reached through (OpenSSH's ProxyJump). All of
// them share one connection to it, which is made when the first needs it and
// closed gateLinger after the last is gone. It only passes bytes on: the login and
// the encryption are between this device and the server behind it.
type Gate struct {
	Name string // for errors
	Addr string // host:port, to find out whether it can be reached again; "" if it is behind another gate
	// Changed is called when State may have.
	Changed func()
	// Open connects to the gate. ctx ends when nobody waits for it any more; quiet
	// means that nobody asked for the connection just now (a reconnect).
	Open func(ctx context.Context, quiet bool) (*Conn, error)

	mu     sync.Mutex
	cur    *gateConn
	failed time.Time // when it last didn't answer; zero once it did
}

// GateState says what a gate does now.
type GateState int

const (
	GateIdle GateState = iota
	GateUsed           // servers are connected through it
	GateGone           // it didn't answer
)

func (g *Gate) State() GateState {
	g.mu.Lock()
	defer g.mu.Unlock()
	if gc := g.cur; gc != nil {
		select {
		case <-gc.ready:
			switch {
			case gc.err != nil:
			case gc.conn.Silent():
				return GateGone
			case gc.users > 0 && gc.usable():
				return GateUsed
			}
		default:
		}
	}
	if !g.failed.IsZero() {
		return GateGone
	}
	return GateIdle
}

func (g *Gate) failedLately() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.failed.IsZero() && time.Since(g.failed) < gateDown
}

func (g *Gate) changed() {
	if g.Changed != nil {
		g.Changed()
	}
}

// gateLinger spares servers that are visited one after another a login at the
// gate for each. (A variable only for tests.)
var gateLinger = 20 * time.Second

type gateConn struct {
	ready  chan struct{} // closed once conn or err is set
	cancel context.CancelFunc
	conn   *Conn
	err    error
	users  int
	idle   *time.Timer
}

// GateError is a failure at the gate, not at the server behind it.
type GateError struct {
	Name   string
	Err    error
	Beyond bool // the gate itself is there, but can't reach the server
	Direct bool // the gate is behind no other: this device should reach it by itself
}

func (e *GateError) Error() string {
	if e.Beyond {
		return fmt.Sprintf("%s can't reach the server: %v", e.Name, e.Err)
	}
	return fmt.Sprintf("through %s: %v", e.Name, e.Err)
}

func (e *GateError) Unwrap() error { return e.Err }

// ErrNoForwarding means that the gate's settings don't let connections through.
var ErrNoForwarding = errors.New("the server doesn't allow TCP forwarding")

// fail is about g, or about the gate before it if that is where it ended.
func (g *Gate) fail(err error) error {
	if before := (*GateError)(nil); errors.As(err, &before) && !before.Beyond {
		return before
	}
	return &GateError{Name: g.Name, Err: err, Direct: g.Addr != ""}
}

// usable reports whether gc can take one more. A connection that doesn't answer
// stays with those that have it, in case it comes back; others get a new one.
func (gc *gateConn) usable() bool {
	select {
	case <-gc.ready:
	default:
		return true
	}
	if gc.err != nil || gc.conn.Silent() {
		return false
	}
	select {
	case <-gc.conn.Done():
		return false
	default:
		return true
	}
}

func (g *Gate) acquire(ctx context.Context, quiet bool) (*gateConn, error) {
	g.mu.Lock()
	gc := g.cur
	if gc == nil || !gc.usable() {
		octx, cancel := context.WithCancel(context.Background())
		gc = &gateConn{ready: make(chan struct{}), cancel: cancel}
		g.cur = gc
		go func() {
			conn, err := g.Open(octx, quiet)
			defer g.changed()
			g.mu.Lock()
			defer g.mu.Unlock()
			gc.conn, gc.err = conn, err
			switch {
			case err == nil:
				g.failed = time.Time{}
			case octx.Err() == nil && unanswered(err):
				g.failed = time.Now()
			}
			close(gc.ready)
			if err == nil && gc.users == 0 { // nobody waited
				go conn.Close()
			}
			if (err != nil || gc.users == 0) && g.cur == gc {
				g.cur = nil
			}
		}()
	}
	gc.users++
	if gc.idle != nil {
		gc.idle.Stop()
		gc.idle = nil
	}
	g.mu.Unlock()
	select {
	case <-gc.ready:
	case <-ctx.Done():
		g.release(gc)
		return nil, ctx.Err()
	}
	if gc.err != nil {
		g.release(gc)
		return nil, g.fail(gc.err)
	}
	return gc, nil
}

func (g *Gate) release(gc *gateConn) {
	defer g.changed()
	g.mu.Lock()
	defer g.mu.Unlock()
	if gc.users--; gc.users > 0 {
		return
	}
	select {
	case <-gc.ready:
	default: // still connecting, and nobody wants it
		gc.cancel()
		if g.cur == gc {
			g.cur = nil
		}
		return
	}
	gc.cancel()
	if gc.err != nil {
		return
	}
	if g.cur != gc {
		go gc.conn.Close()
		return
	}
	gc.idle = time.AfterFunc(gateLinger, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if gc.users > 0 {
			return
		}
		if g.cur == gc {
			g.cur = nil
		}
		go gc.conn.Close()
	})
}

// dial opens a connection to addr, as the gate sees it.
func (g *Gate) dial(ctx context.Context, addr string, timeout time.Duration, quiet bool) (net.Conn, error) {
	gc, err := g.acquire(ctx, quiet)
	if err != nil {
		return nil, err
	}
	c, err := gc.open(ctx, addr, timeout)
	if err != nil {
		g.release(gc)
		var refused *ssh.OpenChannelError
		switch {
		case !errors.As(err, &refused):
			if errors.Is(err, context.DeadlineExceeded) {
				return nil, &GateError{Name: g.Name, Err: err, Beyond: true}
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, g.fail(err)
		case refused.Reason == ssh.Prohibited, refused.Reason == ssh.UnknownChannelType:
			return nil, g.fail(ErrNoForwarding)
		}
		return nil, &GateError{Name: g.Name, Err: errors.New(strings.ToLower(refused.Message)), Beyond: true}
	}
	return &gatedConn{Conn: c, g: g, gc: gc, done: func() { g.release(gc) }}, nil
}

func (gc *gateConn) open(ctx context.Context, addr string, timeout time.Duration) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return gc.conn.Client.DialContext(ctx, "tcp", addr)
}

// gatedConn is a server's connection inside that of its gate.
type gatedConn struct {
	net.Conn
	g    *Gate
	gc   *gateConn
	once sync.Once
	done func()
}

// Close doesn't wait: with a gate that doesn't answer it could take long.
func (c *gatedConn) Close() error {
	c.once.Do(func() {
		go func() {
			c.Conn.Close()
			c.done()
		}()
	})
	return nil
}

// reach finds out whether the server behind the gate can be reached now.
func (c *gatedConn) reach(ctx context.Context, addr string, timeout time.Duration) bool {
	if c.gc.conn.Silent() {
		return false
	}
	p, err := c.gc.open(ctx, addr, timeout)
	if err != nil {
		return false
	}
	p.Close()
	return true
}

// Dial opens a connection to addr, as the gate sees it, without a login there. It
// is for finding out whether that works.
func (g *Gate) Dial(ctx context.Context, addr string, timeout time.Duration) (net.Conn, error) {
	return g.dial(ctx, addr, timeout, false)
}

// Latency is that of the connection to the gate, 0 without one.
func (g *Gate) Latency() time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cur == nil || !g.cur.usable() {
		return 0
	}
	select {
	case <-g.cur.ready:
		return g.cur.conn.Latency()
	default:
		return 0
	}
}
