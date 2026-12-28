package term

import (
	"encoding/base64"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"gioui.org/f32"
	"gioui.org/io/clipboard"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
)

// Mouse reporting modes a program can turn on (tmux "mouse on", vim, htop).
const (
	mouseClicks = 1 << iota // ?9, ?1000: press and release
	mouseDrag               // ?1002: also motion with a button down
	mouseMove               // ?1003: also motion without a button
	focusReport             // ?1004: focus in and out
	lineEditor              // ?2004: pastes are bracketed; shells ask for it only while a command is typed
)

func modeBit(m ansi.Mode) uint32 {
	switch m {
	case ansi.ModeMouseX10, ansi.ModeMouseNormal:
		return mouseClicks
	case ansi.ModeMouseButtonEvent:
		return mouseDrag
	case ansi.ModeMouseAnyEvent:
		return mouseMove
	case ansi.ModeFocusEvent:
		return focusReport
	case ansi.ModeBracketedPaste:
		return lineEditor
	}
	return 0
}

// setMode runs inside cvt's Write.
func (t *Terminal) setMode(m ansi.Mode, on bool) {
	bit := modeBit(m)
	if bit == lineEditor {
		if on {
			t.promptOn()
		} else {
			t.promptOff()
		}
	}
	for bit != 0 {
		old := t.modes.Load()
		v := old | bit
		if !on {
			v = old &^ bit
		}
		if t.modes.CompareAndSwap(old, v) {
			return
		}
	}
}

// MouseReporting reports that the program in the terminal takes the mouse.
func (t *Terminal) MouseReporting() bool {
	return t.modes.Load()&(mouseClicks|mouseDrag|mouseMove) != 0
}

// selection units: a double click selects words, a triple click lines.
const (
	byChar = iota
	byWord
	byLine
)

const (
	multiClick = 400 * time.Millisecond
	wheelNotch = 3 // lines per wheel step
)

// primary is the text selected last in any terminal, pasted by a middle
// click like the X11 primary selection.
var primary string

func (t *Terminal) colAt(x float32, pad int) int {
	return min(max(int((x-float32(pad))/max(1, t.cellW)), 0), t.cols-1)
}

func (t *Terminal) cellFromPoint(p f32.Point, pad int) cellPos {
	x := t.colAt(p.X, pad)
	y := (int(p.Y) - pad) / max(1, t.cellH)
	y = min(max(y, 0), t.rows-1)
	abs := t.historyLen() - t.scrollOff + y
	// Right-to-left text is drawn in another order than it is stored.
	cells := t.rowCells(abs)
	for i, v := range visualOrder(cells, rtlSpans(cells)) {
		if v == x {
			x = i
			break
		}
	}
	return cellPos{x, abs}
}

// wheelSteps turns a scroll distance into wheel steps. Wheels report at least
// 10 pixels per notch; touchpads report small distances, which add up.
func (t *Terminal) wheelSteps(y float32) int {
	if absf(y) >= 10 {
		t.scrollAcc = 0
		return sign(y) * max(1, int(absf(y))/max(1, wheelNotch*t.cellH))
	}
	t.scrollAcc += y
	n := int(t.scrollAcc / float32(max(1, t.cellH)))
	t.scrollAcc -= float32(n * t.cellH)
	return n
}

func uvButton(b pointer.Buttons) uv.MouseButton {
	switch {
	case b.Contain(pointer.ButtonPrimary):
		return uv.MouseLeft
	case b.Contain(pointer.ButtonTertiary):
		return uv.MouseMiddle
	case b.Contain(pointer.ButtonSecondary):
		return uv.MouseRight
	}
	return uv.MouseNone
}

