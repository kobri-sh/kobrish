package ui

import (
	"image"
	"image/color"
	"math"
	"time"
	"unicode"

	"gioui.org/f32"
	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

var (
	rigid   = layout.Rigid
	flexed  = layout.Flexed
	spacerW = func(dp unit.Dp) layout.FlexChild { return layout.Rigid(layout.Spacer{Width: dp}.Layout) }
	spacerH = func(dp unit.Dp) layout.FlexChild { return layout.Rigid(layout.Spacer{Height: dp}.Layout) }
)

// --- primitives -----------------------------------------------------------

func fill(gtx C, r image.Rectangle, c color.NRGBA) {
	defer clip.Rect(r).Push(gtx.Ops).Pop()
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

func fillRRect(gtx C, r image.Rectangle, radius int, c color.NRGBA) {
	paint.FillShape(gtx.Ops, c, clip.UniformRRect(r, radius).Op(gtx.Ops))
}

func strokeRRect(gtx C, r image.Rectangle, radius int, width float32, c color.NRGBA) {
	rr := clip.UniformRRect(r, radius)
	paint.FillShape(gtx.Ops, c, clip.Stroke{Path: rr.Path(gtx.Ops), Width: width}.Op())
}

func fillCircle(gtx C, center image.Point, r int, c color.NRGBA) {
	rect := image.Rect(center.X-r, center.Y-r, center.X+r, center.Y+r)
	paint.FillShape(gtx.Ops, c, clip.Ellipse(rect).Op(gtx.Ops))
}

// box draws a rounded background (and optional border) behind w.
func box(gtx C, radius unit.Dp, bg, border color.NRGBA, w layout.Widget) D {
	return layout.Background{}.Layout(gtx, func(gtx C) D {
		sz := gtx.Constraints.Min
		r := image.Rectangle{Max: sz}
		rad := gtx.Dp(radius)
		if bg.A > 0 {
			fillRRect(gtx, r, rad, bg)
		}
		if border.A > 0 {
			bw := float32(gtx.Dp(1))
			strokeRRect(gtx, r.Inset(int(bw/2)), rad, bw, border)
		}
		return D{Size: sz}
	}, w)
}

// pad applies a uniform inset.
func pad(gtx C, dp unit.Dp, w layout.Widget) D { return layout.UniformInset(dp).Layout(gtx, w) }

// hoverOverlay tints a pressed/hovered clickable area.
func hoverOverlay(gtx C, th *Theme, click *widget.Clickable, size image.Point, radius unit.Dp) {
	if click.Pressed() {
		fillRRect(gtx, image.Rectangle{Max: size}, gtx.Dp(radius), th.P.Press)
	} else if click.Hovered() {
		fillRRect(gtx, image.Rectangle{Max: size}, gtx.Dp(radius), th.P.Hover)
	}
}

// focusRing outlines a button that has the keyboard focus. Only Tab gives a
// button the focus (a click doesn't), so mouse and touch users never see it.
func focusRing(gtx C, th *Theme, click *widget.Clickable, size image.Point, radius unit.Dp) {
	if gtx.Focused(click) {
		strokeRRect(gtx, image.Rectangle{Max: size}.Inset(gtx.Dp(1)), gtx.Dp(radius), float32(gtx.Dp(2)), th.P.Primary)
	}
}

// pressable wraps w in click with a hover/press highlight.
func pressable(gtx C, th *Theme, click *widget.Clickable, radius unit.Dp, w layout.Widget) D {
	dims := clickUnder(gtx, click, w)
	hoverOverlay(gtx, th, click, dims.Size, radius)
	focusRing(gtx, th, click, dims.Size, radius)
	return dims
}

// clickUnder makes w clickable without making w's own buttons children of
// the click area. Gio delivers a press to the hit area and all enclosing
// areas, so a button nested inside click.Layout would also click the row
// or card around it. Here the click area is a sibling registered beneath
// w's content: buttons inside w take their taps, the rest of w falls
// through to click.
func clickUnder(gtx C, click *widget.Clickable, w layout.Widget) D {
	m := op.Record(gtx.Ops)
	dims := w(gtx)
	call := m.Stop()
	cgtx := gtx
	cgtx.Constraints = layout.Exact(dims.Size)
	click.Layout(cgtx, func(gtx C) D {
		pointer.CursorPointer.Add(gtx.Ops)
		return D{Size: dims.Size}
	})
	call.Add(gtx.Ops)
	return dims
}

// contextArea makes the area of w a target for right-clicks (see rightClicked). Handlers inside
// it, such as a Clickable, keep getting their own events.
func contextArea(gtx C, tag *bool, w layout.Widget) D {
	m := op.Record(gtx.Ops)
	dims := w(gtx)
	call := m.Stop()
	defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, tag)
	call.Add(gtx.Ops)
	return dims
}

// rightClicked reports a secondary-button press in a contextArea.
func rightClicked(gtx C, tag *bool) bool {
	hit := false
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press})
		if !ok {
			return hit
		}
		if pe, ok := ev.(pointer.Event); ok && pe.Buttons.Contain(pointer.ButtonSecondary) {
			hit = true
		}
	}
}

