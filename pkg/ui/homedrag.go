package ui

import (
	"image"
	"slices"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// homeDrag puts the categories and servers of the home page in order with the
// mouse, as tabs are. "General" stays the first, and a server stays within its
// category, among the pinned ones or the others. On phones the menus do it: a
// finger that drags scrolls the page.
type homeDrag struct {
	tag        int // around the list
	id         pointer.ID
	down       bool
	start, pos float32
	dropped    bool

	moving dragKey
	place  int     // among those it can change places with
	grab   float32 // where the row is held, from its top
	fresh  bool    // the list has to follow, and what was drawn doesn't count yet

	keys    []dragRow // rows that can be dragged, as in the list
	first   int       // where the items that keys count from begin in the list
	tops    map[int]span
	heights map[int]int
	drawn   op.CallOp
	size    image.Point
	h       int // of the list
	pad     int // above everything, so that a short list stays under the pointer
}

// dragKey is a category or a server.
type dragKey struct {
	cat, host, in string
	fav           bool
}

type dragRow struct {
	dragKey
	at int
}

type span struct{ top, h int }

// with reports whether a and b can change places.
func (a dragKey) with(b dragKey) bool {
	return (a.cat != "") == (b.cat != "") && a.in == b.in && a.fav == b.fav
}

func (d *homeDrag) reset() {
	*d = homeDrag{keys: d.keys, first: d.first, tops: d.tops, heights: d.heights, h: d.h}
}

func (d *homeDrag) events(gtx C, u *UI) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &d.tag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Press:
			d.reset()
			d.id, d.start, d.pos = e.PointerID, e.Position.Y, e.Position.Y
			d.down = e.Source == pointer.Mouse && e.Buttons == pointer.ButtonPrimary && e.Modifiers == 0
		case pointer.Drag:
			d.pos = e.Position.Y
		case pointer.Release:
			d.pos, d.dropped = e.Position.Y, d.down
		case pointer.Cancel:
			d.reset()
		}
	}
	if u.modal != nil || u.over != nil || u.selectingHosts() || u.home.searching {
		d.reset()
	}
	if m := d.pos - d.start; !d.down || d.moving != (dragKey{}) || max(m, -m) < float32(gtx.Dp(6)) {
		if d.dropped && d.moving == (dragKey{}) {
			d.reset()
		}
		return
	}
	for _, r := range d.keys {
		s, ok := d.tops[d.first+r.at]
		if !ok || int(d.start) < s.top || int(d.start) >= s.top+s.h {
			continue
		}
		if r.host != "" && int(d.start)-s.top >= u.home.hostRow(r.host).headH {
			break // its saved folders, which have an order of their own
		}
		d.moving, d.grab, d.fresh = r.dragKey, d.start-float32(s.top), true
		d.place = slices.Index(d.others(true), r.dragKey)
		gtx.Execute(pointer.GrabCmd{Tag: &d.tag, ID: d.id}) // no click
		return
	}
	d.down = false
}

// others are the rows it can change places with, in the order on the page.
func (d *homeDrag) others(self bool) (out []dragKey) {
	for _, r := range d.keys {
		if r.with(d.moving) && (self || r.dragKey != d.moving) {
			out = append(out, r.dragKey)
		}
	}
	return out
}

// top is where the dragged row is drawn in the list.
func (d *homeDrag) top() int { return max(0, min(int(d.pos-d.grab), d.h-d.size.Y)) }

