package ui

import (
	"image"
	"slices"
	"time"

	"gioui.org/gesture"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
	"github.com/kobri-sh/kobrish/pkg/term"
)

// A terminal tab can be split into parts, as in Terminator (desktop only). Each
// part is a shell of its own on the server's connection, and a *termTab in
// Session.Terms; Session.ActiveTerm is the part with the keyboard. What
// belongs together is a termGroup, which is what the row of tabs shows.

// termGroup is a tab: one shell, or several beside and below each other.
type termGroup struct {
	root  *splitNode
	front *termTab // the part used last
	zoom  *termTab // the part that fills the tab for now, over the others; not saved
}

// splitNode is a part of the tab: a shell, or two nodes with an edge between.
type splitNode struct {
	tab *termTab // nil = divided

	a, b  *splitNode // left and right, or with down above and below
	down  bool
	at    float32 // share of a
	drag  gesture.Drag
	off   int           // where the edge is, for dragging
	click time.Duration // when it was pressed
	grab  float32       // from the pointer to the edge

	rect image.Rectangle // where it was drawn last, in the terminal's area
}

const (
	splitEdge  = 1   // dp, the line between two parts
	splitHit   = 8   // dp, where it can be dragged
	minSplitW  = 120 // dp, of a part
	minSplitH  = 70
	minSplitAt = 0.05
)

func (n *splitNode) parts() []*termTab {
	if n.tab != nil {
		return []*termTab{n.tab}
	}
	return append(n.a.parts(), n.b.parts()...)
}

// find returns the node of tab and the one above it.
func (n *splitNode) find(tab *termTab) (node, parent *splitNode) {
	if n.tab != nil {
		if n.tab == tab {
			return n, nil
		}
		return nil, nil
	}
	for _, c := range []*splitNode{n.a, n.b} {
		if x, up := c.find(tab); x != nil {
			if up == nil {
				up = n
			}
			return x, up
		}
	}
	return nil, nil
}

func newGroup(tab *termTab) *termGroup {
	g := &termGroup{root: &splitNode{tab: tab}, front: tab}
	tab.in = g
	return g
}

// groups is the tabs of s, in their order.
func (s *Session) groups() []*termGroup {
	var out []*termGroup
	for _, tab := range s.Terms {
		if !slices.Contains(out, tab.in) {
			out = append(out, tab.in)
		}
	}
	return out
}

// frontGroup is the tab in front; nil without a terminal.
func (s *Session) frontGroup() *termGroup {
	if s.activeTerm() == nil {
		return nil
	}
	return s.Terms[s.ActiveTerm].in
}

// chip is the part that stands for the whole tab: it has its name.
func (g *termGroup) chip() *termTab {
	n := g.root
	for n.tab == nil {
		n = n.a
	}
	return n.tab
}

func (g *termGroup) split() bool { return g.root.tab == nil }

// setFront gives tab the front.
func (s *Session) setFront(tab *termTab) {
	if i := slices.Index(s.Terms, tab); i >= 0 {
		s.ActiveTerm = i
		tab.in.front = tab
		if tab.in.zoom != tab {
			tab.in.zoom = nil
		}
	}
}

// joinTerm puts tab beside (or with down below) of, in the same tab.
func (s *Session) joinTerm(tab, of *termTab, down bool) {
	g := of.in
	n, _ := g.root.find(of)
	if n == nil || tab.in.split() || tab == of {
		return
	}
	n.a, n.b = &splitNode{tab: of}, &splitNode{tab: tab}
	n.tab, n.down, n.at = nil, down, 0.5
	tab.in, g.zoom = g, nil
	// The parts of a tab follow each other in s.Terms.
	s.Terms = slices.DeleteFunc(s.Terms, func(x *termTab) bool { return x == tab })
	s.Terms = slices.Insert(s.Terms, slices.Index(s.Terms, of)+1, tab)
	s.setFront(tab)
}

