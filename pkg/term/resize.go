package term

import (
	"reflect"
	"slices"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
)

// cvt resizes a screen by cutting rows off the bottom, which is where the
// newest output is: opening the phone's keyboard or making the window
// smaller erased it. mainScreen moves the top rows into the history instead
// and brings them back when there is room, like other terminals. It reaches
// cvt's fields by name, like findAltScreens; TestResizeKeepsOutput fails if
// a cvt update renames them. When the width changes, long lines are wrapped
// again (rewrap), which needs the marks of our patched cvt.
type mainScreen struct {
	scr        *cvt.Screen
	buf        *uv.RenderBuffer
	cur, saved *cvt.Cursor
	// editing: a shell's line editor draws the line with the cursor.
	editing bool
	// slack is how many rows the shell may have left blank under that line
	// since the last resize, by drawing it in fewer rows than it had. The
	// screen still counts as full then. Kept between resizes.
	slack *int
}

func field[T any](v reflect.Value, name string) *T {
	f := v.FieldByName(name)
	if !f.IsValid() || f.Type() != reflect.TypeFor[T]() {
		return nil
	}
	return (*T)(f.Addr().UnsafePointer())
}

func findMainScreen(scr *cvt.Screen) (m mainScreen, ok bool) {
	v := reflect.ValueOf(scr).Elem()
	buf := field[*uv.RenderBuffer](v, "buf")
	m = mainScreen{scr: scr, cur: field[cvt.Cursor](v, "cur"), saved: field[cvt.Cursor](v, "saved")}
	if buf == nil || *buf == nil || m.cur == nil || m.saved == nil || scr.Scrollback() == nil {
		return m, false
	}
	m.buf = *buf
	return m, true
}

// lastRow is the last row in use: the cursor's, or one with text below it.
func (m mainScreen) lastRow() int {
	for y := len(m.buf.Lines) - 1; y > m.cur.Y; y-- {
		for i := range m.buf.Lines[y] {
			if c := &m.buf.Lines[y][i]; (c.Content != "" && c.Content != " ") || c.Style.Bg != nil {
				return y
			}
		}
	}
	return m.cur.Y
}

// resize runs cvt's resize with the rows moved out of its way. Call with the
// emulator locked. pending is cvt's flag for a cursor waiting after the last
// column; nil while another screen is shown.
func (m mainScreen) resize(cols, rows int, pending *bool, resize func()) {
	if cols != m.buf.Width() {
		m.rewrap(cols, rows, pending, resize)
		return
	}
	old, last := len(m.buf.Lines), m.lastRow()
	if over := min(last+1-rows, m.cur.Y); over > 0 {
		for _, line := range m.buf.Lines[:over] {
			m.scr.Scrollback().Push(line)
		}
		m.buf.Lines = m.buf.Lines[over:]
		m.moveCursor(-over)
	}
	resize()
	// Only a screen that was full gets lines back: under a cleared screen
	// there is blank space, and it should stay on top.
	if rows > old && last >= old-1-*m.slack {
		back := m.popHistory(min(rows-old, m.scr.Scrollback().Len()), cols)
		n := len(back)
		m.buf.Lines = append(back, m.buf.Lines[:rows-n]...)
		m.moveCursor(n)
	}
}

// mark is a place in the text that is followed through rewrap.
type mark struct{ row, x int }

