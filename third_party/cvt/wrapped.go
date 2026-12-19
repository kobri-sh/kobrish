package cvt

// kobrish: this file is an addition.

import (
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
)

// A line that was too long for the screen and went on in the next row carries
// a mark in its last cell. There it moves, scrolls and goes into the
// scrollback with the row, and is gone as soon as the cell is written or
// erased again. Link parameters hold it, as nothing draws them.
const (
	wrapMark = "\x00wrapped" // the line goes on in the next row
	wrapPad  = "\x00padded"  // and the last cell is only filling up: a wide character didn't fit
)

// MarkWrapped marks the row as going on in the next one. pad says that its
// last cell isn't part of the line.
func MarkWrapped(line uv.Line, pad bool) {
	if len(line) == 0 {
		return
	}
	UnmarkWrapped(line)
	mark := wrapMark
	if pad {
		mark = wrapPad
	}
	l := &line[len(line)-1].Link
	if l.Params == "" {
		l.Params = mark // no allocation
	} else {
		l.Params = mark + l.Params
	}
}

// Wrapped reports whether the row goes on in the next one.
func Wrapped(line uv.Line) (wrapped, pad bool) {
	if len(line) == 0 {
		return false, false
	}
	return CellWrapped(&line[len(line)-1])
}

// CellWrapped is Wrapped for the last cell of a row.
func CellWrapped(c *uv.Cell) (wrapped, pad bool) {
	p := c.Link.Params
	pad = strings.HasPrefix(p, wrapPad)
	return pad || strings.HasPrefix(p, wrapMark), pad
}

// UnmarkWrapped removes the mark.
func UnmarkWrapped(line uv.Line) {
	if len(line) == 0 {
		return
	}
	l := &line[len(line)-1].Link
	if l.Params != "" {
		l.Params = strings.TrimPrefix(strings.TrimPrefix(l.Params, wrapMark), wrapPad)
	}
}

// TrimLine cuts empty cells off the end.
func TrimLine(line uv.Line) uv.Line {
	n := len(line)
	for n > 0 && isBlank(&line[n-1]) {
		n--
	}
	return line[:n]
}

// wrapLine moves the cursor to the next row because the line is full.
func (e *Emulator) wrapLine(pad bool) {
	if _, y := e.scr.CursorPosition(); y < len(e.scr.buf.Lines) {
		MarkWrapped(e.scr.buf.Lines[y], pad)
		e.scr.markUsed(y, e.scr.Width())
	}
	e.index()
}