// --- buttons ---------------------------------------------------------------

func iconButton(gtx C, th *Theme, click *widget.Clickable, ic Icon, c color.NRGBA) D {
	return iconButtonSized(gtx, th, click, ic, 24, 44, c)
}

// tipButton is an icon button whose meaning label shows as a tooltip.
func tipButton(gtx C, th *Theme, click *widget.Clickable, ic Icon, icon, target unit.Dp, c color.NRGBA, label string) D {
	dims := iconButtonSized(gtx, th, click, ic, icon, target, c)
	tooltip(gtx, th, click, dims.Size, label, false)
	return dims
}

// tipState follows the button the pointer rests on, for its tooltip.
type tipState struct {
	click *widget.Clickable
	since time.Time
	seen  bool // drawn this frame, so it stays
}

// tipDelay is how long the pointer has to rest on a button for its tooltip.
const tipDelay = 600 * time.Millisecond

// tipFrame forgets a tooltip whose button wasn't hovered in the last frame.
func (t *Theme) tipFrame() {
	if !t.tip.seen {
		t.tip = tipState{}
	}
	t.tip.seen = false
}

// tooltip shows label under a button of the given size once the pointer has rested on it,
// on top of everything (op.Defer). Waiting costs one frame, not one per pointer move. The
// label lines up with the button's end, where toolbars are, so it stays in the window.
// Touch screens have no pointer to rest, so no tooltips. atStart lines it up with the button's
// start, for one at the window's start edge.
func tooltip(gtx C, th *Theme, click *widget.Clickable, size image.Point, label string, atStart bool) {
	if th.Touch || label == "" || !click.Hovered() || click.Pressed() {
		return
	}
	if th.tip.click != click {
		th.tip = tipState{click: click, since: gtx.Now}
	}
	th.tip.seen = true
	if at := th.tip.since.Add(tipDelay); gtx.Now.Before(at) {
		gtx.Execute(op.InvalidateCmd{At: at})
		return
	}
	m := op.Record(gtx.Ops)
	lgtx := gtx
	lgtx.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(320), gtx.Dp(200))}
	dims := box(lgtx, 6, th.P.Text, color.NRGBA{}, func(gtx C) D {
		return layout.Inset{Top: 4, Bottom: 4, Left: 8, Right: 8}.Layout(gtx, func(gtx C) D {
			return th.Text(gtx, 12, label, th.P.Surface, false)
		})
	})
	call := m.Stop()
	x := size.X - dims.Size.X
	if th.RTL != atStart {
		x = 0
	}
	m = op.Record(gtx.Ops)
	op.Offset(image.Pt(x, size.Y+gtx.Dp(4))).Add(gtx.Ops)
	call.Add(gtx.Ops)
	op.Defer(gtx.Ops, m.Stop())
}