// arrange moves the dragged one in groups to where it is now, for good once it
// was let go.
func (d *homeDrag) arrange(u *UI, groups []catGroup) {
	if d.moving == (dragKey{}) {
		return
	}
	// The rows above and below, as they were drawn last.
	if !d.fresh {
		mid, n, seen := d.top()+d.size.Y/2, 0, 1<<30
		for i := range d.tops {
			seen = min(seen, i)
		}
		for _, r := range d.keys {
			if !r.with(d.moving) || r.dragKey == d.moving {
				continue
			}
			i := d.first + r.at
			if s, ok := d.tops[i]; ok && s.top+s.h/2 < mid || !ok && i < seen {
				n++
			}
		}
		d.place = n
	}
	if d.moving.cat != "" {
		general := 0
		if groups[0].ID == "" {
			general = 1
		}
		list := groups[general:]
		i := slices.IndexFunc(list, func(g catGroup) bool { return g.ID == d.moving.cat })
		if i < 0 {
			d.reset() // deleted meanwhile
			return
		}
		to := min(d.place, len(list)-1)
		shift(list, i, to)
		if d.dropped && i != to {
			u.data.MoveCategory(d.moving.cat, to-i)
			u.save()
		}
	} else {
		g := slices.IndexFunc(groups, func(g catGroup) bool { return g.ID == d.moving.in })
		if g < 0 {
			d.reset()
			return
		}
		list := groups[g].hosts
		pinned := slices.IndexFunc(list, func(h store.Host) bool { return !h.Favorite })
		if pinned < 0 {
			pinned = len(list)
		}
		if d.moving.fav {
			list = list[:pinned]
		} else {
			list = list[pinned:]
		}
		i := slices.IndexFunc(list, func(h store.Host) bool { return h.ID == d.moving.host })
		if i < 0 {
			d.reset()
			return
		}
		to := min(d.place, len(list)-1)
		shift(list, i, to)
		if d.dropped && i != to {
			u.data.PlaceHosts(idsOf(list))
			u.save()
		}
	}
}

func idsOf(hosts []store.Host) (out []string) {
	for _, h := range hosts {
		out = append(out, h.ID)
	}
	return out
}

// shift moves list[from] to place to.
func shift[T any](list []T, from, to int) {
	x := list[from]
	copy(list, slices.Insert(slices.Delete(slices.Clone(list), from, from+1), to, x))
}

// follow scrolls so that the row stays under the pointer when the servers of
// the categories are hidden for the drag, and shown again after it.
func (d *homeDrag) follow(h *homeScreen) {
	if d.moving.cat == "" || !d.fresh && !d.dropped {
		return
	}
	y := d.start // where it was
	if d.dropped {
		y = d.pos
	}
	for _, r := range d.keys {
		if r.dragKey == d.moving {
			h.list.Position = layout.Position{BeforeEnd: true, First: d.first + r.at, Offset: -max(0, int(y-d.grab))}
		}
	}
}