// reportMouse passes an event to the program if it asked for it. Holding
// Shift keeps the mouse for selecting and for the menu, as in other terminals.
func (t *Terminal) reportMouse(e pointer.Event, pad int) bool {
	modes := t.modes.Load()
	if modes&(mouseClicks|mouseDrag|mouseMove) == 0 || e.Source == pointer.Touch || t.ReadOnly || t.sel.dragging {
		return false
	}
	if t.mouseBtn == uv.MouseNone && e.Modifiers.Contain(key.ModShift) {
		return false
	}
	// Programs see screen columns, not the stored order of Arabic text.
	m := uv.Mouse{
		X:   t.colAt(e.Position.X, pad),
		Y:   min(max((int(e.Position.Y)-pad)/max(1, t.cellH), 0), t.rows-1),
		Mod: uvMods(e.Modifiers),
	}
	at := cellPos{m.X, m.Y}
	switch e.Kind {
	case pointer.Press:
		if t.scrollOff != 0 {
			t.scrollOff = 0
		}
		t.mouseBtn = uvButton(e.Buttons)
		m.Button = t.mouseBtn
		t.mouseAt = at
		t.sel = selection{}
		t.emu.SendMouse(uv.MouseClickEvent(m))
	case pointer.Release, pointer.Cancel:
		if t.mouseBtn == uv.MouseNone {
			return false
		}
		m.Button = t.mouseBtn
		t.mouseBtn = uv.MouseNone
		t.emu.SendMouse(uv.MouseReleaseEvent(m))
	case pointer.Drag, pointer.Move:
		want := uint32(mouseMove)
		if t.mouseBtn != uv.MouseNone {
			want |= mouseDrag
		}
		if modes&want != 0 && at != t.mouseAt {
			m.Button = t.mouseBtn
			t.emu.SendMouse(uv.MouseMotionEvent(m))
		}
		t.mouseAt = at
	case pointer.Scroll:
		n := t.wheelSteps(e.Scroll.Y)
		m.Button = uv.MouseWheelDown
		if n < 0 {
			m.Button, n = uv.MouseWheelUp, -n
		}
		for range min(n, 10) {
			t.emu.SendMouse(uv.MouseWheelEvent(m))
		}
	}
	return true
}

func (t *Terminal) onPointer(gtx layout.Context, e pointer.Event, pad int) {
	if t.onScrollbar(gtx, e, pad) {
		return
	}
	if e.Kind == pointer.Press {
		t.wantFocus = true
		t.wantKeyboard = e.Source == pointer.Touch
	}
	if t.reportMouse(e, pad) {
		t.hover = link{}
		return
	}
	switch e.Kind {
	case pointer.Scroll:
		n := t.wheelSteps(e.Scroll.Y) * wheelNotch
		if !t.emu.IsAltScreen() {
			t.scrollBy(-n)
			return
		}
		t.scrollKeys(-n)
	case pointer.Move:
		t.hover = t.linkAt(t.cellFromPoint(e.Position, pad))
	case pointer.Leave:
		t.hover = link{}
	case pointer.Press:
		t.dragTouch = e.Source == pointer.Touch
		t.lastY = e.Position.Y
		t.hold = touchHold{}
		switch {
		case t.dragTouch:
			t.hold = touchHold{down: true, since: gtx.Now, at: e.Position}
		case e.Buttons.Contain(pointer.ButtonSecondary):
			l := t.linkAt(t.cellFromPoint(e.Position, pad))
			if t.OnMenu != nil {
				t.OnMenu(l.url)
			}
		case e.Buttons.Contain(pointer.ButtonTertiary):
			if primary != "" {
				t.Paste(primary)
			} else {
				t.RequestPaste(gtx)
			}
		case e.Buttons.Contain(pointer.ButtonPrimary):
			t.pressSelect(e, t.cellFromPoint(e.Position, pad))
		}
	case pointer.Drag:
		if t.hold.down && !t.hold.on {
			if d := e.Position.Sub(t.hold.at); max(d.X, -d.X, d.Y, -d.Y) > float32(gtx.Dp(8)) {
				t.hold.down = false // scrolling
			}
		}
		if t.dragTouch && !t.hold.on {
			dy := e.Position.Y - t.lastY
			t.scrollAcc += dy
			lines := int(t.scrollAcc / float32(max(1, t.cellH)))
			if lines != 0 {
				t.scrollAcc -= float32(lines * t.cellH)
				t.scrollTouch(lines, e.Position, pad)
				t.wantKeyboard = false
			}
			t.lastY = e.Position.Y
			return
		}
		if t.sel.dragging {
			// Dragging past the edge scrolls.
			if e.Position.Y < float32(pad) {
				t.scrollBy(1)
			} else if e.Position.Y > float32(pad+t.rows*t.cellH) {
				t.scrollBy(-1)
			}
			t.extendSelection(t.cellFromPoint(e.Position, pad))
		}
	case pointer.Release, pointer.Cancel:
		if t.sel.dragging {
			t.sel.dragging = false
			if t.sel.active {
				primary = t.SelectionText()
			}
		}
		h := t.hold
		t.hold = touchHold{}
		switch {
		case e.Kind == pointer.Cancel:
		case h.on && t.OnMenu != nil:
			t.OnMenu(t.linkAt(t.cellFromPoint(h.at, pad)).url)
		case h.down: // a tap
			t.ClearSelection()
		}
	}
}

