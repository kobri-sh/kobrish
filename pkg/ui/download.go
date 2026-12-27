package ui

import (
	"path/filepath"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

// askDownloadDir asks where to save es on a desktop, starting with the folder
// chosen last, unless the user wants no question. Nothing is downloaded before.
func (u *UI) askDownloadDir(es []sftpx.Entry, save func(dir string)) {
	if u.data.Settings.DownloadAuto {
		save(u.downloadDir())
		return
	}
	th := u.th
	f := newField(i18n.T("dl.folder"), true)
	f.LTR = true
	set := func(dir string) {
		f.Editor.SetText(dir)
		f.Editor.SetCaret(f.Editor.Len(), f.Editor.Len())
		f.Err = ""
	}
	set(u.downloadDir())
	var browse, local widget.Clickable
	always := &widget.Bool{}
	what := es[0].Name
	if len(es) > 1 {
		what = i18n.Plural("files.items", len(es))
	}
	d := &Dialog{Title: i18n.T("dl.title"), Message: i18n.F("dl.msg", i18n.Keep(what), u.active.Host.Title()), Icon: icDownload, Wide: true, First: f}
	ok := func() bool {
		dir := f.Text()
		if !filepath.IsAbs(dir) {
			f.Err = i18n.T("dl.abs")
			return false
		}
		dir = filepath.Clean(dir)
		if st := &u.data.Settings; st.DownloadDir != dir && dir != u.downloadDir() || always.Value {
			st.DownloadDir, st.DownloadAuto = dir, always.Value
			u.save()
		}
		u.modal = nil
		save(dir)
		return true
	}
	d.Buttons = []DialogBtn{
		{Label: i18n.T("action.cancel"), Kind: btnText},
		{Label: i18n.T("action.save"), Kind: btnFilled, Action: func(*Dialog) bool { return ok() }},
	}
	open := ""
	if u.local != nil && u.local.Path != "" && u.active != nil && !u.active.panes.hides(true) {
		open = u.local.Path
	}
	d.Body = func(gtx C) D {
		for {
			ev, more := f.Editor.Update(gtx)
			if !more {
				break
			}
			if _, enter := ev.(widget.SubmitEvent); enter && ok() {
				return D{}
			}
		}
		if browse.Clicked(gtx) {
			go func() {
				if dir, err := u.plat.ChooseFolder(); err == nil && dir != "" {
					u.post(func() { set(dir) })
				}
			}()
		}
		if local.Clicked(gtx) {
			set(open)
		}
		return th.Col(gtx,
			rigid(func(gtx C) D { return f.Layout(gtx, th) }),
			rigid(func(gtx C) D {
				var row []layout.FlexChild
				if u.plat.ChooseFolder != nil {
					row = append(row, rigid(func(gtx C) D {
						return smallButton(gtx, th, &browse, icFolderOpen, i18n.T("dl.change"), th.P.Text)
					}), spacerW(8))
				}
				if open != "" {
					row = append(row, rigid(func(gtx C) D { return smallButton(gtx, th, &local, icComputer, i18n.T("dl.local"), th.P.Text) }))
				}
				if len(row) == 0 {
					return D{}
				}
				return th.Inset(10, 0, 4, 0).Layout(gtx, func(gtx C) D { return th.Row(gtx, layout.Middle, row...) })
			}),
			rigid(func(gtx C) D {
				return th.Inset(10, 0, 0, 0).Layout(gtx, func(gtx C) D { return checkLine(gtx, th, always, i18n.T("dl.always")) })
			}),
		)
	}
	u.openModal(d)
}
