package sshx

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
	"time"
)

// Route is the way to the servers of a network that this device can't always
// reach: directly if Direct is set and it works, else through the first of Gates
// that answers. The gates are alternatives; the way to one of them may be a Route again
// (the Config that its Open uses). All servers of a network
// share one, so that what was found out for one spares the others the wait.
type Route struct {
	// ID stands for the network in the name a key is kept under (Config.KnownAs):
	// two networks may use the same private addresses, and a gate may be replaced.
	ID     string
	Direct bool
	Gates  []*Gate

	mu      sync.Mutex
	probing chan struct{} // the first attempt to connect directly is under way
	away    time.Time     // until then nobody tries directly again
}

// (Variables only for tests.)
var (
	directWait = 2 * time.Second  // for an open connection to the server itself
	directKey  = 5 * time.Second  // for its key after that
	awayFor    = 30 * time.Second // after an attempt that got nowhere
	gateDown   = time.Minute      // a gate that didn't answer is tried last
)

// ErrNoGate means that the network has no gate to go through.
var ErrNoGate = errors.New("the network has no gateway")

// dial connects to the server of cfg.
func (r *Route) dial(ctx context.Context, cfg Config) (*Conn, error) {
	if r.Direct {
		if c, err, over := r.directly(ctx, cfg); over {
			return c, err
		}
	}
	gates := slices.Clone(r.Gates)
	slices.SortStableFunc(gates, func(a, b *Gate) int { return b2i(a.failedLately()) - b2i(b.failedLately()) })
	first := error(nil)
	for _, g := range gates {
		raw, err := g.dial(ctx, cfg.HostPort(), cfg.Timeout, cfg.ViaQuiet)
		if err == nil {
			return dialOver(ctx, cfg, raw)
		}
		if ctx.Err() != nil || !unanswered(err) {
			return nil, err
		}
		if first == nil || beyond(err) && !beyond(first) { // the one that says most
			first = err
		}
	}
	if first == nil {
		return nil, ErrNoGate
	}
	return nil, first
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func beyond(err error) bool {
	var g *GateError
	return errors.As(err, &g) && g.Beyond
}

// unanswered reports whether another gate may do better after err. A key that
// isn't trusted and a refused login are for the user to look at.
func unanswered(err error) bool {
	return !errors.Is(err, ErrHostKeyRejected) && !errors.Is(err, ErrNoPassword) && !errors.Is(err, ErrNoLogin) &&
		!strings.Contains(err.Error(), "unable to authenticate")
}

// directly tries without a gate, if the server's key is known: at this address
// there may be another machine in the network this device is in now. over: that
// was the server, whatever became of it. Nothing is sent to any other machine.
func (r *Route) directly(ctx context.Context, cfg Config) (c *Conn, err error, over bool) {
	if cfg.KnownHosts == nil {
		return nil, nil, false
	}
	if _, _, ok := cfg.KnownHosts.Lookup(cfg.KnownAs()); !ok {
		return nil, nil, false
	}
	raw := r.reachDirectly(ctx, cfg.HostPort())
	if raw == nil {
		return nil, nil, false
	}
	dctx, cancel := context.WithCancel(ctx)
	late := time.AfterFunc(directKey, cancel)
	cfg.ConfirmHostKey = nil
	cfg.keySeen = func() { over = late.Stop() }
	c, err = dialOver(dctx, cfg, raw)
	if err != nil {
		cancel()
		return nil, err, over
	}
	c.OnClose(func(error) { cancel() })
	return c, nil, true
}

// reachDirectly opens a connection to addr. The first to try finds out for all.
func (r *Route) reachDirectly(ctx context.Context, addr string) net.Conn {
	r.mu.Lock()
	if wait := r.probing; wait != nil {
		r.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return nil
		}
		r.mu.Lock()
	}
	if time.Now().Before(r.away) {
		r.mu.Unlock()
		return nil
	}
	var mine chan struct{}
	if r.probing == nil {
		mine = make(chan struct{})
		r.probing = mine
	}
	r.mu.Unlock()
	d := net.Dialer{Timeout: directWait, KeepAlive: -1}
	raw, err := d.DialContext(ctx, "tcp", addr)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		raw = nil
		if ctx.Err() == nil {
			r.away = time.Now().Add(awayFor)
		}
	}
	if mine != nil {
		r.probing = nil
		close(mine)
	}
	return raw
}

// elsewhere reports whether a silent connection of cfg, which goes through cur
// (nil = directly), should make room for one on another way. Its own way may only
// be gone for a moment, so another one has to be there for sure.
func (r *Route) elsewhere(ctx context.Context, cfg Config, cur *gatedConn, local net.Addr) bool {
	if cur != nil && !cur.gc.conn.Silent() || cur == nil && stillHere(local) {
		return false // the server itself is away
	}
	for _, g := range r.Gates {
		if g.Addr == "" || cur != nil && g == cur.g {
			continue
		}
		d := net.Dialer{Timeout: probeEvery, KeepAlive: -1}
		if raw, err := d.DialContext(ctx, "tcp", g.Addr); err == nil {
			raw.Close()
			return true
		}
	}
	if !r.Direct || cur == nil || cfg.KnownHosts == nil {
		return false
	}
	_, pinned, ok := cfg.KnownHosts.Lookup(cfg.KnownAs())
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, directKey)
	defer cancel()
	cfg.Via = nil
	got, err := HostKey(ctx, cfg)
	return err == nil && got.Key == pinned
}

// stillHere reports whether this device still has the address a connection was
// made from.
func stillHere(local net.Addr) bool {
	t, ok := local.(*net.TCPAddr)
	all, err := net.InterfaceAddrs()
	if !ok || err != nil {
		return true
	}
	return slices.ContainsFunc(all, func(a net.Addr) bool {
		n, ok := a.(*net.IPNet)
		return ok && n.IP.Equal(t.IP)
	})
}