// scrollKeys scrolls a full-screen program that doesn't take the mouse (less,
// man) with arrow keys; n > 0 is up.
func (t *Terminal) scrollKeys(n int) {
	code := uv.KeyUp
	if n < 0 {
		code, n = uv.KeyDown, -n
	}
	for range min(n, 30) {
		if !t.ReadOnly {
			t.emu.SendKey(uv.KeyPressEvent{Code: code})
		}
	}
}

// scrollTouch scrolls by n lines under a finger; n > 0 is up, toward older
// output. Programs that take the mouse, like tmux, get the wheel.
func (t *Terminal) scrollTouch(n int, at f32.Point, pad int) {
	switch {
	case t.MouseReporting() && !t.ReadOnly:
		// Programs scroll several lines per notch.
		t.hold.lines += n
		n = t.hold.lines / wheelNotch
		t.hold.lines -= n * wheelNotch
		x := t.colAt(at.X, pad)
		y := min(max((int(at.Y)-pad)/max(1, t.cellH), 0), t.rows-1)
		m := uv.Mouse{X: x, Y: y, Button: uv.MouseWheelUp}
		if n < 0 {
			m.Button, n = uv.MouseWheelDown, -n
		}
		for range min(n, 10) {
			t.emu.SendMouse(uv.MouseWheelEvent(m))
		}
	case t.emu.IsAltScreen():
		t.scrollKeys(n)
	default:
		t.scrollBy(n)
	}
}

// touchHold is a finger resting on the terminal. Holding it selects the word
// under it, dragging on extends the selection, and lifting it opens the menu.
type touchHold struct {
	down, on bool
	since    time.Time
	at       f32.Point
	lines    int // scrolled but not yet sent
}

const holdTime = 450 * time.Millisecond

func (t *Terminal) updateHold(gtx layout.Context, pad int) {
	if !t.hold.down || t.hold.on {
		return
	}
	due := t.hold.since.Add(holdTime)
	if gtx.Now.Before(due) {
		gtx.Execute(op.InvalidateCmd{At: due})
		return
	}
	t.hold.on = true
	t.wantKeyboard = false
	t.sel = selection{active: true, dragging: true, unit: byWord}
	t.sel.from, t.sel.to = t.expand(t.cellFromPoint(t.hold.at, pad), byWord)
	t.sel.a, t.sel.b = t.sel.from, t.sel.to
}

func (t *Terminal) pressSelect(e pointer.Event, p cellPos) {
	if e.Modifiers.Contain(key.ModCtrl) {
		if l := t.linkAt(p); l.url != "" {
			t.act(OpenURL, l.url)
			return
		}
	}
	if e.Modifiers.Contain(key.ModShift) && t.sel.active {
		t.sel.dragging = true
		t.extendSelection(p)
		return
	}
	if e.Time-t.clickTime < multiClick && p == t.clickAt {
		t.clicks = t.clicks%3 + 1
	} else {
		t.clicks = 1
	}
	t.clickTime, t.clickAt = e.Time, p
	t.sel = selection{dragging: true, unit: t.clicks - 1}
	t.sel.from, t.sel.to = t.expand(p, t.sel.unit)
	t.sel.a, t.sel.b = t.sel.from, t.sel.to
	t.sel.active = t.sel.unit != byChar
}

// extendSelection moves the free end of the selection to p.
func (t *Terminal) extendSelection(p cellPos) {
	a, b := t.expand(p, t.sel.unit)
	if before(a, t.sel.from) {
		t.sel.a, t.sel.b = a, t.sel.to
	} else {
		t.sel.a, t.sel.b = t.sel.from, b
	}
	t.sel.active = t.sel.unit != byChar || t.sel.a != t.sel.b
}

