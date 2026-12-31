package ui

import (
	"context"
	"gioui.org/io/input"
	"image"
	"image/color"
	"io/fs"
	"strconv"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// Modal is an overlay (dialog or action sheet).
type Modal interface {
	Layout(gtx C, u *UI) D
}

func (u *UI) openModal(m Modal) {
	u.modal = m
	u.plat.Invalidate()
}

func (u *UI) closeModal() {
	d, ok := u.modal.(*Dialog)
	u.modal = nil
	if ok && d.OnDismiss != nil {
		d.OnDismiss() // may open another
	}
}

var scrimTag = new(int)

func (u *UI) layoutModal(gtx C) {
	// Scrim: dims the app and closes dismissable modals on tap.
	area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, scrimTag)
	if !u.popupOpen() { // a menu at the pointer doesn't dim the window
		fill(gtx, image.Rectangle{Max: gtx.Constraints.Max}, u.th.P.Scrim)
	}
	area.Pop()
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: scrimTag, Kinds: pointer.Press | pointer.Release | pointer.Scroll,
			ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20}})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok && e.Kind == pointer.Release {
			if u.clickBeside() {
				return
			}
		}
	}
	if u.modal != nil {
		u.modal.Layout(gtx, u)
	}
}

// popupOpen reports a menu that opened at the pointer.
func (u *UI) popupOpen() bool {
	if _, ok := u.modal.(*popupMenu); ok {
		return true
	}
	m, ok := u.modal.(*Menu)
	return ok && m.popup(u)
}

// noteTyping remembers what was typed in when a question came up, and
// typeOn gives it the keyboard back once the question is gone, unless
// something else took it.
func (u *UI) noteTyping(gtx C) {
	if t := u.frontTerm(); t != nil && t.Focused() {
		u.typing = func(C) {
			if u.frontTerm() == t {
				t.RequestFocus(false)
			}
		}
	} else if ed := &u.editorScr.ed; u.page == PageEditor && gtx.Focused(ed) {
		u.typing = func(gtx C) {
			if u.page == PageEditor {
				gtx.Execute(key.FocusCmd{Tag: ed})
			}
		}
	}
}

func (u *UI) typeOn(gtx C) {
	if u.typing == nil || u.modal != nil || u.locked {
		return
	}
	if gtx.Focused(nil) {
		u.typing(gtx)
		gtx.Execute(op.InvalidateCmd{})
	}
	u.typing = nil
}

// clickBeside closes what is open after a click beside it, if it may.
func (u *UI) clickBeside() bool {
	if d, ok := u.modal.(*Dialog); ok && (d.NoDismiss || d.form()) {
		return false
	}
	popup, isPopup := u.modal.(*popupMenu)
	u.closeModal()
	if isPopup && popup.after != nil {
		popup.after()
	}
	return true
}

// absorb stops pointer events from reaching the scrim beneath a card.
func absorb(gtx C, size image.Point, tag event.Tag) {
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, tag)
	for {
		if _, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press | pointer.Release}); !ok {
			break
		}
	}
}

// --- Dialog ---------------------------------------------------------------------

// DialogBtn is a dialog action; Action returns false to keep the dialog open.
type DialogBtn struct {
	Icon   Icon // or nil
	Label  string
	Kind   btnKind
	Action func(d *Dialog) bool
}

// Dialog is a centered card with title, message, fields and buttons.
type Dialog struct {
	Title     string
	Message   string
	Icon      Icon
	IconColor color.NRGBA
	Fields    []*Field
	Body      func(gtx C) D
	Under     layout.Widget // below the fields
	Rows      *widget.List  // the list in Body, if it scrolls: the dialog doesn't then, or it would take the finger
	Check     string        // a checkbox below the fields, "" for none
	Checked   widget.Bool
	First     *Field // focused at first on desktop, for fields drawn by Body
	Buttons   []DialogBtn
	NoDismiss bool
	NoEnter   bool // Enter doesn't press the main button
	Wide      bool
	Stacked   bool // buttons below each other on phones, where they don't fit in a row
	OnDismiss func()

	clicks  widgetClicks
	list    widget.List
	focused bool
}

