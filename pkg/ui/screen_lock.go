package ui

import (
	"image"
	"image/color"
	"unicode/utf8"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

type lockScreen struct {
	pw, pw2  *Field
	submit   widget.Clickable
	langBtn  widget.Clickable
	themeBtn widget.Clickable
	resetBtn widget.Clickable
	busy     bool
	err      string
	create   bool
	focused  bool
	list     widget.List

	bioBtn widget.Clickable
	// autoBio asks for the fingerprint without a click: when the app starts
	// and when it locked itself, but not after the user locked it.
	autoBio bool
}

func (l *lockScreen) init(u *UI) {
	l.create = !store.Exists(u.plat.DataDir)
	l.pw = newField("", true)
	l.pw.Secret = true
	l.pw.LTR = true
	l.pw2 = newField("", true)
	l.pw2.Secret = true
	l.pw2.LTR = true
}

func (l *lockScreen) reset() {
	l.pw.Editor.SetText("")
	l.pw2.Editor.SetText("")
	l.err, l.busy, l.focused = "", false, false
}

const minPassword = 8

func (l *lockScreen) Layout(gtx C, u *UI) D {
	th := u.th
	if l.langBtn.Clicked(gtx) {
		if i18n.Lang() == i18n.Arabic {
			u.prefs.Language = i18n.English
		} else {
			u.prefs.Language = i18n.Arabic
		}
		u.savePrefs()
	}
	if l.themeBtn.Clicked(gtx) {
		if u.dark() {
			u.prefs.Theme = "light"
		} else {
			u.prefs.Theme = "dark"
		}
		u.savePrefs()
	}
	if l.resetBtn.Clicked(gtx) {
		u.confirmReset()
	}
	l.pw.Label = i18n.T("lock.password")
	l.pw2.Label = i18n.T("lock.confirm")
	submitted := false
	for _, f := range []*Field{l.pw, l.pw2} {
		for {
			ev, ok := f.Editor.Update(gtx)
			if !ok {
				break
			}
			if _, ok := ev.(widget.ChangeEvent); ok && !l.busy && f.Editor.Len() > 0 {
				l.err = "" // it was about the text before; a wrong password is also emptied by the app
			}
			if _, ok := ev.(widget.SubmitEvent); ok {
				if f == l.pw && l.create {
					gtx.Execute(key.FocusCmd{Tag: &l.pw2.Editor})
				} else {
					submitted = true
				}
			}
		}
	}
	if (l.submit.Clicked(gtx) || submitted) && !l.busy {
		l.doSubmit(u)
	}
	if l.bioOffered(u) && (l.bioBtn.Clicked(gtx) || l.autoBio) {
		l.autoBio = false
		l.askBio(u)
	}
	if !l.focused {
		gtx.Execute(key.FocusCmd{Tag: &l.pw.Editor})
		l.focused = true
	}

	return layout.Stack{}.Layout(gtx,
		layout.Stacked(func(gtx C) D {
			gtx.Constraints.Min = gtx.Constraints.Max
			l.list.Axis = layout.Vertical
			return layout.Center.Layout(gtx, func(gtx C) D {
				return th.List(gtx, &l.list, 1, func(gtx C, _ int) D {
					return layout.Center.Layout(gtx, func(gtx C) D {
						gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(420))
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						// Top room for the language/theme buttons overlaid above.
						return layout.Inset{Top: 64, Bottom: 24, Left: 24, Right: 24}.Layout(gtx, func(gtx C) D { return l.form(gtx, u) })
					})
				})
			})
		}),
		layout.Expanded(func(gtx C) D {
			// The button sits on the side its label is read from: "English"
			// on the left, "العربية" on the right. The theme toggle takes
			// the other end. Laid out without mirroring, so the sides are
			// fixed whatever the current direction.
			return layout.N.Layout(gtx, func(gtx C) D {
				return layout.UniformInset(12).Layout(gtx, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					label, langLeft := "العربية", false
					if i18n.Lang() == i18n.Arabic {
						label, langLeft = "English", true
					}
					lang := rigid(func(gtx C) D { return button(gtx, th, &l.langBtn, btnOutline, nil, label) })
					theme := rigid(func(gtx C) D {
						dims := iconButtonSized(gtx, th, &l.themeBtn, icDarkMode, 24, 44, th.P.TextSec)
						tooltip(gtx, th, &l.themeBtn, dims.Size, i18n.T("tip.theme"), true)
						return dims
					})
					gap := flexed(1, func(gtx C) D { return D{Size: image.Pt(gtx.Constraints.Min.X, 0)} })
					if !langLeft {
						lang, theme = theme, lang
					}
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx, lang, gap, theme)
				})
			})
		}),
	)
}

