// Package netcheck finds out how far a server can be reached: its name, a ping
// and its SSH port. It sends no login, and nothing after it returned.
package netcheck

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"
)

// Tries is how many pings are sent, one after another.
const Tries = 4

// (Variables only for tests.)
var (
	pingWait  = 2 * time.Second // for each answer
	pingEvery = 500 * time.Millisecond
	portWait  = 8 * time.Second
	helloWait = 5 * time.Second
)

// ErrNoPing means that the system doesn't let the app send pings.
var ErrNoPing = errors.New("pings aren't possible on this system")

// Kind is what came back for one ping.
type Kind int

const (
	Silent Kind = iota
	Answered
	Unreachable // somebody on the way, or this device, says that there is no way
)

// Reply is what came of one ping.
type Reply struct {
	Seq  int
	Kind Kind
	TTL  int // 0 if the system doesn't tell
	Time time.Duration
	From netip.Addr // who says Unreachable; invalid if it is this device
}

// String is the line for it, in the words of the ping command.
func (r Reply) String() string {
	switch r.Kind {
	case Answered:
		ttl := ""
		if r.TTL > 0 {
			ttl = fmt.Sprintf("  ttl=%d", r.TTL)
		}
		return fmt.Sprintf("seq=%d%s  time=%s ms", r.Seq, ttl, Millis(r.Time))
	case Unreachable:
		if r.From.IsValid() {
			return fmt.Sprintf("seq=%d  %s: unreachable", r.Seq, r.From)
		}
		return fmt.Sprintf("seq=%d  unreachable", r.Seq)
	}
	return fmt.Sprintf("seq=%d  no answer", r.Seq)
}

// Millis is d in milliseconds, with as many digits as say something.
func Millis(d time.Duration) string {
	ms := float64(d) / float64(time.Millisecond)
	if ms < 1 {
		return fmt.Sprintf("%.2f", ms)
	}
	return fmt.Sprintf("%.1f", ms)
}

// Summary says what came of all of them.
type Summary struct {
	Sent, Answered int
	Unreachable    int
	Average        time.Duration
	From           netip.Addr // the first that said Unreachable
}

func (s *Summary) add(r Reply) {
	s.Sent++
	switch r.Kind {
	case Answered:
		s.Average = (s.Average*time.Duration(s.Answered) + r.Time) / time.Duration(s.Answered+1)
		s.Answered++
	case Unreachable:
		s.Unreachable++
		if !s.From.IsValid() {
			s.From = r.From
		}
	}
}

func (s Summary) String() string {
	return fmt.Sprintf("%d sent, %d received, %d%% loss", s.Sent, s.Answered, 100*(s.Sent-s.Answered)/max(1, s.Sent))
}

// Lookup is the address that a connection to host would try first.
func Lookup(ctx context.Context, host string) (netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return a.Unmap(), nil
	}
	all, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return netip.Addr{}, err
	}
	if len(all) == 0 {
		return netip.Addr{}, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	return all[0].Unmap(), nil
}

// pinger sends one ping and waits for what comes back.
type pinger interface {
	ping(ctx context.Context, seq int, wait time.Duration) (Reply, error)
	Close() error
}

// Ping sends Tries pings to addr and gives each result to got, on this goroutine.
// The error is ErrNoPing or that of ctx.
func Ping(ctx context.Context, addr netip.Addr, got func(Reply)) (Summary, error) {
	return pings(ctx, addr, Tries, func(r Reply) bool { got(r); return true })
}

// First is the first answer to at most two pings, or what came of the second.
func First(ctx context.Context, addr netip.Addr) (r Reply, err error) {
	_, err = pings(ctx, addr, 2, func(got Reply) bool { r = got; return got.Kind != Answered })
	return r, err
}

// pings sends n of them, or fewer if got says no.
func pings(ctx context.Context, addr netip.Addr, n int, got func(Reply) bool) (sum Summary, err error) {
	p, err := newPinger(addr)
	if err != nil {
		return sum, ErrNoPing
	}
	defer p.Close()
	own := ownAddr(addr)
	for seq := 1; seq <= n; seq++ {
		start := time.Now()
		r, err := p.ping(ctx, seq, pingWait)
		if ctx.Err() != nil {
			return sum, ctx.Err()
		}
		if err != nil {
			return sum, ErrNoPing
		}
		r.Seq = seq
		if r.From = r.From.Unmap(); r.From == own {
			r.From = netip.Addr{}
		}
		sum.add(r)
		if !got(r) || seq == n {
			break
		}
		select {
		case <-time.After(pingEvery - time.Since(start)):
		case <-ctx.Done():
			return sum, ctx.Err()
		}
	}
	return sum, nil
}

// ownAddr is the address that this device sends from to addr. Nothing is sent.
func ownAddr(addr netip.Addr) netip.Addr {
	c, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(addr, 9)))
	if err != nil {
		return netip.Addr{}
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
}

// Port is what came of opening the SSH port.
type Port struct {
	Err  error // nil = open
	Took time.Duration
	SSH  bool // an SSH server greeted
}

// TryPort opens a connection to hostPort with dial (nil = from this device) and
// waits for the greeting. Nothing is sent over it.
func TryPort(ctx context.Context, hostPort string, dial func(ctx context.Context, addr string, wait time.Duration) (net.Conn, error)) Port {
	if dial == nil {
		dial = func(ctx context.Context, addr string, wait time.Duration) (net.Conn, error) {
			d := net.Dialer{Timeout: wait, KeepAlive: -1}
			return d.DialContext(ctx, "tcp", addr)
		}
	}
	start := time.Now()
	c, err := dial(ctx, hostPort, portWait)
	p := Port{Err: err, Took: time.Since(start)}
	if err != nil {
		return p
	}
	defer c.Close()
	// Closing rather than a deadline: connections inside SSH have none.
	hctx, cancel := context.WithTimeout(ctx, helloWait)
	defer cancel()
	defer context.AfterFunc(hctx, func() { c.Close() })()
	p.SSH = greeted(c)
	return p
}

// greeted reads until the line that every SSH server starts with. Others may come
// before it.
func greeted(c net.Conn) bool {
	buf := make([]byte, 0, 4096)
	for len(buf) < cap(buf) {
		n, err := c.Read(buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+n]
		if bytes.HasPrefix(buf, []byte("SSH-")) || bytes.Contains(buf, []byte("\nSSH-")) {
			return true
		}
		if err != nil {
			return false
		}
	}
	return false
}
