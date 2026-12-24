package term

import (
	"io"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestRest: quiet terminals give up most of their screen's memory, and come
// back with the same text.
func TestRest(t *testing.T) {
	defer RestAfter(restAfter)
	RestAfter(2 * time.Second) // none may rest before the first measurement
	heap := func() uint64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	const n = 50
	var ts []*Terminal
	var ws []*io.PipeWriter
	for range n {
		r, w := io.Pipe()
		tm := New(r, io.Discard, nil, nil, 1000)
		w.Write([]byte("hello\r\nworld"))
		ts, ws = append(ts, tm), append(ws, w)
	}
	before := heap()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if !slices.ContainsFunc(ts, func(tm *Terminal) bool { return tm.resting.Load() }) {
			break
		}
	}
	after := heap()
	want := int64(150)
	if strconv.IntSize == 32 {
		want = 90 // cells are smaller: their pointers and strings are
	}
	if saved := (int64(before) - int64(after)) / n; saved < want<<10 {
		t.Errorf("resting saves %d KiB a terminal, want at least %d", saved>>10, want)
	}
	for i, tm := range ts {
		ws[i].Write([]byte("!"))
		if c := tm.emu.CellAt(4, 0); c == nil || c.Content != "o" {
			t.Fatalf("terminal %d lost its text: %+v", i, c)
		}
		if c := tm.emu.CellAt(79, 23); c == nil || c.Content != " " {
			t.Fatalf("terminal %d lost its empty cells: %+v", i, c)
		}
		// The write returns when the terminal has taken the byte, which can be
		// before it notes that it was used.
		for end := time.Now().Add(5 * time.Second); !tm.resting.Load(); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("terminal %d won't rest again", i)
			}
		}
	}
	for _, w := range ws {
		w.Close()
	}
}

// TestReattachAtRest: a terminal nobody looked at for a while goes on with a new
// shell after a drop, a full-screen program's too.
func TestReattachAtRest(t *testing.T) {
	defer RestAfter(restAfter)
	RestAfter(20 * time.Millisecond)
	for name, out := range map[string]string{"shell": "hello\r\nworld", "vim": "hello\r\nworld\x1b[?1049h\x1b[Htext"} {
		r, w := io.Pipe()
		tm := New(r, io.Discard, &fakeShell{}, nil, 1000)
		w.Write([]byte(out))
		for end := time.Now().Add(5 * time.Second); tm.resting.Load(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s: doesn't rest", name)
			}
		}
		time.Sleep(20 * time.Millisecond) // the flag goes down just before
		w.Close()
		tm.Finish()
		r2, w2 := io.Pipe()
		tm.Reattach(r2, io.Discard, &fakeShell{}, nil, "back")
		w2.Write([]byte("$ "))
		w2.Write(nil)
		time.Sleep(20 * time.Millisecond)
		if got := strings.Fields(tm.ScreenText()); strings.Join(got, " ") != "hello world back $" {
			t.Errorf("%s: %q", name, got)
		}
		w2.Close()
	}
}
