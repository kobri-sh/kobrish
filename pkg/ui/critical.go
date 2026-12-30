package ui

import (
	"image"
	"image/color"
	"strings"
	"unicode"

	"gioui.org/layout"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
	"github.com/kobri-sh/kobrish/pkg/term"
)

// Important servers (Host.Critical): a red bar over what belongs to them, and
// more than a click before deleting there or pasting several lines. What is
// typed in the terminal isn't watched (decided): that could never catch it
// all, and would promise that it does.

// critical reports whether s is a server marked as important, as saved now:
// the mark may have changed after connecting, here or on another device.
func (u *UI) critical(s *Session) bool {
	if s == nil {
		return false
	}
	if h, ok := u.data.Host(s.Host.ID); ok {
		return h.Critical
	}
	return s.Host.Critical
}

// criticalBar is the red bar, or nothing for other servers.
func (u *UI) criticalBar(gtx C, s *Session) D {
	if !u.critical(s) {
		return D{}
	}
	th := u.th
	white := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	return box(gtx, 0, criticalRed, color.NRGBA{}, func(gtx C) D {
		gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
		return layout.Inset{Top: 3, Bottom: 3, Left: 12, Right: 12}.Layout(gtx, func(gtx C) D {
			return layout.Center.Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D { return drawIcon(gtx, icWarning, 14, white) }),
					spacerW(6),
					rigid(func(gtx C) D { return th.Text(gtx, 12, i18n.F("critical.bar", s.Host.Title()), white, true) }),
				)
			})
		})
	})
}

// criticalMark is the sign after an important server's name.
func criticalMark(gtx C, th *Theme, on bool) D {
	if !on {
		return D{}
	}
	return th.Inset(0, 0, 0, 6).Layout(gtx, func(gtx C) D { return drawIcon(gtx, icWarning, 16, th.P.Danger) })
}

// criticalRed is dark enough for white text in both themes.
var criticalRed = rgb(0xC62828)

// underCritical draws w with the bar of s above it.
func (u *UI) underCritical(gtx C, s *Session, w layout.Widget) D {
	if !u.critical(s) {
		return w(gtx)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		rigid(func(gtx C) D { return u.criticalBar(gtx, s) }),
		flexed(1, w),
	)
}

// confirmTyped is confirm for an important server: its name has to be typed.
func (u *UI) confirmTyped(title, msg, ok, name string, onOK func()) {
	f := newField(i18n.F("critical.type", name), true)
	f.LTR = !hasArabic(name)
	u.openModal(&Dialog{Title: title, Message: msg, Icon: icWarning, IconColor: u.th.P.Danger, Fields: []*Field{f}, Buttons: []DialogBtn{
		{Label: i18n.T("action.cancel"), Kind: btnText},
		{Label: ok, Kind: btnDanger, Action: func(*Dialog) bool {
			if !strings.EqualFold(f.Text(), strings.TrimSpace(name)) {
				f.Err = i18n.T("critical.mismatch")
				return false
			}
			u.modal = nil // first, so that onOK can go back or open another dialog
			onOK()
			return true
		}},
	}})
}

// confirmDeleteHost asks before a saved server is deleted.
func (u *UI) confirmDeleteHost(h store.Host, onOK func()) {
	title, msg := i18n.T("hosts.deletetitle"), i18n.F("hosts.deletemsg", h.Title())
	if n := u.cutOff(func(id string) bool { return id == h.ID }); n > 0 {
		msg += "\n\n" + i18n.Plural("via.behind", n)
	}
	if h.Critical {
		u.confirmTyped(title, msg, i18n.T("action.delete"), h.Title(), onOK)
		return
	}
	u.confirm(title, msg, i18n.T("action.delete"), true, onOK)
}

// confirmPaste shows what is about to be pasted into a terminal of an
// important server, where every line could be a command.
func (u *UI) confirmPaste(s *Session, t *term.Terminal, text string, send func()) {
	lines, more := pastePreview(text)
	th := u.th
	d := &Dialog{Title: i18n.T("paste.title"), Message: i18n.F("paste.msg", s.Host.Title()), Icon: icWarning, IconColor: th.P.Danger,
		Wide: true, NoEnter: true, Buttons: []DialogBtn{
			{Label: i18n.T("action.cancel"), Kind: btnText, Action: func(*Dialog) bool { t.RequestFocus(false); return true }},
			{Label: i18n.T("term.paste"), Kind: btnDanger, Action: func(*Dialog) bool {
				send()
				t.RequestFocus(false)
				return true
			}},
		}}
	d.Body = func(gtx C) D {
		return th.Col(gtx,
			rigid(func(gtx C) D {
				return box(gtx, 10, th.P.SurfaceAlt, th.P.Border, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					gtx.Locale = ltrLocale
					return layout.UniformInset(10).Layout(gtx, func(gtx C) D { return monoWrap(gtx, th, lines, th.P.Text) })
				})
			}),
			rigid(func(gtx C) D {
				if more == 0 {
					return D{}
				}
				return th.Inset(8, 0, 0, 0).Layout(gtx, func(gtx C) D {
					return th.Wrap(gtx, 13, i18n.Plural("paste.more", more), th.P.TextSec)
				})
			}),
		)
	}
	u.openModal(d)
}

// pastePreview is the start of text for the eye, and how many lines it leaves
// out. Characters that could hide something show as a mark.
func pastePreview(text string) (shown string, more int) {
	const most, wide = 12, 400
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.TrimRight(text, "\r\n"))
	lines := strings.Split(text, "\n")
	if len(lines) > most {
		lines, more = lines[:most], len(lines)-most
	}
	for i, l := range lines {
		if r := []rune(l); len(r) > wide {
			l = string(r[:wide]) + "…"
		}
		lines[i] = strings.Map(func(r rune) rune {
			switch {
			case r == '\t':
				return ' '
			case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
				return '�'
			}
			return r
		}, l)
	}
	return strings.Join(lines, "\n"), more
}