func (l *lockScreen) form(gtx C, u *UI) D {
	th := u.th
	title, sub := i18n.T("lock.unlock.title"), i18n.T("lock.unlock.sub")
	if l.create {
		title, sub = i18n.T("lock.create.title"), i18n.T("lock.create.sub")
	}
	return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
		rigid(func(gtx C) D {
			s := gtx.Dp(84)
			fillRRect(gtx, image.Rect(0, 0, s, s), gtx.Dp(26), th.P.Primary)
			gtx.Constraints = layout.Exact(image.Pt(s, s))
			return layout.Center.Layout(gtx, func(gtx C) D { return drawIcon(gtx, icTerminal, 50, th.P.OnPrimary) })
		}),
		spacerH(18),
		rigid(func(gtx C) D { return centered(gtx, th, 26, i18n.T("app.name"), th.P.Text, true) }),
		spacerH(6),
		rigid(func(gtx C) D { return centered(gtx, th, 17, title, th.P.Text, true) }),
		spacerH(6),
		rigid(func(gtx C) D { return centered(gtx, th, 14, sub, th.P.TextSec, false) }),
		spacerH(22),
		rigid(func(gtx C) D { return l.pw.Layout(gtx, th) }),
		rigid(func(gtx C) D {
			if !l.create {
				return D{}
			}
			return layout.Inset{Top: 12}.Layout(gtx, func(gtx C) D { return l.pw2.Layout(gtx, th) })
		}),
		rigid(func(gtx C) D {
			if l.err == "" {
				return D{}
			}
			return layout.Inset{Top: 10}.Layout(gtx, func(gtx C) D { return centered(gtx, th, 14, l.err, th.P.Danger, false) })
		}),
		spacerH(20),
		rigid(func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			if l.busy {
				return layout.Center.Layout(gtx, func(gtx C) D {
					gtx.Constraints.Max = image.Pt(gtx.Dp(36), gtx.Dp(36))
					ld := material.Loader(th.Theme)
					ld.Color = th.P.Primary
					return ld.Layout(gtx)
				})
			}
			label := i18n.T("lock.unlock")
			if l.create {
				label = i18n.T("lock.create")
			}
			return button(gtx, th, &l.submit, btnFilled, icLock, label)
		}),
		rigid(func(gtx C) D {
			if l.busy || !l.bioOffered(u) {
				return D{}
			}
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Inset{Top: 10}.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return button(gtx, th, &l.bioBtn, btnTonal, icFingerpr, i18n.T("bio.use"))
			})
		}),
		spacerH(14),
		rigid(func(gtx C) D {
			if l.create {
				return centered(gtx, th, 12, i18n.T("lock.create.note"), th.P.TextMuted, false)
			}
			return button(gtx, th, &l.resetBtn, btnText, nil, i18n.T("lock.forgot"))
		}),
	)
}

func (l *lockScreen) doSubmit(u *UI) {
	pw := l.pw.Editor.Text()
	l.err = ""
	if l.create {
		if utf8.RuneCountInString(pw) < minPassword {
			l.err = i18n.F("lock.tooshort", minPassword)
			return
		}
		if pw != l.pw2.Editor.Text() {
			l.err = i18n.T("lock.mismatch")
			return
		}
	} else if pw == "" {
		return
	}
	dir, create := u.plat.DataDir, l.create
	l.open(u, func(v *store.Vault) (*store.Vault, func() error, error) {
		if v != nil {
			finish, err := v.Unlock(pw)
			return v, finish, err
		}
		if create {
			v, err := store.Create(dir, pw)
			return v, nil, err
		}
		v, err := store.Open(dir, pw)
		return v, nil, err
	}, nil, func(v *store.Vault) { u.strengthen(v, pw) })
}

// open runs get in the background and shows the vault it returns. get is
// given the vault that is open behind the lock screen, if any; finish, when
// it returns one, runs on the frame goroutine. explain may have its own words
// for an error; then, if any, runs once the vault is shown.
func (l *lockScreen) open(u *UI, get func(existing *store.Vault) (v *store.Vault, finish func() error, err error), explain func(error) string, then func(*store.Vault)) {
	l.busy = true
	existing := u.vault
	go func() {
		v, finish, err := get(existing)
		u.post(func() {
			l.busy = false
			if existing != u.vault {
				return // the vault was deleted meanwhile
			}
			if err == nil && finish != nil {
				err = finish()
			}
			if u.storeGone(err) {
				return
			}
			if err != nil {
				own := ""
				if explain != nil {
					own = explain(err)
				}
				switch {
				case own != "":
					l.err = own
				case err == store.ErrWrongPassword:
					l.err = i18n.T("lock.wrong")
				case err == store.ErrNewerVault:
					l.err = i18n.T("lock.newer")
				case err == store.ErrBusy:
					l.err = i18n.T("err.busy")
				case err == store.ErrExists:
					l.create = false
					l.err = i18n.T("lock.exists")
					l.pw2.Editor.SetText("")
				default:
					l.err = errText(err)
				}
				l.pw.Editor.SetText("")
				l.focused = false
				return
			}
			l.create = false
			l.reset()
			u.unlocked(v)
			if then != nil {
				then(v)
			}
		})
	}()
}

// strengthen moves a vault made by an older build to what new ones cost to
// guess. Only the password can do it, so it follows an unlock with it, in the
// background. Whatever keeps it from happening, the next unlock tries again.
func (u *UI) strengthen(v *store.Vault, pw string) {
	if !v.Weak() {
		return
	}
	go func() {
		finish, err := v.PrepareStronger(pw)
		if err != nil || finish == nil {
			return
		}
		u.post(func() {
			if v != u.vault || u.bio.busy {
				return
			}
			if !u.bio.on {
				u.storeGone(finish())
				return
			}
			// The fingerprint opens the old key: it has to seal the new one,
			// and refusing that would turn it off. So ask first.
			if u.locked || u.modal != nil || !u.bio.ready {
				return
			}
			u.openModal(&Dialog{Title: i18n.T("stronger.title"), Message: i18n.T("stronger.msg"), Icon: icFingerpr, Buttons: []DialogBtn{
				{Label: i18n.T("bio.notnow"), Kind: btnText},
				{Label: i18n.T("bio.use"), Kind: btnFilled, Action: func(*Dialog) bool {
					u.post(func() { // between frames: finish may replace lists
						if v != u.vault || u.locked {
							return
						}
						if err := finish(); err != nil {
							if !u.storeGone(err) {
								u.toastErr(errText(err))
							}
							return
						}
						u.enableBio()
					})
					return true
				}},
			}})
		})
	}()
}

var _ = color.NRGBA{}