// form reports a dialog that is typed into. A stray tap beside it must not
// throw that away; Cancel, Back and Esc close it.
func (d *Dialog) form() bool { return d.First != nil || len(d.Fields) > 0 }

func (d *Dialog) Layout(gtx C, u *UI) D {
	th := u.th
	// Enter in the last field triggers the primary (last) button.
	for i, f := range d.Fields {
		for {
			ev, ok := f.Editor.Update(gtx)
			if !ok {
				break
			}
			if _, ok := ev.(widget.SubmitEvent); ok {
				if i < len(d.Fields)-1 {
					gtx.Execute(key.FocusCmd{Tag: &d.Fields[i+1].Editor})
				} else if n := len(d.Buttons); n > 0 {
					d.press(u, n-1)
					return D{}
				}
			}
		}
	}
	for i := range d.Buttons {
		if d.clicks.at(i).Clicked(gtx) {
			d.press(u, i)
			return D{}
		}
	}
	if !d.focused {
		d.focused = true
		if len(d.Fields) > 0 {
			gtx.Execute(key.FocusCmd{Tag: &d.Fields[0].Editor})
		} else if d.First != nil && !u.mobile() {
			gtx.Execute(key.FocusCmd{Tag: &d.First.Editor})
		} else {
			u.noteTyping(gtx)
			gtx.Execute(key.FocusCmd{}) // typing must not reach what is behind it
		}
	}

	maxW := gtx.Dp(420)
	if d.Wide {
		maxW = gtx.Dp(560)
	}
	return layout.Center.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X-gtx.Dp(32), maxW)
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		gtx.Constraints.Max.Y -= gtx.Dp(48)
		buttons := func(gtx C) D {
			// Full width so the spacer pushes the buttons to the end edge.
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			if d.Stacked && u.class == compact {
				var col []layout.FlexChild
				for i := len(d.Buttons) - 1; i >= 0; i-- {
					b := d.Buttons[i]
					col = append(col, rigid(func(gtx C) D {
						return layout.Inset{Top: 4}.Layout(gtx, func(gtx C) D { return button(gtx, th, d.clicks.at(i), b.Kind, b.Icon, b.Label) })
					}))
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, col...)
			}
			children := []layout.FlexChild{flexed(1, func(gtx C) D { return D{Size: image.Pt(gtx.Constraints.Min.X, 0)} })}
			for i, b := range d.Buttons {
				i, b := i, b
				children = append(children, rigid(func(gtx C) D {
					return th.Inset(0, 0, 0, 8).Layout(gtx, func(gtx C) D {
						return button(gtx, th, d.clicks.at(i), b.Kind, b.Icon, b.Label)
					})
				}))
			}
			return th.Row(gtx, layout.Middle, children...)
		}
		m := op.Record(gtx.Ops)
		dims := box(gtx, 22, th.P.Surface, color.NRGBA{}, func(gtx C) D {
			return layout.UniformInset(22).Layout(gtx, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					rigid(func(gtx C) D {
						return th.Row(gtx, layout.Middle,
							rigid(func(gtx C) D {
								if d.Icon == nil {
									return D{}
								}
								c := d.IconColor
								if c.A == 0 {
									c = th.P.Primary
								}
								return th.Inset(0, 10, 0, 0).Layout(gtx, func(gtx C) D { return drawIcon(gtx, d.Icon, 26, c) })
							}),
							flexed(1, func(gtx C) D {
								return Fill(gtx, func(gtx C) D {
									l := th.Label(19, d.Title, th.P.Text, true)
									l.MaxLines = 2
									return l.Layout(gtx)
								})
							}),
						)
					}),
					spacerH(12),
					rigid(func(gtx C) D {
						// Rigid so the dialog wraps its content, but leave room
						// for the buttons below: measure them with input
						// disabled (so no clicks are consumed) and discard.
						mgtx := gtx
						mgtx.Source = input.Source{}
						rec := op.Record(gtx.Ops)
						bd := buttons(mgtx)
						rec.Stop()
						gtx.Constraints.Max.Y = max(0, gtx.Constraints.Max.Y-bd.Size.Y-gtx.Dp(18))
						d.list.Axis = layout.Vertical
						items := d.items()
						if d.Rows != nil {
							col := make([]layout.FlexChild, len(items))
							for i, it := range items {
								col[i] = rigid(func(gtx C) D { return it(gtx, th) })
							}
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx, col...)
						}
						// The scroll bar goes into the dialog's margin, so that the
						// fields are as wide as the title and the buttons.
						bar := th.scrollBarW(gtx)
						if th.Touch {
							bar = gtx.Dp(material.Scrollbar(th.Theme, nil).Width())
						}
						gtx.Constraints.Max.X += bar
						gtx.Constraints.Min.X = min(gtx.Constraints.Min.X, gtx.Constraints.Max.X)
						left := 0
						if th.RTL {
							left = bar
						}
						off := op.Offset(image.Pt(-left, 0)).Push(gtx.Ops)
						dims := th.List(gtx, &d.list, len(items), func(gtx C, i int) D {
							if th.Touch { // drawn over the list there
								gtx.Constraints.Max.X -= bar
								gtx.Constraints.Min.X = min(gtx.Constraints.Min.X, gtx.Constraints.Max.X)
								off := op.Offset(image.Pt(left, 0)).Push(gtx.Ops)
								dims := items[i](gtx, th)
								off.Pop()
								dims.Size.X += bar
								return dims
							}
							return items[i](gtx, th)
						})
						off.Pop()
						dims.Size.X -= bar
						return dims
					}),
					spacerH(18),
					rigid(buttons),
				)
			})
		})
		call := m.Stop()
		absorb(gtx, dims.Size, d)
		call.Add(gtx.Ops)
		return dims
	})
}

