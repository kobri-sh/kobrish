package sshx_test

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
)

func gateTo(name string, s *sshtest.Server) *sshx.Gate {
	return &sshx.Gate{Name: name, Addr: net.JoinHostPort(s.Addr, strconv.Itoa(s.Port)), Open: func(ctx context.Context, _ bool) (*sshx.Conn, error) {
		return sshx.Dial(ctx, confOf(s, s.Port))
	}}
}

func deadPort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func pinned(s *sshtest.Server) string {
	return base64.StdEncoding.EncodeToString(s.HostKey.PublicKey().Marshal())
}

// The second gate is for when the first doesn't answer, not for when the first
// isn't trusted or refuses the login.
func TestRouteSecondGate(t *testing.T) {
	g1, g2, hs := sshtest.Start(t, t.TempDir()), sshtest.Start(t, t.TempDir()), sshtest.Start(t, t.TempDir())
	away := deadPort(t)
	conf := confOf(g1, away)
	tries := 0
	first := &sshx.Gate{Name: "first", Open: func(ctx context.Context, _ bool) (*sshx.Conn, error) {
		tries++
		return sshx.Dial(ctx, conf)
	}}
	r := via(first, gateTo("second", g2))
	cfg := confOf(hs, hs.Port)
	cfg.Via = r
	for range 2 {
		c, err := sshx.Dial(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		if c.Gate() != r.Gates[1] || first.State() != sshx.GateGone || r.Gates[1].State() != sshx.GateUsed {
			t.Fatal(c.Gate().Name, first.State(), r.Gates[1].State())
		}
		c.Close()
	}
	if tries != 1 {
		t.Fatalf("the one that doesn't answer was tried %d times", tries)
	}

	for _, change := range []func(*sshx.Config){
		func(c *sshx.Config) { c.Password = "wrong" },
		func(c *sshx.Config) { c.ConfirmHostKey = func(sshx.HostKeyRequest) bool { return false } },
	} {
		first = &sshx.Gate{Name: "first", Open: func(ctx context.Context, _ bool) (*sshx.Conn, error) {
			c := confOf(g1, g1.Port)
			change(&c)
			return sshx.Dial(ctx, c)
		}}
		before := g2.Conns.Load()
		cfg.Via = via(first, gateTo("second", g2))
		var ge *sshx.GateError
		if _, err := sshx.Dial(context.Background(), cfg); !errors.As(err, &ge) || ge.Name != "first" || g2.Conns.Load() != before {
			t.Fatal("went on to the second gate:", err)
		}
	}

	cfg.Via = via()
	if _, err := sshx.Dial(context.Background(), cfg); !errors.Is(err, sshx.ErrNoGate) {
		t.Fatal(err)
	}
}

// Directly only to the machine whose key is known, and no other gets a password.
func TestRouteDirect(t *testing.T) {
	gs, hs := sshtest.Start(t, t.TempDir()), sshtest.Start(t, t.TempDir())
	known := &memKnown{m: map[string][2]string{}}
	cfg := confOf(hs, hs.Port)
	cfg.KnownHosts = known
	r := &sshx.Route{ID: "net", Direct: true, Gates: []*sshx.Gate{gateTo("gate", gs)}}
	cfg.Via = r
	how := func() *sshx.Gate {
		t.Helper()
		c, err := sshx.Dial(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if _, err := c.Run(context.Background(), "echo hi"); err != nil {
			t.Fatal(err)
		}
		return c.Gate()
	}
	if how() == nil {
		t.Fatal("directly though the key wasn't known")
	}
	if how() != nil {
		t.Fatal("not directly though it can be reached")
	}
	r.Direct = false
	if how() == nil {
		t.Fatal("directly though it is off")
	}
	r.Direct = true

	// Another machine has the address here.
	logins := 0
	hs.Change(func(c *ssh.ServerConfig) {
		old := c.PasswordCallback
		c.PasswordCallback = func(m ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			logins++
			return old(m, pw)
		}
	})
	other := sshtest.Start(t, t.TempDir())
	known.Pin(cfg.KnownAs(), "ssh-ed25519", pinned(other), "")
	cfg.ConfirmHostKey = func(r sshx.HostKeyRequest) bool {
		if !r.Changed {
			t.Error("not called a changed key")
		}
		return false
	}
	before := gs.Conns.Load()
	r.Gates[0] = gateTo("gate", gs) // a new connection to it
	if _, err := sshx.Dial(context.Background(), cfg); !errors.Is(err, sshx.ErrHostKeyRejected) {
		t.Fatal(err)
	}
	if gs.Conns.Load() == before || logins != 0 {
		t.Fatalf("gate %d, %d logins at the wrong machine", gs.Conns.Load()-before, logins)
	}

	// A refused login is the server's word: the gate wouldn't change it.
	known.Pin(cfg.KnownAs(), "ssh-ed25519", pinned(hs), "")
	cfg.Password = "wrong"
	before = gs.Conns.Load()
	if _, err := sshx.Dial(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "unable to authenticate") || gs.Conns.Load() != before {
		t.Fatal(err)
	}
}

// A machine that accepts and says nothing doesn't hold up the way through the gate.
func TestRouteDirectSilent(t *testing.T) {
	defer sshx.ShortDirect(200 * time.Millisecond)()
	gs, hs := sshtest.Start(t, t.TempDir()), sshtest.Start(t, t.TempDir())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	known := &memKnown{m: map[string][2]string{}}
	cfg := confOf(hs, port)
	cfg.KnownHosts, cfg.Via = known, &sshx.Route{ID: "net", Direct: true, Gates: []*sshx.Gate{gateTo("gate", gs)}}
	known.Pin(cfg.KnownAs(), "ssh-ed25519", pinned(hs), "")
	before := gs.Conns.Load()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := sshx.Dial(ctx, cfg); err == nil || gs.Conns.Load() == before {
		t.Fatal("the gate wasn't asked", err)
	}
}

// A key that is trusted for the address elsewhere needn't be asked for again.
func TestKnownElsewhere(t *testing.T) {
	gs, hs := sshtest.Start(t, t.TempDir()), sshtest.Start(t, t.TempDir())
	asks := 0
	known := &memKnown{m: map[string][2]string{}}
	cfg := confOf(hs, hs.Port)
	cfg.KnownHosts = known
	cfg.ConfirmHostKey = func(sshx.HostKeyRequest) bool { asks++; return true }
	for i, r := range []*sshx.Route{nil, via(gateTo("a", gs)), {ID: "other", Gates: []*sshx.Gate{gateTo("b", gs)}}} {
		cfg.Via = r
		c, err := sshx.Dial(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
		if _, _, ok := known.Lookup(cfg.KnownAs()); !ok || asks != 1 {
			t.Fatalf("%d: asked %d times, kept %v", i, asks, ok)
		}
	}
	known.m = map[string][2]string{hs.Addr + ":" + strconv.Itoa(hs.Port): {"ssh-ed25519", pinned(gs)}}
	cfg.Via = via(gateTo("a", gs))
	c, err := sshx.Dial(context.Background(), cfg)
	if err != nil || asks != 2 {
		t.Fatal("another key elsewhere counts", err, asks)
	}
	c.Close()
}

// When the gate goes away and another can be reached, the connection ends instead
// of waiting, so that it is made again through that one.
func TestRoutePatient(t *testing.T) {
	defer sshx.FastProbes()()
	gs, g2, hs := sshtest.Start(t, t.TempDir()), sshtest.Start(t, t.TempDir()), sshtest.Start(t, t.TempDir())
	v := startVPN(t, net.JoinHostPort(gs.Addr, strconv.Itoa(gs.Port)))
	patient := func(c sshx.Config) sshx.Config {
		c.Patient, c.KeepAlive, c.Timeout = true, 100*time.Millisecond, 500*time.Millisecond
		return c
	}
	first := &sshx.Gate{Name: "first", Addr: net.JoinHostPort("127.0.0.1", strconv.Itoa(v.port)), Open: func(ctx context.Context, _ bool) (*sshx.Conn, error) {
		return sshx.Dial(ctx, patient(confOf(gs, v.port)))
	}}
	r := via(first, gateTo("second", g2))
	cfg := patient(confOf(hs, hs.Port))
	cfg.Via = r
	c, err := sshx.Dial(context.Background(), cfg)
	if err != nil || c.Gate() != first {
		t.Fatal(err)
	}
	v.cut()
	select {
	case <-c.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("still waits for the first gate")
	}
	c, err = sshx.Dial(context.Background(), cfg)
	if err != nil || c.Gate() != r.Gates[1] {
		t.Fatal("not through the second", err)
	}
	c.Close()
}