// list draws the items of the home page, the dragged one last and where the pointer is.
func (d *homeDrag) list(gtx C, u *UI, h *homeScreen, items []layout.Widget) D {
	th := u.th
	lifted := -1
	if d.moving != (dragKey{}) && !d.dropped {
		for _, r := range d.keys {
			if r.dragKey == d.moving {
				lifted = d.first + r.at
			}
		}
	}
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &d.tag)
	d.h = gtx.Constraints.Max.Y
	if lifted >= 0 && !d.fresh {
		d.scroll(gtx, h)
	}
	if d.heights == nil {
		d.heights = map[int]int{}
	}
	heights := d.heights
	clear(heights)
	x, found := 0, false
	h.list.Axis = layout.Vertical
	assumed := map[int]int{} // where cards with many folders were taken to be
	defer func() { h.view = homeView{} }()
	el := func(gtx C, i int) D {
		h.view = homeView{h: d.h, i: i, assumed: assumed, y: -h.list.Position.Offset, up: i < h.list.Position.First}
		for k := h.list.Position.First; k < i; k++ {
			h.view.y += heights[k]
		}
		avail := gtx.Constraints.Max.X
		dims := layout.Center.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(920))
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return th.Inset(0, 16, 0, 16).Layout(gtx, func(gtx C) D {
				if i == 0 && d.pad > 0 {
					return layout.Inset{Top: gtx.Metric.PxToDp(d.pad)}.Layout(gtx, items[i])
				}
				if i == len(items)-1 && d.moving.cat != "" && !d.dropped { // room to scroll as far as before
					return layout.Inset{Bottom: gtx.Metric.PxToDp(d.h)}.Layout(gtx, items[i])
				}
				if i != lifted {
					return items[i](gtx)
				}
				x = (avail - gtx.Constraints.Max.X) / 2
				m := op.Record(gtx.Ops)
				dims := items[i](gtx)
				d.drawn, d.size, found = m.Stop(), dims.Size, true
				return D{Size: dims.Size}
			})
		})
		heights[i] = dims.Size.Y
		return dims
	}
	if d.fresh && d.moving.cat != "" {
		// What is above it may have shrunk to less than there was.
		m, was := op.Record(gtx.Ops), h.list.Position
		th.List(gtx, &h.list, len(items), el)
		m.Stop() // not drawn
		d.measure(h)
		if s, ok := d.tops[lifted]; ok {
			d.pad = max(0, int(d.start-d.grab)-s.top)
		}
		h.list.Position = was
	}
	dims := th.List(gtx, &h.list, len(items), el)
	d.measure(h)
	for i, y := range assumed {
		if s, ok := d.tops[i]; ok && max(s.top-y, y-s.top) > d.h/3 { // moved while it was laid out
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	switch {
	case d.dropped:
		d.reset()
		gtx.Execute(op.InvalidateCmd{})
	case d.fresh:
		d.fresh = false
		gtx.Execute(op.InvalidateCmd{})
	}
	if found {
		if th.RTL {
			x += th.scrollBarW(gtx)
		}
		defer op.Offset(image.Pt(x, d.top())).Push(gtx.Ops).Pop()
		r := image.Rectangle{Max: d.size}
		if d.moving.host != "" {
			r.Max.Y -= gtx.Dp(10) // the room below a card
		}
		fillRRect(gtx, r, gtx.Dp(14), th.P.Surface)
		d.drawn.Add(gtx.Ops)
		w := gtx.Dp(1)
		strokeRRect(gtx, r.Inset(w/2), gtx.Dp(14), float32(w), th.P.Primary)
	}
	return dims
}

// measure notes where the rows were drawn.
func (d *homeDrag) measure(h *homeScreen) {
	if d.tops == nil {
		d.tops = map[int]span{}
	}
	clear(d.tops)
	y := -h.list.Position.Offset
	for i := h.list.Position.First; y < d.h; i++ {
		n, ok := d.heights[i]
		if !ok {
			break
		}
		d.tops[i] = span{y, n}
		y += n
	}
}

// scroll moves the page while the row is held at its upper or lower edge.
func (d *homeDrag) scroll(gtx C, h *homeScreen) {
	edge, by := float32(gtx.Dp(32)), 0
	p := &h.list.Position
	switch {
	case d.pos < edge && (p.First > d.first || p.First == d.first && p.Offset > 0):
		by = -gtx.Dp(6)
	case d.pos > float32(d.h)-edge && p.BeforeEnd:
		last := 0
		for _, r := range d.keys {
			if r.with(d.moving) {
				last = d.first + r.at
			}
		}
		if s, ok := d.tops[last]; ok && s.top+s.h <= d.h {
			return
		}
		by = gtx.Dp(6)
	default:
		return
	}
	p.BeforeEnd = true
	p.Offset += by
	gtx.Execute(op.InvalidateCmd{})
}

// moveItems puts a server before or after its neighbour, from its menu on phones.
func (u *UI) moveItems(host store.Host, groups []catGroup) (out []MenuItem) {
	for _, g := range groups {
		var list []store.Host
		for _, h := range g.hosts {
			if h.Favorite == host.Favorite {
				list = append(list, h)
			}
		}
		i := slices.IndexFunc(list, func(h store.Host) bool { return h.ID == host.ID })
		if i < 0 {
			continue
		}
		move := func(to int) func() {
			return func() {
				shift(list, i, to)
				u.data.PlaceHosts(idsOf(list))
				u.save()
			}
		}
		if i > 0 {
			out = append(out, MenuItem{Icon: icUp, Label: i18n.T("cat.up"), Action: move(i - 1)})
		}
		if i < len(list)-1 {
			out = append(out, MenuItem{Icon: icDown, Label: i18n.T("cat.down"), Action: move(i + 1)})
		}
	}
	return out
}