type dialogItem func(gtx C, th *Theme) D

func (d *Dialog) items() []dialogItem {
	var out []dialogItem
	if d.Message != "" {
		out = append(out, func(gtx C, th *Theme) D {
			return th.Inset(0, 0, 12, 0).Layout(gtx, func(gtx C) D {
				return Fill(gtx, func(gtx C) D { return th.Wrap(gtx, 14, d.Message, th.P.TextSec) })
			})
		})
	}
	if d.Body != nil {
		out = append(out, func(gtx C, th *Theme) D { return d.Body(gtx) })
	}
	for _, f := range d.Fields {
		f := f
		out = append(out, func(gtx C, th *Theme) D {
			return th.Inset(0, 0, 12, 0).Layout(gtx, func(gtx C) D { return f.Layout(gtx, th) })
		})
	}
	if d.Under != nil {
		out = append(out, func(gtx C, th *Theme) D { return d.Under(gtx) })
	}
	if d.Check != "" {
		out = append(out, func(gtx C, th *Theme) D { return checkRow(gtx, th, &d.Checked, d.Check) })
	}
	return out
}

func (d *Dialog) press(u *UI, i int) {
	b := d.Buttons[i]
	if b.Action == nil || b.Action(d) {
		if u.modal == Modal(d) {
			d.OnDismiss = nil
			u.modal = nil
		}
	}
}

// --- Menu (action sheet) -------------------------------------------------------------

// MenuItem is one action in a sheet.
type MenuItem struct {
	Icon   Icon
	Label  string
	Keys   string // its shortcut, shown on a desktop
	Danger bool
	// Selected marks the current choice (teal text on a soft teal row).
	Selected bool
	// Trail is drawn at the row's end edge (the chosen-option dot).
	Trail  Icon
	Action func()
}

// Menu is an action sheet: at the bottom on phones, centered on tablets, and
// at the mouse pointer on desktop.
type Menu struct {
	Title    string
	Subtitle string
	Lead     Icon
	Points   []string // above the items, scrolled with them: what an offer holds
	Note     string   // below the points
	Items    []MenuItem
	clicks   widgetClicks
	list     widget.List
	at       *f32.Point // where it opened, on desktop
}

func (m *Menu) points(gtx C, th *Theme) D {
	var rows []layout.FlexChild
	for _, p := range m.Points {
		rows = append(rows, rigid(func(gtx C) D {
			return th.Inset(0, 0, 7, 0).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Start,
					rigid(func(gtx C) D { return drawIcon(gtx, icCheck, 18, th.P.Primary) }),
					spacerW(10),
					flexed(1, func(gtx C) D { return th.Wrap(gtx, 14, p, th.P.Text) }),
				)
			})
		}))
	}
	rows = append(rows, rigid(func(gtx C) D { return th.Wrap(gtx, 13, m.Note, th.P.TextSec) }))
	return th.Inset(2, 14, 10, 14).Layout(gtx, func(gtx C) D { return th.Col(gtx, rows...) })
}