func iconButtonSized(gtx C, th *Theme, click *widget.Clickable, ic Icon, icon, target unit.Dp, c color.NRGBA) D {
	return click.Layout(gtx, func(gtx C) D {
		s := gtx.Dp(target)
		gtx.Constraints = layout.Exact(image.Pt(s, s))
		if click.Pressed() || click.Hovered() {
			dark := th.Dark || int(c.R)+int(c.G)+int(c.B) > 3*0xA0 // a light icon is on something dark
			tint := withAlpha(th.P.Text, 0x14)
			switch {
			case dark && click.Pressed():
				tint = DarkPalette.Press
			case dark:
				tint = argb(0x05FFFFFF)
			case click.Pressed():
				tint.A = 0x24
			}
			fillCircle(gtx, image.Pt(s/2, s/2), s/2, tint)
		}
		pointer.CursorPointer.Add(gtx.Ops)
		focusRing(gtx, th, click, image.Pt(s, s), target/2)
		return layout.Center.Layout(gtx, func(gtx C) D { return drawIcon(gtx, ic, icon, c) })
	})
}

type btnKind int

const (
	btnFilled btnKind = iota
	btnTonal
	btnOutline
	btnText
	btnDanger
	btnDangerText // a red text button (Reset in the settings)
)

func button(gtx C, th *Theme, click *widget.Clickable, kind btnKind, ic Icon, label string) D {
	var bg, fg, border color.NRGBA
	switch kind {
	case btnFilled:
		bg, fg = th.P.Primary, th.P.OnPrimary
	case btnTonal:
		bg, fg = th.P.PrimarySoft, th.P.Primary
	case btnOutline:
		fg, border = th.P.Text, th.P.Border
	case btnText:
		fg = th.P.Primary
	case btnDanger:
		bg, fg = th.P.Danger, color.NRGBA{255, 255, 255, 255}
	case btnDangerText:
		fg = th.P.Danger
	}
	if !gtx.Enabled() {
		bg, fg = th.P.SurfaceAlt, th.P.TextMuted
	}
	gtx.Constraints.Min.Y = 0 // a tall row must not stretch it
	return pressable(gtx, th, click, 12, func(gtx C) D {
		return box(gtx, 12, bg, border, func(gtx C) D {
			gtx.Constraints.Min.Y = gtx.Dp(40)
			return th.Inset(0, 16, 0, 14).Layout(gtx, func(gtx C) D {
				return layout.Center.Layout(gtx, func(gtx C) D {
					return th.Row(gtx, layout.Middle,
						rigid(func(gtx C) D {
							if ic == nil {
								return D{}
							}
							return th.Inset(0, 8, 0, 0).Layout(gtx, func(gtx C) D { return drawIcon(gtx, ic, 18, fg) })
						}),
						rigid(func(gtx C) D { return th.Text(gtx, 14, label, fg, true) }),
					)
				})
			})
		})
	})
}

// segmented draws pill tabs; returns dims. clicks must have len(labels).
func segmented(gtx C, th *Theme, clicks []widget.Clickable, labels []string, selected int) D {
	return box(gtx, 22, th.P.SurfaceAlt, color.NRGBA{}, func(gtx C) D {
		return pad(gtx, 4, func(gtx C) D {
			children := make([]layout.FlexChild, len(labels))
			for i := range labels {
				i := i
				children[i] = flexed(1, func(gtx C) D {
					return clicks[i].Layout(gtx, func(gtx C) D {
						pointer.CursorPointer.Add(gtx.Ops)
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						gtx.Constraints.Min.Y = gtx.Dp(40)
						sel := i == selected
						bg := color.NRGBA{}
						if sel {
							bg = th.P.Surface
						}
						defer focusRing(gtx, th, &clicks[i], gtx.Constraints.Min, 18)
						return box(gtx, 18, bg, color.NRGBA{}, func(gtx C) D {
							c := th.P.TextSec
							if sel {
								c = th.P.Text
								// Accent underline like the mockup.
								size := gtx.Constraints.Min
								w, h := gtx.Dp(18), gtx.Dp(3)
								x, y := (size.X-w)/2, size.Y-h-gtx.Dp(3)
								fillRRect(gtx, image.Rect(x, y, x+w, y+h), h/2, th.P.Primary)
							}
							return layout.Center.Layout(gtx, func(gtx C) D { return th.Text(gtx, 15, labels[i], c, sel) })
						})
					})
				})
			}
			return th.Row(gtx, layout.Middle, children...)
		})
	})
}

