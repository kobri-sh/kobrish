package term

import (
	"io"
	"runtime"
	"strings"
	"testing"
	"time"

	"charm.land/cvt"
)

// TestParserShrunk guards shrinkParser: if a cvt update renames its parser
// field, every terminal silently goes back to costing 4 MiB.
func TestParserShrunk(t *testing.T) {
	if !shrinkParser(cvt.NewEmulator(80, 24), smallParserData) {
		t.Fatal("cvt.Emulator has no *ansi.Parser field named parser; update shrinkParser")
	}
	// A shrunk terminal still handles titles and OSC 7 folders.
	e := cvt.NewSafeEmulator(80, 24)
	shrinkParser(e.Emulator, smallParserData)
	var title, cwd string
	e.SetCallbacks(cvt.Callbacks{
		Title:            func(s string) { title = s },
		WorkingDirectory: func(s string) { cwd = s },
	})
	e.Write([]byte("\x1b]2;my title\x07\x1b]7;file://host/var/www\x07"))
	if title != "my title" || parseOSC7(cwd) != "/var/www" {
		t.Errorf("title %q cwd %q", title, cwd)
	}
}

func TestTerminalHeap(t *testing.T) {
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	es := make([]*cvt.SafeEmulator, 20)
	for i := range es {
		es[i] = cvt.NewSafeEmulator(80, 24)
		shrinkParser(es[i].Emulator, smallParserData)
	}
	runtime.GC()
	runtime.ReadMemStats(&b)
	per := (b.HeapAlloc - a.HeapAlloc) / uint64(len(es))
	t.Logf("emulator heap: %d KiB each", per>>10)
	if per > 1<<20 {
		t.Errorf("emulator uses %d KiB, want < 1 MiB", per>>10)
	}
	runtime.KeepAlive(es)
}

// TestLongStrings: the parser's buffer grows for a string that needs it,
// however the string is cut into reads.
func TestLongStrings(t *testing.T) {
	title := strings.Repeat("long title ", 1000)
	for _, cut := range []int{1, 2, 7, 500, 3000, 1 << 20} {
		r, w := io.Pipe()
		tm := New(r, io.Discard, nil, nil, 100)
		out := "short \x1b]2;a\x07\x1b[1mbold\x1b[0m\x1b]2;" + title + "\x1b\\done"
		for len(out) > 0 {
			n := min(cut, len(out))
			w.Write([]byte(out[:n]))
			out = out[n:]
		}
		w.Close()
		for range 200 {
			if !tm.Alive() {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if got := tm.Title(); got != title {
			t.Errorf("cut into %d: title of %d bytes, want %d", cut, len(got), len(title))
		}
	}
	for s, want := range map[string]bool{
		"plain": false, "\x1b[31mred": false, "\x1b]0;t\x07$ ": false, "\x1b]0;t\x1b\\": false,
		"\x1b]0;unfinished": true, "half\x1b": true, "\x1bPq" + title: true,
	} {
		if longString([]byte(s)) != want {
			t.Errorf("longString(%.20q) = %v", s, !want)
		}
	}
}
