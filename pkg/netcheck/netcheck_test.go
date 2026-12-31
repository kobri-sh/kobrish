package netcheck

import (
	"context"
	"net"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	for _, c := range []struct{ out, want string }{
		{"PING 192.0.2.10 (192.0.2.10) 56(84) bytes of data.\n64 bytes from 192.0.2.10: icmp_seq=1 ttl=54 time=22.4 ms\n\n--- 192.0.2.10 ping statistics ---\n", "seq=1  ttl=54  time=22.4 ms"},
		{"PING ::1 (::1): 56 data bytes\n64 bytes from ::1: seq=0 ttl=64 time=0.070 ms\n", "seq=1  ttl=64  time=0.07 ms"},         // BusyBox
		{"PING6(56=40+8+8 bytes) ::1 --> ::1\n16 bytes from ::1, icmp_seq=0 hlim=64 time=1.5 ms\n", "seq=1  ttl=64  time=1.5 ms"}, // macOS
		{"PING 192.0.2.10 (192.0.2.10) 56(84) bytes of data.\nFrom 192.0.2.1 icmp_seq=1 Destination Host Unreachable\n", "seq=1  192.0.2.1: unreachable"},
		{"From 2001:db8::1 icmp_seq=1 Destination unreachable: No route\n", "seq=1  2001:db8::1: unreachable"},
		{"92 bytes from 192.0.2.1: Destination Host Unreachable\n", "seq=1  192.0.2.1: unreachable"},
		{"ping: connect: Network is unreachable\n", "seq=1  unreachable"},
		{"PING 192.0.2.10 (192.0.2.10) 56(84) bytes of data.\n\n--- 192.0.2.10 ping statistics ---\n1 packets transmitted, 0 received, 100% packet loss, time 0ms\n", "seq=1  no answer"},
	} {
		r, ok := parse(c.out)
		r.Seq = 1
		if r.String() != c.want || ok != (r.Kind != Silent) {
			t.Errorf("%q, %v, want %q", r, ok, c.want)
		}
	}
}

func TestSummary(t *testing.T) {
	var s Summary
	from := netip.MustParseAddr("192.0.2.1")
	for _, r := range []Reply{{Kind: Answered, Time: 20 * time.Millisecond}, {}, {Kind: Unreachable, From: from}, {Kind: Answered, Time: 30 * time.Millisecond}} {
		s.add(r)
	}
	if s.Average != 25*time.Millisecond || s.From != from || s.Unreachable != 1 || s.String() != "4 sent, 2 received, 50% loss" {
		t.Errorf("%+v %s", s, s)
	}
}

// TestPingLoopback uses whatever this system has for pings.
func TestPingLoopback(t *testing.T) {
	defer func(d time.Duration) { pingEvery = d }(pingEvery)
	pingEvery = 10 * time.Millisecond
	for _, a := range []string{"127.0.0.1", "::1"} {
		var lines []string
		s, err := Ping(t.Context(), netip.MustParseAddr(a), func(r Reply) { lines = append(lines, r.String()) })
		if err != nil {
			t.Logf("%s: %v", a, err)
			continue
		}
		t.Logf("%s: %q, %s", a, lines, s)
		if len(lines) != Tries || a == "127.0.0.1" && s.Answered != Tries {
			t.Errorf("%s: %q", a, lines)
		}
	}
}

func TestPingCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, cancel)
	start := time.Now()
	_, err := Ping(ctx, netip.MustParseAddr("192.0.2.10"), func(Reply) {})
	if err == nil || time.Since(start) > 2500*time.Millisecond {
		t.Errorf("%v after %v", err, time.Since(start))
	}
}

func TestTryPort(t *testing.T) {
	defer func(d time.Duration) { helloWait = d }(helloWait)
	helloWait = 200 * time.Millisecond
	for _, c := range []struct {
		hello string
		ssh   bool
	}{{"SSH-2.0-OpenSSH_9.6\r\n", true}, {"welcome\r\nSSH-2.0-x\r\n", true}, {"HTTP/1.1 400 Bad Request\r\n", false}, {"", false}} {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		got := make(chan int, 1)
		go func() {
			c2, err := l.Accept()
			if err != nil {
				return
			}
			c2.Write([]byte(c.hello))
			n, _ := c2.Read(make([]byte, 100))
			got <- n
			c2.Close()
		}()
		p := TryPort(t.Context(), l.Addr().String(), nil)
		if p.Err != nil || p.SSH != c.ssh {
			t.Errorf("%q: %+v", c.hello, p)
		}
		if n := <-got; n != 0 {
			t.Errorf("%d bytes sent to the server", n)
		}
		l.Close()
		if p := TryPort(t.Context(), l.Addr().String(), nil); p.Err == nil {
			t.Error("a closed port is open")
		}
	}
}

func TestLookup(t *testing.T) {
	if a, err := Lookup(t.Context(), "::ffff:192.0.2.10"); err != nil || a.String() != "192.0.2.10" {
		t.Error(a, err)
	}
	if _, err := Lookup(t.Context(), "no-such-host.invalid"); err == nil {
		t.Error("found")
	}
}

// TestPingAddr pings PING="addr addr…" and prints what came back.
func TestPingAddr(t *testing.T) {
	if os.Getenv("PING") == "" {
		t.Skip("set PING")
	}
	for _, a := range strings.Fields(os.Getenv("PING")) {
		p, _ := newPinger(netip.MustParseAddr(a))
		s, err := Ping(t.Context(), netip.MustParseAddr(a), func(r Reply) { t.Log(r) })
		t.Logf("%s: %T, %s, from %v, %v", a, p, s, s.From, err)
	}
}