// --- tiles, fab, ring --------------------------------------------------------

func tile(gtx C, th *Theme, click *widget.Clickable, ic Icon, label string, col [3]color.NRGBA) D {
	return pressable(gtx, th, click, 16, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return box(gtx, 16, col[0], col[1], func(gtx C) D {
			return layout.Inset{Top: 10, Bottom: 10, Left: 4, Right: 4}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
					rigid(func(gtx C) D {
						return layout.Center.Layout(gtx, func(gtx C) D {
							s := gtx.Dp(52)
							fillCircle(gtx, image.Pt(s/2, s/2), s/2, col[2])
							gtx.Constraints = layout.Exact(image.Pt(s, s))
							return layout.Center.Layout(gtx, func(gtx C) D {
								return drawIcon(gtx, ic, 28, color.NRGBA{255, 255, 255, 255})
							})
						})
					}),
					spacerH(8),
					rigid(func(gtx C) D {
						return layout.Center.Layout(gtx, func(gtx C) D { return th.Text(gtx, 13, label, th.P.Text, false) })
					}),
				)
			})
		})
	})
}

func fab(gtx C, th *Theme, click *widget.Clickable, ic Icon) D {
	return click.Layout(gtx, func(gtx C) D {
		s := gtx.Dp(58)
		// Soft shadow.
		fillCircle(gtx, image.Pt(s/2, s/2+gtx.Dp(3)), s/2, withAlpha(color.NRGBA{}, 0x30))
		c := th.P.Primary
		if click.Hovered() || click.Pressed() {
			c = th.P.PrimaryHi
		}
		fillCircle(gtx, image.Pt(s/2, s/2), s/2, c)
		if gtx.Focused(click) {
			strokeRRect(gtx, image.Rect(0, 0, s, s), s/2, float32(gtx.Dp(3)), th.P.Text)
		}
		pointer.CursorPointer.Add(gtx.Ops)
		gtx.Constraints = layout.Exact(image.Pt(s, s))
		return layout.Center.Layout(gtx, func(gtx C) D { return drawIcon(gtx, ic, 30, th.P.OnPrimary) })
	})
}

