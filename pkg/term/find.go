package term

import (
	"regexp"
	"strings"
	"unicode"
)

// link is a web address on screen: cells [x0, x1) of line y.
type link struct {
	url       string
	y, x0, x1 int
}

var urlRe = regexp.MustCompile(`https?://[^\s<>"'` + "`" + `]+`)

// lineIndex returns the text of a line and the column of each of its bytes.
func (t *Terminal) lineIndex(y int, fold bool) (string, []int) {
	var b strings.Builder
	cols := make([]int, 0, t.cols+1)
	for x, c := range t.rowCells(y) {
		if c != nil && c.Width == 0 && c.Content == "" {
			continue
		}
		s := cellText(c)
		if fold {
			s = strings.Map(unicode.ToLower, s)
		}
		for range len(s) {
			cols = append(cols, x)
		}
		b.WriteString(s)
	}
	return b.String(), append(cols, t.cols)
}

// linkAt returns the web address at p: an OSC 8 hyperlink or a plain URL.
func (t *Terminal) linkAt(p cellPos) link {
	cells := t.rowCells(p.Y)
	if c := cells[p.X]; c != nil && isWeb(c.Link.URL) {
		l := link{c.Link.URL, p.Y, p.X, p.X + 1}
		for l.x0 > 0 && cells[l.x0-1] != nil && cells[l.x0-1].Link.URL == l.url {
			l.x0--
		}
		for l.x1 < t.cols && cells[l.x1] != nil && cells[l.x1].Link.URL == l.url {
			l.x1++
		}
		return l
	}
	s, cols := t.lineIndex(p.Y, false)
	if !strings.Contains(s, "://") {
		return link{}
	}
	for _, m := range urlRe.FindAllStringIndex(s, -1) {
		u := strings.TrimRight(s[m[0]:m[1]], ".,;:!?")
		if !strings.Contains(u, "(") {
			u = strings.TrimRight(u, ")]}")
		}
		x0, x1 := cols[m[0]], cols[m[0]+len(u)]
		if p.X >= x0 && p.X < x1 {
			return link{u, p.Y, x0, x1}
		}
	}
	return link{}
}

func isWeb(u string) bool {
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")
}

// Find selects the next match of q below (dir > 0) or above the current
// selection, ignoring case and starting over at the end. Without a selection
// it looks up from the bottom. It reports whether there is a match.
func (t *Terminal) Find(q string, dir int) bool {
	q = strings.Map(unicode.ToLower, q)
	total := t.historyLen() + t.rows
	if q == "" || total == 0 {
		return false
	}
	at := cellPos{t.cols, total - 1}
	if t.sel.active {
		at, _ = orderSel(t.sel.a, t.sel.b)
	} else if dir > 0 {
		at = cellPos{-1, 0}
	}
	// The line of the selection is searched twice: first past it, and last in full.
	for i := 0; i <= total; i++ {
		y := ((at.Y+i*dir)%total + total) % total
		s, cols := t.lineIndex(y, true)
		best := -1
		for off := 0; ; {
			k := strings.Index(s[off:], q)
			if k < 0 {
				break
			}
			k += off
			off = k + 1
			x := cols[k]
			if i == 0 && (dir > 0 && x <= at.X || dir < 0 && x >= at.X) {
				continue
			}
			best = k
			if dir > 0 {
				break
			}
		}
		if best < 0 {
			continue
		}
		a, b := cellPos{cols[best], y}, cellPos{cols[best+len(q)] - 1, y}
		t.sel = selection{active: true, a: a, b: cellPos{max(a.X, b.X), y}}
		t.sel.from, t.sel.to = t.sel.a, t.sel.b
		t.reveal(y)
		return true
	}
	return false
}

// reveal scrolls line y into view.
func (t *Terminal) reveal(y int) {
	top := t.historyLen() - t.scrollOff
	if y < top || y >= top+t.rows {
		t.scrollOff = 0
		t.scrollBy(t.historyLen() - y + t.rows/2)
	}
}

// ClearSelection removes the selection.
func (t *Terminal) ClearSelection() { t.sel = selection{} }
