package ui

import (
	"image"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"

	"github.com/kobri-sh/kobrish/pkg/i18n"
)

// paneView is how the desktop file page shows its two panes. Each session has
// its own (Session.panes), which starts as minLocal and isn't saved.
type paneView int

const (
	bothPanes paneView = iota
	maxRemote          // only the server's files, without the usage card
	maxLocal
	minRemote // folded to a strip at the side
	minLocal
)

// hides reports whether v hides the files of the local or the server's pane.
func (v paneView) hides(local bool) bool {
	if local {
		return v == maxRemote || v == minLocal
	}
	return v == maxLocal || v == minRemote
}

// maximized reports whether one pane has the page for itself.
func (v paneView) maximized() bool { return v == maxRemote || v == maxLocal }

// setPanes changes the view. The keyboard goes to b, or to the other pane when
// v hides b.
func (u *UI) setPanes(v paneView, b, other *Browser) {
	if u.active == nil {
		return
	}
	if v.maximized() && !u.active.panes.maximized() {
		u.active.panesWas = u.active.panes
	}
	u.active.panes = v
	if v.hides(b.sess == nil) {
		b, other = other, b
	}
	if other != nil && v.hides(other.sess == nil) {
		other.pathEd.on = false // Esc would close it unseen
	}
	if b != nil {
		u.usePane(b)
		b.focusPane()
	}
	u.plat.Invalidate()
}

// paneButtons handles a pane's minimize and maximize buttons.
func (u *UI) paneButtons(gtx C, b, other *Browser) {
	minV := minRemote
	if b.sess == nil {
		minV = minLocal
	}
	if b.maxBtn.Clicked(gtx) || doubleClicked(gtx, &b.titleClick) {
		u.toggleMax(b, other)
		gtx.Execute(op.InvalidateCmd{}) // the terminal beside it was already decided on
	}
	if b.minBtn.Clicked(gtx) {
		u.setPanes(minV, b, other)
	}
}

// toggleMax gives the whole page to pane b, or brings back what was there.
func (u *UI) toggleMax(b, other *Browser) {
	if u.active == nil {
		return
	}
	v := maxRemote
	if b.sess == nil {
		v = maxLocal
	}
	if u.active.panes == v {
		v = u.active.panesWas
		if v.hides(b.sess == nil) {
			v = bothPanes
		}
	}
	u.setPanes(v, b, other)
}

// paneStrip is a minimized pane: its icon and title, which bring it back.
func (u *UI) paneStrip(gtx C, b, other *Browser) D {
	th := u.th
	if b == nil {
		return D{}
	}
	if b.strip.Clicked(gtx) {
		u.setPanes(bothPanes, b, other)
	}
	title, icon := paneTitle(b)
	gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(40), gtx.Constraints.Max.Y))
	return pressable(gtx, th, &b.strip, 16, func(gtx C) D {
		return card(gtx, th, func(gtx C) D {
			gtx.Constraints.Min = gtx.Constraints.Max
			return layout.Inset{Top: 14, Bottom: 14}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
					rigid(func(gtx C) D { return drawIcon(gtx, icon, 18, th.P.TextSec) }),
					spacerH(12),
					flexed(1, func(gtx C) D {
						return sideways(gtx, func(gtx C) D { return th.Text(gtx, 14, title, th.P.Text, true) })
					}),
				)
			})
		})
	})
}

// paneTitle is a pane's heading and icon.
func paneTitle(b *Browser) (string, Icon) {
	if b.sess != nil {
		return i18n.F("pane.remote", b.sess.Host.Title()), icLanguage
	}
	return i18n.T("pane.local"), icComputer
}

// sideways lays out w turned a quarter clockwise, so that it reads downwards.
func sideways(gtx C, w layout.Widget) D {
	c := gtx
	c.Constraints = layout.Constraints{Max: image.Pt(gtx.Constraints.Max.Y, gtx.Constraints.Max.X)}
	m := op.Record(gtx.Ops)
	d := w(c)
	call := m.Stop()
	// (x, y) goes to (height-y, x).
	defer op.Affine(f32.NewAffine2D(0, -1, float32(d.Size.Y), 1, 0, 0)).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	return D{Size: image.Pt(d.Size.Y, d.Size.X)}
}
