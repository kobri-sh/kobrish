package ui

import (
	"runtime"
	"strings"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/op"
	"gioui.org/op/clip"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

// fileKeys handles the keyboard in the desktop file pane in use, with the keys
// that file managers have.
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
		filters = append(filters, paneKeys(&b.keys, u.th.RTL)...)
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			return
		}
		if f, ok := ev.(key.FocusEvent); ok && f.Focus {
			u.usePane(b)
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			u.fileKey(b, e)
			gtx.Execute(op.InvalidateCmd{})
		}
	}
}

const onMac = runtime.GOOS == "darwin"

// typeKeys are the keys that look for a name by its first letters.
const typeKeys = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-"

func paneKeys(tag event.Tag, rtl bool) []event.Filter {
	var out []event.Filter
	add := func(need, may key.Modifiers, names ...key.Name) {
		for _, n := range names {
			out = append(out, key.Filter{Focus: tag, Name: n, Required: need, Optional: may})
		}
	}
	add(0, key.ModShift, key.NameUpArrow, key.NameDownArrow, key.NameHome, key.NameEnd, key.NamePageUp, key.NamePageDown)
	add(0, 0, key.NameReturn, key.NameEnter, key.NameDeleteBackward, key.NameDeleteForward, key.NameF2, key.NameF5, key.NameF11)
	add(key.ModShortcut, 0, "A", "C", "X", "V")
	add(key.ModShortcut|key.ModShift, 0, "N")
	add(key.ModAlt, 0, key.NameLeftArrow, key.NameRightArrow, key.NameUpArrow, key.NameReturn, key.NameEnter)
	if onMac {
		add(key.ModShortcut, 0, "[", "]", "I", key.NameUpArrow, key.NameDeleteBackward)
	}
	for _, c := range typeKeys {
		add(0, 0, key.Name(c))
	}
	return out
}

func (u *UI) fileKey(b *Browser, e key.Event) {
	sel := b.selection()
	shift := e.Modifiers.Contain(key.ModShift)
	switch alt := e.Modifiers.Contain(key.ModAlt); {
	case alt && (e.Name == key.NameLeftArrow || e.Name == key.NameRightArrow):
		if (e.Name == key.NameLeftArrow) != u.th.RTL { // back points against the reading direction
			b.goBack()
		} else {
			b.goForward()
		}
		return
	case alt && e.Name == key.NameUpArrow, onMac && e.Modifiers.Contain(key.ModShortcut) && e.Name == key.NameUpArrow:
		b.up()
		return
	case alt: // Enter
		if len(sel) == 1 {
			u.showProperties(b, sel[0])
		}
		return
	case onMac && e.Modifiers.Contain(key.ModShortcut) && e.Name == key.NameDeleteBackward:
		e.Name = key.NameDeleteForward
	}
	page := max(1, b.list.Position.Count-1)
	switch e.Name {
	case key.NameUpArrow:
		b.moveCursor(-1, shift)
	case key.NameDownArrow:
		b.moveCursor(1, shift)
	case key.NamePageUp:
		b.moveCursor(-page, shift)
	case key.NamePageDown:
		b.moveCursor(page, shift)
	case key.NameHome:
		b.moveCursor(-len(b.view), shift)
	case key.NameEnd:
		b.moveCursor(len(b.view), shift)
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
	case key.NameF11:
		other := u.local
		if b == other {
			other = u.active.Remote
		}
		u.toggleMax(b, other)
	case key.NameF5:
		b.reload()
	case "[":
		b.goBack()
	case "]":
		b.goForward()
	default:
		if !e.Modifiers.Contain(key.ModShortcut) {
			b.typeAhead(strings.ToLower(string(e.Name)))
			return
		}
		switch e.Name {
		case "A":
			if !b.allSelected() {
				b.selectAll()
			}
		case "C":
			b.toClip(sel, false)
		case "X":
			b.toClip(sel, true)
		case "V":
			b.paste()
		case "N":
			u.newFolderDialog(b)
		case "I":
			if len(sel) == 1 {
				u.showProperties(b, sel[0])
			}
		}
	}
}

// moveCursor selects the entry d rows from the one selected last, and keeps it
// in view. extend selects everything on the way too.
func (b *Browser) moveCursor(d int, extend bool) {
	if len(b.view) == 0 {
		return
	}
	at := -1
	for i, e := range b.view {
		if e.Path == b.cursor {
			at = i
		}
	}
	if at < 0 && d < 0 {
		at = len(b.view)
	}
	b.goRow(max(0, min(at+d, len(b.view)-1)), extend)
}

// goRow selects row at, or up to it.
func (b *Browser) goRow(at int, extend bool) {
	if extend {
		b.selectTo(b.view[at].Path)
	} else {
		b.selectOnly(b.view[at].Path)
	}
	if p := b.list.Position; at <= p.First {
		b.list.ScrollTo(at)
	} else if last := p.First + p.Count - 1; at >= last {
		b.list.ScrollTo(p.First + at - last + 1)
	}
}

// typeAhead selects the next name that starts with what is being typed. The
// same letter again goes on to the next one.
func (b *Browser) typeAhead(c string) {
	now := time.Now()
	if now.Sub(b.typedAt) > time.Second {
		b.typed = ""
	}
	b.typedAt = now
	b.typed += c
	want, from := b.typed, 0
	if strings.Trim(want, c) == "" {
		want = c
	}
	for i, e := range b.view {
		if e.Path == b.cursor && b.selected[e.Path] {
			from = i
			if len(want) == 1 {
				from++
			}
		}
	}
	for n := range b.view {
		i := (from + n) % len(b.view)
		if strings.HasPrefix(strings.ToLower(b.view[i].Name), want) {
			b.goRow(i, false)
			return
		}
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