// ring draws the storage ring with a teal→blue gradient arc.
func ring(gtx C, th *Theme, frac float32, size, thick unit.Dp, from, to color.NRGBA, center layout.Widget) D {
	s := gtx.Dp(size)
	w := float32(gtx.Dp(thick))
	r := float32(s)/2 - w/2
	c := f32.Pt(float32(s)/2, float32(s)/2)
	arc := func(a, sweep float64) clip.PathSpec {
		var p clip.Path
		p.Begin(gtx.Ops)
		p.MoveTo(f32.Pt(c.X+r*float32(math.Cos(a)), c.Y+r*float32(math.Sin(a))))
		p.ArcTo(c, c, float32(sweep))
		return p.End()
	}
	// Track.
	paint.FillShape(gtx.Ops, th.P.RingTrack, clip.Stroke{Path: arc(0, 2*math.Pi), Width: w}.Op())
	if frac > 0 {
		if frac > 1 {
			frac = 1
		}
		sweep := 2 * math.Pi * float64(frac)
		start := -math.Pi / 2
		if th.RTL {
			sweep = -sweep
		}
		// A filled annulus sector rather than clip.Stroke: some renderers
		// (seen with SwiftShader on Android) leak the gradient outside a
		// stroked arc as faint vertical streaks inside the ring.
		ro, ri := r+w/2, r-w/2
		var p clip.Path
		p.Begin(gtx.Ops)
		p.MoveTo(f32.Pt(c.X+ro*float32(math.Cos(start)), c.Y+ro*float32(math.Sin(start))))
		p.ArcTo(c, c, float32(sweep))
		end0 := start + sweep
		p.LineTo(f32.Pt(c.X+ri*float32(math.Cos(end0)), c.Y+ri*float32(math.Sin(end0))))
		p.ArcTo(c, c, float32(-sweep))
		p.Close()
		st := clip.Outline{Path: p.End()}.Op().Push(gtx.Ops)
		paint.LinearGradientOp{
			Stop1: f32.Pt(c.X, 0), Color1: from,
			Stop2: f32.Pt(c.X, float32(s)), Color2: to,
		}.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		st.Pop()
		// Round caps.
		capR := int(w / 2)
		fillCircle(gtx, image.Pt(int(c.X), int(c.Y-r)), capR, from)
		end := start + sweep
		ex, ey := c.X+r*float32(math.Cos(end)), c.Y+r*float32(math.Sin(end))
		// Match the vertical gradient at the end point.
		fillCircle(gtx, image.Pt(int(ex), int(ey)), capR, mix(from, to, ey/float32(s)))
	}
	gtx.Constraints = layout.Exact(image.Pt(s, s))
	layout.Center.Layout(gtx, center)
	return D{Size: image.Pt(s, s)}
}

func progressBar(gtx C, th *Theme, frac float32, height unit.Dp, c color.NRGBA) D {
	w := gtx.Constraints.Max.X
	h := gtx.Dp(height)
	fillRRect(gtx, image.Rect(0, 0, w, h), h/2, th.P.RingTrack)
	if frac > 1 {
		frac = 1
	}
	if frac > 0 {
		fw := int(float32(w) * frac)
		if fw < h {
			fw = h
		}
		r := image.Rect(0, 0, fw, h)
		if th.RTL {
			r = image.Rect(w-fw, 0, w, h)
		}
		fillRRect(gtx, r, h/2, c)
	}
	return D{Size: image.Pt(w, h)}
}

func dot(gtx C, c color.NRGBA, size unit.Dp) D {
	s := gtx.Dp(size)
	fillCircle(gtx, image.Pt(s/2, s/2), s/2, c)
	return D{Size: image.Pt(s, s)}
}

func divider(gtx C, th *Theme) D {
	h := max(1, gtx.Dp(1))
	fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, h), th.P.Divider)
	return D{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

func vdivider(gtx C, th *Theme) D {
	w := max(1, gtx.Dp(1))
	fill(gtx, image.Rect(0, 0, w, gtx.Constraints.Min.Y), th.P.Divider)
	return D{Size: image.Pt(w, gtx.Constraints.Min.Y)}
}

// checkbox draws a rounded teal checkbox (state owned by the caller).
func checkbox(gtx C, th *Theme, click *widget.Clickable, checked bool) D {
	return click.Layout(gtx, func(gtx C) D {
		t := gtx.Dp(40)
		gtx.Constraints = layout.Exact(image.Pt(t, t))
		pointer.CursorPointer.Add(gtx.Ops)
		focusRing(gtx, th, click, image.Pt(t, t), 8)
		return layout.Center.Layout(gtx, func(gtx C) D { return checkMark(gtx, th, checked) })
	})
}

// checkRow is a checkbox with its label; all of it can be clicked.
func checkRow(gtx C, th *Theme, b *widget.Bool, label string) D {
	b.Update(gtx)
	return b.Layout(gtx, func(gtx C) D {
		pointer.CursorPointer.Add(gtx.Ops)
		return th.Inset(6, 0, 10, 0).Layout(gtx, func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				rigid(func(gtx C) D { return checkMark(gtx, th, b.Value) }), spacerW(10),
				flexed(1, func(gtx C) D {
					return Fill(gtx, func(gtx C) D { return th.Wrap(gtx, 14, label, th.P.Text) })
				}),
			)
		})
	})
}

