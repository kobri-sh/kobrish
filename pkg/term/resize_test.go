package term

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

func screen(tm *Terminal, cols, rows int) string {
	tm.cols, tm.rows = cols, rows
	return tm.ScreenText()
}

func emuText(tm *Terminal) string {
	tm.alts.mu.RLock()
	defer tm.alts.mu.RUnlock()
	return tm.emu.Emulator.String()
}

func waitText(t *testing.T, tm *Terminal, want string) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if strings.Contains(emuText(tm), want) {
			return
		}
	}
	t.Fatalf("no %q on screen:\n%s", want, emuText(tm))
}

// Making the terminal shorter (the phone's keyboard opens, the window
// shrinks) moves the top lines into the history instead of cutting off the
// newest ones, and making it taller brings them back.
func TestResizeKeepsOutput(t *testing.T) {
	for _, alt := range []bool{false, true} {
		t.Run(fmt.Sprintf("fullscreen=%v", alt), func(t *testing.T) {
			tm, out, _ := setup(t)
			tm.resizeEmu(80, 20)
			for i := 1; i <= 40; i++ {
				fmt.Fprintf(out, "line %02d\r\n", i)
			}
			out.Write([]byte("$ "))
			waitText(t, tm, "$")
			before := screen(tm, 80, 20)
			total := tm.historyLen() + 20
			if alt { // a full-screen program is open meanwhile
				out.Write([]byte("\x1b[?1049hprogram"))
				waitText(t, tm, "program")
			}
			tm.resizeEmu(120, 8)
			if !alt {
				got := screen(tm, 120, 8)
				if !strings.HasPrefix(got, "line 34\n") || !strings.Contains(got, "line 40\n$") {
					t.Fatalf("after shrinking:\n%s", got)
				}
				if n := tm.historyLen() + 8; n != total {
					t.Fatalf("%d lines in all, want %d", n, total)
				}
				if p := tm.emu.CursorPosition(); p.X != 2 || p.Y != 7 {
					t.Fatalf("cursor at %v, want (2,7)", p)
				}
			}
			tm.resizeEmu(80, 20)
			if alt {
				out.Write([]byte("\x1b[?1049l"))
				waitText(t, tm, "line 40")
			}
			if got := screen(tm, 80, 20); got != before {
				t.Fatalf("after growing again:\n%s\nwant:\n%s", got, before)
			}
			// What is typed next continues at the prompt.
			out.Write([]byte("typed"))
			waitText(t, tm, "$ typed")
		})
	}
}

// Blank lines under the prompt are used up first, and a cleared screen stays
// clear when it grows.
func TestResizeBlankLines(t *testing.T) {
	tm, out, _ := setup(t)
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(out, "old %02d\r\n", i)
	}
	out.Write([]byte("\x1b[H\x1b[Jtop\r\n$ "))
	waitText(t, tm, "$")
	hist := tm.historyLen()
	tm.resizeEmu(80, 10)
	tm.resizeEmu(80, 30)
	if got := screen(tm, 80, 30); got != "top\n$\n" || tm.historyLen() != hist {
		t.Fatalf("history %d → %d, screen:\n%s", hist, tm.historyLen(), got)
	}
}

// A full history is handled too: it is a ring buffer inside.
func TestResizeFullHistory(t *testing.T) {
	tm, out, _ := setup(t)
	tm.emu.SetScrollbackSize(30)
	tm.resizeEmu(80, 10)
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(out, "n%03d\r\n", i)
	}
	out.Write([]byte("$ "))
	waitText(t, tm, "$")
	for _, rows := range []int{4, 10, 25, 5, 12} {
		tm.resizeEmu(80, rows)
		var want strings.Builder
		for i := 102 - rows; i <= 100; i++ {
			fmt.Fprintf(&want, "n%03d\n", i)
		}
		if got := screen(tm, 80, rows); got != want.String()+"$\n" {
			t.Fatalf("%d rows:\n%s", rows, got)
		}
	}
	fmt.Fprint(out, "\r\nmore\r\nlines\r\n$ end")
	waitText(t, tm, "$ end")
}

type sizeLog struct {
	mu   sync.Mutex
	last [2]int
	n    int
}

