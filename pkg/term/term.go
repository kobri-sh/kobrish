// Package term is a Gio terminal widget backed by the charm.land/cvt xterm
// emulator. It draws the cell grid, maps keyboard/IME input to escape
// sequences, and supports scrollback, mouse selection and clipboard.
package term

import (
	"bytes"
	"image"
	"image/color"
	"io"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
)

// Colors is the terminal palette.
type Colors struct {
	Bg, Fg, Cursor, Selection color.NRGBA
	// SelectionFg is the colour of selected text; transparent keeps each
	// character's own colour.
	SelectionFg color.NRGBA
	ANSI        [16]color.NRGBA
}

// Shell is the remote side of the terminal.
type Shell interface {
	Resize(cols, rows int) error
	Close() error
}

// Terminal is one interactive terminal tab.
type Terminal struct {
	emu    *cvt.SafeEmulator
	alts   *altScreens // nil if cvt's internals changed (see altscreen.go)
	shell  Shell
	notify func()

	loops sync.WaitGroup // the shell's readLoop and inputLoop

	mu       sync.Mutex // also guards shell and notify, which Reattach changes
	title    string
	cwd      string
	altOn    bool
	clip     string // copied by the program (OSC 52), for the next frame
	slack    int    // see mainScreen.slack
	wantSize [2]int // newest size to tell the server (resize.go)
	telling  bool
	closed   atomic.Bool
	track    cmdTrack    // the running command (command.go), guarded by mu
	unread   atomic.Bool // a prompt came and nothing was typed yet
	prompts  atomic.Int64
	modes    atomic.Uint32 // mouse and focus reporting (mouse.go)
	exitErr  error
	lastPost atomic.Int64
	lastUse  atomic.Int64 // rest.go
	resting  atomic.Bool

	cols, rows   int
	cellW        float32 // a column's width; columns start at colX
	cellH        int
	metricsKey   metricsKey
	scrollOff    int     // lines scrolled into history
	scrollAcc    float32 // fractional wheel/drag accumulation
	focused      bool
	wantFocus    bool
	wantKeyboard bool
	sel          selection
	dragTouch    bool
	hold         touchHold
	lastY        float32

	rowBuf    []*uv.Cell
	rowData   []uv.Cell
	hover     link // web address under the mouse
	clickTime time.Duration
	clickAt   cellPos
	clicks    int
	mouseBtn  uv.MouseButton // held while the program gets the mouse
	mouseAt   cellPos
	barDrag   bool
	barHover  bool
	noBar     bool // Style.NoBar
	barGrab   float32
	blinkAt   time.Time // start of the cursor's blink cycle

	// ReadOnly keeps input from reaching the program.
	ReadOnly bool
	// OnMenu opens the context menu; url is the link under the mouse, if any.
	OnMenu func(url string)
	// OnAction runs a shortcut that concerns the whole app. It returns false
	// for one that doesn't apply, which then goes to the program.
	OnAction func(a Action, arg string) bool
	// OnPaste is asked before text that may run several commands is pasted.
	// It returns true to take over, and calls send if the user agrees.
	OnPaste func(text string, send func()) bool

	// Latches are one-shot modifiers set by the on-screen key row.
	CtrlLatch, AltLatch bool
}

type metricsKey struct {
	size unit.Sp
	ppdp float32
}

type cellPos struct{ X, Y int } // Y is absolute: history lines then screen

type selection struct {
	active, dragging bool
	a, b             cellPos
	unit             int     // byChar, byWord or byLine
	from, to         cellPos // what the first click selected; it stays selected
}

// Action is a shortcut handled outside the terminal.
type Action int

const (
	NewTab Action = iota
	CloseTab
	NextTab
	PrevTab
	GoToTab // arg: "1" to "9"
	FindText
	FindNext
	FindPrev
	ZoomIn
	ZoomOut
	ZoomReset
	FullScreen
	SplitRight
	SplitDown
	ZoomPart
	GoToPart // arg: the name of an arrow key
	OpenURL  // arg: the address
)

func (t *Terminal) act(a Action, arg string) bool { return t.OnAction != nil && t.OnAction(a, arg) }

// New starts a terminal reading stdout and writing input to stdin. notify is
// called (throttled) when the screen changes.
func New(stdout io.Reader, stdin io.Writer, sh Shell, notify func(), scrollback int) *Terminal {
	t := &Terminal{emu: cvt.NewSafeEmulator(80, 24), shell: sh, notify: notify, cols: 80, rows: 24}
	shrinkParser(t.emu.Emulator, smallParserData)
	alts, lazyAlt := findAltScreens(t.emu)
	if lazyAlt {
		alts.drop()
		t.alts = &alts
	}
	if scrollback > 0 {
		t.emu.SetScrollbackSize(scrollback)
	}
	t.emu.SetCallbacks(cvt.Callbacks{
		Title: func(s string) {
			t.mu.Lock()
			t.title = s
			t.mu.Unlock()
		},
		WorkingDirectory: func(s string) {
			t.mu.Lock()
			t.cwd = parseOSC7(s)
			t.mu.Unlock()
		},
		EnableMode:  func(m ansi.Mode) { t.setMode(m, true) },
		DisableMode: func(m ansi.Mode) { t.setMode(m, false) },
		AltScreen: func(on bool) {
			// Runs inside cvt's Write, with the emulator locked.
			if lazyAlt {
				if on {
					alts.grow()
				} else {
					alts.drop()
				}
			}
			t.mu.Lock()
			t.altOn = on
			t.mu.Unlock()
		},
	})
	t.emu.Emulator.RegisterOscHandler(52, t.setClipboard)
	t.used()
	t.start(stdout, stdin)
	return t
}

