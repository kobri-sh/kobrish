package ui

import (
	"image"
	"image/color"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
)

// The bar at the top of a desktop window holds the tabs of the open servers,
// as a browser does. Where the app draws the window's title bar
// (Platform.OwnTitle), this is it: it has the window's buttons, and its empty
// parts move the window. It stays above dialogs and the lock screen, so the
// window can always be moved and closed.

const titleH = 44 // dp

type titleBar struct {
	own       bool // the system draws no title bar
	maximized bool
	h         int           // height in the last frame (px)
	act       system.Action // asked for with a button

	find          widget.Clickable
	min, max, cls widget.Clickable
	cover         bool // tag: over the tabs while a dialog is open
}

// SetWindow says how the window is: own means that the app has to draw the
// title bar.
func (u *UI) SetWindow(own, maximized bool) {
	u.title.own, u.title.maximized = own, maximized
}

// WindowAction is what a button of the title bar asked for since the last call.
func (u *UI) WindowAction() system.Action {
	a := u.title.act
	u.title.act = 0
	return a
}

// OwnTitle reports whether the app should draw the window's title bar.
func (u *UI) OwnTitle() bool { return u.plat.OwnTitle && !u.prefs.SysTitle }

// tabsOnTop reports that the open servers are tabs in the bar, not a strip
// above the files.
func (u *UI) tabsOnTop() bool {
	return u.class == expanded || u.class == medium && u.title.own
}

// titleHeight is the height (px) of the bar, 0 when there is none.
func (u *UI) titleHeight(gtx C) int {
	if u.title.own || u.class == expanded && !u.locked {
		return gtx.Dp(titleH)
	}
	return 0
}

func titleBg(th *Theme) color.NRGBA {
	if th.Dark {
		return th.P.SurfaceAlt
	}
	return rgb(0xDFE5E7)
}

func (u *UI) layoutTitle(gtx C) {
	th, t := u.th, &u.title
	size := image.Pt(gtx.Constraints.Max.X, t.h)
	gtx.Constraints = layout.Exact(size)
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	fill(gtx, image.Rectangle{Max: size}, titleBg(th))
	if t.own { // beneath the tabs and the buttons, which take their clicks
		area := clip.Rect{Max: size}.Push(gtx.Ops)
		system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
		area.Pop()
	}
	if t.find.Clicked(gtx) {
		u.openSwitcher(swAll)
	}

	m := op.Record(gtx.Ops)
	wgtx := gtx
	wgtx.Constraints.Min = image.Point{}
	bd := u.windowButtons(wgtx)
	buttons := m.Stop()

	tabs := !u.locked && u.tabsOnTop()
	th.Inset(0, 0, 0, 8).Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min = gtx.Constraints.Max
		return th.Row(gtx, layout.Middle,
			flexed(1, func(gtx C) D {
				if tabs {
					return u.topTabs(gtx)
				}
				return th.Row(gtx, layout.Middle,
					spacerW(6),
					rigid(func(gtx C) D { return drawIcon(gtx, icTerminal, 18, th.P.Primary) }),
					spacerW(8),
					rigid(func(gtx C) D { return th.Text(gtx, 14, i18n.T("app.name"), th.P.TextSec, true) }),
				)
			}),
			rigid(func(gtx C) D {
				if !tabs || len(u.sessions)+len(u.data.Hosts) == 0 {
					return D{}
				}
				return tipButton(gtx, th, &t.find, icSearch, 20, 36, th.P.TextSec, i18n.T("top.search"))
			}),
			spacerW(6),
			rigid(func(gtx C) D { return D{Size: image.Pt(bd.Size.X, 0)} }),
		)
	})
	if !u.locked {
		u.coverTitle(gtx, size)
	}
	at := image.Pt(size.X-bd.Size.X, (size.Y-bd.Size.Y)/2)
	if th.RTL {
		at.X = 0
	}
	defer op.Offset(at).Push(gtx.Ops).Pop()
	buttons.Add(gtx.Ops)
}