func checkMark(gtx C, th *Theme, checked bool) D {
	s := gtx.Dp(20)
	r := image.Rect(0, 0, s, s)
	if checked {
		fillRRect(gtx, r, gtx.Dp(4), th.P.Primary)
		gtx.Constraints = layout.Exact(image.Pt(s, s))
		return layout.Center.Layout(gtx, func(gtx C) D { return drawIcon(gtx, icCheck, 16, th.P.OnPrimary) })
	}
	strokeRRect(gtx, r.Inset(gtx.Dp(1)), gtx.Dp(4), float32(gtx.Dp(2)), th.P.TextMuted)
	return D{Size: image.Pt(s, s)}
}

func toggle(gtx C, th *Theme, b *widget.Bool) D {
	sw := material.Switch(th.Theme, b, "")
	sw.Color.Enabled = th.P.Primary
	sw.Color.Disabled = th.P.TextMuted
	sw.Color.Track = withAlpha(th.P.TextMuted, 0x60)
	return th.Mirror(gtx, sw.Layout)
}

// sectionHeader renders "Title (n)" with an optional trailing action link.
func sectionHeader(gtx C, th *Theme, title string, action string, click *widget.Clickable) D {
	return th.Inset(18, 4, 8, 0).Layout(gtx, func(gtx C) D {
		return th.RowSpacing(gtx, layout.Middle, layout.SpaceBetween,
			flexed(1, func(gtx C) D { return Fill(gtx, func(gtx C) D { return th.Text(gtx, 17, title, th.P.Text, true) }) }),
			rigid(func(gtx C) D {
				if action == "" || click == nil {
					return D{}
				}
				return pressable(gtx, th, click, 8, func(gtx C) D {
					return th.Inset(4, 0, 4, 8).Layout(gtx, func(gtx C) D {
						return th.Row(gtx, layout.Middle,
							rigid(func(gtx C) D { return th.Text(gtx, 15, action, th.P.Primary, false) }),
							rigid(func(gtx C) D {
								return th.Mirror(gtx, func(gtx C) D { return drawIcon(gtx, icChevron, 20, th.P.TextMuted) })
							}),
						)
					})
				})
			}),
		)
	})
}

// card is the standard white rounded container.
func card(gtx C, th *Theme, w layout.Widget) D {
	return box(gtx, 16, th.P.Card, th.P.Border, w)
}

// emptyState centers an icon, title, hint and optional button.
func emptyState(gtx C, th *Theme, ic Icon, title, hint string, click *widget.Clickable, action string) D {
	return emptyStateBtn(gtx, th, ic, title, hint, click, icAdd, action)
}

