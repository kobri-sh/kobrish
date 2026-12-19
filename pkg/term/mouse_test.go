package term

import (
	"fmt"
	"image"
	"io"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
)

// rig drives a terminal through a Gio router, like a window does.
type rig struct {
	t   *testing.T
	tm  *Terminal
	out io.Writer
	in  chan []byte
	r   input.Router
	st  Style
	now time.Duration
}

func newRig(t *testing.T) *rig {
	tm, out, in := setup(t)
	g := &rig{t: t, tm: tm, out: out, in: in, st: Style{
		Shaper: text.NewShaper(text.NoSystemFonts(), text.WithCollection(gofont.Collection())),
		Face:   font.Typeface("Go Mono"), TextSize: 14, Padding: 10,
	}}
	g.frame()
	tm.RequestFocus(false)
	g.frame()
	g.frame()
	return g
}

func (g *rig) frame() {
	ops := new(op.Ops)
	g.tm.Layout(layout.Context{Ops: ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(800, 400)), Source: g.r.Source()}, g.st)
	g.r.Frame(ops)
}

func (g *rig) print(s, want string) {
	g.t.Helper()
	io.WriteString(g.out, s)
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if strings.Contains(g.tm.ScreenText(), want) {
			g.frame()
			return
		}
	}
	g.t.Fatalf("%q never showed: %q", want, g.tm.ScreenText())
}

// at is the middle of a cell.
func (g *rig) at(x, y int) f32.Point {
	return f32.Pt(10+(float32(x)+.5)*g.tm.cellW, 10+(float32(y)+.5)*float32(g.tm.cellH))
}

func (g *rig) mouse(k pointer.Kind, b pointer.Buttons, m key.Modifiers, x, y int) {
	g.now += 10 * time.Millisecond
	e := pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: b, Modifiers: m, Position: g.at(x, y), Time: g.now}
	if k == pointer.Scroll {
		e.Scroll.Y = float32(b)
		e.Buttons = 0
	}
	g.r.Queue(e)
	g.frame()
}

func (g *rig) click(x, y int) {
	g.mouse(pointer.Press, pointer.ButtonPrimary, 0, x, y)
	g.mouse(pointer.Release, 0, 0, x, y)
}

// sent collects what reached the program.
func (g *rig) sent() string {
	var b strings.Builder
	for {
		select {
		case p := <-g.in:
			b.Write(p)
		case <-time.After(80 * time.Millisecond):
			return b.String()
		}
	}
}

// TestMouseReporting turns on the modes tmux uses with "mouse on".
func TestMouseReporting(t *testing.T) {
	g := newRig(t)
	g.print("\x1b[?1000h\x1b[?1002h\x1b[?1006hready", "ready")
	if !g.tm.MouseReporting() {
		t.Fatal("mouse reporting is off")
	}
	g.mouse(pointer.Press, pointer.ButtonPrimary, 0, 4, 2)
	g.mouse(pointer.Move, pointer.ButtonPrimary, 0, 6, 2)
	g.mouse(pointer.Release, 0, 0, 6, 2)
	if s, want := g.sent(), "\x1b[<0;5;3M\x1b[<32;7;3M\x1b[<0;7;3m"; s != want {
		t.Errorf("drag sent %q, want %q", s, want)
	}
	g.mouse(pointer.Scroll, 10, 0, 0, 0)
	if s, want := g.sent(), "\x1b[<65;1;1M"; s != want {
		t.Errorf("wheel sent %q, want %q", s, want)
	}
	g.mouse(pointer.Press, pointer.ButtonSecondary, 0, 1, 1)
	g.mouse(pointer.Release, 0, 0, 1, 1)
	if s, want := g.sent(), "\x1b[<2;2;2M\x1b[<2;2;2m"; s != want {
		t.Errorf("right click sent %q, want %q", s, want)
	}
	// Shift keeps the mouse in the terminal.
	g.mouse(pointer.Press, pointer.ButtonPrimary, key.ModShift, 0, 0)
	g.mouse(pointer.Move, pointer.ButtonPrimary, key.ModShift, 4, 0)
	g.mouse(pointer.Release, 0, key.ModShift, 4, 0)
	if s := g.tm.SelectionText(); s != "ready" {
		t.Errorf("shift+drag selected %q", s)
	}
	if s := g.sent(); s != "" {
		t.Errorf("shift+drag sent %q", s)
	}
	// "reset" turns reporting off.
	g.print("\x1bcagain", "again")
	if g.tm.MouseReporting() {
		t.Error("still reporting after a reset")
	}
}