// popup reports whether m is laid out at the pointer.
func (m *Menu) popup(u *UI) bool { return !u.mobile() && u.class != compact }

// popupAt draws a menu recorded in call with its corner at p, or as close to
// it as the window allows.
func (u *UI) popupAt(gtx C, p f32.Point, size image.Point, tag event.Tag, call op.CallOp) D {
	full, pos := gtx.Constraints.Max, p.Round()
	if u.th.RTL { // opens toward the reading direction
		pos.X -= size.X
	}
	gap := gtx.Dp(4)
	pos.X = max(0, min(max(pos.X, gap), full.X-size.X-gap))
	pos.Y = max(0, min(pos.Y, full.Y-size.Y-gap))
	defer op.Offset(pos).Push(gtx.Ops).Pop()
	absorb(gtx, size, tag)
	call.Add(gtx.Ops)
	return D{Size: size}
}

func (m *Menu) Layout(gtx C, u *UI) D {
	th := u.th
	for i, it := range m.Items {
		if m.clicks.at(i).Clicked(gtx) {
			u.modal = nil
			if it.Action != nil {
				it.Action()
			}
			return D{}
		}
	}
	sheet, popup := u.class == compact, m.popup(u)
	dir, vpad := layout.Center, unit.Dp(13)
	if sheet {
		dir = layout.S
	}
	if popup {
		dir, vpad = layout.NW, 9
		if m.at == nil {
			at := u.pointerAt
			m.at = &at
		}
	}
	full := gtx
	return dir.Layout(gtx, func(gtx C) D {
		if popup {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(320))
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		} else if sheet {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		} else {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X-gtx.Dp(32), gtx.Dp(380))
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		gtx.Constraints.Max.Y = gtx.Constraints.Max.Y * 85 / 100
		rec := op.Record(gtx.Ops)
		dims := layout.Stack{}.Layout(gtx,
			layout.Expanded(func(gtx C) D {
				sz := gtx.Constraints.Min
				rad := gtx.Dp(22)
				r := image.Rectangle{Max: sz}
				if sheet {
					// Round only the top corners.
					rr := clip.RRect{Rect: r, NW: rad, NE: rad}
					paintRRect(gtx, rr, th.P.Surface)
				} else if popup {
					box(gtx, 14, th.P.Surface, th.P.Border, func(C) D { return D{Size: sz} })
				} else {
					fillRRect(gtx, r, rad, th.P.Surface)
				}
				return D{Size: sz}
			}),
			layout.Stacked(func(gtx C) D {
				return layout.Inset{Top: 10, Bottom: 14, Left: 8, Right: 8}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						rigid(func(gtx C) D {
							if !sheet {
								return D{}
							}
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return layout.Center.Layout(gtx, func(gtx C) D {
								w, h := gtx.Dp(36), gtx.Dp(4)
								fillRRect(gtx, image.Rect(0, 0, w, h), h/2, th.P.Border)
								return D{Size: image.Pt(w, h+gtx.Dp(6))}
							})
						}),
						rigid(func(gtx C) D {
							if m.Title == "" {
								return D{}
							}
							return th.Inset(8, 14, 10, 14).Layout(gtx, func(gtx C) D {
								return th.Row(gtx, layout.Middle,
									rigid(func(gtx C) D {
										if m.Lead == nil {
											return D{}
										}
										return th.Inset(0, 12, 0, 0).Layout(gtx, func(gtx C) D { return m.Lead.Layout(gtx, th.P.Text) })
									}),
									flexed(1, func(gtx C) D {
										return th.Col(gtx,
											rigid(func(gtx C) D { return th.Text(gtx, 17, m.Title, th.P.Text, true) }),
											rigid(func(gtx C) D {
												if m.Subtitle == "" {
													return D{}
												}
												// Up to four lines: some menus explain what their items do
												// (the sync trial), and one line cut that short.
												gtx.Constraints.Min.Y = 0
												l := th.Label(13, i18n.Keep(m.Subtitle), th.P.TextSec, false)
												l.MaxLines = 9 // the Pro offer has to say all its terms
												return l.Layout(gtx)
											}),
										)
									}),
								)
							})
						}),
						rigid(func(gtx C) D { // rigid: the sheet wraps its items (and scrolls when long)
							m.list.Axis = layout.Vertical
							n, points, first := len(m.Items), -1, 0
							if len(m.Points) > 0 {
								// On a low screen below the items: these would be out of sight.
								if points = 0; full.Constraints.Max.Y < gtx.Dp(420) {
									points = n
								} else {
									first = 1
								}
								n++
							}
							return m.list.Layout(gtx, n, func(gtx C, i int) D {
								if i == points {
									return m.points(gtx, th)
								}
								i -= first
								it := m.Items[i]
								c := th.P.Text
								if it.Danger {
									c = th.P.Danger
								}
								if it.Selected {
									c = th.P.Primary
								}
								return pressable(gtx, th, m.clicks.at(i), 12, func(gtx C) D {
									gtx.Constraints.Min.X = gtx.Constraints.Max.X
									if it.Selected {
										m := op.Record(gtx.Ops)
										dims := th.Inset(vpad, 14, vpad, 14).Layout(gtx, func(gtx C) D { return menuRow(gtx, th, it, c) })
										call := m.Stop()
										fillRRect(gtx, image.Rectangle{Max: dims.Size}, gtx.Dp(12), th.P.PrimarySoft)
										call.Add(gtx.Ops)
										return dims
									}
									return th.Inset(vpad, 14, vpad, 14).Layout(gtx, func(gtx C) D { return menuRow(gtx, th, it, c) })
								})
							})
						}),
					)
				})
			}),
		)
		call := rec.Stop()
		if popup {
			return u.popupAt(full, *m.at, dims.Size, m, call)
		}
		absorb(gtx, dims.Size, m)
		call.Add(gtx.Ops)
		return dims
	})
}

