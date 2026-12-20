package term

import (
	"io"
	"runtime"
	"strconv"
	"testing"
	"time"
)

// TestRest: quiet terminals give up most of their screen's memory, and come
// back with the same text.
func TestRest(t *testing.T) {
	defer RestAfter(restAfter)
	RestAfter(300 * time.Millisecond)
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
	time.Sleep(time.Second)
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
