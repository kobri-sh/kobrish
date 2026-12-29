package ui

import (
	"image"
	"image/color"
	"slices"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/term"
)

// defaultTermFont is the size "Normal Size" goes back to.
const defaultTermFont = 14

// frontTerm is the terminal tab in front, if any. Layout compares it before
// and after a frame: one that was switched during the frame is not on screen
// yet, and its output doesn't ask for redraws until it is.
func (u *UI) frontTerm() *term.Terminal {
	if u.active == nil {
		return nil
	}
	return u.active.activeTerm()
}

// termAction runs a terminal shortcut (the same keys as gnome-terminal).
func (u *UI) termAction(s *Session, t *term.Terminal, a term.Action, arg string) bool {
	ts := &u.termScr
	tabs := s.groups()
	tab := func(i int) bool {
		if i < 0 || i >= len(tabs) {
			return false
		}
		s.setFront(tabs[i].front)
		tabs[i].front.t.RequestFocus(false)
		return true
	}
	at := slices.Index(tabs, s.frontGroup())
	switch a {
	case term.NewTab:
		s.openTerminal(s.termDir(t), false) // as GNOME Terminal: in the folder of the tab it came from
	case term.CloseTab:
		for i, x := range s.Terms {
			if x.t == t {
				s.closeTerm(i)
				break
			}
		}
		if n := s.activeTerm(); n != nil {
			n.RequestFocus(false)
		}
	case term.NextTab:
		return tab(at + 1)
	case term.PrevTab:
		return tab(at - 1)
	case term.GoToTab:
		return tab(int(arg[0] - '1'))
	case term.SplitRight, term.SplitDown:
		if u.mobile() {
			return false
		}
		u.splitTerm(s, t, a == term.SplitDown)
	case term.ZoomPart:
		return s.zoomPart()
	case term.GoToPart:
		return s.goPart(key.Name(arg))
	case term.FindText:
		ts.openFind(t)
	case term.FindNext, term.FindPrev:
		if ts.findText() == "" {
			ts.openFind(t)
			return true
		}
		ts.find(t, map[bool]int{true: 1, false: -1}[a == term.FindNext])
	case term.ZoomIn:
		u.termFont(1)
	case term.ZoomOut:
		u.termFont(-1)
	case term.ZoomReset:
		u.termFont(defaultTermFont - u.data.Settings.TermFontSize)
	case term.FullScreen:
		if u.class != expanded {
			return false
		}
		u.shell.dockMax = !u.shell.dockMax
	case term.OpenURL:
		if u.plat.OpenURL != nil {
			if err := u.plat.OpenURL(arg); err != nil {
				u.toastErr(errText(err))
			}
		}
	}
	return true
}

// termMenu is the terminal's right-click menu.
func (u *UI) termMenu(s *Session, t *term.Terminal, url string) {
	act := func(a term.Action) func() { return func() { u.termAction(s, t, a, "") } }
	p := &popupMenu{}
	if url != "" {
		if u.plat.OpenURL != nil {
			p.add("term.openlink", "", func() { u.termAction(s, t, term.OpenURL, url) })
		}
		p.add("term.copylink", "", func() { u.pendingCopy = url })
		p.sep()
	}
	p.add("action.copy", "Ctrl+Shift+C", func() { u.pendingCopy = t.SelectionText() }).Disabled = !t.HasSelection()
	p.add("term.paste", "Ctrl+Shift+V", func() { u.pendingPaste = t }).Disabled = t.ReadOnly
	p.add("term.selectall", "Ctrl+Shift+A", t.SelectAll)
	p.sep()
	p.add("term.find", "Ctrl+Shift+F", act(term.FindText))
	p.add("term.readonly", "", func() { t.ReadOnly = !t.ReadOnly }).Checked = t.ReadOnly
	p.sep()
	p.add("term.zoomin", "Ctrl++", act(term.ZoomIn))
	p.add("term.zoomout", "Ctrl+−", act(term.ZoomOut))
	p.add("term.zoomreset", "Ctrl+0", act(term.ZoomReset))
	p.sep()
	if !u.mobile() {
		p.add("term.splitright", "Ctrl+Shift+E", act(term.SplitRight)).Disabled = !u.canSplit(s, t, false)
		p.add("term.splitdown", "Ctrl+Shift+O", act(term.SplitDown)).Disabled = !u.canSplit(s, t, true)
	}
	p.add("term.newtab", "Ctrl+Shift+T", act(term.NewTab))
	if g := s.frontGroup(); g != nil && g.split() {
		p.add("term.zoompart", "Ctrl+Shift+X", act(term.ZoomPart)).Checked = g.zoom != nil
		p.add("term.closepart", "Ctrl+Shift+W", act(term.CloseTab))
	} else {
		p.add("term.closetab", "Ctrl+Shift+W", act(term.CloseTab))
	}
	if u.class == expanded {
		p.add("term.fullscreen", "F11", act(term.FullScreen)).Checked = u.shell.dockMax
	}
	p.sep()
	p.add("term.preferences", "", func() { u.navigateRoot(PageSettings) })
	p.after = func() { t.RequestFocus(false) }
	u.openModal(p)
}