// partGone takes tab, which was closed, out of its tab and returns the part
// that takes over, or nil if it was the only one.
func (g *termGroup) partGone(tab *termTab) *termTab {
	n, up := g.root.find(tab)
	if n == nil || up == nil {
		return nil
	}
	first := g.chip() == tab
	rest := up.a
	if rest == n {
		rest = up.b
	}
	*up = *rest
	if g.zoom == tab || !g.split() {
		g.zoom = nil
	}
	next := up
	for next.tab == nil {
		next = next.a
	}
	if first { // the tab keeps its name
		c := g.chip()
		c.n, tab.n = tab.n, c.n
		if c.name == "" {
			c.name = tab.name
		}
	}
	if g.front == tab {
		g.front = next.tab
	}
	return g.front
}

// closeGroup closes a tab with all its parts.
func (s *Session) closeGroup(g *termGroup) {
	for _, tab := range g.root.parts() {
		s.closeTerm(slices.Index(s.Terms, tab))
	}
}

// canSplit reports whether both halves of t would have room for some text.
func (u *UI) canSplit(s *Session, t *term.Terminal, down bool) bool {
	i := slices.IndexFunc(s.Terms, func(x *termTab) bool { return x.t == t })
	if i < 0 || u.mobile() || !s.connected() || u.splitDp == 0 {
		return false
	}
	n, _ := s.Terms[i].in.root.find(s.Terms[i])
	size := n.rect.Size()
	if down {
		return float32(size.Y)/u.splitDp >= 2*minSplitH
	}
	return float32(size.X)/u.splitDp >= 2*minSplitW
}

// splitTerm opens a shell beside t, or below it, in the same folder.
func (u *UI) splitTerm(s *Session, t *term.Terminal, down bool) {
	if !s.connected() || u.mobile() {
		return
	}
	if !u.canSplit(s, t, down) {
		u.toastMsg(i18n.T("term.nosplit"))
		return
	}
	of := s.Terms[slices.IndexFunc(s.Terms, func(x *termTab) bool { return x.t == t })]
	was := of.in.front
	s.startShell(s.termDir(t), "", func(nt *term.Terminal) {
		tab := s.Terms[len(s.Terms)-1]
		if slices.Contains(s.Terms, of) {
			s.joinTerm(tab, of, down)
		}
		u.noteSoon()
		if u.active == s && (was.t.Focused() || of.t.Focused() || u.modal == nil) {
			nt.RequestFocus(false)
		}
	})
}

// goPart gives the keyboard to the part next to the active one. It reports
// false if the tab isn't split: the key then belongs to the shell.
func (s *Session) goPart(dir key.Name) bool {
	g := s.frontGroup()
	if g == nil || !g.split() {
		return false
	}
	tab := s.Terms[s.ActiveTerm]
	n, _ := g.root.find(tab)
	from, mid := n.rect, n.rect.Min.Add(n.rect.Max).Div(2)
	var best *termTab
	bestGap, bestOff := 1<<30, 1<<30
	for _, x := range g.root.parts() {
		xn, _ := g.root.find(x)
		r := xn.rect
		var gap, off int
		beside := r.Min.Y < from.Max.Y && from.Min.Y < r.Max.Y
		above := r.Min.X < from.Max.X && from.Min.X < r.Max.X
		switch dir {
		case key.NameLeftArrow:
			gap, off = from.Min.X-r.Max.X, outside(mid.Y, r.Min.Y, r.Max.Y)
			above = false
		case key.NameRightArrow:
			gap, off = r.Min.X-from.Max.X, outside(mid.Y, r.Min.Y, r.Max.Y)
			above = false
		case key.NameUpArrow:
			gap, off = from.Min.Y-r.Max.Y, outside(mid.X, r.Min.X, r.Max.X)
			beside = false
		default:
			gap, off = r.Min.Y-from.Max.Y, outside(mid.X, r.Min.X, r.Max.X)
			beside = false
		}
		if x == tab || gap < 0 || !beside && !above {
			continue
		}
		if gap < bestGap || gap == bestGap && off < bestOff {
			best, bestGap, bestOff = x, gap, off
		}
	}
	if best != nil {
		s.setFront(best)
		best.t.RequestFocus(false)
	}
	return true
}