func (s *sizeLog) Resize(c, r int) error {
	time.Sleep(time.Duration(c%3) * time.Millisecond) // a slow network
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last, s.n = [2]int{c, r}, s.n+1
	return nil
}
func (s *sizeLog) Close() error { return nil }

// The server ends up with the newest size however fast it changes.
func TestServerGetsLastSize(t *testing.T) {
	log := &sizeLog{}
	tm := &Terminal{shell: log}
	for i := range 200 {
		tm.tellSize(80+i, 24)
	}
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		log.mu.Lock()
		last := log.last
		log.mu.Unlock()
		if last == [2]int{279, 24} {
			time.Sleep(20 * time.Millisecond)
			log.mu.Lock()
			defer log.mu.Unlock()
			if log.last != last {
				t.Fatalf("size went back to %v", log.last)
			}
			return
		}
	}
	t.Fatalf("server has %v", log.last)
}

// A long line is wrapped again when the width changes, on screen and in the
// history, and the cursor stays in its place in the text.
func TestRewrap(t *testing.T) {
	tm, out, _ := setup(t)
	tm.resizeEmu(40, 10)
	long := strings.Repeat("0123456789", 9) // 90
	fmt.Fprintf(out, "short\r\n%s\r\nexact %s\r\n\r\n$ typed", long, strings.Repeat("e", 34))
	waitText(t, tm, "$ typed")
	if got := screen(tm, 40, 10); !strings.Contains(got, "\n\n$ typed") {
		t.Fatalf("a line as wide as the screen:\n%s", got)
	}
	for _, size := range [][2]int{{30, 10}, {100, 10}, {25, 4}, {100, 12}, {17, 30}, {40, 10}} {
		cols, rows := size[0], size[1]
		tm.resizeEmu(cols, rows)
		tm.cols, tm.rows = cols, rows
		var got []string
		for y := range tm.historyLen() + rows {
			got = append(got, strings.TrimRight(tm.lineText(y, 0, cols), " "))
		}
		var want []string
		for _, l := range []string{"short", long, "exact " + strings.Repeat("e", 34), "", "$ typed"} {
			for len(l) > cols {
				want, l = append(want, l[:cols]), l[cols:]
			}
			want = append(want, l)
		}
		if g, w := strings.TrimRight(strings.Join(got, "\n"), "\n"), strings.Join(want, "\n"); g != w {
			t.Fatalf("%dx%d:\n%s\nwant:\n%s", cols, rows, g, w)
		}
		if p := tm.emu.CursorPosition(); p.X != 7 || !strings.HasPrefix(got[tm.historyLen()+p.Y], "$ typed") {
			t.Fatalf("%dx%d: cursor at %v", cols, rows, p)
		}
		// Copying gives the line back in one piece.
		tm.sel = selection{active: true, b: cellPos{cols - 1, tm.historyLen() + rows - 1}}
		if s := tm.SelectionText(); !strings.HasPrefix(s, "short\n"+long+"\nexact ") {
			t.Fatalf("%dx%d: copied %q", cols, rows, s)
		}
	}
	out.Write([]byte("!"))
	waitText(t, tm, "$ typed!")
}

// Wide characters are never cut in half, and a cursor that waits behind a
// full row goes on right after the text.
func TestRewrapWideAndPending(t *testing.T) {
	tm, out, _ := setup(t)
	tm.resizeEmu(21, 6)
	wide := strings.Repeat("漢字", 12) // 48 columns
	fmt.Fprintf(out, "%s\r\n%s", wide, strings.Repeat("x", 21))
	waitText(t, tm, "xxx")
	for _, cols := range []int{13, 30, 11, 60, 21} {
		tm.resizeEmu(cols, 6)
		tm.cols, tm.rows = cols, 6
		tm.sel = selection{active: true, b: cellPos{cols - 1, tm.historyLen() + 5}}
		if s := strings.TrimRight(tm.SelectionText(), "\n"); s != wide+"\n"+strings.Repeat("x", 21) {
			t.Fatalf("%d columns: %q", cols, s)
		}
	}
	out.Write([]byte("yz"))
	waitText(t, tm, "yz")
	tm.resizeEmu(40, 6)
	if s := screen(tm, 40, 6); !strings.Contains(s, strings.Repeat("x", 21)+"yz\n") {
		t.Fatalf("typed in the wrong place:\n%s", s)
	}
}

