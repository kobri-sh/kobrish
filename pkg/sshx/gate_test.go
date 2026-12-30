package sshx_test

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
)

func confOf(s *sshtest.Server, port int) sshx.Config {
	return sshx.Config{Addr: s.Addr, Port: port, User: s.User, Password: s.Password,
		ConfirmHostKey: func(sshx.HostKeyRequest) bool { return true }, KeepAlive: time.Minute}
}

func via(gates ...*sshx.Gate) *sshx.Route { return &sshx.Route{ID: "net", Gates: gates} }

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not in time: " + what)
		}
	}
}

func TestGate(t *testing.T) {
	defer sshx.SetGateLinger(300 * time.Millisecond)()
	gs, hs := sshtest.Start(t, t.TempDir()), sshtest.Start(t, t.TempDir())
	var opened atomic.Int32
	var gateConn atomic.Pointer[sshx.Conn]
	g := &sshx.Gate{Name: "gate", Open: func(ctx context.Context, _ bool) (*sshx.Conn, error) {
		opened.Add(1)
		c, err := sshx.Dial(ctx, confOf(gs, gs.Port))
		gateConn.Store(c)
		return c, err
	}}
	cfg := confOf(hs, hs.Port)
	cfg.Via = via(g)
	var asked sync.Map
	cfg.ConfirmHostKey = func(r sshx.HostKeyRequest) bool { asked.Store(r.Host, r.KeyType); return true }
	conns := make([]*sshx.Conn, 8)
	var wg sync.WaitGroup
	for i := range conns {
		wg.Go(func() {
			c, err := sshx.Dial(context.Background(), cfg)
			if err != nil {
				t.Error(err)
				return
			}
			conns[i] = c
			if out, err := c.Run(context.Background(), "echo hi"); err != nil || strings.TrimSpace(string(out)) != "hi" {
				t.Errorf("%q %v", out, err)
			}
			if _, err := c.SFTP(); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	if opened.Load() != 1 || gs.Conns.Load() != 1 {
		t.Fatalf("the gate was connected to %d times", opened.Load())
	}
	if _, ok := asked.Load(net.JoinHostPort(hs.Addr, strconv.Itoa(hs.Port)) + " via net"); !ok {
		t.Fatal("the key isn't asked for under the name of both")
	}
	for _, c := range conns {
		c.Close()
	}
	select {
	case <-gateConn.Load().Done():
		t.Fatal("the gate's connection was closed at once")
	case <-time.After(100 * time.Millisecond):
	}
	c, err := sshx.Dial(context.Background(), cfg) // within the linger
	if err != nil || opened.Load() != 1 {
		t.Fatalf("%v, opened %d", err, opened.Load())
	}
	time.Sleep(500 * time.Millisecond)
	if _, err := c.Run(context.Background(), "echo hi"); err != nil {
		t.Fatal("closed while used:", err)
	}
	// When the gate goes, so do those behind it, and the next connection opens it again.
	gateConn.Load().Close()
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("still open without the gate")
	}
	c, err = sshx.Dial(context.Background(), cfg)
	if err != nil || opened.Load() != 2 {
		t.Fatalf("%v, opened %d", err, opened.Load())
	}
	c.Close()
	select {
	case <-gateConn.Load().Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the gate's connection stays open")
	}
}

func TestGateErrors(t *testing.T) {
	gs, hs := sshtest.Start(t, t.TempDir()), sshtest.Start(t, t.TempDir())
	pw := gs.Password
	g := &sshx.Gate{Name: "gate", Open: func(ctx context.Context, _ bool) (*sshx.Conn, error) {
		c := confOf(gs, gs.Port)
		c.Password = pw
		return sshx.Dial(ctx, c)
	}}
	dial := func(port int) error {
		cfg := confOf(hs, port)
		cfg.Via = via(g)
		c, err := sshx.Dial(context.Background(), cfg)
		if err == nil {
			c.Close()
		}
		return err
	}
	var ge *sshx.GateError
	pw = "wrong"
	if err := dial(hs.Port); !errors.As(err, &ge) || ge.Beyond || !strings.Contains(err.Error(), "unable to authenticate") {
		t.Fatal(err)
	}
	pw = gs.Password
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	if err := dial(closed); !errors.As(err, &ge) || !ge.Beyond || !strings.Contains(err.Error(), "refused") {
		t.Fatal(err)
	}
	gs.NoForwarding.Store(true)
	if err := dial(hs.Port); !errors.Is(err, sshx.ErrNoForwarding) {
		t.Fatal(err)
	}
	gs.NoForwarding.Store(false)
	if err := dial(hs.Port); err != nil {
		t.Fatal(err)
	}

	// Nobody waits any more: the attempt at the gate ends too.
	ended := make(chan struct{})
	slow := &sshx.Gate{Name: "slow", Open: func(ctx context.Context, _ bool) (*sshx.Conn, error) {
		<-ctx.Done()
		close(ended)
		return nil, ctx.Err()
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	cfg := confOf(hs, hs.Port)
	cfg.Via = via(slow)
	if _, err := sshx.Dial(ctx, cfg); err == nil {
		t.Fatal("connected")
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("goes on at the gate")
	}
}

// A server that accepts and says nothing is given up behind a gate too, though
// closing the connection there ends nothing by itself.
func TestGateSilentServer(t *testing.T) {
	gs := sshtest.Start(t, t.TempDir())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	g := &sshx.Gate{Name: "gate", Open: func(ctx context.Context, _ bool) (*sshx.Conn, error) {
		return sshx.Dial(ctx, confOf(gs, gs.Port))
	}}
	cfg := confOf(gs, ln.Addr().(*net.TCPAddr).Port)
	cfg.Via = via(g)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := sshx.Dial(ctx, cfg); err == nil || time.Since(start) > 5*time.Second {
		t.Fatal(err, time.Since(start))
	}
}

// The network to the gate goes and comes back: the shells behind it go on.
func TestGatePatient(t *testing.T) {
	defer sshx.FastProbes()()
	gs, hs := sshtest.Start(t, t.TempDir()), sshtest.Start(t, t.TempDir())
	v := startVPN(t, net.JoinHostPort(gs.Addr, strconv.Itoa(gs.Port)))
	patient := func(c sshx.Config) sshx.Config {
		c.Patient, c.KeepAlive, c.Timeout = true, 100*time.Millisecond, 200*time.Millisecond
		return c
	}
	var opened atomic.Int32
	cfg := patient(confOf(hs, hs.Port))
	cfg.Via = via(&sshx.Gate{Name: "gate", Open: func(ctx context.Context, _ bool) (*sshx.Conn, error) {
		opened.Add(1)
		return sshx.Dial(ctx, patient(confOf(gs, v.port)))
	}})
	c, err := sshx.Dial(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	sh, err := c.OpenShell(80, 24)
	if err != nil {
		t.Fatal(err)
	}
	go io.Copy(io.Discard, sh.Stdout)
	v.cut()
	waitFor(t, "silent", c.Silent)
	time.Sleep(time.Second) // longer than the grace
	select {
	case <-c.Done():
		t.Fatal("given up while the network is away:", c.Err())
	default:
	}
	v.back(t)
	waitFor(t, "answers again", func() bool { return !c.Silent() })
	if _, err := c.Run(context.Background(), "echo hi"); err != nil || opened.Load() != 1 {
		t.Fatal(err, opened.Load())
	}
}

// A gate behind another: the bytes go through both, and an error names the one
// where it ended.
func TestGateBehindGate(t *testing.T) {
	g1, g2, hs := sshtest.Start(t, t.TempDir()), sshtest.Start(t, t.TempDir()), sshtest.Start(t, t.TempDir())
	dial := func(port1, port2 int) (*sshx.Conn, error) {
		first := &sshx.Gate{Name: "first", Open: func(ctx context.Context, _ bool) (*sshx.Conn, error) {
			return sshx.Dial(ctx, confOf(g1, port1))
		}}
		second := &sshx.Gate{Name: "second", Open: func(ctx context.Context, _ bool) (*sshx.Conn, error) {
			c := confOf(g2, port2)
			c.Via = via(first)
			return sshx.Dial(ctx, c)
		}}
		cfg := confOf(hs, hs.Port)
		cfg.Via = via(second)
		return sshx.Dial(context.Background(), cfg)
	}
	c, err := dial(g1.Port, g2.Port)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := c.Run(context.Background(), "echo hi"); err != nil || c.Gate().Name != "second" {
		t.Fatal(string(out), err)
	}
	c.Close()
	var ge *sshx.GateError
	if _, err := dial(deadPort(t), g2.Port); !errors.As(err, &ge) || ge.Name != "first" || ge.Beyond {
		t.Fatal("the first is away:", err)
	}
	ge = nil
	if _, err := dial(g1.Port, deadPort(t)); !errors.As(err, &ge) || ge.Name != "second" || !strings.Contains(err.Error(), "first can't reach") {
		t.Fatal("the second is away:", err)
	}
}