func (t *Terminal) start(stdout io.Reader, stdin io.Writer) {
	t.loops.Add(2)
	go func() { defer t.loops.Done(); t.readLoop(stdout) }()
	go func() { defer t.loops.Done(); t.inputLoop(stdin) }()
}

// Finish closes the shell and waits until nothing of it is left to read. It can
// block for a moment: not for the frame goroutine.
func (t *Terminal) Finish() {
	t.Close()
	t.loops.Wait()
}

// modesOff undoes what the program that was cut off may have changed: half a
// sequence (CAN), mouse and focus reports, bracketed paste, a hidden cursor,
// wrapping, margins (which move the cursor), colours, character sets, keypad.
const modesOff = "\x18\x1b[?9;1000;1002;1003;1004;1005;1006;1015;1016;2004;2026;2048;1;5;6l\x1b[?7;25h\x1b[4;20l" +
	"\x1b7\x1b[r\x1b8\x1b[0m\x1b(B\x1b)B\x0f\x1b>\x1b[0 q"

// Reattach goes on with a new shell after the old one was cut off: the output
// and history stay, and note says on a line of its own that a new shell starts.
// Call it on the frame goroutine, after Finish.
func (t *Terminal) Reattach(stdout io.Reader, stdin io.Writer, sh Shell, notify func(), note string) {
	t.emu.Reopen()
	if t.emu.IsAltScreen() {
		t.emu.WriteString("\x18\x1b[?47;1047;1049l") // vim is gone: back to what was under it
	}
	t.emu.WriteString(modesOff)
	t.modes.Store(0)
	if t.emu.CursorPosition().X > 0 {
		t.emu.WriteString("\r\n")
	}
	t.emu.WriteString("\x1b[2m" + note + "\x1b[0m\r\n")
	t.mu.Lock()
	t.shell, t.notify = sh, notify
	t.title, t.exitErr = "", nil
	t.track = cmdTrack{}
	t.unread.Store(false)
	t.mu.Unlock()
	t.mouseBtn = 0
	t.closed.Store(false)
	t.used()
	t.start(stdout, stdin)
	t.tellSize(t.cols, t.rows) // it may have changed while the shell was opening
}

// parserDataSize caps OSC/DCS payloads (titles, OSC 7 folders, OSC 8
// links). cvt allocates 4 MiB per terminal for them up front, which made a
// terminal cost ~4.6 MiB; 100 open shells came to 470 MiB.
//
// Nearly all of them are short, so a terminal starts with smallParserData and
// gets the rest when a long one arrives (longString).
const (
	parserDataSize  = 64 << 10
	smallParserData = 1 << 10
)

// longString reports whether p may hold an OSC, DCS or similar string longer
// than smallParserData: one that long, or one that goes on after p.
func longString(p []byte) bool {
	for {
		i := bytes.IndexByte(p, 0x1b)
		if i < 0 {
			return false
		}
		if i+1 == len(p) {
			return true
		}
		kind := p[i+1]
		p = p[i+1:]
		if !bytes.ContainsRune([]byte("]PX^_"), rune(kind)) {
			continue
		}
		end := bytes.IndexAny(p[:min(len(p), smallParserData)], "\a\x1b")
		if end < 0 {
			return true
		}
		p = p[end:]
	}
}

// shrinkParser replaces cvt's 4 MiB parser buffer with one of size bytes. cvt does not export the
// parser, so this reaches the field by name; it reports false (and changes
// nothing) if a cvt update renamed it, which TestParserShrunk catches.
func shrinkParser(e *cvt.Emulator, size int) bool {
	f := reflect.ValueOf(e).Elem().FieldByName("parser")
	if !f.IsValid() || f.Type() != reflect.TypeFor[*ansi.Parser]() || f.IsNil() {
		return false
	}
	(*ansi.Parser)(f.UnsafePointer()).SetDataSize(size)
	return true
}

// resizeEmu resizes the emulator without losing output, keeping the alternate screen at 1×1 while
// it isn't in use (cvt resizes both screens).
func (t *Terminal) resizeEmu(cols, rows int) {
	if t.alts == nil {
		t.emu.Resize(cols, rows)
		return
	}
	t.alts.mu.Lock()
	defer t.alts.mu.Unlock()
	t.emu.Emulator.Unpack()
	resize := func() { t.emu.Emulator.Resize(cols, rows) }
	if m, ok := findMainScreen(t.alts.main); ok {
		var pending *bool
		if !t.emu.Emulator.IsAltScreen() {
			pending = field[bool](reflect.ValueOf(t.emu.Emulator).Elem(), "atPhantom")
		}
		m.slack = &t.slack
		m.editing = pending != nil && t.modes.Load()&lineEditor != 0
		m.resize(cols, rows, pending, resize)
	} else {
		resize()
	}
	if !t.emu.Emulator.IsAltScreen() {
		t.alts.drop()
	}
}

// parseOSC7 turns "file://host/path" into "/path".
func parseOSC7(s string) string {
	if rest, ok := strings.CutPrefix(s, "file://"); ok {
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			return rest[i:]
		}
	}
	return s
}

func (t *Terminal) readLoop(r io.Reader) {
	// Most shells are quiet most of the time: a small buffer that grows while
	// output streams.
	buf := make([]byte, 2<<10)
	small := true // the parser's buffer
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if small && longString(buf[:n]) {
				small = false
				shrinkParser(t.emu.Emulator, parserDataSize)
			}
			if bytes.Contains(buf[:n], []byte("\x1bc")) {
				t.modes.Store(0) // a full reset clears modes without a callback
			}
			t.emu.Write(buf[:n])
			t.used()
			t.post()
			if n == len(buf) && n < 32<<10 {
				buf = make([]byte, 4*n)
			}
		}
		if err != nil {
			if err != io.EOF {
				t.mu.Lock()
				t.exitErr = err
				t.mu.Unlock()
			}
			t.closed.Store(true)
			t.emu.Close()
			t.notifyNow()
			return
		}
	}
}