// While a full-screen program runs, the text behind it is wrapped too.
func TestRewrapBehindProgram(t *testing.T) {
	tm, out, _ := setup(t)
	tm.resizeEmu(50, 10)
	long := strings.Repeat("abcdefghij", 7)
	fmt.Fprintf(out, "%s\r\n$ \x1b[?1049hprogram", long)
	waitText(t, tm, "program")
	tm.resizeEmu(30, 10)
	out.Write([]byte("\x1b[?1049lend"))
	waitText(t, tm, "$ end")
	if s := screen(tm, 30, 10); s != long[:30]+"\n"+long[30:60]+"\n"+long[60:]+"\n$ end\n" {
		t.Fatalf("%s", s)
	}
}

// Rewrapping a full history of long lines must keep up with dragging a
// window's edge.
func BenchmarkRewrap(b *testing.B) {
	for _, n := range []int{60, 200} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			r, w := io.Pipe()
			defer w.Close()
			tm := New(r, io.Discard, nil, func() {}, 10000)
			tm.resizeEmu(100, 40)
			for range 10100 {
				fmt.Fprintf(w, "%s\r\n", strings.Repeat("w", n))
			}
			w.Write([]byte("done"))
			b.ResetTimer()
			for i := range b.N {
				tm.resizeEmu(90+i%2*20, 40)
			}
		})
	}
}

// The command being typed keeps its rows when the width changes: the shell
// draws it again, going up by as many rows as it had. Everything else wraps.
func TestRewrapKeepsTypedLine(t *testing.T) {
	tm, out, _ := setup(t)
	tm.resizeEmu(40, 12)
	long, cmd := strings.Repeat("0123456789", 7), "$ "+strings.Repeat("command ", 12) // 98: 3 rows
	fmt.Fprintf(out, "%s\r\nabove\r\n\x1b[?2004h%s", long, cmd)
	waitText(t, tm, "command")
	for _, cols := range []int{30, 25, 90, 60} { // several before the shell answers
		tm.resizeEmu(cols, 12)
		s := strings.Split(screen(tm, cols, 12), "\n")
		y := tm.emu.CursorPosition().Y
		if !strings.HasPrefix(s[y-2], "$ ") || s[y-3] != "above" || s[0] != long[:min(cols, 70)] {
			t.Fatalf("%d columns, cursor in row %d:\n%s", cols, y, strings.Join(s, "\n"))
		}
	}
	// What the shell then does.
	fmt.Fprintf(out, "\r\x1b[2A\x1b[J%s", cmd)
	want := long[:60] + "\n" + long[60:] + "\nabove\n" + cmd[:60] + "\n" + strings.TrimRight(cmd[60:], " ") + "\n"
	for end := time.Now().Add(2 * time.Second); screen(tm, 60, 12) != want; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s", screen(tm, 60, 12))
		}
	}
}

// The shell draws the command in fewer rows when the window gets wider. The
// blank rows that leaves must not stop the history from filling the screen.
func TestRewrapRefillsWhileTyping(t *testing.T) {
	tm, out, _ := setup(t)
	was := 20
	tm.resizeEmu(was, 12)
	for i := range 30 {
		fmt.Fprintf(out, "%02d %s\r\n", i, strings.Repeat("x", 30))
	}
	cmd := "$ " + strings.Repeat("command ", 9) // 74 and the end: 4 rows
	fmt.Fprintf(out, "\x1b[?2004h%send0", cmd)
	waitText(t, tm, "end0")
	for i, cols := range []int{27, 40, 60, 80} {
		tm.resizeEmu(cols, 12)
		end := fmt.Sprint("end", i+1)
		fmt.Fprintf(out, "\r\x1b[%dA\x1b[J%s%s", (len(cmd)+3)/was, cmd, end)
		waitText(t, tm, end)
		was = cols
	}
	s := strings.Split(screen(tm, 80, 12), "\n")
	if !strings.HasPrefix(s[0], "20 ") || !strings.HasPrefix(s[9], "29 ") || s[10] != cmd+"end4" {
		t.Fatalf("%s", strings.Join(s, "\n"))
	}
}