// menuRow is one menu item: icon, label, and an optional trailing icon.
func menuRow(gtx C, th *Theme, it MenuItem, c color.NRGBA) D {
	return th.Row(gtx, layout.Middle,
		rigid(func(gtx C) D {
			if it.Icon == nil {
				return D{}
			}
			ic := c
			if !it.Danger && !it.Selected {
				ic = th.P.TextSec
			}
			return th.Inset(0, 16, 0, 0).Layout(gtx, func(gtx C) D { return drawIcon(gtx, it.Icon, 22, ic) })
		}),
		flexed(1, func(gtx C) D { return Fill(gtx, func(gtx C) D { return th.Text(gtx, 15, it.Label, c, it.Selected) }) }),
		rigid(func(gtx C) D {
			if it.Keys == "" || th.Touch {
				return D{}
			}
			gtx.Locale = ltrLocale
			return th.Text(gtx, 12, it.Keys, th.P.TextMuted, false)
		}),
		rigid(func(gtx C) D {
			if it.Trail == nil {
				return D{}
			}
			return th.Inset(0, 0, 0, 12).Layout(gtx, func(gtx C) D { return drawIcon(gtx, it.Trail, 20, c) })
		}),
	)
}

func paintRRect(gtx C, rr clip.RRect, c color.NRGBA) {
	defer rr.Push(gtx.Ops).Pop()
	fill(gtx, rr.Rect, c)
}

// --- concrete dialogs -----------------------------------------------------------------

func (u *UI) confirm(title, msg, ok string, danger bool, onOK func()) {
	kind := btnFilled
	if danger {
		kind = btnDanger
	}
	u.openModal(&Dialog{Title: title, Message: msg, Buttons: []DialogBtn{
		{Label: i18n.T("action.cancel"), Kind: btnText},
		{Label: ok, Kind: kind, Action: func(*Dialog) bool {
			u.modal = nil // first, so that onOK can go back or open another dialog
			onOK()
			return true
		}},
	}})
}

// info shows something longer than a toast can hold.
func (u *UI) info(title, msg string) {
	u.openModal(&Dialog{Title: title, Message: msg, Buttons: []DialogBtn{{Label: i18n.T("action.close"), Kind: btnFilled}}})
}

