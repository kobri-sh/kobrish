package ui

import (
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
)

// pathEdit is the path bar's text field: click the bar's empty space or its
// pencil, or press Ctrl+L, type a path and press Enter.
type pathEdit struct {
	field     *Field
	on        bool
	focus     bool // take the focus in the next frame
	had       bool // had the focus, so losing it cancels
	busy      bool
	bar, edit widget.Clickable
	saved     widget.Clickable // the saved folders
	ok        widget.Clickable
}

func (b *Browser) editPath() {
	p := &b.pathEd
	if p.field == nil {
		p.field = newField("", true)
		p.field.LTR = true
	}
	if p.on { // keep what was typed, and select it
		p.focus = true
		p.field.Editor.SetCaret(p.field.Editor.Len(), 0)
		b.u.plat.Invalidate()
		return
	}
	p.field.Err = ""
	p.field.Editor.SetText(b.Path)
	p.field.Editor.SetCaret(p.field.Editor.Len(), 0)
	p.on, p.focus, p.had, p.busy = true, true, false, false
	b.u.plat.Invalidate()
}

// cancelPathEdit closes an open path field; it reports whether there was one.
func (u *UI) cancelPathEdit() bool {
	bs := []*Browser{u.currentBrowser(), u.local}
	if u.active != nil {
		bs = append(bs, u.active.Remote)
	}
	for _, b := range bs {
		if b != nil && b.pathEd.on {
			b.pathEd.on = false
			b.focusPane()
			return true
		}
	}
	return false
}

// cleanPath resolves typed text: "~" is the home folder, and anything that
// isn't absolute starts at the current folder.
func (b *Browser) cleanPath(s string) (string, error) {
	s = strings.TrimSpace(s)
	if n := len(s); n > 1 && (s[0] == '"' || s[0] == '\'') && s[n-1] == s[0] {
		s = s[1 : n-1] // a quoted path, as copied from a shell
	}
	if s == "~" || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, `~\`) {
		home, err := b.fs.Home()
		if err != nil {
			return "", err
		}
		return b.fs.Join(home, s[1:]), nil
	}
	abs := strings.HasPrefix(s, "/")
	if !b.fs.Remote() {
		abs = isAbsLocal(s)
	}
	if abs && len(s) == 2 && s[1] == ':' {
		return s + `\`, nil // "C:" is the drive's root
	}
	if !abs {
		return b.fs.Join(b.Path, s), nil
	}
	return b.fs.Join(s), nil
}

// goTo opens the typed path: a folder, or the folder of a file with the file
// selected.
func (b *Browser) goTo(text string) {
	p := &b.pathEd
	if strings.TrimSpace(text) == "" {
		p.on = false
		return
	}
	p.busy, p.field.Err = true, ""
	f := b.fs
	go func() {
		path, err := b.cleanPath(text)
		dir, file := path, ""
		if err == nil {
			fi, serr := f.Stat(path)
			err = serr
			if err == nil && !fi.IsDir() {
				dir, file = f.Dir(path), path
			}
			if err == nil {
				_, err = f.ReadDir(dir) // allowed to look inside?
			}
		}
		b.u.post(func() {
			p.busy = false
			if !p.on {
				return
			}
			if err != nil {
				p.field.Err = i18n.F("path.failed", errText(err))
				p.focus = true
				return
			}
			p.on = false
			b.open(dir)
			b.selectNext = file
			b.focusPane() // the arrows and the first letters work at once
		})
	}()
}

// pathBar is the breadcrumb row, or the text field while typing a path.
func (u *UI) pathBar(gtx C, b *Browser) D {
	th, p := u.th, &b.pathEd
	if p.bar.Clicked(gtx) || p.edit.Clicked(gtx) {
		b.editPath()
	}
	if u.class != expanded && b.backBtn.Clicked(gtx) {
		b.goBack()
		gtx.Execute(op.InvalidateCmd{})
	}
	if p.saved.Clicked(gtx) {
		u.savedFolders(b)
	}
	if !p.on {
		if u.class != expanded {
			gtx.Constraints.Min.Y = gtx.Dp(36) // the same with and without the Back button
		}
		return th.Row(gtx, layout.Middle,
			rigid(func(gtx C) D {
				if u.class == expanded || len(b.back) == 0 { // a desktop has it in the toolbar
					return D{}
				}
				return tipButton(gtx, th, &b.backBtn, rtlMirror{icBack}, 20, 36, th.P.TextSec, i18n.T("tip.back"))
			}),
			flexed(1, func(gtx C) D {
				return clickUnder(gtx, &p.bar, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return u.breadcrumbs(gtx, b)
				})
			}),
			rigid(func(gtx C) D {
				if b.sess == nil { // folders are saved for servers only
					return D{}
				}
				ic, c := icBookmarkBorder, th.P.TextMuted
				if u.folderSaved(b, b.Path) {
					ic, c = icBookmark, th.P.Primary
				}
				return tipButton(gtx, th, &p.saved, ic, 18, 32, c, i18n.T("fold.title"))
			}),
			rigid(func(gtx C) D {
				return tipButton(gtx, th, &p.edit, icEdit, 16, 32, th.P.TextMuted, i18n.T("tip.typepath"))
			}),
		)
	}
	if p.focus {
		gtx.Execute(key.FocusCmd{Tag: &p.field.Editor})
		p.focus = false
	}
	for {
		ev, ok := p.field.Editor.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.SubmitEvent:
			b.goTo(p.field.Editor.Text())
		case widget.ChangeEvent:
			p.field.Err = ""
		}
	}
	if p.ok.Clicked(gtx) {
		b.goTo(p.field.Editor.Text())
	}
	switch focused := gtx.Focused(&p.field.Editor); {
	case focused:
		if !p.had {
			b.u.usePane(b)
		}
		p.had = true
	case p.had && !p.busy && p.field.Err == "" && !p.ok.Pressed():
		p.on = false // clicked elsewhere
	}
	return th.Col(gtx,
		rigid(func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				flexed(1, func(gtx C) D { return p.field.boxPad(gtx, th, 7) }),
				rigid(func(gtx C) D { return tipButton(gtx, th, &p.ok, icCheck, 18, 34, th.P.Primary, i18n.T("tip.go")) }),
			)
		}),
		rigid(func(gtx C) D {
			if p.field.Err == "" {
				return D{}
			}
			return th.Inset(4, 2, 0, 2).Layout(gtx, func(gtx C) D { return th.Wrap(gtx, 12, p.field.Err, th.P.Danger) })
		}),
	)
}