func TestSelectWordsAndLines(t *testing.T) {
	g := newRig(t)
	g.print("open /var/log/app-1.log now", "now")
	g.click(8, 0)
	g.click(8, 0)
	if s := g.tm.SelectionText(); s != "/var/log/app-1.log" {
		t.Errorf("double click selected %q", s)
	}
	g.click(8, 0)
	if s := g.tm.SelectionText(); s != "open /var/log/app-1.log now" {
		t.Errorf("triple click selected %q", s)
	}
	// Middle click pastes the selection, like the X11 primary selection.
	g.mouse(pointer.Press, pointer.ButtonTertiary, 0, 0, 3)
	if s := g.sent(); s != "open /var/log/app-1.log now" {
		t.Errorf("middle click pasted %q", s)
	}
}

func TestContextMenuAndLinks(t *testing.T) {
	g := newRig(t)
	g.print("see https://example.com/a?b=1. bye", "bye")
	var url, opened string
	menus := 0
	g.tm.OnMenu = func(u string) { url = u; menus++ }
	g.tm.OnAction = func(a Action, arg string) bool { opened = arg; return a == OpenURL }
	g.mouse(pointer.Press, pointer.ButtonSecondary, 0, 10, 0)
	if menus != 1 || url != "https://example.com/a?b=1" {
		t.Errorf("menus=%d url=%q", menus, url)
	}
	g.mouse(pointer.Release, 0, 0, 10, 0)
	g.mouse(pointer.Press, pointer.ButtonPrimary, key.ModCtrl, 10, 0)
	if opened != "https://example.com/a?b=1" {
		t.Errorf("ctrl+click opened %q", opened)
	}
	if s := g.sent(); s != "" {
		t.Errorf("sent %q", s)
	}
}

func TestReadOnly(t *testing.T) {
	g := newRig(t)
	g.tm.ReadOnly = true
	g.r.Queue(key.EditEvent{Text: "x"}, key.Event{Name: key.NameReturn, State: key.Press})
	g.frame()
	g.tm.Paste("y")
	if s := g.sent(); s != "" {
		t.Errorf("read-only terminal sent %q", s)
	}
}

func TestTypeArabic(t *testing.T) {
	g := newRig(t)
	for _, r := range "سلام" {
		g.r.Queue(key.EditEvent{Text: string(r)})
		g.frame()
	}
	if s := g.sent(); s != "سلام" {
		t.Errorf("sent %q", s)
	}
}

func TestVisualOrder(t *testing.T) {
	g := newRig(t)
	g.print("ab سلام 12 عالم cd", "cd")
	cells := g.tm.rowCells(0)
	spans := rtlSpans(cells)
	if len(spans) != 1 || spans[0] != (span{3, 15}) {
		t.Fatalf("spans %v", spans)
	}
	vis := visualOrder(cells, spans)
	// The first letter is drawn last; the number keeps its order.
	if vis[0] != 0 || vis[3] != 14 || vis[14] != 3 || vis[8] != 8 || vis[9] != 9 {
		t.Errorf("order %v", vis)
	}
	seen := map[int]bool{}
	for _, v := range vis {
		seen[v] = true
	}
	if len(seen) != len(vis) {
		t.Errorf("not a permutation: %v", vis)
	}
	// A date after Arabic keeps its order.
	g.print("\r\nنسخة 2026-12-16", "16")
	cells = g.tm.rowCells(1)
	vis = visualOrder(cells, rtlSpans(cells))
	for i := 5; i < 15; i++ {
		if vis[i] != i-5 {
			t.Errorf("date cell %d is drawn at %d", i, vis[i])
		}
	}
	// Dragging over the rightmost word selects the first one stored.
	g.mouse(pointer.Press, pointer.ButtonPrimary, 0, 14, 0)
	g.mouse(pointer.Move, pointer.ButtonPrimary, 0, 11, 0)
	g.mouse(pointer.Release, 0, 0, 11, 0)
	if s := g.tm.SelectionText(); s != "سلام" {
		t.Errorf("selected %q", s)
	}
	// Columns stay left to right.
	g.print("\r\nملف     صورة", "صورة")
	if s := rtlSpans(g.tm.rowCells(2)); len(s) != 2 {
		t.Errorf("column spans %v", s)
	}
}