func (u *UI) prompt(title, label, initial, ok string, ltr bool, onOK func(string)) {
	f := newField(label, true)
	f.LTR = ltr
	f.Editor.SetText(initial)
	// Select the stem so typing replaces the name but keeps the extension.
	stem := len([]rune(initial))
	if i := strings.LastIndexByte(initial, '.'); i > 0 {
		stem = len([]rune(initial[:i]))
	}
	f.Editor.SetCaret(stem, 0)
	u.openModal(&Dialog{Title: title, Fields: []*Field{f}, Buttons: []DialogBtn{
		{Label: i18n.T("action.cancel"), Kind: btnText},
		{Label: ok, Kind: btnFilled, Action: func(*Dialog) bool {
			if f.Text() == "" {
				f.Err = i18n.T("err.required")
				return false
			}
			onOK(f.Text())
			return true
		}},
	}})
}

// askConn shows a question of a connection that is being made (host key,
// password) once those before it are answered: a second dialog would take the
// place of the first and leave its connection waiting. While the app is locked
// it waits too. ctx ends when nobody needs the answer any more.
func (u *UI) askConn(ctx context.Context, show func()) {
	again := func() { u.askConn(ctx, show) }
	if u.locked || u.keyAsk != nil && u.modal == Modal(u.keyAsk) {
		u.keyWait = append(u.keyWait, again)
		return
	}
	if ctx.Err() != nil {
		u.nextAsk()
		return
	}
	u.keyShow = again
	show()
}

func (u *UI) nextAsk() {
	if len(u.keyWait) == 0 {
		u.showCheck()
		return
	}
	ask := u.keyWait[0]
	u.keyWait = append([]func(){}, u.keyWait[1:]...)
	ask()
}

type passwordAnswer struct {
	pw   string
	ok   bool
	save bool
}

// showLoginDialog asks for the password of a server that has none saved, or
// one that is refused. It is kept in memory only, for reconnects
// (Session.typedPw), unless the user has it saved in place of the wrong one.
func (u *UI) showLoginDialog(h store.Host, again bool, reply chan<- passwordAnswer) {
	answered := false
	var d *Dialog
	answer := func(pw string, ok bool) {
		if !answered {
			answered = true
			reply <- passwordAnswer{pw, ok, ok && d.Checked.Value}
			u.post(u.nextAsk)
		}
	}
	d = passwordDialog(i18n.F("login.title", h.Title()), i18n.T("login.msg"), i18n.F("login.password", h.User), answer)
	if _, saved := u.data.Host(h.ID); saved && h.Password != "" {
		d.Message, d.Check, d.Checked.Value = i18n.T("login.refused"), i18n.T("login.save"), true
	}
	if again {
		d.Fields[0].Err = i18n.T("root.wrong")
	}
	u.keyAsk = d
	u.openModal(d)
}

// passwordDialog asks for a password. answer may be called more than once; only
// the first one counts.
func passwordDialog(title, msg, label string, answer func(pw string, ok bool)) *Dialog {
	f := newField(label, true)
	f.Secret, f.LTR = true, true
	f.Editor.InputHint = key.HintPassword
	return &Dialog{Title: title, Message: msg, Icon: icSecurity, Fields: []*Field{f}, NoDismiss: true,
		OnDismiss: func() { answer("", false) },
		Buttons: []DialogBtn{
			{Label: i18n.T("action.cancel"), Kind: btnText, Action: func(*Dialog) bool { answer("", false); return true }},
			{Label: i18n.T("root.go"), Kind: btnFilled, Action: func(*Dialog) bool {
				pw := f.Editor.Text() // as it is: spaces count
				if pw == "" {
					f.Err = i18n.T("err.required")
					return false
				}
				answer(pw, true)
				return true
			}},
		}}
}