// zoomPart makes the part in front fill its tab, or shows all of them again. The
// others go on running. It reports false if the tab isn't split.
func (s *Session) zoomPart() bool {
	g := s.frontGroup()
	if g == nil || !g.split() {
		return false
	}
	tab := s.Terms[s.ActiveTerm]
	if g.zoom != nil {
		g.zoom = nil
	} else {
		g.zoom = tab
	}
	tab.t.RequestFocus(false)
	return true
}

// zoomChip says that a part hides the others, and brings them back.
func (u *UI) zoomChip(gtx C, s *Session) D {
	if s == nil || s.frontGroup() == nil || s.frontGroup().zoom == nil {
		return D{}
	}
	th, g, click := u.th, s.frontGroup(), &u.termScr.unzoom
	parts := g.root.parts()
	return th.Inset(0, 6, 0, 6).Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min = image.Point{}
		d := pressable(gtx, th, click, 8, func(gtx C) D {
			return box(gtx, 8, th.P.TermChromeHi, th.P.TermChromeBorder, func(gtx C) D {
				return th.Inset(5, 8, 5, 7).Layout(gtx, func(gtx C) D {
					return th.Row(gtx, layout.Middle,
						rigid(func(gtx C) D { return drawIcon(gtx, icFullscreenExit, 16, th.P.TermChromeText) }),
						spacerW(5),
						rigid(func(gtx C) D {
							return th.Text(gtx, 12, itoa(slices.Index(parts, g.zoom)+1)+"/"+itoa(len(parts)), th.P.TermChromeText, true)
						}),
					)
				})
			})
		})
		tooltip(gtx, th, click, d.Size, i18n.T("term.allparts"), false)
		return d
	})
}

// outside is how far v is from the range a to b.
func outside(v, a, b int) int { return max(a-v, v-b, 0) }

// layoutTerms draws the tab in front with all its parts.
func (u *UI) layoutTerms(gtx C, s *Session) D {
	g := s.frontGroup()
	if g == nil {
		return D{Size: gtx.Constraints.Max}
	}
	u.splitDp = gtx.Metric.PxPerDp
	g.front = s.Terms[s.ActiveTerm]
	size := gtx.Constraints.Max
	if g.zoom != nil && g.zoom == g.front {
		// The others keep the places they had, for Alt and the arrows.
		gtx.Constraints.Min = size
		u.layoutTerm(gtx, g.zoom.t)
		return D{Size: size}
	}
	g.zoom = nil
	u.layoutSplit(gtx, s, g, g.root, image.Rectangle{Max: size})
	return D{Size: size}
}