// emptyStateBtn is emptyState with a chosen button icon (Retry uses refresh)
// and perhaps more buttons beside it.
func emptyStateBtn(gtx C, th *Theme, ic Icon, title, hint string, click *widget.Clickable, btnIcon Icon, action string, more ...layout.Widget) D {
	return layout.Center.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(420))
		return layout.UniformInset(24).Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				rigid(func(gtx C) D {
					s := gtx.Dp(76)
					fillCircle(gtx, image.Pt(s/2, s/2), s/2, th.P.PrimarySoft)
					gtx.Constraints = layout.Exact(image.Pt(s, s))
					return layout.Center.Layout(gtx, func(gtx C) D { return drawIcon(gtx, ic, 36, th.P.Primary) })
				}),
				spacerH(14),
				rigid(func(gtx C) D { return centered(gtx, th, 17, title, th.P.Text, true) }),
				spacerH(6),
				rigid(func(gtx C) D { return centered(gtx, th, 14, hint, th.P.TextSec, false) }),
				spacerH(16),
				rigid(func(gtx C) D {
					if click == nil {
						return D{}
					}
					row := []layout.FlexChild{rigid(func(gtx C) D { return button(gtx, th, click, btnFilled, btnIcon, action) })}
					var below []layout.FlexChild
					for i, w := range more {
						if i > 0 && gtx.Constraints.Max.X < gtx.Dp(360) { // a phone has room for two in a row
							below = append(below, spacerH(10), rigid(w))
							continue
						}
						row = append(row, spacerW(10), rigid(w))
					}
					rows := append([]layout.FlexChild{rigid(func(gtx C) D { return th.Row(gtx, layout.Middle, row...) })}, below...)
					return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, rows...)
				}),
			)
		})
	})
}

func centered(gtx C, th *Theme, size unit.Sp, s string, c color.NRGBA, bold bool) D {
	l := th.Label(size, s, c, bold)
	l.MaxLines = 0
	l.Alignment = text.Middle
	return l.Layout(gtx)
}

// --- text fields ---------------------------------------------------------------

// Field is a labeled outlined text input.
type Field struct {
	Editor   widget.Editor
	Label    string
	Hint     string
	Secret   bool
	Mono     bool
	LTR      bool          // force left-to-right input (hosts, paths, keys)
	reveal   gesture.Click // not a Clickable: Tab goes on to the next field
	visible  bool
	Err      string
	hadFocus bool
	menu     editMenu
	errShown bool   // Err is on screen,
	errText  string // for this text
}

func newField(label string, singleLine bool) *Field {
	f := &Field{Label: label}
	f.Editor.SingleLine = singleLine
	f.Editor.Submit = singleLine
	return f
}

// Text returns the trimmed content.
func (f *Field) Text() string { return trimSpace(f.Editor.Text()) }

func (f *Field) Layout(gtx C, th *Theme) D {
	// An error goes away once the text is corrected.
	switch {
	case f.Err == "":
		f.errShown = false
	case !f.errShown:
		f.errShown, f.errText = true, f.Editor.Text()
	case f.Editor.Text() != f.errText:
		f.Err, f.errShown = "", false
	}
	if f.Secret {
		f.Editor.InputHint = key.HintPassword // phone keyboards learn and suggest words otherwise
		f.menu.skip = 44
		for {
			e, ok := f.reveal.Update(gtx.Source)
			if !ok {
				break
			}
			if e.Kind == gesture.KindClick {
				f.visible = !f.visible
			}
		}
		if f.visible {
			f.Editor.Mask = 0
		} else {
			f.Editor.Mask = '•'
		}
	}
	return th.Col(gtx,
		rigid(func(gtx C) D {
			if f.Label == "" {
				return D{}
			}
			return th.Inset(0, 2, 6, 2).Layout(gtx, func(gtx C) D { return th.Text(gtx, 13, f.Label, th.P.TextSec, false) })
		}),
		rigid(func(gtx C) D { return f.box(gtx, th) }),
		rigid(func(gtx C) D {
			if f.Err == "" {
				return D{}
			}
			return th.Inset(4, 2, 0, 2).Layout(gtx, func(gtx C) D { return th.Wrap(gtx, 12, f.Err, th.P.Danger) })
		}),
	)
}

// box draws the input itself, without its label and error.
func (f *Field) box(gtx C, th *Theme) D { return f.boxPad(gtx, th, 11) }

func (f *Field) boxPad(gtx C, th *Theme, vpad unit.Dp) D {
	focused := gtx.Focused(&f.Editor)
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	border := th.P.Border
	if focused {
		border = th.P.Primary
	}
	if f.Err != "" {
		border = th.P.Danger
	}
	return box(gtx, 12, th.P.Surface, border, func(gtx C) D {
		return f.menu.Layout(gtx, th, &f.Editor, f.Secret && !f.visible, func(gtx C) D { return f.inner(gtx, th, vpad) })
	})
}