func (u *UI) showHostKeyDialog(req sshx.HostKeyRequest, reply chan<- bool) {
	answered := false
	answer := func(ok bool) {
		if !answered {
			answered = true
			reply <- ok
			u.post(u.nextAsk) // later: this dialog is still being closed
		}
	}
	d := &Dialog{NoDismiss: true, Wide: true, OnDismiss: func() { answer(false) }}
	if req.Changed {
		d.Title = i18n.T("hostkey.changed.title")
		d.Icon, d.IconColor = icWarning, u.th.P.Danger
		d.Message = i18n.F("hostkey.changed.msg", u.keyHost(req.Host))
	} else {
		d.Title = i18n.T("hostkey.new.title")
		d.Icon = icFingerpr
		d.Message = i18n.F("hostkey.new.msg", u.keyHost(req.Host))
	}
	d.Body = func(gtx C) D {
		th := u.th
		return box(gtx, 12, th.P.SurfaceAlt, color.NRGBA{}, func(gtx C) D {
			return layout.UniformInset(12).Layout(gtx, func(gtx C) D {
				gtx.Locale = ltrLocale
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					rigid(func(gtx C) D { return th.Text(gtx, 12, req.KeyType, th.P.TextSec, false) }),
					rigid(func(gtx C) D { return monoWrap(gtx, th, req.Fingerprint, th.P.Text) }),
					rigid(func(gtx C) D {
						if req.OldFingerprint == "" {
							return D{}
						}
						return layout.Inset{Top: 8}.Layout(gtx, func(gtx C) D {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								rigid(func(gtx C) D { return th.Text(gtx, 12, i18n.T("hostkey.previous"), th.P.TextSec, false) }),
								rigid(func(gtx C) D { return monoWrap(gtx, th, req.OldFingerprint, th.P.Danger) }),
							)
						})
					}),
				)
			})
		})
	}
	acceptKind := btnFilled
	acceptLabel := i18n.T("hostkey.trust")
	if req.Changed {
		acceptKind, acceptLabel = btnDanger, i18n.T("hostkey.replace")
	}
	d.Buttons = []DialogBtn{
		{Label: i18n.T("action.cancel"), Kind: btnText, Action: func(*Dialog) bool { answer(false); return true }},
		{Label: acceptLabel, Kind: acceptKind, Action: func(*Dialog) bool { answer(true); return true }},
	}
	u.keyAsk = d
	u.openModal(d)
}

func monoWrap(gtx C, th *Theme, s string, c color.NRGBA) D {
	l := th.Label(13, s, c, false)
	l.Font.Typeface = th.Mono
	l.MaxLines = 0
	l.Truncator = ""
	l.WrapPolicy = text.WrapGraphemes // full lines: there are no words
	return l.Layout(gtx)
}

// chmodDialog edits permission bits with a 3x3 grid and an octal field.
func (u *UI) chmodDialog(b *Browser, e sftpx.Entry) {
	mode := e.Mode.Perm()
	f := newField(i18n.T("chmod.octal"), true)
	f.Editor.InputHint = key.HintNumeric
	f.LTR = true
	f.Editor.SetText(strconv.FormatUint(uint64(mode), 8))
	var bits [9]widget.Clickable
	who := []string{i18n.T("chmod.owner"), i18n.T("chmod.group"), i18n.T("chmod.others")}
	what := []string{"r", "w", "x"}
	d := &Dialog{Title: i18n.F("chmod.title", e.Name), Fields: []*Field{f}}
	d.Body = func(gtx C) D {
		th := u.th
		if v, err := strconv.ParseUint(f.Text(), 8, 32); err == nil && v <= 0o777 {
			mode = fs.FileMode(v)
		}
		for i := range bits {
			if bits[i].Clicked(gtx) {
				mode ^= 1 << (8 - i)
				f.Editor.SetText(strconv.FormatUint(uint64(mode), 8))
			}
		}
		rows := make([]layout.FlexChild, 0, 4)
		for r := 0; r < 3; r++ {
			r := r
			rows = append(rows, rigid(func(gtx C) D {
				return layout.Inset{Bottom: 4}.Layout(gtx, func(gtx C) D {
					cells := []layout.FlexChild{flexed(1, func(gtx C) D {
						return Fill(gtx, func(gtx C) D { return th.Text(gtx, 14, who[r], th.P.Text, false) })
					})}
					for c := 0; c < 3; c++ {
						i := r*3 + c
						on := mode&(1<<(8-i)) != 0
						cells = append(cells, rigid(func(gtx C) D {
							return th.Row(gtx, layout.Middle,
								rigid(func(gtx C) D { return checkbox(gtx, th, &bits[i], on) }),
								rigid(func(gtx C) D { return th.Text(gtx, 13, what[c], th.P.TextSec, false) }),
								spacerW(6),
							)
						}))
					}
					return th.Row(gtx, layout.Middle, cells...)
				})
			}))
		}
		rows = append(rows, rigid(func(gtx C) D {
			return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx C) D {
				return Fill(gtx, func(gtx C) D { return th.Name(gtx, 13, permString(mode, e.IsDir), th.P.TextSec, false) })
			})
		}))
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
	}
	d.Buttons = []DialogBtn{
		{Label: i18n.T("action.cancel"), Kind: btnText},
		{Label: i18n.T("action.apply"), Kind: btnFilled, Action: func(*Dialog) bool {
			v, err := strconv.ParseUint(f.Text(), 8, 32)
			if err != nil || v > 0o7777 {
				f.Err = i18n.T("chmod.invalid")
				return false
			}
			b.chmod(e, fs.FileMode(v))
			return true
		}},
	}
	u.openModal(d)
}