func (u *UI) layoutSplit(gtx C, s *Session, g *termGroup, n *splitNode, r image.Rectangle) {
	n.rect = r
	if n.tab != nil {
		t := n.tab.t
		was := t.Focused()
		defer op.Offset(r.Min).Push(gtx.Ops).Pop()
		gtx.Constraints.Min, gtx.Constraints.Max = r.Size(), r.Size()
		u.layoutTerm(gtx, t)
		if t.Focused() && !was && g.front != n.tab {
			s.setFront(n.tab) // clicked
			gtx.Execute(op.InvalidateCmd{})
		}
		if g.split() && t.Focused() {
			fill(gtx, image.Rect(0, 0, r.Dx(), gtx.Dp(2)), u.th.P.Primary)
		}
		return
	}
	// Coordinates along the axis that is divided.
	axis, lo, hi, least := gesture.Horizontal, r.Min.X, r.Max.X, unit.Dp(minSplitW)
	if n.down {
		axis, lo, hi, least = gesture.Vertical, r.Min.Y, r.Max.Y, minSplitH
	}
	edge := gtx.Dp(splitEdge)
	room := max(1, hi-lo-edge)
	for {
		ev, ok := n.drag.Update(gtx.Metric, gtx.Source, axis)
		if !ok {
			break
		}
		pos := ev.Position.X
		if n.down {
			pos = ev.Position.Y
		}
		pos += float32(n.off) // events are relative to the edge as it was drawn
		switch ev.Kind {
		case pointer.Press:
			n.grab = pos - float32(lo) - n.at*float32(room)
			if n.click > 0 && ev.Time-n.click < doubleClick {
				n.at, n.click = 0.5, 0
			} else {
				n.click = ev.Time
			}
		case pointer.Drag:
			at := (pos - n.grab - float32(lo)) / float32(room)
			if d := (at - n.at) * float32(room); max(d, -d) < float32(gtx.Dp(2)) {
				break
			}
			low := min(0.5, float32(gtx.Dp(least))/float32(room))
			n.at, n.click = min(1-low, max(low, at)), 0
			u.noteSoon()
		}
	}
	mid := lo + int(n.at*float32(room)+0.5)
	ra, rb, line := r, r, r
	if n.down {
		ra.Max.Y, line.Min.Y, line.Max.Y, rb.Min.Y = mid, mid, mid+edge, mid+edge
	} else {
		ra.Max.X, line.Min.X, line.Max.X, rb.Min.X = mid, mid, mid+edge, mid+edge
	}
	u.layoutSplit(gtx, s, g, n.a, ra)
	u.layoutSplit(gtx, s, g, n.b, rb)
	c := u.th.P.TermChromeBorder
	if n.drag.Dragging() {
		c = u.th.P.Primary
	}
	fill(gtx, line, c)
	// The edge is thin; what can be grabbed is wider and lies over the parts.
	hit, wide := line, (gtx.Dp(splitHit)-edge)/2
	cursor := pointer.CursorColResize
	if n.down {
		hit.Min.Y, hit.Max.Y, cursor = hit.Min.Y-wide, hit.Max.Y+wide, pointer.CursorRowResize
		n.off = hit.Min.Y
	} else {
		hit.Min.X, hit.Max.X = hit.Min.X-wide, hit.Max.X+wide
		n.off = hit.Min.X
	}
	defer op.Offset(hit.Min).Push(gtx.Ops).Pop()
	defer clip.Rect{Max: hit.Size()}.Push(gtx.Ops).Pop()
	cursor.Add(gtx.Ops)
	n.drag.Add(gtx.Ops)
}

// --- going back to it at the next start ---------------------------------------

// saved is how g is divided: the nodes from the top, the first half first.
func (n *splitNode) saved() []store.OpenSplit {
	if n.tab != nil {
		return nil
	}
	out := []store.OpenSplit{{Down: n.down, At: n.at, First: len(n.a.parts())}}
	return append(append(out, n.a.saved()...), n.b.saved()...)
}

// splitFrom is the opposite of saved; nil if it doesn't fit parts.
func splitFrom(how []store.OpenSplit, parts []*termTab) *splitNode {
	if len(parts) != len(how)+1 {
		return nil
	}
	if len(how) == 0 {
		return &splitNode{tab: parts[0]}
	}
	h := how[0]
	if h.First < 1 || h.First >= len(parts) {
		return nil
	}
	at := h.At
	if !(at >= minSplitAt && at <= 1-minSplitAt) {
		at = 0.5
	}
	a, b := splitFrom(how[1:h.First], parts[:h.First]), splitFrom(how[h.First:], parts[h.First:])
	if a == nil || b == nil {
		return nil
	}
	return &splitNode{a: a, b: b, down: h.Down, at: at}
}

// regroup collects the shells of a split tab while they open one by one.
type regroup struct {
	how   []store.OpenSplit
	parts []*termTab
	left  int // still to be opened
}

// next counts a shell that is about to be opened, and reports whether it is
// part of a split tab.
func (r *regroup) next(o store.OpenTerm) bool {
	if len(o.Split) > 0 {
		*r = regroup{how: o.Split, left: len(o.Split) + 1}
	}
	if r.left == 0 {
		return false
	}
	r.left--
	return true
}

// finish makes them one tab again, once all are there.
func (r *regroup) finish(s *Session) {
	if r.how == nil || r.left > 0 {
		return
	}
	how, parts := r.how, r.parts
	*r = regroup{}
	for _, p := range parts {
		if !slices.Contains(s.Terms, p) || p.in.split() {
			return // closed or split meanwhile: they stay tabs
		}
	}
	root := splitFrom(how, parts)
	if root == nil {
		return
	}
	g := &termGroup{root: root, front: parts[0]}
	for i, p := range parts {
		p.in = g
		if s.Terms[s.ActiveTerm] == p {
			g.front = parts[i]
		}
	}
}
