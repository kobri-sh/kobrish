package term

import (
	"io"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
)

type fakeShell struct{ cols, rows int }

func (f *fakeShell) Resize(c, r int) error { f.cols, f.rows = c, r; return nil }
func (f *fakeShell) Close() error          { return nil }

func setup(t *testing.T) (*Terminal, io.Writer, chan []byte) {
	outR, outW := io.Pipe()
	inR, inW := io.Pipe()
	got := make(chan []byte, 16)
	go func() {
		buf := make([]byte, 256)
		for {
			n, err := inR.Read(buf)
			if n > 0 {
				got <- append([]byte(nil), buf[:n]...)
			}
			if err != nil {
				return
			}
		}
	}()
	tm := New(outR, inW, &fakeShell{}, nil, 100)
	t.Cleanup(func() { outW.Close() })
	return tm, outW, got
}

func recv(t *testing.T, ch chan []byte) string {
	t.Helper()
	select {
	case b := <-ch:
		return string(b)
	case <-time.After(2 * time.Second):
		t.Fatal("no input received")
		return ""
	}
}

func TestInputEncoding(t *testing.T) {
	tm, _, got := setup(t)
	tm.SendText("ls")
	if s := recv(t, got); s != "ls" {
		t.Fatalf("text %q", s)
	}
	tm.CtrlLatch = true
	tm.SendText("c")
	if s := recv(t, got); s != "\x03" {
		t.Fatalf("ctrl latch %q", s)
	}
	if tm.CtrlLatch {
		t.Fatal("latch not cleared")
	}
	tm.AltLatch = true
	tm.SendText("b")
	if s := recv(t, got); s != "\x1bb" {
		t.Fatalf("alt latch %q", s)
	}
	tm.SendKey(uv.KeyUp, 0)
	if s := recv(t, got); s != "\x1b[A" {
		t.Fatalf("up %q", s)
	}
	tm.SendText("a\nb")
	if s := recv(t, got); s != "a\rb" {
		t.Fatalf("newline mapping %q", s)
	}
}

func TestOutputRendersToScreen(t *testing.T) {
	tm, out, _ := setup(t)
	io.WriteString(out, "hello \x1b[32mworld\x1b[0m\r\nsecond line")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if s := tm.ScreenText(); strings.Contains(s, "hello world") && strings.Contains(s, "second line") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("screen: %q", tm.ScreenText())
}

func TestSelectionText(t *testing.T) {
	tm, out, _ := setup(t)
	io.WriteString(out, "abc def\r\nxyz")
	time.Sleep(100 * time.Millisecond)
	h := tm.historyLen()
	tm.sel = selection{active: true, a: cellPos{4, h}, b: cellPos{1, h + 1}}
	if s := tm.SelectionText(); s != "def\nxy" {
		t.Fatalf("selection %q", s)
	}
}

func TestXterm256(t *testing.T) {
	if c := xterm256(196); c.R != 255 || c.G != 0 || c.B != 0 {
		t.Fatalf("196 = %v", c)
	}
	if c := xterm256(255); c.R != 238 {
		t.Fatalf("255 = %v", c)
	}
}
