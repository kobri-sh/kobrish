package ui

import (
	"image"
	"image/color"

	"gioui.org/layout"
	"gioui.org/widget"
)

// What the pages about several servers have in common: adding them from a file
// (hostimport.go), uploading to them (sendmany.go) and running a command on
// them (runmany.go). All of it is part of Pro on phones.

// actionPage is a page with its main button at the bottom, in reach however
// many servers are listed.
func (u *UI) actionPage(gtx C, bar *appBarState, list *widget.List, title, sub string, items []layout.Widget, action layout.Widget, tools ...barAction) D {
	if action == nil {
		return u.pageScaffold(gtx, bar, list, title, sub, items, nil, tools...)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		flexed(1, func(gtx C) D { return u.pageScaffold(gtx, bar, list, title, sub, items, nil, tools...) }),
		rigid(func(gtx C) D { return divider(gtx, u.th) }),
		rigid(func(gtx C) D {
			return layout.UniformInset(10).Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Center.Layout(gtx, func(gtx C) D {
					gtx.Constraints.Min.X = 0
					return action(gtx)
				})
			})
		}),
	)
}

// formCard has the settings of such a page, one below the other.
func formCard(gtx C, th *Theme, rows ...layout.Widget) D {
	return card(gtx, th, func(gtx C) D {
		return layout.UniformInset(14).Layout(gtx, func(gtx C) D {
			var ch []layout.FlexChild
			for i, w := range rows {
				if i > 0 {
					ch = append(ch, spacerH(12))
				}
				ch = append(ch, rigid(w))
			}
			return th.Col(gtx, ch...)
		})
	})
}

// sideBySide puts a and b beside each other where there is room.
func (u *UI) sideBySide(gtx C, a, b layout.Widget) D {
	if u.class == compact {
		return u.th.Col(gtx, rigid(a), spacerH(12), rigid(b))
	}
	return u.th.Row(gtx, layout.Start, flexed(1, a), spacerW(14), flexed(1, b))
}

// rowTag is a short state at the end of a row.
func rowTag(gtx C, th *Theme, s string, c color.NRGBA) D {
	return box(gtx, 9, withAlpha(c, 28), withAlpha(c, 60), func(gtx C) D {
		return layout.Inset{Left: 8, Right: 8, Top: 3, Bottom: 3}.Layout(gtx, func(gtx C) D { return th.Text(gtx, 12, s, c, false) })
	})
}

// severalRow is a server in one of these lists: lead, name and address, and a
// tag. below, if not nil, comes under them.
func severalRow(gtx C, th *Theme, lead layout.Widget, name, sub, tag string, tagCol color.NRGBA, below layout.Widget) D {
	return foldRow(gtx, th, lead, name, sub, tag, tagCol, nil, false, below)
}

// underName is where the name in a foldRow starts, for what comes below it.
const underName = 22 + 40 + 8

// noArrow is given to foldRow where there is nothing to show yet: the name stays
// in line with those of the other rows.
var noArrow widget.Clickable

// foldRow is severalRow with an arrow, for something that can be hidden.
func foldRow(gtx C, th *Theme, lead layout.Widget, name, sub, tag string, tagCol color.NRGBA, fold *widget.Clickable, open bool, below layout.Widget) D {
	return card(gtx, th, func(gtx C) D {
		return th.Inset(8, 12, 8, 8).Layout(gtx, func(gtx C) D {
			head := func(gtx C) D {
				gtx.Constraints.Min.Y = gtx.Dp(40)
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D {
						switch fold {
						case nil:
							return D{}
						case &noArrow:
							return layout.Spacer{Width: 22}.Layout(gtx)
						}
						return foldArrow(gtx, th, open)
					}),
					rigid(func(gtx C) D {
						gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(40), gtx.Dp(40)))
						return layout.Center.Layout(gtx, lead)
					}),
					spacerW(8),
					flexed(1, func(gtx C) D {
						gtx.Constraints.Min.Y = 0
						return Fill(gtx, func(gtx C) D {
							return th.Col(gtx,
								rigid(func(gtx C) D { return th.Name(gtx, 15, name, th.P.Text, true) }),
								rigid(func(gtx C) D {
									if sub == "" {
										return D{}
									}
									return th.Name(gtx, 12, sub, th.P.TextSec, false)
								}),
							)
						})
					}),
					rigid(func(gtx C) D {
						if tag == "" {
							return D{}
						}
						gtx.Constraints.Min.Y = 0
						gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(180))
						return layout.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx C) D { return rowTag(gtx, th, tag, tagCol) })
					}),
				)
			}
			if fold != nil && fold != &noArrow {
				in := head
				head = func(gtx C) D { return pressable(gtx, th, fold, 10, in) }
			}
			ch := []layout.FlexChild{rigid(head)}
			if below != nil {
				ch = append(ch, spacerH(8), rigid(below))
			}
			return th.Col(gtx, ch...)
		})
	})
}

// linkRow leads to another page: its arrow is at the end, unlike that of a foldRow.
func linkRow(gtx C, th *Theme, click *widget.Clickable, lead layout.Widget, name, sub string) D {
	return pressable(gtx, th, click, 16, func(gtx C) D {
		return card(gtx, th, func(gtx C) D {
			return th.Inset(8, 12, 8, 8).Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.Y = gtx.Dp(40)
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D {
						gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(40), gtx.Dp(40)))
						return layout.Center.Layout(gtx, lead)
					}),
					spacerW(8),
					flexed(1, func(gtx C) D {
						gtx.Constraints.Min.Y = 0
						return Fill(gtx, func(gtx C) D {
							return th.Col(gtx,
								rigid(func(gtx C) D { return th.Name(gtx, 15, name, th.P.Text, true) }),
								rigid(func(gtx C) D { return th.Name(gtx, 12, sub, th.P.TextSec, false) }),
							)
						})
					}),
					rigid(func(gtx C) D {
						return th.Mirror(gtx, func(gtx C) D { return drawIcon(gtx, icChevron, 22, th.P.TextMuted) })
					}),
				)
			})
		})
	})
}

// foldArrow is at the start of everything that folds, on every page: it points
// down over what is shown, else at the name.
func foldArrow(gtx C, th *Theme, open bool) D {
	if open {
		return drawIcon(gtx, icExpand, 22, th.P.TextMuted)
	}
	return th.Mirror(gtx, func(gtx C) D { return drawIcon(gtx, icChevron, 22, th.P.TextMuted) })
}
