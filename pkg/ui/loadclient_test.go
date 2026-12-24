//go:build linux || android

package ui

import (
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/store"
	"github.com/kobri-sh/kobrish/pkg/term"
)

// TestClientLoad measures the app's side alone, unlike TestHundredSessions,
// whose figures include the server. On Android run it with the app's
// GODEBUG=madvdontneed=1, or RSS doesn't go down. It opens LOAD_N (1000) sessions with a
// shell each to a test server in another process:
//
//	SSHTEST_SERVE=10m go test ./pkg/sshx/sshtest -run TestServe -v -timeout 0
//	LOAD_SERVER=127.0.0.1:<port> go test ./pkg/ui -run TestClientLoad -v
//
// Both need `ulimit -n` above the number of sessions. LOAD_GPROF and
// LOAD_HEAPPROF write profiles of the sessions at rest.
func TestClientLoad(t *testing.T) {
	addr, portS, err := net.SplitHostPort(os.Getenv("LOAD_SERVER"))
	if err != nil {
		t.Skip("set LOAD_SERVER to the address of a test server")
	}
	n := 1000
	if v, err := strconv.Atoi(os.Getenv("LOAD_N")); err == nil && v > 0 {
		n = v
	}
	e, srv := newShotEnv(t, t.TempDir(), "en", "light", 1)
	u := e.u
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	host, _ := u.data.Host("h1")
	host.Addr, host.StartDir = addr, ""
	host.Port, _ = strconv.Atoi(portS)

	// Trust the server first, or every session would ask.
	c, err := ssh.Dial("tcp", net.JoinHostPort(addr, portS), &ssh.ClientConfig{User: srv.User, Auth: []ssh.AuthMethod{ssh.Password(srv.Password)},
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			u.data.PutKnownHost(store.KnownHost{Host: net.JoinHostPort(addr, portS), Type: k.Type(),
				Key: base64.StdEncoding.EncodeToString(k.Marshal()), Fingerprint: ssh.FingerprintSHA256(k)})
			return nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("key exchange %s", c.Conn.(ssh.AlgorithmsConnMetadata).Algorithms().KeyExchange)
	c.Close()

	status := func(key string) float64 {
		b, _ := os.ReadFile("/proc/self/status")
		for _, l := range strings.Split(string(b), "\n") {
			if f := strings.Fields(l); len(f) > 1 && f[0] == key+":" {
				kb, _ := strconv.ParseFloat(f[1], 64)
				return kb / 1024
			}
		}
		return 0
	}
	var rss0 float64
	report := func(what string) {
		debug.FreeOSMemory()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		rss := status("VmRSS")
		if rss0 == 0 {
			rss0 = rss
		}
		t.Logf("%-22s RSS %6.1f MiB (%5.1f KiB/session), heap %5.1f, stacks %5.1f, goroutines %d", what, rss,
			(rss-rss0)*1024/float64(n), float64(m.HeapAlloc)/(1<<20), float64(m.StackInuse)/(1<<20), runtime.NumGoroutine())
	}
	all := func(what string, ss []*Session, ok func(*Session) bool) {
		t.Helper()
		if !pump(t, u, 4*time.Minute, func() bool {
			for _, s := range ss {
				if !ok(s) {
					return false
				}
			}
			return true
		}) {
			bad, why := 0, ""
			for _, s := range ss {
				if !ok(s) {
					bad++
					why = s.Err
				}
			}
			t.Fatalf("%s: %d of %d failed, e.g. %q", what, bad, n, why)
		}
	}

	e.frame(360, 740)
	report("start")
	start, cpu := time.Now(), cpuTime()
	var ss []*Session
	for i := range n {
		h := host
		h.ID, h.Name = fmt.Sprintf("load%d", i), fmt.Sprintf("load-%d", i)
		ss = append(ss, u.connect(h, nil))
	}
	all("connect", ss, func(s *Session) bool { return s.connected() && s.Remote != nil && len(s.Remote.entries) > 0 })
	t.Logf("connected and listed %d in %v, CPU %v", n, time.Since(start).Round(time.Millisecond), (cpuTime() - cpu).Round(time.Millisecond))
	report("connected")

	const rest = 4 * time.Second // instead of 15
	term.RestAfter(rest)
	defer term.RestAfter(15 * time.Second)
	for _, s := range ss {
		s.openTerminal("", false)
	}
	all("shell", ss, func(s *Session) bool { return len(s.Terms) == 1 })
	report("with a shell each")
	time.Sleep(rest + 2*time.Second)
	u.drain()
	report("at rest")
	for env, name := range map[string]string{"LOAD_GPROF": "goroutine", "LOAD_HEAPPROF": "heap"} {
		if p := os.Getenv(env); p != "" {
			if f, err := os.Create(p); err == nil {
				pprof.Lookup(name).WriteTo(f, 0)
				f.Close()
			}
		}
	}
	cpu = cpuTime()
	time.Sleep(20 * time.Second)
	t.Logf("idle for 20 s: CPU %v", (cpuTime() - cpu).Round(time.Millisecond))

	// The network goes away for all of them at once.
	old := map[*Session]*sshx.Conn{}
	for _, s := range ss {
		old[s] = s.Conn
	}
	start, cpu = time.Now(), cpuTime()
	for _, c := range old {
		go c.Close()
	}
	all("back", ss, func(s *Session) bool {
		return s.Conn != old[s] && s.connected() && s.reviving == 0 && s.Terms[0].t.Alive()
	})
	t.Logf("all dropped and back in %v, CPU %v", time.Since(start).Round(time.Millisecond), (cpuTime() - cpu).Round(time.Millisecond))
	old = nil
	report("back")
	time.Sleep(rest + 2*time.Second)
	u.drain()
	report("at rest again")

	u.Shutdown()
	ss = nil
	pump(t, u, 10*time.Second, func() bool { return runtime.NumGoroutine() < 20 })
	runtime.GC()
	report("closed")
	if g := runtime.NumGoroutine(); g >= 20 {
		t.Errorf("%d goroutines left", g)
		var b strings.Builder
		pprof.Lookup("goroutine").WriteTo(&b, 1)
		t.Log(b.String()[:min(b.Len(), 6000)])
	}
}