// rewrap joins the rows of each long line, in the history too, splits them at
// the new width and fills the screen from the end, as resize does.
func (m mainScreen) rewrap(cols, rows int, pending *bool, resize func()) {
	sb := m.scr.Scrollback()
	lines := field[[]uv.Line](reflect.ValueOf(sb).Elem(), "lines")
	if lines == nil {
		resize()
		return
	}
	sb.SetMaxLines(sb.MaxLines()) // puts the ring buffer in order
	hist := len(*lines)
	last := m.lastRow()
	full := last >= len(m.buf.Lines)-1-*m.slack
	*m.slack = 0
	all := append(slices.Clip(*lines), m.buf.Lines[:last+1]...)

	top := mark{hist, 0}
	cur := mark{hist + m.cur.Y, m.cur.X}
	saved := mark{hist + min(m.saved.Y, last), m.saved.X}
	if pending != nil && *pending {
		cur.x++
	}
	old := [3]mark{top, saved, cur}
	marks := [3]*mark{&top, &saved, &cur}
	cur0 := cur.row

	out := make([]uv.Line, 0, len(all)+rows)
	for i := 0; i < len(all); {
		j := i
		for j < len(all)-1 {
			if w, _ := cvt.Wrapped(all[j]); !w {
				break
			}
			j++
		}
		touched := j >= old[0].row || i <= old[1].row && old[1].row <= j
		if i == j && !touched {
			// Most of the history: one row that still fits stays as it is.
			if w, _ := cvt.Wrapped(all[i]); !w && len(all[i]) <= cols {
				out = append(out, all[i])
				i++
				continue
			}
		}

		if m.editing && i <= cur0 && cur0 <= j {
			// The shell draws this line again after a resize. It starts from
			// where the line began when it last drew it, so the number of rows
			// must stay; wrapping it here left a second copy or wiped the
			// line above.
			for k := i; k <= j; k++ {
				for n, o := range old {
					if o.row == k {
						*marks[n] = mark{len(out), min(o.x, cols-1)}
					}
				}
				out = append(out, cutRow(all[k], cols))
			}
			if full {
				*m.slack = j - i
			}
			i = j + 1
			continue
		}

		// The whole line, and where the marks are in it.
		var line uv.Line
		at := [3]int{-1, -1, -1}
		for k := i; k <= j; k++ {
			row := all[k]
			for n, o := range old {
				if o.row == k {
					at[n] = len(line) + o.x
				}
			}
			if _, pad := cvt.Wrapped(row); pad && k < j {
				row = row[:len(row)-1]
			} else if k == j {
				row = cvt.TrimLine(row)
			}
			if i == j && k < hist {
				line = row // the history's own cells can stay where they are
			} else {
				line = append(line, row...)
			}
			cvt.UnmarkWrapped(line)
		}
		i = j + 1
		for at[2] > len(line) { // up to the cursor, blanks count
			line = append(line, uv.EmptyCell)
		}

		for pos := 0; ; {
			end, pad := min(pos+cols, len(line)), false
			if end < len(line) && end-pos > 1 && line[end].Width == 0 && line[end-1].Width > 1 {
				end, pad = end-1, true // keep a wide character in one piece
			}
			row := line[pos:end:end]
			if end < len(line) {
				if pad {
					row = append(row, uv.EmptyCell)
				}
				cvt.MarkWrapped(row, pad)
			}
			for n, o := range at {
				if o >= pos && (o < end || end == len(line)) {
					*marks[n] = mark{len(out), o - pos}
				}
			}
			out = append(out, row)
			if pos = end; pos >= len(line) {
				break
			}
		}
	}

	first := len(out) - rows
	if !full {
		first = max(first, top.row)
	}
	first = max(0, min(first, cur.row))
	screen := make([]uv.Line, rows)
	for y := range screen {
		row := make(uv.Line, cols)
		n := 0
		if first+y < len(out) {
			n = copy(row, out[first+y])
		}
		for x := n; x < cols; x++ {
			row[x] = uv.EmptyCell
		}
		screen[y] = row
	}
	clear(out[first:])
	out = out[:first]
	*lines = out[max(0, first-sb.MaxLines()):]

	wait := cur.x >= cols
	m.buf.Lines = screen
	m.cur.X, m.cur.Y = min(cur.x, cols-1), cur.row-first
	m.saved.X, m.saved.Y = min(saved.x, cols-1), max(0, min(saved.row-first, rows-1))
	if pending != nil {
		*pending = false
	}
	resize()
	if pending != nil {
		*pending = wait
	}
}

func (m mainScreen) moveCursor(dy int) {
	m.cur.Y += dy
	m.saved.Y = max(0, m.saved.Y+dy)
}

// popHistory takes the newest n lines out of the history, cols wide.
func (m mainScreen) popHistory(n, cols int) []uv.Line {
	sb := m.scr.Scrollback()
	lines := field[[]uv.Line](reflect.ValueOf(sb).Elem(), "lines")
	if n <= 0 || lines == nil {
		return nil
	}
	sb.SetMaxLines(sb.MaxLines()) // puts the ring buffer in order
	keep := len(*lines) - n
	out := make([]uv.Line, n)
	for i, src := range (*lines)[keep:] {
		row := make(uv.Line, cols)
		used := copy(row, src)
		if used == cols && row[cols-1].Width > 1 {
			used-- // half of a wide character
		}
		for x := used; x < cols; x++ {
			row[x] = uv.EmptyCell
		}
		out[i] = row
	}
	clear((*lines)[keep:])
	*lines = (*lines)[:keep]
	return out
}

// cutRow copies a row to another width.
func cutRow(src uv.Line, cols int) uv.Line {
	row := make(uv.Line, cols)
	n := copy(row, src)
	cvt.UnmarkWrapped(row[:n])
	if n == cols && row[cols-1].Width > 1 {
		n-- // half of a wide character
	}
	for x := n; x < cols; x++ {
		row[x] = uv.EmptyCell
	}
	if w, pad := cvt.Wrapped(src); w {
		cvt.MarkWrapped(row, pad)
	}
	return row
}

// tellSize tells the server the new size. Sizes that change quickly are sent
// one after another, skipping to the newest, so an old one never arrives last.
func (t *Terminal) tellSize(cols, rows int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.wantSize = [2]int{cols, rows}
	if t.telling {
		return
	}
	t.telling = true
	go func() {
		for {
			t.mu.Lock()
			size, sh := t.wantSize, t.shell
			t.mu.Unlock()
			sh.Resize(size[0], size[1])
			t.mu.Lock()
			if size == t.wantSize {
				t.telling = false
				t.mu.Unlock()
				return
			}
			t.mu.Unlock()
		}
	}()
}