// --- popup menu ---------------------------------------------------------------

type popupItem struct {
	Label, Keys       string
	Disabled, Checked bool
	Action            func() // nil for a separator
	click             widget.Clickable
}

// popupMenu is a compact menu that opens at the mouse pointer.
type popupMenu struct {
	items []*popupItem
	at    *f32.Point // where it opened
	list  widget.List
	after func() // runs when the menu closes
	// keepFocus leaves the keyboard where it is.
	keepFocus bool
	width     unit.Dp // 0 = 290
	frame     bool    // absorbs clicks between the items
}

func (p *popupMenu) add(label, keys string, f func()) *popupItem {
	it := &popupItem{Label: i18n.T(label), Keys: keys, Action: f}
	p.items = append(p.items, it)
	return it
}

func (p *popupMenu) sep() { p.items = append(p.items, &popupItem{}) }

func (p *popupMenu) Layout(gtx C, u *UI) D {
	th := u.th
	if p.at == nil {
		at := u.pointerAt
		p.at = &at
		if !p.keepFocus {
			gtx.Execute(key.FocusCmd{}) // typing must not reach the terminal behind it
		}
	}
	for _, it := range p.items {
		if it.Action != nil && it.click.Clicked(gtx) && !it.Disabled {
			if u.over == p {
				u.over = nil
			} else {
				u.modal = nil
			}
			if p.after != nil {
				p.after()
			}
			it.Action()
			return D{}
		}
	}
	side := unit.Dp(7)
	if u.mobile() { // room for fingers, and no shortcuts to show
		side = 12
		for _, it := range p.items {
			it.Keys = ""
		}
	}
	full := gtx.Constraints.Max
	width := p.width
	if width == 0 {
		width = 290
	}
	w := min(gtx.Dp(width), full.X)
	gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, full.Y-gtx.Dp(8))}
	rec := op.Record(gtx.Ops)
	dims := box(gtx, 10, th.P.Surface, th.P.Border, func(gtx C) D {
		return layout.Inset{Top: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
			p.list.Axis = layout.Vertical
			return p.list.Layout(gtx, len(p.items), func(gtx C, i int) D {
				it := p.items[i]
				if it.Action == nil {
					return layout.Inset{Top: 5, Bottom: 5}.Layout(gtx, func(gtx C) D { return divider(gtx, th) })
				}
				c, kc := th.P.Text, th.P.TextMuted
				if it.Disabled {
					c = th.P.TextMuted
					return th.Inset(side, 14, side, 34).Layout(gtx, func(gtx C) D { return popupRow(gtx, th, it, c, kc) })
				}
				return pressable(gtx, th, &it.click, 0, func(gtx C) D {
					return layout.Stack{}.Layout(gtx,
						layout.Stacked(func(gtx C) D {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return th.Inset(side, 14, side, 34).Layout(gtx, func(gtx C) D { return popupRow(gtx, th, it, c, kc) })
						}),
						layout.Expanded(func(gtx C) D {
							if !it.Checked {
								return D{}
							}
							return th.Start().Layout(gtx, func(gtx C) D {
								return layout.Inset{Left: 10, Right: 10}.Layout(gtx, func(gtx C) D { return drawIcon(gtx, icCheck, 16, th.P.Primary) })
							})
						}),
					)
				})
			})
		})
	})
	call := rec.Stop()
	gtx.Constraints.Max = full
	return u.popupAt(gtx, *p.at, dims.Size, &p.frame, call)
}

func popupRow(gtx C, th *Theme, it *popupItem, c, kc color.NRGBA) D {
	return th.Row(gtx, layout.Middle,
		flexed(1, func(gtx C) D { return Fill(gtx, func(gtx C) D { return th.Text(gtx, 14, it.Label, c, false) }) }),
		rigid(func(gtx C) D {
			if it.Keys == "" {
				return D{}
			}
			gtx.Locale = ltrLocale
			return th.Text(gtx, 12, it.Keys, kc, false)
		}),
	)
}

// --- find ---------------------------------------------------------------------

// findBar searches a terminal's text.
type findBar struct {
	t                *term.Terminal // nil when closed
	field            *Field
	prev, next, stop widget.Clickable
	miss             bool
	focus            bool
	tag              bool
}