// post throttles redraws to ~60/s while output streams.
func (t *Terminal) post() {
	now := time.Now().UnixNano()
	last := t.lastPost.Load()
	if now-last < int64(16*time.Millisecond) {
		// Make sure the final chunk is drawn.
		time.AfterFunc(20*time.Millisecond, func() {
			if t.lastPost.Load() == last {
				t.notifyNow()
			}
		})
		return
	}
	t.notifyNow()
}

func (t *Terminal) notifyNow() {
	t.lastPost.Store(time.Now().UnixNano())
	t.mu.Lock()
	notify := t.notify
	t.mu.Unlock()
	if notify != nil {
		notify()
	}
}

func (t *Terminal) inputLoop(stdin io.Writer) {
	buf := make([]byte, 256) // keys are short; a paste gets a larger one
	for {
		n, err := t.emu.Read(buf)
		if n > 0 {
			if _, werr := stdin.Write(buf[:n]); werr != nil {
				return
			}
			if n == len(buf) && n < 16<<10 {
				buf = make([]byte, 4*n)
			}
		}
		if err != nil {
			return
		}
	}
}

// Title is the window title set by the remote program (may be empty).
func (t *Terminal) Title() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.title
}

// Cwd is the remote working directory if the shell reports it (OSC 7).
func (t *Terminal) Cwd() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cwd
}

// Alive reports whether the remote shell is still running.
func (t *Terminal) Alive() bool { return !t.closed.Load() }

// Close ends the shell.
func (t *Terminal) Close() {
	t.mu.Lock()
	sh := t.shell
	t.mu.Unlock()
	if sh != nil {
		sh.Close()
	}
}

// Size returns the grid size.
func (t *Terminal) Size() (cols, rows int) { return t.cols, t.rows }

// SendText types text, applying latched modifiers to a single character.
func (t *Terminal) SendText(s string) {
	if s == "" || t.ReadOnly {
		return
	}
	if (t.CtrlLatch || t.AltLatch) && utf8.RuneCountInString(s) == 1 {
		r, _ := utf8.DecodeRuneInString(s)
		var mod uv.KeyMod
		if t.CtrlLatch {
			mod |= uv.ModCtrl
			if r >= 'A' && r <= 'Z' {
				r += 'a' - 'A'
			}
		}
		if t.AltLatch {
			mod |= uv.ModAlt
		}
		t.CtrlLatch, t.AltLatch = false, false
		t.notePrompt()
		k := uv.KeyPressEvent{Code: r, Mod: mod}
		if mod&uv.ModCtrl == 0 {
			k.Text = string(r)
		}
		t.emu.SendKey(k)
		t.followOutput()
		return
	}
	t.CtrlLatch, t.AltLatch = false, false
	// Newlines typed from soft keyboards should act as Enter.
	s = strings.ReplaceAll(s, "\n", "\r")
	t.notePrompt()
	t.emu.SendText(s)
	t.followOutput()
}

// SendKey sends a special key (uv.KeyUp, uv.KeyTab, ...) with modifiers;
// latched modifiers are added and cleared.
func (t *Terminal) SendKey(code rune, mod uv.KeyMod) {
	if t.ReadOnly {
		return
	}
	if t.CtrlLatch {
		mod |= uv.ModCtrl
	}
	if t.AltLatch {
		mod |= uv.ModAlt
	}
	t.CtrlLatch, t.AltLatch = false, false
	t.notePrompt()
	t.emu.SendKey(uv.KeyPressEvent{Code: code, Mod: mod})
	t.followOutput()
}

// Paste sends text using bracketed paste when the program enabled it.
func (t *Terminal) Paste(s string) {
	if t.ReadOnly || s == "" {
		return
	}
	t.askPaste(s, func() {
		t.notePrompt()
		t.emu.Paste(s)
		t.followOutput()
	})
}

// askPaste sends text that holds more than one line only after OnPaste. One
// line that ends in a newline counts too when the program doesn't mark pastes:
// it would run at once.
func (t *Terminal) askPaste(s string, send func()) {
	body := strings.TrimRight(s, "\r\n")
	runs := strings.ContainsAny(body, "\r\n") || len(body) < len(s) && t.modes.Load()&lineEditor == 0
	if runs && t.OnPaste != nil && t.OnPaste(s, send) {
		return
	}
	send()
}

func (t *Terminal) followOutput() {
	t.scrollOff = 0
	t.sel = selection{}
	t.blinkAt = time.Now()
}

// RequestFocus focuses the terminal on the next frame and optionally shows
// the soft keyboard.
func (t *Terminal) RequestFocus(showKeyboard bool) {
	t.wantFocus = true
	t.wantKeyboard = showKeyboard
}

// Focused reports keyboard focus.
func (t *Terminal) Focused() bool { return t.focused }

