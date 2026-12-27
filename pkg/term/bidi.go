package term

import (
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
)

// maxRTLGap is the widest space kept inside a right-to-left phrase. Wider
// gaps are columns (ls, top), which stay in their left-to-right order.
const maxRTLGap = 2

// span is the cells [s, e) of a row.
type span struct{ s, e int }

// rtlSpans finds the right-to-left phrases of a row: Arabic or Hebrew words
// with the spaces, punctuation and numbers between them, and a number right
// after them. Each is drawn as one piece so its letters join and it reads
// from the right.
func rtlSpans(cells []*uv.Cell) []span {
	var out []span
	for i := 0; i < len(cells); i++ {
		if !isRTL(cellText(cells[i])) {
			continue
		}
		end, gap := i+1, 0
		for j := i + 1; j < len(cells); j++ {
			s := cellText(cells[j])
			if isRTL(s) || isMark(s) || isDigit(s) || isRTLPunct(s) {
				end, gap = j+1, 0
				continue
			}
			if s == " " {
				if gap++; gap > maxRTLGap {
					break
				}
				continue
			}
			if gap = 0; !isNeutral(s) {
				break
			}
		}
		if blank(cells[:i]) { // a line of its own: the full stop belongs to it too
			k := end
			for k < len(cells) && isNeutral(cellText(cells[k])) {
				k++
			}
			if blank(cells[k:]) {
				end = k
			}
		}
		out = append(out, span{i, end})
		i = end
	}
	return out
}

func blank(cells []*uv.Cell) bool {
	for _, c := range cells {
		if cellText(c) != " " {
			return false
		}
	}
	return true
}

// isRTLPunct reports whether a cell holds the Arabic comma, semicolon or
// question mark. They belong to the phrase before them.
func isRTLPunct(s string) bool { return s == "،" || s == "؛" || s == "؟" }

func isDigit(s string) bool   { return len(s) == 1 && s[0] >= '0' && s[0] <= '9' }
func isNeutral(s string) bool { return len(s) == 1 && strings.Contains(".,:;-_/()[]!?'\"+*=%#&@|", s) }

// numberEnd is where the number starting at a ends. Dates, times and versions
// count as one number: Unicode's rules would turn 2026-12-16 after Arabic
// text into 16-12-2026, which is misleading in a terminal.
func numberEnd(cells []*uv.Cell, a, limit int) int {
	b := a + 1
	for b < limit {
		s := cellText(cells[b])
		if !isDigit(s) && !(b+1 < limit && len(s) == 1 && strings.Contains(".,:-/", s) && isDigit(cellText(cells[b+1]))) {
			break
		}
		b++
	}
	return b
}

// visualOrder maps each cell of a row to the column it is drawn in: reversed
// inside right-to-left phrases, where numbers keep their own order. It is
// nil for a row without any, which is drawn as stored.
func visualOrder(cells []*uv.Cell, spans []span) []int {
	if len(spans) == 0 {
		return nil
	}
	vis := make([]int, len(cells))
	for i := range vis {
		vis[i] = i
	}
	for _, r := range spans {
		for i := r.s; i < r.e; i++ {
			vis[i] = r.s + r.e - 1 - i
		}
		for a := r.s; a < r.e; a++ {
			if !isDigit(cellText(cells[a])) {
				continue
			}
			b := numberEnd(cells, a, r.e)
			for i := a; i < b; i++ {
				vis[i] = r.s + r.e - b + (i - a)
			}
			a = b
		}
	}
	return vis
}

// rowCells reads a line of the grid. The result, cells included, is reused by
// the next call.
func (t *Terminal) rowCells(y int) []*uv.Cell {
	if cap(t.rowBuf) < t.cols {
		t.rowBuf, t.rowData = make([]*uv.Cell, t.cols), make([]uv.Cell, t.cols)
	}
	cells := t.rowBuf[:t.cols]
	t.emu.ReadRow(y, t.rowData, cells)
	return cells
}