func before(a, b cellPos) bool { return a.Y < b.Y || a.Y == b.Y && a.X < b.X }

// expand grows a cell to the word or line around it.
func (t *Terminal) expand(p cellPos, unit int) (a, b cellPos) {
	switch unit {
	case byLine:
		return cellPos{0, p.Y}, cellPos{t.cols - 1, p.Y}
	case byWord:
		cells := t.rowCells(p.Y)
		if !isWord(cellText(cells[p.X])) {
			return p, p
		}
		a, b = p, p
		for a.X > 0 && isWord(cellText(cells[a.X-1])) {
			a.X--
		}
		for b.X < t.cols-1 && isWord(cellText(cells[b.X+1])) {
			b.X++
		}
		return a, b
	}
	return p, p
}

// isWord follows gnome-terminal: letters, digits and the punctuation of paths
// and addresses.
func isWord(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || strings.ContainsRune("-#%&+,./=?@\\_~", r)
}

// SelectAll selects the history and the screen.
func (t *Terminal) SelectAll() {
	t.sel = selection{active: true, b: cellPos{t.cols - 1, t.historyLen() + t.rows - 1}}
	t.sel.from, t.sel.to = t.sel.a, t.sel.b
	primary = t.SelectionText()
}

// HasSelection reports whether any text is selected.
func (t *Terminal) HasSelection() bool { return t.sel.active }

// --- scrollbar ---------------------------------------------------------------

// barGeom returns the scrollbar's thumb, and the length it travels.
func (t *Terminal) barGeom(gtx layout.Context, pad int) (y, h, travel int) {
	hist := t.historyLen()
	track := t.rows * t.cellH
	h = min(track, max(gtx.Dp(24), track*t.rows/max(1, hist+t.rows)))
	travel = track - h
	return pad + travel*(hist-t.scrollOff)/max(1, hist), h, travel
}

// onScrollbar handles the mouse on the scrollbar.
func (t *Terminal) onScrollbar(gtx layout.Context, e pointer.Event, pad int) bool {
	if e.Source == pointer.Touch || t.noBar {
		return false
	}
	hist := t.historyLen()
	over := hist > 0 && int(e.Position.X) >= gtx.Constraints.Max.X-gtx.Dp(barWidth)
	if e.Kind == pointer.Move || e.Kind == pointer.Leave {
		t.barHover = over && e.Kind == pointer.Move
	}
	y, h, travel := t.barGeom(gtx, pad)
	switch e.Kind {
	case pointer.Press:
		if !over || !e.Buttons.Contain(pointer.ButtonPrimary) {
			return false
		}
		t.barDrag = true
		t.barGrab = e.Position.Y - float32(y)
		if t.barGrab < 0 || t.barGrab > float32(h) {
			t.barGrab = float32(h) / 2 // a click on the track jumps there
		}
	case pointer.Drag:
	case pointer.Release, pointer.Cancel:
		was := t.barDrag
		t.barDrag = false
		return was
	default:
		return false
	}
	if !t.barDrag {
		return false
	}
	pos := (e.Position.Y - t.barGrab - float32(pad)) / float32(max(1, travel))
	t.scrollOff = 0
	t.scrollBy(hist - int(min(max(pos, 0), 1)*float32(hist)+0.5))
	return true
}

// --- clipboard from programs ---------------------------------------------------

// setClipboard handles OSC 52, which tmux, vim and others use to copy text.
// Reading the clipboard ("?") is not supported, so a server can't see it. It
// runs inside cvt's Write; the next frame passes the text on.
func (t *Terminal) setClipboard(data []byte) bool {
	p := strings.SplitN(string(data), ";", 3)
	if len(p) != 3 || p[2] == "?" {
		return true
	}
	b, err := base64.StdEncoding.DecodeString(p[2])
	if err != nil || len(b) == 0 || !utf8.Valid(b) {
		return true
	}
	t.mu.Lock()
	t.clip = string(b)
	t.mu.Unlock()
	return true
}

func (t *Terminal) flushClipboard(gtx layout.Context) {
	t.mu.Lock()
	s := t.clip
	t.clip = ""
	t.mu.Unlock()
	if s != "" && t.focused {
		primary = s
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(s))})
	}
}