func (ts *terminalScreen) openFind(t *term.Terminal) {
	f := &ts.search
	if f.field == nil {
		f.field = newField("", true)
	}
	f.t, f.miss, f.focus = t, false, true
	f.field.Editor.SetCaret(0, f.field.Editor.Len())
}

func (ts *terminalScreen) findText() string {
	if ts.search.field == nil {
		return ""
	}
	return ts.search.field.Editor.Text()
}

func (ts *terminalScreen) find(t *term.Terminal, dir int) {
	q := ts.findText()
	ts.search.miss = q != "" && !t.Find(q, dir)
}

// closeFind closes the find bar and gives the terminal its focus back.
func (ts *terminalScreen) closeFind() bool {
	t := ts.search.t
	if t == nil {
		return false
	}
	ts.search.t = nil
	t.RequestFocus(false)
	return true
}

// layoutFind draws the find bar over the terminal's top edge.
func (ts *terminalScreen) layoutFind(gtx C, u *UI, t *term.Terminal) {
	th, f := u.th, &ts.search
	if f.t != t {
		return
	}
	if f.focus {
		gtx.Execute(key.FocusCmd{Tag: &f.field.Editor})
		f.focus = false
	}
	f.field.Hint = i18n.T("term.findhint")
	for {
		ev, ok := f.field.Editor.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.SubmitEvent:
			ts.find(t, -1) // up, toward older output, like gnome-terminal
		case widget.ChangeEvent:
			t.ClearSelection()
			ts.find(t, -1)
		}
		gtx.Execute(op.InvalidateCmd{}) // the terminal under the bar was drawn before
	}
	if f.prev.Clicked(gtx) {
		gtx.Execute(op.InvalidateCmd{})
		ts.find(t, -1)
	}
	if f.next.Clicked(gtx) {
		gtx.Execute(op.InvalidateCmd{})
		ts.find(t, 1)
	}
	if f.stop.Clicked(gtx) {
		ts.closeFind()
		return
	}
	f.field.Err = ""
	if f.miss {
		f.field.Err = " "
	}
	th.TopEnd().Layout(gtx, func(gtx C) D {
		return layout.UniformInset(8).Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(360))
			m := op.Record(gtx.Ops)
			dims := card(gtx, th, func(gtx C) D {
				return layout.UniformInset(6).Layout(gtx, func(gtx C) D {
					return th.Row(gtx, layout.Middle,
						flexed(1, func(gtx C) D { return f.field.box(gtx, th) }),
						rigid(func(gtx C) D {
							return tipButton(gtx, th, &f.prev, icCollapse{}, 20, 34, th.P.TextSec, i18n.T("tip.prev"))
						}),
						rigid(func(gtx C) D { return tipButton(gtx, th, &f.next, icExpand, 20, 34, th.P.TextSec, i18n.T("tip.next")) }),
						rigid(func(gtx C) D {
							return tipButton(gtx, th, &f.stop, icClose, 18, 34, th.P.TextSec, i18n.T("action.close"))
						}),
					)
				})
			})
			call := m.Stop()
			absorb(gtx, dims.Size, &f.tag)
			call.Add(gtx.Ops)
			return dims
		})
	})
}

// icCollapse is icExpand pointing up.
type icCollapse struct{}

func (icCollapse) Layout(gtx C, c color.NRGBA) D {
	m := op.Record(gtx.Ops)
	d := icExpand.Layout(gtx, c)
	call := m.Stop()
	h := float32(d.Size.Y)
	defer op.Affine(f32.NewAffine2D(1, 0, 0, 0, -1, h)).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	return d
}

// --- pointer ------------------------------------------------------------------

// watchInput runs at the start of a frame. Clicks are handled while laying
// out, after parts of the frame were drawn, so a press or release always gets
// a second frame: without it the old state stayed on screen until something
// else redrew the window (switching terminal tabs took up to 3 seconds).
//
// Scrolling is asked for without a range: that shows that somebody is there
// and leaves the distance to the lists below. Taking it, as any range does,
// turns off the mouse wheel in the whole window.
func (u *UI) watchInput(gtx C) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &u.lastActivity, Kinds: pointer.Press | pointer.Release | pointer.Scroll})
		if !ok {
			return
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		if e.Kind != pointer.Release {
			u.lastActivity = u.now
			u.noteSoon()
		}
		if e.Kind != pointer.Scroll {
			u.pointerAt = e.Position.Sub(f32.Pt(0, float32(u.title.h)))
			gtx.Execute(op.InvalidateCmd{})
		}
	}
}

// watchArea covers the window for watchInput, without taking the events.
func (u *UI) watchArea(gtx C) {
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &u.lastActivity)
}