// inner is the editor and, for secrets, the eye button.
func (f *Field) inner(gtx C, th *Theme, vpad unit.Dp) D {
	return th.Inset(0, 4, 0, 14).Layout(gtx, func(gtx C) D {
		return th.Row(gtx, layout.Middle,
			flexed(1, func(gtx C) D {
				return layout.Inset{Top: vpad, Bottom: vpad}.Layout(gtx, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					if f.LTR || f.Mono {
						gtx.Locale = ltrLocale
					}
					e := material.Editor(th.Theme, &f.Editor, f.Hint)
					e.Color, e.HintColor = th.P.Text, th.P.TextMuted
					e.SelectionColor = withAlpha(th.P.Primary, 0x50)
					e.Font.Typeface = th.Face
					if f.Mono {
						e.Font.Typeface = th.Mono
						e.TextSize = 13
					}
					d := e.Layout(gtx)
					f.selectOnTab(gtx)
					return d
				})
			}),
			rigid(func(gtx C) D {
				if !f.Secret {
					return layout.Spacer{Width: 10}.Layout(gtx)
				}
				ic := icEye
				if f.visible {
					ic = icEyeOff
				}
				s := gtx.Dp(40)
				gtx.Constraints = layout.Exact(image.Pt(s, s))
				defer clip.Rect{Max: image.Pt(s, s)}.Push(gtx.Ops).Pop()
				f.reveal.Add(gtx.Ops)
				if f.reveal.Hovered() {
					fillCircle(gtx, image.Pt(s/2, s/2), s/2, th.P.Press)
				}
				pointer.CursorPointer.Add(gtx.Ops)
				return layout.Center.Layout(gtx, func(gtx C) D { return drawIcon(gtx, ic, 20, th.P.TextMuted) })
			}),
		)
	})
}

// selectOnTab selects a single-line field's text when it gains focus with the caret still at the
// start (keyboard focus via Tab), so typing replaces it as in other apps. A click places the caret
// where it lands and is left alone.
func (f *Field) selectOnTab(gtx C) {
	now := gtx.Focused(&f.Editor)
	if now && !f.hadFocus && f.Editor.SingleLine && f.Editor.Len() > 0 {
		if a, b := f.Editor.Selection(); a == 0 && b == 0 {
			f.Editor.SetCaret(f.Editor.Len(), 0)
		}
	}
	f.hadFocus = now
}

// optionRow is a selectable list row with a radio-style check.
func optionRow(gtx C, th *Theme, click *widget.Clickable, label, sub string, selected bool) D {
	return pressable(gtx, th, click, 12, func(gtx C) D {
		bg, border := th.P.Surface, th.P.Border
		if selected {
			bg, border = th.P.PrimarySoft, th.P.Primary
		}
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return box(gtx, 12, bg, border, func(gtx C) D {
			return th.Inset(10, 12, 10, 14).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					flexed(1, func(gtx C) D {
						return th.Col(gtx,
							rigid(func(gtx C) D { return th.Text(gtx, 15, label, th.P.Text, selected) }),
							rigid(func(gtx C) D {
								if sub == "" {
									return D{}
								}
								// Key types, fingerprints, user@host: read and cut left to right.
								return th.Name(gtx, 12, sub, th.P.TextSec, false)
							}),
						)
					}),
					rigid(func(gtx C) D {
						if !selected {
							return D{}
						}
						return drawIcon(gtx, icCheckCirc, 20, th.P.Primary)
					}),
				)
			})
		})
	})
}

// hasArabic reports whether s contains Arabic letters.
func hasArabic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Arabic, r) {
			return true
		}
	}
	return false
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	return s[start:end]
}