// coverTitle keeps clicks from the tabs while something is open over the page.
// A menu closes with them, as with any click beside it.
func (u *UI) coverTitle(gtx C, size image.Point) {
	if u.modal == nil && u.over == nil {
		return
	}
	t := &u.title
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &t.cover)
	if u.modal != nil && !u.popupOpen() {
		fill(gtx, image.Rectangle{Max: size}, u.th.P.Scrim)
		if t.own {
			system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
		}
	}
	area.Pop()
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &t.cover, Kinds: pointer.Press | pointer.Release})
		if !ok {
			return
		}
		if e, ok := ev.(pointer.Event); ok && e.Kind == pointer.Release {
			if u.over != nil {
				u.over = nil
			} else if u.modal != nil {
				u.clickBeside()
			}
			gtx.Execute(op.InvalidateCmd{})
			return
		}
	}
}

// windowButtons are the window's own: minimize, maximize and close.
func (u *UI) windowButtons(gtx C) D {
	th, t := u.th, &u.title
	if !t.own {
		return D{}
	}
	for _, b := range []struct {
		c *widget.Clickable
		a system.Action
	}{{&t.min, system.ActionMinimize}, {&t.max, system.ActionMaximize}, {&t.cls, system.ActionClose}} {
		if !b.c.Clicked(gtx) {
			continue
		}
		if t.act = b.a; b.c == &t.max && t.maximized {
			t.act = system.ActionUnmaximize
		}
	}
	big, tip := Icon(icWinMax{}), i18n.T("tip.maximize")
	if t.maximized {
		big, tip = icWinRestore{}, i18n.T("tip.restore")
	}
	btn := func(c *widget.Clickable, ic Icon, tip string) layout.FlexChild {
		return rigid(func(gtx C) D { return tipButton(gtx, th, c, ic, 16, 36, th.P.Text, tip) })
	}
	return th.Row(gtx, layout.Middle,
		btn(&t.min, icWinMin{}, i18n.T("tip.minimize")),
		btn(&t.max, big, tip),
		btn(&t.cls, icClose, i18n.T("tip.closewin")),
		spacerW(6),
	)
}

// windowEdge draws a thin line around a window without the system's frame:
// it has no shadow, and would run into what is behind it.
func (u *UI) windowEdge(gtx C) {
	if !u.title.own || u.title.maximized {
		return
	}
	s, w := gtx.Constraints.Max, max(1, gtx.Dp(1))
	c := u.th.P.TextMuted
	fill(gtx, image.Rect(0, 0, s.X, w), c)
	fill(gtx, image.Rect(0, s.Y-w, s.X, s.Y), c)
	fill(gtx, image.Rect(0, 0, w, s.Y), c)
	fill(gtx, image.Rect(s.X-w, 0, s.X, s.Y), c)
}

// topTab draws the shape of a tab: the open one is joined to the page below.
func topTab(gtx C, r image.Rectangle, c color.NRGBA) {
	rad := gtx.Dp(10)
	rr := clip.RRect{Rect: r, NW: rad, NE: rad}
	paint.FillShape(gtx.Ops, c, rr.Op(gtx.Ops))
}

type (
	icWinMin     struct{}
	icWinMax     struct{}
	icWinRestore struct{}
)

func winIcon(gtx C, draw func(s, w float32)) D {
	sz := gtx.Constraints.Min.X
	if sz == 0 {
		sz = gtx.Dp(unit.Dp(16))
	}
	draw(float32(sz), max(1, float32(sz)*0.09))
	return D{Size: image.Pt(sz, sz)}
}

func (icWinMin) Layout(gtx C, c color.NRGBA) D {
	return winIcon(gtx, func(s, w float32) {
		fill(gtx, image.Rect(int(s*.16), int(s*.5), int(s*.84), int(s*.5+max(1, w))), c)
	})
}

func (icWinMax) Layout(gtx C, c color.NRGBA) D {
	return winIcon(gtx, func(s, w float32) {
		strokeRRect(gtx, image.Rect(int(s*.18), int(s*.18), int(s*.82), int(s*.82)), int(s*.1), w, c)
	})
}

func (icWinRestore) Layout(gtx C, c color.NRGBA) D {
	return winIcon(gtx, func(s, w float32) {
		strokeRRect(gtx, image.Rect(int(s*.16), int(s*.32), int(s*.68), int(s*.84)), int(s*.1), w, c)
		// The window behind, where it shows.
		a, b, e := int(s*.32), int(s*.16), int(s*.84)
		t := int(max(1, w))
		fill(gtx, image.Rect(a, b, e, b+t), c)
		fill(gtx, image.Rect(e-t, b, e, int(s*.68)), c)
	})
}
