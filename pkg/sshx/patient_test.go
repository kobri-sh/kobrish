package sshx_test

import (
	"context"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
)

// vpn relays to a server until it is cut; then what is sent waits, as TCP's own
// buffers do, and new connections fail.
type vpn struct {
	port int
	mu   sync.Mutex
	up   chan struct{} // closed while up
	ln   net.Listener
	to   string
	// forget has old connections stay dead when it comes back.
	forget atomic.Bool
}

func startVPN(t *testing.T, to string) *vpn {
	v := &vpn{to: to, up: make(chan struct{})}
	close(v.up)
	v.listen(t, "127.0.0.1:0")
	v.port = v.ln.Addr().(*net.TCPAddr).Port
	t.Cleanup(func() { v.ln.Close() })
	return v
}

func (v *vpn) listen(t *testing.T, addr string) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	v.ln = ln
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s, err := net.Dial("tcp", v.to)
			if err != nil {
				c.Close()
				continue
			}
			var dead atomic.Bool
			pipe := func(dst, src net.Conn) {
				defer dst.Close()
				buf := make([]byte, 32<<10)
				for {
					n, err := src.Read(buf)
					v.mu.Lock()
					up := v.up
					v.mu.Unlock()
					select {
					case <-up:
					default:
						<-up
						if v.forget.Load() {
							dead.Store(true)
						}
					}
					if n > 0 && !dead.Load() {
						dst.Write(buf[:n])
					}
					if err != nil {
						return
					}
				}
			}
			go pipe(s, c)
			go pipe(c, s)
		}
	}()
}

func (v *vpn) cut() {
	v.mu.Lock()
	v.up = make(chan struct{})
	v.mu.Unlock()
	v.ln.Close()
}

func (v *vpn) back(t *testing.T) {
	v.listen(t, net.JoinHostPort("127.0.0.1", itoa(v.port)))
	v.mu.Lock()
	close(v.up)
	v.mu.Unlock()
}

func itoa(n int) string { return (&net.TCPAddr{Port: n}).String()[1:] }

// TestPatient: a connection that gets no answer is kept while the server can't be
// reached. If it answers then, its shells go on; if it doesn't, it ends.
func TestPatient(t *testing.T) {
	defer sshx.FastProbes()()
	s := sshtest.Start(t, t.TempDir())
	for _, forget := range []bool{false, true} {
		v := startVPN(t, net.JoinHostPort(s.Addr, itoa(s.Port)))
		confirms := 0
		cfg := cfgFor(s, &memKnown{m: map[string][2]string{}}, &confirms)
		cfg.Addr, cfg.Port = "127.0.0.1", v.port
		cfg.KeepAlive, cfg.Patient = 50*time.Millisecond, true
		var calls atomic.Int32
		cfg.OnSilent = func() { calls.Add(1) }
		c, err := sshx.Dial(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		sh, err := c.OpenShell(80, 24)
		if err != nil {
			t.Fatal(err)
		}
		io.ReadFull(sh.Stdout, make([]byte, 2)) // "$ "
		wait := func(what string, cond func() bool) {
			t.Helper()
			for end := time.Now().Add(5 * time.Second); !cond(); time.Sleep(10 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatalf("forget=%v: %s", forget, what)
				}
			}
		}
		v.cut()
		wait("the silence wasn't noticed", c.Silent)
		time.Sleep(time.Second) // far longer than an impatient connection lives
		if !c.Silent() || c.Err() != nil {
			t.Fatalf("given up while the server can't be reached: %v", c.Err())
		}
		v.forget.Store(forget)
		v.back(t)
		if forget {
			wait("a dead connection was kept", func() bool { return c.Err() != nil })
			continue
		}
		wait("still silent", func() bool { return !c.Silent() })
		sh.Stdin.Write([]byte("x"))
		b := make([]byte, 1)
		if _, err := io.ReadFull(sh.Stdout, b); err != nil || b[0] != 'x' || calls.Load() != 2 {
			t.Errorf("the shell after the outage: %q %v, %d calls", b, err, calls.Load())
		}
		c.Close()
	}
}
