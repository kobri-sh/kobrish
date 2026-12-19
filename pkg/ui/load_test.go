package ui

import (
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
	"strconv"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/store"
	"github.com/kobri-sh/kobrish/pkg/term"
)

// TestHundredSessions opens 100 simultaneous sessions (LOAD_N=1000 for the
// big run; it passes on the Android emulator too) (SSH + SFTP listing,
// then a shell each) against the in-process test server and checks that:
//   - all of them connect and list their folder;
//   - sessions nobody is looking at send no stats commands;
//   - the one on screen does;
//   - a frame with 100 sessions stays cheap;
//   - closing them all releases their goroutines.
//
// It logs time, goroutines and heap per stage. Run it with -v to see them.
// The server runs in the same process, so the goroutine and heap figures
// include its side of each connection too.
func TestHundredSessions(t *testing.T) {
	if testing.Short() {
		t.Skip("load test")
	}
	n := 100
	if v, err := strconv.Atoi(os.Getenv("LOAD_N")); err == nil && v > 0 {
		n = v // LOAD_N=1000 for the big run
	}
	e, srv := newShotEnv(t, t.TempDir(), "en", "light", 1)
	u := e.u
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	u.data.Settings.StatsInterval = 1
	base, _ := u.data.Host("h1")

	type mark struct {
		g           int
		heap, stack uint64
	}
	measure := func() mark {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return mark{runtime.NumGoroutine(), m.HeapAlloc, m.StackInuse}
	}
	mb := func(b uint64) string { return fmt.Sprintf("%.1f MiB", float64(b)/(1<<20)) }
	m0 := measure()

	// 1. Connect all at once.
	start := time.Now()
	var ss []*Session
	for i := 0; i < n; i++ {
		h := base
		h.ID = fmt.Sprintf("load%03d", i)
		h.Name = fmt.Sprintf("load-%03d", i)
		ss = append(ss, u.connect(h, nil))
	}
	ready := func() bool {
		for _, s := range ss {
			if !s.connected() || s.Remote == nil || len(s.Remote.entries) == 0 {
				return false
			}
		}
		return true
	}
	if !pump(t, u, 90*time.Second, ready) {
		bad := 0
		for _, s := range ss {
			if !s.connected() {
				bad++
				t.Logf("session %s: state=%v err=%q", s.Host.ID, s.State, s.Err)
			}
		}
		t.Fatalf("%d of %d sessions not ready", bad, n)
	}
	connectT := time.Since(start)
	if got := srv.Conns.Load(); got < int64(n) {
		t.Errorf("server saw %d connections, want %d", got, n)
	}
	m1 := measure()
	if p := os.Getenv("LOAD_GPROF"); p != "" {
		if f, err := os.Create(p); err == nil {
			pprof.Lookup("goroutine").WriteTo(f, 1)
			f.Close()
		}
	}
	t.Logf("connect+list %d sessions: %v; goroutines %d -> %d (%.1f/session); heap %s -> %s (%s/session)",
		n, connectT.Round(time.Millisecond), m0.g, m1.g, float64(m1.g-m0.g)/float64(n),
		mb(m0.heap), mb(m1.heap), mb((m1.heap-m0.heap)/uint64(n)))

	// 2. Nothing draws a stats view: no session may poll. The CPU figure
	// is mostly keepalives (one per session per 20 s, both ends).
	x0 := srv.Execs.Load()
	c0 := cpuTime()
	if p := os.Getenv("LOAD_CPUPROF"); p != "" {
		if f, err := os.Create(p); err == nil {
			pprof.StartCPUProfile(f)
			defer f.Close()
		}
	}
	window := 4 * time.Second // 4 stats intervals
	if v, err := strconv.Atoi(os.Getenv("LOAD_IDLE")); err == nil && v > 0 {
		window = time.Duration(v) * time.Second // 40 has two rounds of keepalives in it
	}
	time.Sleep(window)
	pprof.StopCPUProfile()
	u.drain()
	t.Logf("idle with %d sessions: %v CPU over %v (app and server)", n, (cpuTime() - c0).Round(time.Millisecond), window)
	if idle := srv.Execs.Load() - x0; idle != 0 {
		t.Errorf("%d stats commands while no session was on screen, want 0", idle)
	}

	// 3. The session on screen polls, and only it.
	u.active = ss[0]
	ss[0].watchStats(time.Now())
	if !pump(t, u, 5*time.Second, func() bool { return ss[0].Stats.Valid }) {
		t.Errorf("watched session got no stats")
	}
	x1 := srv.Execs.Load()
	for i := 0; i < 3; i++ {
		ss[0].watchStats(time.Now())
		time.Sleep(time.Second)
	}
	if got := srv.Execs.Load() - x1; got < 2 || got > 4 {
		t.Errorf("one watched session over 3 s sent %d stats commands, want 2-4", got)
	}
	for _, s := range ss[1:] {
		if s.Stats.Valid {
			t.Errorf("unwatched session %s has stats", s.Host.ID)
			break
		}
	}

	// 4. A shell in every session.
	const rest = 4 * time.Second // instead of 15
	term.RestAfter(rest)
	defer term.RestAfter(15 * time.Second)
	for _, s := range ss {
		s.openTerminal("", false)
	}
	if !pump(t, u, 60*time.Second, func() bool {
		for _, s := range ss {
			if len(s.Terms) == 0 {
				return false
			}
		}
		return true
	}) {
		t.Fatal("not every session got a shell")
	}
	m2 := measure()
	if p := os.Getenv("LOAD_HEAPPROF"); p != "" {
		if f, err := os.Create(p); err == nil {
			pprof.WriteHeapProfile(f)
			f.Close()
		}
	}
	t.Logf("plus a shell each: goroutines %d (%.1f/session); heap %s (%s/session), stacks %s",
		m2.g, float64(m2.g-m0.g)/float64(n), mb(m2.heap), mb((m2.heap-m0.heap)/uint64(n)), mb(m2.stack))

	// Left alone, the terminals give up their empty cells.
	time.Sleep(rest + 2*time.Second)
	u.drain()
	mr := measure()
	t.Logf("terminals at rest: heap %s (%s/session), stacks %s", mb(mr.heap), mb((mr.heap-m0.heap)/uint64(n)), mb(mr.stack))
	if mr.heap > m2.heap-uint64(n)*100<<10 {
		t.Errorf("resting terminals freed %s", mb(m2.heap-mr.heap))
	}

	// 5. Frame cost with 100 sessions listed (home) and on the files page.
	timeFrames := func(page Page) time.Duration {
		u.navigate(page)
		for i := 0; i < 3; i++ {
			e.frame(1080, 2340)
		}
		const frames = 30
		st := time.Now()
		for i := 0; i < frames; i++ {
			e.frame(1080, 2340)
		}
		return time.Since(st) / frames
	}
	home := timeFrames(PageHome)
	files := timeFrames(PageFiles)
	t.Logf("frame with %d sessions: home %v, files %v", n, home.Round(time.Microsecond), files.Round(time.Microsecond))
	if home > 50*time.Millisecond || files > 50*time.Millisecond {
		t.Errorf("frames too slow: home %v, files %v", home, files)
	}

	// 6. Close everything: goroutines go back to where they started.
	u.Shutdown()
	if len(u.sessions) != 0 {
		t.Errorf("%d sessions left after Shutdown", len(u.sessions))
	}
	ss = nil            // the UI must not keep anything alive on its own
	e.frame(1080, 2340) // replaces the last frame's widgets in the router
	var m3 mark
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		u.drain()
		if m3 = measure(); m3.g <= m0.g+5 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	// Closed connections are freed by cleanups that run after a GC, so
	// give the heap a few cycles to settle before judging it.
	for i := 0; i < 20; i++ { // until it stops shrinking
		time.Sleep(200 * time.Millisecond)
		u.drain()
		m := measure()
		shrunk := m.heap+1<<20 < m3.heap
		m3 = m
		if !shrunk && m3.heap < m0.heap+64<<20 {
			break
		}
	}
	if p := os.Getenv("LOAD_HEAPPROF2"); p != "" {
		if f, err := os.Create(p); err == nil {
			pprof.WriteHeapProfile(f)
			f.Close()
		}
	}
	t.Logf("after closing all: goroutines %d, heap %s", m3.g, mb(m3.heap))
	if m3.heap > m0.heap+64<<20 {
		t.Errorf("heap still %s after closing everything (started at %s)", mb(m3.heap), mb(m0.heap))
	}
	if m3.g > m0.g+5 {
		buf := make([]byte, 1<<20)
		t.Errorf("goroutines leaked: %d before, %d after closing\n%s", m0.g, m3.g, buf[:runtime.Stack(buf, true)])
	}
}