func TestFind(t *testing.T) {
	g := newRig(t)
	var b strings.Builder
	for i := range 60 {
		fmt.Fprintf(&b, "line %d\r\n", i)
		if i == 5 || i == 40 {
			b.WriteString("Needle سلام\r\n")
		}
	}
	g.print(b.String()+"end", "end")
	total := 0
	for range 2 {
		if !g.tm.Find("needle", -1) {
			t.Fatal("not found")
		}
		if s := g.tm.SelectionText(); s != "Needle" {
			t.Fatalf("selected %q", s)
		}
		y := g.tm.sel.a.Y
		if top := g.tm.historyLen() - g.tm.scrollOff; y < top || y >= top+g.tm.rows {
			t.Errorf("match on line %d is out of view (top %d)", y, top)
		}
		total += y
	}
	if total != 6+42 {
		t.Errorf("found lines add up to %d", total)
	}
	if !g.tm.Find("needle", -1) || g.tm.sel.a.Y != 42 {
		t.Errorf("did not wrap around: line %d", g.tm.sel.a.Y)
	}
	if !g.tm.Find("needle", 1) || g.tm.sel.a.Y != 6 {
		t.Errorf("did not wrap down: line %d", g.tm.sel.a.Y)
	}
	if !g.tm.Find("سلام", 1) || g.tm.SelectionText() != "سلام" {
		t.Errorf("Arabic match %q", g.tm.SelectionText())
	}
	if g.tm.Find("missing", -1) {
		t.Error("found missing text")
	}
}

func TestClipboardFromProgram(t *testing.T) {
	g := newRig(t)
	g.print("\x1b]52;c;2LPZhNin2YU=\x07ok", "ok")
	if primary != "سلام" {
		t.Errorf("clipboard %q", primary)
	}
	g.print("\x1b]52;c;?\x07done", "done")
	if s := g.sent(); s != "" {
		t.Errorf("a program read the clipboard: %q", s)
	}
}

// TestTouch holds a word with a finger to select it and open the menu, and
// scrolls inside a program that takes the mouse.
func TestTouch(t *testing.T) {
	g := newRig(t)
	menus := 0
	g.tm.OnMenu = func(string) { menus++ }
	g.print("one two three", "three")
	touch := func(k pointer.Kind, x, y int) {
		g.now += 10 * time.Millisecond
		g.r.Queue(pointer.Event{Kind: k, Source: pointer.Touch, Position: g.at(x, y), Time: g.now})
		g.frame()
	}
	touch(pointer.Press, 5, 0)
	time.Sleep(holdTime + 20*time.Millisecond)
	g.frame()
	if s := g.tm.SelectionText(); s != "two" {
		t.Errorf("held word: %q", s)
	}
	touch(pointer.Move, 10, 0)
	touch(pointer.Release, 10, 0)
	if s := g.tm.SelectionText(); s != "two three" || menus != 1 {
		t.Errorf("after dragging: %q, menus opened: %d", s, menus)
	}
	touch(pointer.Press, 1, 2)
	touch(pointer.Release, 1, 2)
	if g.tm.HasSelection() || menus != 1 {
		t.Error("a tap should only clear the selection")
	}
	g.print("\x1b[?1000h\x1b[?1006hready", "ready")
	touch(pointer.Press, 0, 0)
	touch(pointer.Move, 0, 6)
	touch(pointer.Release, 0, 6)
	if s, want := g.sent(), "\x1b[<64;1;7M\x1b[<64;1;7M"; s != want {
		t.Errorf("finger scroll sent %q, want %q", s, want)
	}
}