// ScreenText returns the visible screen as text.
func (t *Terminal) ScreenText() string {
	var b strings.Builder
	for y := 0; y < t.rows; y++ {
		b.WriteString(strings.TrimRight(t.lineText(t.historyLen()+y-t.scrollOff, 0, t.cols), " "))
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// SelectionText returns the selected text (empty if none).
func (t *Terminal) SelectionText() string {
	if !t.sel.active {
		return ""
	}
	a, b := orderSel(t.sel.a, t.sel.b)
	var out strings.Builder
	for y := a.Y; y <= b.Y; y++ {
		x0, x1 := 0, t.cols
		if y == a.Y {
			x0 = a.X
		}
		if y == b.Y {
			x1 = b.X + 1
		}
		if c := t.cellAt(t.cols-1, y); c != nil && y != b.Y {
			if wrapped, pad := cvt.CellWrapped(c); wrapped { // one long line
				if pad {
					x1--
				}
				out.WriteString(t.lineText(y, x0, x1))
				continue
			}
		}
		out.WriteString(strings.TrimRight(t.lineText(y, x0, x1), " "))
		if y != b.Y {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func orderSel(a, b cellPos) (cellPos, cellPos) {
	if b.Y < a.Y || (b.Y == a.Y && b.X < a.X) {
		return b, a
	}
	return a, b
}

func (t *Terminal) historyLen() int {
	if t.emu.IsAltScreen() {
		return 0
	}
	return t.emu.ScrollbackLen()
}

// cellAt returns the cell at absolute line y (history first).
func (t *Terminal) cellAt(x, y int) *uv.Cell {
	h := t.historyLen()
	if y < h {
		return t.emu.ScrollbackCellAt(x, y)
	}
	return t.emu.CellAt(x, y-h)
}

func (t *Terminal) lineText(y, x0, x1 int) string {
	var b strings.Builder
	for x := x0; x < x1; x++ {
		c := t.cellAt(x, y)
		switch {
		case c == nil || c.Content == "":
			if c != nil && c.Width == 0 {
				continue // trailing half of a wide char
			}
			b.WriteByte(' ')
		default:
			b.WriteString(c.Content)
		}
	}
	return b.String()
}

// --- layout -----------------------------------------------------------------

// Style configures rendering.
type Style struct {
	Shaper   *text.Shaper
	Face     font.Typeface
	TextSize unit.Sp
	Colors   Colors
	Padding  unit.Dp
	NoBar    bool // no scroll bar
}

func (t *Terminal) measure(gtx layout.Context, st Style) {
	k := metricsKey{st.TextSize, gtx.Metric.PxPerDp}
	if k == t.metricsKey && t.cellW > 0 {
		return
	}
	t.metricsKey = k
	m := op.Record(gtx.Ops)
	g := gtx
	g.Constraints = layout.Constraints{Max: image.Pt(1<<20, 1<<20)}
	const probe = "MMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMM"
	dims := widget.Label{MaxLines: 1}.Layout(g, st.Shaper, font.Font{Typeface: st.Face}, st.TextSize, probe, op.CallOp{})
	m.Stop()
	t.cellW = max(1, float32(dims.Size.X)/float32(len(probe)))
	t.cellH = max(1, dims.Size.Y)
}

// colX is where column x starts. Letters are rarely a whole number of pixels
// wide, so columns are placed one by one instead of at multiples of a rounded
// width, which let long lines drift away from the cursor and the selection.
func (t *Terminal) colX(x int) int { return int(float32(x)*t.cellW + 0.5) }

// Layout draws the terminal filling the constraints and handles input.
func (t *Terminal) Layout(gtx layout.Context, st Style) layout.Dimensions {
	gtx.Locale = system.Locale{Language: "en", Direction: system.LTR}
	size := gtx.Constraints.Max
	pad := gtx.Dp(st.Padding)
	t.measure(gtx, st)
	t.used()

	cols := max(10, int(float32(size.X-2*pad)/t.cellW))
	rows := max(3, (size.Y-2*pad)/t.cellH)
	if cols != t.cols || rows != t.rows {
		t.cols, t.rows = cols, rows
		t.resizeEmu(cols, rows)
		if t.shell != nil {
			t.tellSize(cols, rows)
		}
		t.scrollOff = 0
		t.sel = selection{}
	}

	t.handleInput(gtx, pad)
	t.flushClipboard(gtx)

	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	paint.ColorOp{Color: st.Colors.Bg}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)

	// Input area.
	event.Op(gtx.Ops, t)
	key.InputHintOp{Tag: t, Hint: key.HintPassword}.Add(gtx.Ops)
	switch {
	case t.hover.url != "":
		pointer.CursorPointer.Add(gtx.Ops)
	case t.MouseReporting() || t.barHover || t.barDrag:
		pointer.CursorDefault.Add(gtx.Ops)
	default:
		pointer.CursorText.Add(gtx.Ops)
	}

	t.draw(gtx, st, pad)
	return layout.Dimensions{Size: size}
}

func (t *Terminal) draw(gtx layout.Context, st Style, pad int) {
	hist := t.historyLen()
	if t.scrollOff > hist {
		t.scrollOff = hist
	}
	top := hist - t.scrollOff
	selA, selB := orderSel(t.sel.a, t.sel.b)
	cur := t.emu.CursorPosition()
	showCursor := t.scrollOff == 0 && !t.emu.CursorHidden() && !t.closed.Load()

	lbl := widget.Label{MaxLines: 1}
	g := gtx
	g.Constraints = layout.Constraints{Max: image.Pt(1<<20, t.cellH)}

	var run strings.Builder
	for row := 0; row < t.rows; row++ {
		y := top + row
		py := pad + row*t.cellH
		cells := t.rowCells(y)
		spans := rtlSpans(cells)
		sel := func(x int) bool { return t.sel.active && inRange(cellPos{x, y}, selA, selB) }
		x := 0
		for x < t.cols {
			if len(spans) > 0 && x == spans[0].s {
				t.drawRTLSpan(gtx, st, cells, spans[0], visualOrder(cells, spans), py, sel)
				x = spans[0].e
				spans = spans[1:]
				continue
			}
			c := cells[x]
			fg, bg, attrs := t.cellColors(c, st.Colors)
			inSel := sel(x)
			// Extend the run while style matches and glyphs are plain ASCII.
			start := x
			run.Reset()
			content := cellText(c)
			run.WriteString(content)
			x += cellWidth(c)
			ascii := isASCII(content)
			for ascii && x < t.cols {
				n := cells[x]
				nf, nb, na := t.cellColors(n, st.Colors)
				nc := cellText(n)
				if nf != fg || nb != bg || na != attrs || sel(x) != inSel || !isASCII(nc) || cellWidth(n) != 1 || !sameUnderline(c, n) {
					break
				}
				run.WriteString(nc)
				x++
			}
			px := pad + t.colX(start)
			width := t.colX(x) - t.colX(start)
			if inSel {
				fg, bg = st.Colors.selected(fg)
			}
			if bg != st.Colors.Bg {
				fillRect(gtx.Ops, image.Rect(px, py, px+width, py+t.cellH), bg)
			}
			s := run.String()
			if strings.TrimSpace(s) != "" && attrs&uv.AttrConceal == 0 {
				f, col := cellFont(st.Face, attrs), faint(fg, attrs)
				off := op.Offset(image.Pt(px, py)).Push(gtx.Ops)
				gc := g
				if !ascii {
					// One non-ASCII cell: keep the glyph inside it.
					gc.Constraints = layout.Constraints{Max: image.Pt(width+2*t.colX(1), t.cellH)}
				}
				lbl.Layout(gc, st.Shaper, f, st.TextSize, s, colorMat(gtx.Ops, col))
				off.Pop()
			}
			t.drawLines(gtx, c, attrs, fg, px, py, width)
		}
		if h := t.hover; h.url != "" && h.y == y {
			w := max(1, t.cellH/14)
			fillRect(gtx.Ops, image.Rect(pad+t.colX(h.x0), py+t.cellH-w-1, pad+t.colX(h.x1), py+t.cellH-1), st.Colors.Fg)
		}
	}

	if showCursor && cur.X >= 0 && cur.Y >= 0 && cur.X < t.cols && cur.Y < t.rows {
		t.drawCursor(gtx, st, pad, cur.X, cur.Y)
	}

	if t.noBar = st.NoBar; hist > 0 && !t.noBar {
		y, h, _ := t.barGeom(gtx, pad)
		w, a := gtx.Dp(4), uint8(0x48)
		if t.barHover || t.barDrag {
			w, a = gtx.Dp(8), 0x80
		}
		right := gtx.Constraints.Max.X - gtx.Dp(1)
		fillRect(gtx.Ops, image.Rect(right-w, y, right, y+h), withAlpha(st.Colors.Fg, a))
	}
}

// barWidth is the mouse area of the scrollbar.
const barWidth = 11

// selected returns the colours of selected text.
func (c Colors) selected(fg color.NRGBA) (color.NRGBA, color.NRGBA) {
	if c.SelectionFg.A != 0 {
		fg = c.SelectionFg
	}
	return fg, c.Selection
}

func cellFont(face font.Typeface, attrs uint8) font.Font {
	f := font.Font{Typeface: face}
	if attrs&uv.AttrBold != 0 {
		f.Weight = font.Bold
	}
	if attrs&uv.AttrItalic != 0 {
		f.Style = font.Italic
	}
	return f
}

func faint(c color.NRGBA, attrs uint8) color.NRGBA {
	if attrs&uv.AttrFaint != 0 {
		c.A /= 2
	}
	return c
}

func sameUnderline(a, b *uv.Cell) bool {
	return (a != nil && a.Style.Underline != 0) == (b != nil && b.Style.Underline != 0)
}

// drawLines draws the underline and strikethrough of cells that share c's style.
func (t *Terminal) drawLines(gtx layout.Context, c *uv.Cell, attrs uint8, fg color.NRGBA, px, py, width int) {
	if attrs&uv.AttrStrikethrough != 0 {
		fillRect(gtx.Ops, image.Rect(px, py+t.cellH/2, px+width, py+t.cellH/2+max(1, t.cellH/16)), fg)
	}
	if c != nil && c.Style.Underline != 0 {
		w := max(1, t.cellH/14)
		fillRect(gtx.Ops, image.Rect(px, py+t.cellH-w-1, px+width, py+t.cellH-1), fg)
	}
}

// drawRTLSpan draws a right-to-left phrase, one piece per style. Selected
// cells are drawn over it in the selection's colours.
func (t *Terminal) drawRTLSpan(gtx layout.Context, st Style, cells []*uv.Cell, r span, vis []int, py int, sel func(int) bool) {
	pad := gtx.Dp(st.Padding)
	for a := r.s; a < r.e; {
		c := cells[a]
		fg, bg, attrs := t.cellColors(c, st.Colors)
		b, end := a+1, r.e
		num := isDigit(cellText(c)) // numbers are drawn on their own
		if num {
			end = numberEnd(cells, a, r.e)
		}
		for b < end {
			if !num && isDigit(cellText(cells[b])) {
				break
			}
			nf, nb, na := t.cellColors(cells[b], st.Colors)
			// A space takes the colour of the text around it, so it doesn't split a phrase.
			if cellText(cells[b]) == " " && nb == bg && b+1 < r.e {
				nf, na = fg, attrs
			}
			if nf != fg || nb != bg || na != attrs {
				break
			}
			b++
		}
		var str strings.Builder
		for i := a; i < b; i++ {
			str.WriteString(cellText(cells[i]))
		}
		// The phrase is mirrored as a whole: its first piece is drawn last.
		left := r.s + r.e - b
		if num {
			left = vis[a]
		}
		px := pad + t.colX(left)
		width := pad + t.colX(left+b-a) - px
		if bg != st.Colors.Bg {
			fillRect(gtx.Ops, image.Rect(px, py, px+width, py+t.cellH), bg)
		}
		draw := func(col color.NRGBA) {
			if attrs&uv.AttrConceal != 0 {
				return
			}
			defer op.Offset(image.Pt(px, py)).Push(gtx.Ops).Pop()
			t.drawRTL(gtx, st, cellFont(st.Face, attrs), str.String(), width, faint(col, attrs))
		}
		draw(fg)
		t.drawLines(gtx, c, attrs, fg, px, py, width)
		for i := a; i < b; i++ {
			if !sel(i) {
				continue
			}
			x, x1 := pad+t.colX(vis[i]), pad+t.colX(vis[i]+1)
			sf, sb := st.Colors.selected(fg)
			area := clip.Rect(image.Rect(x, py, x1, py+t.cellH)).Push(gtx.Ops)
			paint.Fill(gtx.Ops, st.Colors.Bg)
			paint.Fill(gtx.Ops, sb)
			draw(sf)
			area.Pop()
		}
		a = b
	}
}

// The cursor blinks like gnome-terminal's, and rests after blinkFor without
// typing so an idle terminal doesn't keep drawing frames.
const (
	blinkHalf = 600 * time.Millisecond
	blinkFor  = 10 * time.Second
)

func (t *Terminal) drawCursor(gtx layout.Context, st Style, pad, x, y int) {
	cells := t.rowCells(t.historyLen() + y)
	vx, rtl := x, false
	spans := rtlSpans(cells)
	if vis := visualOrder(cells, spans); vis != nil {
		vx = vis[x]
		for _, r := range spans {
			rtl = rtl || x >= r.s && x < r.e
		}
	}
	r := image.Rect(pad+t.colX(vx), pad+y*t.cellH, pad+t.colX(vx+1), pad+(y+1)*t.cellH)
	col := st.Colors.Cursor
	if !t.focused {
		strokeRect(gtx.Ops, r, max(1, gtx.Dp(1)), col)
		return
	}
	shape, blink := t.emu.CursorStyle()
	if blink {
		if since := gtx.Now.Sub(t.blinkAt); since < blinkFor {
			half := max(0, since) / blinkHalf
			gtx.Execute(op.InvalidateCmd{At: t.blinkAt.Add((half + 1) * blinkHalf)})
			if half%2 == 1 {
				return
			}
		}
	}
	switch shape {
	case cvt.CursorUnderline:
		fillRect(gtx.Ops, image.Rect(r.Min.X, r.Max.Y-max(2, t.cellH/8), r.Max.X, r.Max.Y), col)
		return
	case cvt.CursorBar:
		fillRect(gtx.Ops, image.Rect(r.Min.X, r.Min.Y, r.Min.X+max(2, gtx.Dp(2)), r.Max.Y), col)
		return
	}
	if rtl {
		// The letter under the cursor is part of a joined word: show it through the block.
		strokeRect(gtx.Ops, r, max(1, gtx.Dp(1)), col)
		col.A = 0x70
		fillRect(gtx.Ops, r, col)
		return
	}
	fillRect(gtx.Ops, r, col)
	if s := cellText(cells[x]); strings.TrimSpace(s) != "" {
		defer op.Offset(r.Min).Push(gtx.Ops).Pop()
		g := gtx
		g.Constraints = layout.Constraints{Max: image.Pt(1<<20, t.cellH)}
		_, _, attrs := t.cellColors(cells[x], st.Colors)
		widget.Label{MaxLines: 1}.Layout(g, st.Shaper, cellFont(st.Face, attrs), st.TextSize, s, colorMat(gtx.Ops, st.Colors.Bg))
	}
}

func inRange(p, a, b cellPos) bool {
	if p.Y < a.Y || p.Y > b.Y {
		return false
	}
	if p.Y == a.Y && p.X < a.X {
		return false
	}
	if p.Y == b.Y && p.X > b.X {
		return false
	}
	return true
}

func cellText(c *uv.Cell) string {
	if c == nil || c.Content == "" {
		return " "
	}
	return c.Content
}

func cellWidth(c *uv.Cell) int {
	if c == nil || c.Width < 1 {
		return 1
	}
	return c.Width
}

// isRTL reports whether a cell holds a right-to-left letter.
func isRTL(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.In(r, unicode.Arabic, unicode.Hebrew, unicode.Syriac, unicode.Thaana, unicode.Nko)
}

// isMark reports whether a cell holds only a combining mark (Arabic vowel signs).
func isMark(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.Is(unicode.Mn, r)
}

// rtlGrow is how much drawRTL may enlarge a right-to-left run to fill its cells.
const rtlGrow = 1.2

// drawRTL shapes a right-to-left run as one line and fits it into the width of its cells,
// squeezing it horizontally when the joined text is wider. It's drawn at the current offset.
func (t *Terminal) drawRTL(gtx layout.Context, st Style, f font.Font, s string, width int, col color.NRGBA) {
	// The phrase is a right-to-left paragraph of its own, so a number at either end of it
	// lands on the side visualOrder puts it. Without a minimum width the line starts at x=0.
	g := gtx
	g.Locale = system.Locale{Language: "ar", Direction: system.RTL}
	g.Constraints = layout.Constraints{Max: image.Pt(1<<16, t.cellH)}
	m := op.Record(gtx.Ops)
	dims := widget.Label{MaxLines: 1}.Layout(g, st.Shaper, f, st.TextSize, s, colorMat(gtx.Ops, col))
	call := m.Stop()
	w := dims.Size.X
	if w <= 0 {
		return
	}
	// Joined Arabic is usually narrower than the cells it takes, and looks small beside
	// Latin at the same size: enlarge it a little (up to rtlGrow) and centre it in its cells.
	// Text wider than its cells is squeezed horizontally instead.
	fit := float32(width) / float32(w)
	sx, sy := fit, float32(1)
	if fit > 1 {
		sx = min(fit, rtlGrow)
		sy = sx
	}
	dx := (float32(width) - float32(w)*sx) / 2
	dy := float32(t.cellH) * (1 - sy) / 2
	tr := f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(sx, sy)).Offset(f32.Pt(dx, dy))
	defer op.Affine(tr).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func (t *Terminal) cellColors(c *uv.Cell, pal Colors) (fg, bg color.NRGBA, attrs uint8) {
	fg, bg = pal.Fg, pal.Bg
	if c == nil {
		return
	}
	attrs = c.Style.Attrs
	fg = resolve(c.Style.Fg, pal.Fg, pal)
	bg = resolve(c.Style.Bg, pal.Bg, pal)
	if attrs&uv.AttrBold != 0 {
		if b, ok := c.Style.Fg.(ansi.BasicColor); ok && b < 8 {
			fg = pal.ANSI[b+8]
		}
	}
	if attrs&uv.AttrReverse != 0 {
		fg, bg = bg, fg
	}
	return
}

func resolve(c color.Color, def color.NRGBA, pal Colors) color.NRGBA {
	switch v := c.(type) {
	case nil:
		return def
	case ansi.BasicColor:
		return pal.ANSI[v&15]
	case ansi.IndexedColor:
		if v < 16 {
			return pal.ANSI[v]
		}
		return xterm256(uint8(v))
	default:
		r, g, b, a := c.RGBA()
		if a == 0 {
			return def
		}
		return color.NRGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 0xff}
	}
}

func xterm256(i uint8) color.NRGBA {
	if i >= 232 {
		v := 8 + (i-232)*10
		return color.NRGBA{v, v, v, 0xff}
	}
	i -= 16
	steps := [6]uint8{0, 95, 135, 175, 215, 255}
	return color.NRGBA{steps[i/36], steps[(i/6)%6], steps[i%6], 0xff}
}

func colorMat(ops *op.Ops, c color.NRGBA) op.CallOp {
	m := op.Record(ops)
	paint.ColorOp{Color: c}.Add(ops)
	return m.Stop()
}

func fillRect(ops *op.Ops, r image.Rectangle, c color.NRGBA) {
	defer clip.Rect(r).Push(ops).Pop()
	paint.ColorOp{Color: c}.Add(ops)
	paint.PaintOp{}.Add(ops)
}

func strokeRect(ops *op.Ops, r image.Rectangle, w int, c color.NRGBA) {
	fillRect(ops, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+w), c)
	fillRect(ops, image.Rect(r.Min.X, r.Max.Y-w, r.Max.X, r.Max.Y), c)
	fillRect(ops, image.Rect(r.Min.X, r.Min.Y, r.Min.X+w, r.Max.Y), c)
	fillRect(ops, image.Rect(r.Max.X-w, r.Min.Y, r.Max.X, r.Max.Y), c)
}

func withAlpha(c color.NRGBA, a uint8) color.NRGBA { c.A = a; return c }

// --- input ------------------------------------------------------------------

var specialKeys = map[key.Name]rune{
	key.NameUpArrow: uv.KeyUp, key.NameDownArrow: uv.KeyDown,
	key.NameLeftArrow: uv.KeyLeft, key.NameRightArrow: uv.KeyRight,
	key.NameReturn: uv.KeyEnter, key.NameEnter: uv.KeyEnter,
	key.NameDeleteBackward: uv.KeyBackspace, key.NameDeleteForward: uv.KeyDelete,
	key.NameEscape: uv.KeyEscape, key.NameTab: uv.KeyTab,
	key.NameHome: uv.KeyHome, key.NameEnd: uv.KeyEnd,
	key.NamePageUp: uv.KeyPgUp, key.NamePageDown: uv.KeyPgDown,
	key.NameF1: uv.KeyF1, key.NameF2: uv.KeyF2, key.NameF3: uv.KeyF3, key.NameF4: uv.KeyF4,
	key.NameF5: uv.KeyF5, key.NameF6: uv.KeyF6, key.NameF7: uv.KeyF7, key.NameF8: uv.KeyF8,
	key.NameF9: uv.KeyF9, key.NameF10: uv.KeyF10, key.NameF11: uv.KeyF11, key.NameF12: uv.KeyF12,
}

func uvMods(m key.Modifiers) uv.KeyMod {
	var out uv.KeyMod
	if m.Contain(key.ModCtrl) {
		out |= uv.ModCtrl
	}
	if m.Contain(key.ModAlt) {
		out |= uv.ModAlt
	}
	if m.Contain(key.ModShift) {
		out |= uv.ModShift
	}
	return out
}

func (t *Terminal) handleInput(gtx layout.Context, pad int) {
	if t.wantFocus {
		gtx.Execute(key.FocusCmd{Tag: t})
		if t.wantKeyboard {
			gtx.Execute(key.SoftKeyboardCmd{Show: true})
		}
		t.wantFocus, t.wantKeyboard = false, false
	}
	all := key.ModCtrl | key.ModShift | key.ModAlt | key.ModSuper | key.ModCommand
	filters := []event.Filter{
		key.FocusFilter{Target: t},
		transfer.TargetFilter{Target: t, Type: "application/text"},
		pointer.Filter{Target: t, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Scroll | pointer.Move | pointer.Leave | pointer.Cancel,
			ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20}},
		key.Filter{Focus: t, Name: "", Optional: all},
	}
	for name := range specialKeys {
		filters = append(filters, key.Filter{Focus: t, Name: name, Optional: all})
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		switch e := ev.(type) {
		case key.FocusEvent:
			if t.focused != e.Focus && t.modes.Load()&focusReport != 0 {
				t.emu.SendText(map[bool]string{true: ansi.Focus, false: ansi.Blur}[e.Focus])
			}
			t.focused = e.Focus
			t.blinkAt = gtx.Now
		case key.EditEvent:
			if strings.Contains(strings.TrimRight(e.Text, "\n"), "\n") { // a phone keyboard's own paste
				t.askPaste(e.Text, func() { t.SendText(e.Text) })
			} else {
				t.SendText(e.Text)
			}
		case key.Event:
			if e.State == key.Press {
				t.onKey(gtx, e)
			}
		case transfer.DataEvent:
			if r := e.Open(); r != nil {
				b, _ := io.ReadAll(io.LimitReader(r, 1<<20))
				r.Close()
				t.Paste(string(b))
			}
		case pointer.Event:
			t.onPointer(gtx, e, pad)
		}
	}
	t.updateHold(gtx, pad)
}

// shortcut handles the terminal's own keys, the same ones as gnome-terminal.
// On macOS, Cmd takes the place of Ctrl+Shift for copy, paste, tabs and find.
func (t *Terminal) shortcut(gtx layout.Context, e key.Event) bool {
	m := e.Modifiers
	ctrl, shift, alt := m.Contain(key.ModCtrl), m.Contain(key.ModShift), m.Contain(key.ModAlt)
	// To another part of a split tab; elsewhere they are the shell's. First, since
	// Cmd+Up and Cmd+Down scroll on a Mac.
	if alt && !ctrl && !shift && m.Contain(key.ModCommand) == (runtime.GOOS == "darwin") {
		switch e.Name {
		case key.NameUpArrow, key.NameDownArrow, key.NameLeftArrow, key.NameRightArrow:
			return t.act(GoToPart, string(e.Name))
		}
	}
	if ctrl && shift && !alt || m.Contain(key.ModCommand) {
		switch e.Name {
		case "C":
			t.CopySelection(gtx)
			return true
		case "V":
			t.RequestPaste(gtx)
			return true
		case "A":
			t.SelectAll()
			return true
		case "T":
			return t.act(NewTab, "")
		case "W":
			return t.act(CloseTab, "")
		case "F":
			return t.act(FindText, "")
		case "E":
			return t.act(SplitRight, "")
		case "O":
			return t.act(SplitDown, "")
		case "X":
			return t.act(ZoomPart, "")
		case "G":
			return t.act(FindNext, "")
		case "H":
			return t.act(FindPrev, "")
		case key.NameUpArrow:
			t.scrollBy(1)
			return true
		case key.NameDownArrow:
			t.scrollBy(-1)
			return true
		}
	}
	if (ctrl || m.Contain(key.ModCommand)) && !alt {
		switch e.Name {
		case "+", "=":
			return t.act(ZoomIn, "")
		case "-":
			return t.act(ZoomOut, "")
		case "0":
			return t.act(ZoomReset, "")
		case key.NamePageUp:
			return t.act(PrevTab, "")
		case key.NamePageDown:
			return t.act(NextTab, "")
		}
	}
	if shift && !ctrl && !alt {
		switch e.Name {
		case key.NamePageUp:
			t.scrollBy(t.rows - 1)
			return true
		case key.NamePageDown:
			t.scrollBy(-(t.rows - 1))
			return true
		case key.NameHome:
			t.scrollBy(t.historyLen())
			return true
		case key.NameEnd:
			t.scrollOff = 0
			return true
		}
	}
	if alt && !ctrl && !shift && len(e.Name) == 1 && e.Name >= "1" && e.Name <= "9" {
		return t.act(GoToTab, string(e.Name))
	}
	return e.Name == key.NameF11 && m == 0 && t.act(FullScreen, "")
}

func (t *Terminal) onKey(gtx layout.Context, e key.Event) {
	if t.shortcut(gtx, e) || t.ReadOnly {
		return
	}
	if code, ok := specialKeys[e.Name]; ok {
		t.SendKey(code, uvMods(e.Modifiers))
		return
	}
	// Ctrl/Alt + printable key. Plain printable keys arrive as EditEvents.
	if e.Modifiers.Contain(key.ModCtrl) || e.Modifiers.Contain(key.ModAlt) {
		name := string(e.Name)
		if name == string(key.NameSpace) {
			name = " "
		}
		if r, size := utf8.DecodeRuneInString(name); size == len(name) && r != utf8.RuneError {
			if r >= 'A' && r <= 'Z' {
				r += 'a' - 'A'
			}
			mods := uvMods(e.Modifiers) &^ uv.ModShift
			k := uv.KeyPressEvent{Code: r, Mod: mods}
			if mods&uv.ModCtrl == 0 {
				k.Text = string(r)
			}
			t.notePrompt()
			t.emu.SendKey(k)
			t.followOutput()
		}
	}
}

// CopySelection copies the selection (or nothing) to the clipboard.
func (t *Terminal) CopySelection(gtx layout.Context) bool {
	s := t.SelectionText()
	if s == "" {
		return false
	}
	gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(s))})
	return true
}

// RequestPaste asks the system clipboard for text to paste.
func (t *Terminal) RequestPaste(gtx layout.Context) {
	gtx.Execute(clipboard.ReadCmd{Tag: t})
}

func (t *Terminal) scrollBy(lines int) {
	t.scrollOff += lines
	if t.scrollOff < 0 {
		t.scrollOff = 0
	}
	if h := t.historyLen(); t.scrollOff > h {
		t.scrollOff = h
	}
}

func sign(f float32) int {
	if f < 0 {
		return -1
	}
	if f > 0 {
		return 1
	}
	return 0
}

func absf(f float32) float32 {
	if f < 0 {
		return -f
	}
	return f
}
