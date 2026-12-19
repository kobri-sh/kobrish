package ui

import (
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/op"
	"gioui.org/op/clip"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

// fileKeys handles the keyboard in the desktop file pane in use:
// arrows, Enter, Backspace, F2, Delete, Ctrl+A and F5.
func (u *UI) fileKeys(gtx C, b *Browser) {
	area := clip.Rect{}.Push(gtx.Ops) // of no size, so it takes no clicks
	event.Op(gtx.Ops, &b.keys)
	area.Pop()
	if b.takeFocus {
		b.takeFocus = false
		gtx.Execute(key.FocusCmd{Tag: &b.keys})
	}
	filters := []event.Filter{key.FocusFilter{Target: &b.keys}}
	if u.modal == nil && u.over == nil {
		for _, n := range []key.Name{key.NameUpArrow, key.NameDownArrow, key.NameHome, key.NameEnd, key.NameReturn, key.NameEnter,
			key.NameDeleteBackward, key.NameDeleteForward, key.NameF2, key.NameF5} {
			filters = append(filters, key.Filter{Focus: &b.keys, Name: n})
		}
		filters = append(filters, key.Filter{Focus: &b.keys, Name: "A", Required: key.ModShortcut})
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			return
		}
		if f, ok := ev.(key.FocusEvent); ok && f.Focus {
			u.usePane(b)
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		sel := b.selection()
		switch e.Name {
		case key.NameUpArrow:
			b.moveCursor(-1)
		case key.NameDownArrow:
			b.moveCursor(1)
		case key.NameHome:
			b.moveCursor(-len(b.view))
		case key.NameEnd:
			b.moveCursor(len(b.view))
		case key.NameReturn, key.NameEnter:
			if len(sel) == 1 && sel[0].IsDir {
				b.open(sel[0].Path)
			} else if len(sel) == 1 {
				u.openEntry(b, sel[0])
			}
		case key.NameDeleteBackward:
			b.up()
		case key.NameDeleteForward:
			if len(sel) > 0 {
				u.confirmDelete(b, sel)
			}
		case key.NameF2:
			if len(sel) == 1 {
				u.renameDialog(b, sel[0])
			}
		case key.NameF5:
			b.reload()
		case "A":
			if !b.allSelected() {
				b.selectAll()
			}
		}
		gtx.Execute(op.InvalidateCmd{})
	}
}

// moveCursor selects the entry d places after the one last selected.
func (b *Browser) moveCursor(d int) {
	if len(b.view) == 0 {
		return
	}
	at := -1
	for i, e := range b.view {
		if e.Path == b.cursor && b.selected[e.Path] {
			at = i
		}
	}
	if at < 0 && d < 0 {
		at = len(b.view)
	}
	at = max(0, min(at+d, len(b.view)-1))
	b.cursor = b.view[at].Path
	b.selected = map[string]bool{b.cursor: true}
	if p := b.list.Position; at <= p.First {
		b.list.ScrollTo(at)
	} else if last := p.First + p.Count - 1; at >= last {
		b.list.ScrollTo(p.First + at - last + 1)
	}
}

func (u *UI) renameDialog(b *Browser, e sftpx.Entry) {
	u.prompt(i18n.T("action.rename"), i18n.T("files.newname"), e.Name, i18n.T("action.rename"), true, func(n string) { b.rename(e, n) })
}

// keepPaneFocus gives the keyboard back to the file pane that had it when a
// dialog or menu opened, once that closes and nothing else took the keyboard
// in the meantime (a terminal that was opened, a field). Without it F2, Delete
// and the arrows did nothing after creating or renaming a file.
func (u *UI) keepPaneFocus(gtx C) {
	if u.modal != nil || u.over != nil {
		if u.refocus == 0 && u.keyPane != nil {
			u.refocus = -1 // open
		}
		return
	}
	switch {
	case u.refocus == -1:
		u.refocus = 3 // the closed dialog's field keeps the focus for a frame
		gtx.Execute(op.InvalidateCmd{})
		return
	case u.refocus > 0:
		u.refocus--
		if gtx.Focused(nil) && u.keyPane == u.currentBrowser() {
			u.keyPane.focusPane()
			u.refocus = 0
		}
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	u.keyPane = nil
	if b := u.currentBrowser(); b != nil && gtx.Focused(&b.keys) {
		u.keyPane = b
	}
}

// focusPane gives the keyboard to the pane (there are none on phones).
func (b *Browser) focusPane() { b.takeFocus = b.u.class == expanded }