func permString(m fs.FileMode, dir bool) string {
	var sb strings.Builder
	if dir {
		sb.WriteByte('d')
	} else if m&fs.ModeSymlink != 0 {
		sb.WriteByte('l')
	} else {
		sb.WriteByte('-')
	}
	const rwx = "rwxrwxrwx"
	for i := 0; i < 9; i++ {
		if m&(1<<(8-i)) != 0 {
			sb.WriteByte(rwx[i])
		} else {
			sb.WriteByte('-')
		}
	}
	return sb.String()
}

// hostLabel is a server's name and address on one line. Without a name of its
// own the address isn't said twice.
func hostLabel(h store.Host) string {
	if h.Title() == h.Addr {
		return i18n.Keep(h.Label())
	}
	return i18n.Dots(h.Title(), h.Label())
}

// pickHost shows a sheet of saved hosts.
func (u *UI) pickHost(title string, onPick func(store.Host)) {
	if len(u.data.Hosts) == 0 {
		u.startNewHost()
		return
	}
	hosts := u.data.RecentHosts()
	if len(hosts) > fewPicks {
		all := []pickItem{{newItem, i18n.T("hosts.add"), ""}}
		for _, h := range hosts {
			all = append(all, pickItem{h.ID, h.Title(), h.Label()})
		}
		u.pickOne(pickServers, icServer, title, "", "", all, func(id string) {
			if id == newItem {
				u.startNewHost()
			} else if h, ok := u.data.Host(id); ok {
				onPick(h)
			}
		})
		return
	}
	m := &Menu{Title: title}
	for _, h := range hosts {
		m.Items = append(m.Items, MenuItem{Icon: icServer, Label: hostLabel(h), Action: func() { onPick(h) }})
	}
	m.Items = append(m.Items, MenuItem{Icon: icAdd, Label: i18n.T("hosts.add"), Action: u.startNewHost})
	u.openModal(m)
}

// sortMenu chooses the browser sort order.
func (u *UI) sortMenu(b *Browser) {
	labels := []string{i18n.T("sort.name"), i18n.T("sort.size"), i18n.T("sort.date"), i18n.T("sort.type")}
	m := &Menu{Title: i18n.T("sort.title")}
	for i, l := range labels {
		i := i
		var trail Icon
		if b.sortBy == i { // choosing it again turns the order around
			trail = sortArrow(b.desc)
		}
		m.Items = append(m.Items, MenuItem{Icon: icSort, Label: l, Selected: b.sortBy == i, Trail: trail, Action: func() {
			if b.sortBy == i {
				b.desc = !b.desc
			} else {
				b.sortBy, b.desc = i, false
			}
			b.applyView()
		}})
	}
	hidden := i18n.T("files.showhidden")
	if u.data.Settings.ShowHidden {
		hidden = i18n.T("files.hidehidden")
	}
	m.Items = append(m.Items, MenuItem{Icon: icEye, Label: hidden, Selected: u.data.Settings.ShowHidden, Action: func() {
		u.data.Settings.ShowHidden = !u.data.Settings.ShowHidden
		u.save()
		b.applyView()
		if u.local != nil && u.local != b {
			u.local.applyView()
		}
	}})
	u.openModal(m)
}

var _ = unit.Dp(0)
