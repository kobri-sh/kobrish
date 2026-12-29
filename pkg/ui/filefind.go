package ui

import (
	"gioui.org/io/key"
	"gioui.org/layout"

	"github.com/kobri-sh/kobrish/pkg/i18n"
)

// The search of a desktop file pane narrows the list to the names that hold
// the text. It ends with Esc or in another folder.

func (b *Browser) openFind() {
	if b.find == nil {
		b.find = newField("", true)
	}
	b.finding, b.findFocus = true, true
}

func (b *Browser) closeFind() {
	if !b.finding {
		return
	}
	b.finding = false
	b.find.Editor.SetText("")
	b.setQuery("")
}

// findKeys handles the search button and field before the pane is drawn.
func (u *UI) findKeys(gtx C, b *Browser) {
	if b.findBtn.Clicked(gtx) {
		if b.finding {
			b.closeFind()
			b.focusPane()
		} else {
			b.openFind()
		}
	}
	if b.finding && b.findX.Clicked(gtx) {
		b.closeFind()
		b.focusPane()
	}
	if !b.finding {
		b.setQuery("")
		return
	}
	ed := &b.find.Editor
	if b.findFocus {
		b.findFocus = false
		gtx.Execute(key.FocusCmd{Tag: ed})
		ed.SetCaret(ed.Len(), 0)
	}
	if gtx.Focused(ed) {
		u.usePane(b)
	}
	b.setQuery(b.find.Text())
	for { // on to the files found
		ev, ok := gtx.Event(key.Filter{Focus: ed, Name: key.NameReturn}, key.Filter{Focus: ed, Name: key.NameEnter},
			key.Filter{Focus: ed, Name: key.NameDownArrow})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press && len(b.view) > 0 {
			b.goRow(0, false)
			b.focusPane()
		}
	}
}

func (b *Browser) findBar(gtx C) D {
	if !b.finding {
		return D{}
	}
	th := b.u.th
	b.find.Hint = i18n.T("files.search")
	return th.Inset(0, 8, 6, 10).Layout(gtx, func(gtx C) D {
		return th.Row(gtx, layout.Middle,
			flexed(1, func(gtx C) D { return b.find.Layout(gtx, th) }),
			spacerW(4),
			rigid(func(gtx C) D {
				return tipButton(gtx, th, &b.findX, icClose, 18, 34, th.P.TextSec, i18n.T("action.close"))
			}),
		)
	})
}
