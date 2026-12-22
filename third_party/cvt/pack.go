package cvt

// kobrish: this file is an addition.

import uv "github.com/charmbracelet/ultraviolet"

// A cell takes more than 100 bytes, most cells of a screen are empty, and most
// terminals are in the background. Pack cuts the empty cells off every line of
// a terminal that isn't being used, and Unpack brings them back. Nothing may
// use the screens in between: SafeEmulator sees to that.

// Pack frees the memory of the empty cells at the ends of the lines.
func (e *Emulator) Pack() {
	if e.packed {
		return
	}
	e.packed = true
	for i := range e.scrs {
		e.scrs[i].pack()
	}
}

// Unpack undoes Pack.
func (e *Emulator) Unpack() {
	if !e.packed {
		return
	}
	e.packed = false
	for i := range e.scrs {
		e.scrs[i].unpack()
	}
}

func (s *Screen) pack() {
	s.packedW = s.buf.Width()
	for y, line := range s.buf.Lines {
		n := len(line)
		for n > 0 && isPlainEmpty(&line[n-1]) {
			n--
		}
		short := make(uv.Line, n)
		copy(short, line)
		s.buf.Lines[y] = short
	}
}

func (s *Screen) unpack() {
	for y, short := range s.buf.Lines {
		line := make(uv.Line, s.packedW)
		fillLine(line[copy(line, short):], uv.EmptyCell)
		s.buf.Lines[y] = line
	}
}

// Pack is Emulator.Pack in a concurrency-safe manner. The next method that
// needs the screen unpacks it.
func (se *SafeEmulator) Pack() {
	se.mu.Lock()
	defer se.mu.Unlock()
	se.Emulator.Pack()
}

// rlock takes the lock for reading an unpacked screen.
func (se *SafeEmulator) rlock() {
	for {
		se.mu.RLock()
		if !se.packed {
			return
		}
		se.mu.RUnlock()
		se.mu.Lock()
		se.Emulator.Unpack()
		se.mu.Unlock()
	}
}

// ReadRow copies line y, counted from the top of the scrollback, into cells
// and points row at the copies; row has nil where there is no cell. Drawing
// reads every row for every frame, and CellAt would allocate each cell.
func (se *SafeEmulator) ReadRow(y int, cells []uv.Cell, row []*uv.Cell) {
	se.rlock()
	defer se.mu.RUnlock()
	h := se.Emulator.ScrollbackLen()
	if se.Emulator.IsAltScreen() {
		h = 0 // full-screen programs have no history
	}
	at := se.Emulator.ScrollbackCellAt
	if y >= h {
		at, y = se.Emulator.CellAt, y-h
	}
	for x := range row {
		row[x] = nil
		if c := at(x, y); c != nil {
			cells[x] = *c
			row[x] = &cells[x]
		}
	}
}
