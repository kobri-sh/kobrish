package sshx_test

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
)

type memKnown struct {
	mu sync.Mutex
	m  map[string][2]string
}

func (k *memKnown) Elsewhere(addr, key string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	for h, e := range k.m {
		if got, _, _ := strings.Cut(h, " via "); got == addr && e[1] == key {
			return true
		}
	}
	return false
}

func (k *memKnown) Lookup(h string) (string, string, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.m[h]
	return v[0], v[1], ok
}

func (k *memKnown) Pin(h, t, b, fp string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.m[h] = [2]string{t, b}
}

func cfgFor(s *sshtest.Server, kh *memKnown, confirms *int) sshx.Config {
	return sshx.Config{
		Addr: s.Addr, Port: s.Port, User: s.User, Password: s.Password,
		KnownHosts: kh,
		ConfirmHostKey: func(r sshx.HostKeyRequest) bool {
			*confirms++
			return true
		},
		Timeout: 5 * time.Second,
	}
}

func TestPasswordAuthAndHostKeyPinning(t *testing.T) {
	s := sshtest.Start(t, t.TempDir())
	kh := &memKnown{m: map[string][2]string{}}
	confirms := 0
	c, err := sshx.Dial(context.Background(), cfgFor(s, kh, &confirms))
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.Run(context.Background(), "echo hello")
	if err != nil || strings.TrimSpace(string(out)) != "hello" {
		t.Fatalf("run: %q %v", out, err)
	}
	c.Close()
	if confirms != 1 {
		t.Fatalf("want 1 confirmation, got %d", confirms)
	}
	// Second connection: key is pinned, no prompt.
	c, err = sshx.Dial(context.Background(), cfgFor(s, kh, &confirms))
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if confirms != 1 {
		t.Fatalf("pinned key prompted again (%d)", confirms)
	}
	// Changed key: prompt reports Changed and rejection fails the dial.
	for h := range kh.m {
		kh.m[h] = [2]string{"ssh-ed25519", "AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"}
	}
	var changed bool
	cfg := cfgFor(s, kh, &confirms)
	cfg.ConfirmHostKey = func(r sshx.HostKeyRequest) bool { changed = r.Changed; return false }
	if _, err := sshx.Dial(context.Background(), cfg); err == nil {
		t.Fatal("dial succeeded with rejected key")
	}
	if !changed {
		t.Fatal("changed key not reported")
	}
}

func TestWrongPassword(t *testing.T) {
	s := sshtest.Start(t, t.TempDir())
	confirms := 0
	cfg := cfgFor(s, &memKnown{m: map[string][2]string{}}, &confirms)
	cfg.Password = "nope"
	if _, err := sshx.Dial(context.Background(), cfg); err == nil {
		t.Fatal("expected auth failure")
	}
}

func TestKeyAuthAndGenerate(t *testing.T) {
	for _, kind := range []string{sshx.KeyEd25519, sshx.KeyECDSA, sshx.KeyMLDSA} {
		pemStr, info, err := sshx.GenerateKey(kind, "me@test")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(info.Fingerprint, "SHA256:") || !strings.HasSuffix(info.Authorized, "me@test") {
			t.Fatalf("bad info %+v", info)
		}
		signer, err := sshx.ParseSigner(pemStr, "")
		if err != nil {
			t.Fatal(err)
		}
		s := sshtest.Start(t, t.TempDir())
		s.Authorize(signer.PublicKey())
		confirms := 0
		cfg := cfgFor(s, &memKnown{m: map[string][2]string{}}, &confirms)
		cfg.Password = ""
		cfg.Signer = signer
		c, err := sshx.Dial(context.Background(), cfg)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if c.AuthMethod() != info.Type {
			t.Fatalf("auth method %q", c.AuthMethod())
		}
		c.Close()
	}
}

func TestShellEcho(t *testing.T) {
	s := sshtest.Start(t, t.TempDir())
	confirms := 0
	c, err := sshx.Dial(context.Background(), cfgFor(s, &memKnown{m: map[string][2]string{}}, &confirms))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	sh, err := c.OpenShell(80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer sh.Close()
	if err := sh.Resize(100, 30); err != nil {
		t.Fatal(err)
	}
	io.WriteString(sh.Stdin, "ls\n")
	buf := make([]byte, 64)
	var got string
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(got, "ls") && time.Now().Before(deadline) {
		n, _ := sh.Stdout.Read(buf)
		got += string(buf[:n])
	}
	if !strings.Contains(got, "$ ") || !strings.Contains(got, "ls") {
		t.Fatalf("shell output %q", got)
	}
}

func TestLocalAndDynamicTunnel(t *testing.T) {
	// Target echo server.
	target, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	go func() {
		for {
			c, err := target.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	tport := target.Addr().(*net.TCPAddr).Port

	s := sshtest.Start(t, t.TempDir())
	confirms := 0
	c, err := sshx.Dial(context.Background(), cfgFor(s, &memKnown{m: map[string][2]string{}}, &confirms))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	tun, err := sshx.StartTunnel(c, sshx.TunnelSpec{Kind: sshx.Local, BindPort: 0, TargetHost: "127.0.0.1", TargetPort: tport})
	if err != nil {
		t.Fatal(err)
	}
	defer tun.Close()
	conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(tun.Spec.BindPort))
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(conn, "ping")
	buf := make([]byte, 4)
	io.ReadFull(conn, buf)
	if string(buf) != "ping" {
		t.Fatalf("local tunnel got %q", buf)
	}
	// Counted while the connection is open, and closed with it.
	stats := func(want string, ok func(active int, bytes int64) bool) {
		t.Helper()
		for end := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			active, _, bytes := tun.Stats()
			if ok(active, bytes) {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("%d active, %d bytes; want %s", active, bytes, want)
			}
		}
	}
	stats("1 and 8", func(a int, b int64) bool { return a == 1 && b == 8 })
	conn.Close()
	stats("0 and 8", func(a int, b int64) bool { return a == 0 && b == 8 })

	socks, err := sshx.StartTunnel(c, sshx.TunnelSpec{Kind: sshx.Dynamic, BindPort: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer socks.Close()
	sc, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(socks.Spec.BindPort))
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()
	sc.Write([]byte{5, 1, 0})
	io.ReadFull(sc, buf[:2])
	sc.Write([]byte{5, 1, 0, 1, 127, 0, 0, 1, byte(tport >> 8), byte(tport)})
	rep := make([]byte, 10)
	io.ReadFull(sc, rep)
	if rep[1] != 0 {
		t.Fatalf("socks reply %v", rep)
	}
	io.WriteString(sc, "pong")
	io.ReadFull(sc, buf)
	if string(buf) != "pong" {
		t.Fatalf("socks tunnel got %q", buf)
	}
	// Losing the server ends what went through it, also when both sides are idle.
	c.Close()
	sc.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := sc.Read(buf); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("connection outlives the server: %v", err)
	}
}

func TestInstallKeyCommand(t *testing.T) {
	cmd := sshx.InstallKeyCommand("ssh-ed25519 AAAA it's")
	if !strings.Contains(cmd, `'ssh-ed25519 AAAA it'\''s'`) {
		t.Fatalf("bad quoting: %s", cmd)
	}
}
