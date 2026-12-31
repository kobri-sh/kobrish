package ui

import (
	"image"
	"image/color"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/store"
	"github.com/kobri-sh/kobrish/pkg/term"
)

func opInvalidate(d time.Duration) op.InvalidateCmd { return op.InvalidateCmd{At: time.Now().Add(d)} }

type settingsScreen struct {
	bar                                                                        appBarState
	list                                                                       widget.List
	lang, theme                                                                [3]widget.Clickable
	lockDec, lockInc                                                           widget.Clickable
	bgDec, bgInc                                                               widget.Clickable
	counts                                                                     [3]widget.Clickable
	palette                                                                    [palLen]widget.Clickable
	paletteReset                                                               widget.Clickable
	fontDec, fontInc, parDec, parInc                                           widget.Clickable
	kaDec, kaInc                                                               widget.Clickable
	hidden, confirmDel, oneClick, dlAuto, reopen, sysTitle, hideRail, hideBars widget.Bool
	dlDir, changePw, lockNow, knownHosts                                       widget.Clickable
	resetApp, syncRow, proRow, privacy                                         widget.Clickable
	updateRow, checkNow                                                        widget.Clickable
	updateAuto, bio                                                            widget.Bool
}

func (s *settingsScreen) Layout(gtx C, u *UI) D {
	th := u.th
	st := &u.data.Settings
	langs := []string{"", i18n.English, i18n.Arabic}
	for i := range s.lang {
		if s.lang[i].Clicked(gtx) {
			u.prefs.Language = langs[i]
			u.savePrefs()
		}
	}
	themes := []string{"", "light", "dark"}
	for i := range s.theme {
		if s.theme[i].Clicked(gtx) {
			u.prefs.Theme = themes[i]
			u.savePrefs()
		}
	}
	lockSel := lockIndex(st.AutoLockMin)
	if s.lockDec.Clicked(gtx) && lockSel > 0 {
		lockSel--
		st.AutoLockMin = lockOpts[lockSel]
		u.save()
	}
	if s.lockInc.Clicked(gtx) && lockSel < len(lockOpts)-1 {
		lockSel++
		st.AutoLockMin = lockOpts[lockSel]
		u.save()
	}
	// Close connections in the background: Never, 5, 10, 30 min. The
	// stepper starts from the effective value, so the default shows as such.
	bgSel := 0
	for i, m := range bgCloseChoices {
		if m == u.bgCloseMin() || (m == -1 && u.bgCloseMin() == 0) {
			bgSel = i
		}
	}
	if s.bgDec.Clicked(gtx) && bgSel > 0 {
		bgSel--
		st.BgCloseMin = bgCloseChoices[bgSel]
		u.save()
	}
	if s.bgInc.Clicked(gtx) && bgSel < len(bgCloseChoices)-1 {
		bgSel++
		st.BgCloseMin = bgCloseChoices[bgSel]
		u.save()
	}
	countModes := []string{"", "wifi", "off"}
	countLabels := []string{i18n.T("set.counts.always"), i18n.T("set.counts.wifi"), i18n.T("set.counts.off")}
	if !u.mobile() || u.plat.Metered == nil { // no Wi-Fi/mobile data distinction here
		countModes, countLabels = []string{"", "off"}, []string{countLabels[0], countLabels[2]}
	}
	for i := range countModes {
		if s.counts[i].Clicked(gtx) {
			st.FolderCounts = countModes[i]
			u.save()
		}
	}
	for i := range s.palette {
		if s.palette[i].Clicked(gtx) {
			i := i
			cur := *palSlot(ptr(u.termColors()), i)
			u.colorDialog(palName(i), cur, *palSlot(&defaultTermColors, i), func(c color.NRGBA) {
				setTermColor(&u.data.Settings, i, c)
				u.save()
			})
		}
	}
	if s.paletteReset.Clicked(gtx) {
		st.TermPalette = nil
		u.save()
	}
	step := func(c *widget.Clickable, v *int, d, lo, hi int) {
		if c.Clicked(gtx) && *v+d >= lo && *v+d <= hi {
			*v += d
			u.save()
		}
	}
	step(&s.fontDec, &st.TermFontSize, -1, 9, 28)
	step(&s.fontInc, &st.TermFontSize, 1, 9, 28)
	step(&s.parDec, &st.Parallel, -1, 1, 8)
	step(&s.parInc, &st.Parallel, 1, 1, 8)
	step(&s.kaDec, &st.KeepAliveSec, -5, 5, 120)
	step(&s.kaInc, &st.KeepAliveSec, 5, 5, 120)
	if s.parDec.Pressed() || s.parInc.Pressed() {
		u.queue.SetParallel(st.Parallel)
	}
	if s.updateRow.Clicked(gtx) && u.upd.release != nil {
		u.updateDialog(*u.upd.release)
	}
	if s.checkNow.Clicked(gtx) {
		u.checkForUpdate()
	}
	s.updateAuto.Value = !u.prefs.UpdateCheckOff
	if s.updateAuto.Update(gtx) {
		u.prefs.UpdateCheckOff = !s.updateAuto.Value
		u.updateOff.Store(u.prefs.UpdateCheckOff)
		u.savePrefs()
	}
	s.hidden.Value = st.ShowHidden
	if s.hidden.Update(gtx) {
		st.ShowHidden = s.hidden.Value
		u.save()
		for _, ss := range u.sessions {
			if ss.Remote != nil {
				ss.Remote.applyView()
			}
		}
		if u.local != nil {
			u.local.applyView()
		}
	}
	s.confirmDel.Value = st.ConfirmDelete
	if s.confirmDel.Update(gtx) {
		st.ConfirmDelete = s.confirmDel.Value
		u.save()
	}
	s.oneClick.Value = st.OneClick
	if s.oneClick.Update(gtx) {
		st.OneClick = s.oneClick.Value
		u.save()
	}
	s.dlAuto.Value = st.DownloadAuto
	if s.dlAuto.Update(gtx) {
		st.DownloadAuto = s.dlAuto.Value
		u.save()
	}
	s.sysTitle.Value = u.prefs.SysTitle
	if s.sysTitle.Update(gtx) {
		u.prefs.SysTitle = s.sysTitle.Value
		u.savePrefs()
	}
	s.hideRail.Value = u.prefs.HideRail
	if s.hideRail.Update(gtx) {
		u.toggleRail()
	}
	s.hideBars.Value = u.prefs.HideBars
	if s.hideBars.Update(gtx) {
		u.prefs.HideBars = s.hideBars.Value
		u.savePrefs()
	}
	s.reopen.Value = !st.StartFresh
	if s.reopen.Update(gtx) {
		st.StartFresh = !s.reopen.Value
		u.noteOpen()
		u.save()
	}
	if s.dlDir.Clicked(gtx) && u.plat.ChooseFolder != nil {
		go func() {
			if dir, err := u.plat.ChooseFolder(); err == nil && dir != "" {
				u.post(func() { u.data.Settings.DownloadDir = dir; u.save() })
			}
		}()
	}
	if s.changePw.Clicked(gtx) {
		u.changePasswordDialog()
	}
	if s.bio.Update(gtx) {
		if s.bio.Value {
			u.enableBio()
		} else {
			u.disableBio()
		}
	}
	s.bio.Value = u.bio.on || u.bio.busy
	if s.lockNow.Clicked(gtx) {
		u.lock()
	}
	if s.knownHosts.Clicked(gtx) {
		u.knownHostsMenu()
	}
	if s.syncRow.Clicked(gtx) {
		u.syncMenu()
	}
	if s.privacy.Clicked(gtx) {
		if err := u.plat.OpenURL(privacyURL()); err != nil {
			u.toastErr(errText(err))
		}
	}
	if s.proRow.Clicked(gtx) {
		u.proMenu()
	}
	if s.resetApp.Clicked(gtx) {
		u.confirmReset()
		return D{}
	}

	sel := func(vals []string, cur string) int {
		for i, v := range vals {
			if v == cur {
				return i
			}
		}
		return 0
	}
	section := func(title string) layout.Widget {
		return func(gtx C) D { return sectionHeader(gtx, th, title, "", nil) }
	}
	rowW := func(title, sub string, trailing layout.Widget) layout.Widget {
		return func(gtx C) D {
			return card(gtx, th, func(gtx C) D {
				return th.Inset(12, 10, 12, 16).Layout(gtx, func(gtx C) D {
					return th.Row(gtx, layout.Middle,
						flexed(1, func(gtx C) D {
							return th.Col(gtx,
								rigid(func(gtx C) D { return th.Text(gtx, 15, title, th.P.Text, false) }),
								rigid(func(gtx C) D {
									if sub == "" {
										return D{}
									}
									return th.Wrap(gtx, 12, sub, th.P.TextSec)
								}),
							)
						}),
						rigid(trailing),
					)
				})
			})
		}
	}
	// stepperW is a − value + row. The buttons keep − on the left in both
	// languages; the value itself is shaped in the page's direction so
	// Arabic units read correctly. minW keeps the buttons still while the
	// value's width changes.
	// Every stepper gives its value the same width, so the − and + buttons line up
	// from row to row ("14", "20 s", "Never").
	const stepVal = unit.Dp(64)
	stepperW := func(dec, inc *widget.Clickable, val string, minW unit.Dp) layout.Widget {
		return func(gtx C) D {
			page := gtx.Locale
			gtx.Locale = ltrLocale
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				rigid(func(gtx C) D { return iconButtonSized(gtx, th, dec, icRemove{}, 20, 38, th.P.Primary) }),
				rigid(func(gtx C) D {
					gtx.Locale = page
					gtx.Constraints.Min.X = gtx.Dp(minW)
					return layout.Center.Layout(gtx, func(gtx C) D { return th.Text(gtx, 15, val, th.P.Text, true) })
				}),
				rigid(func(gtx C) D { return iconButtonSized(gtx, th, inc, icAdd, 20, 38, th.P.Primary) }),
			)
		}
	}
	stepper := func(dec, inc *widget.Clickable, val string) layout.Widget {
		return stepperW(dec, inc, val, stepVal)
	}
	none := func(gtx C) D { return D{} }
	chev := func(gtx C) D {
		return th.Mirror(gtx, func(gtx C) D { return drawIcon(gtx, icChevron, 22, th.P.TextMuted) })
	}
	clickRow := func(click *widget.Clickable, title, sub string) layout.Widget {
		return func(gtx C) D {
			return pressable(gtx, th, click, 16, func(gtx C) D { return rowW(title, sub, chev)(gtx) })
		}
	}
	bgLabel := i18n.T("set.never")
	if m := u.bgCloseMin(); m > 0 {
		bgLabel = i18n.F("set.minshort", m)
	}
	lockLabel := i18n.T("set.never")
	if st.AutoLockMin > 0 {
		lockLabel = i18n.F("set.minshort", st.AutoLockMin)
	}

	fontSub := i18n.T("set.fontsize.sub") // keyboard shortcuts: not on phones
	if u.plat.Mobile {
		fontSub = ""
	}
	var sysTitle, hideRail, hideBars layout.Widget // nil: not here
	if u.plat.OwnTitle {
		sysTitle = rowW(i18n.T("set.systitle"), i18n.T("set.systitle.sub"), func(gtx C) D { return toggle(gtx, th, &s.sysTitle) })
	}
	if !u.mobile() {
		hideRail = rowW(i18n.T("set.hiderail"), i18n.F("set.hiderail.sub", keyLabel("Shift+B")), func(gtx C) D { return toggle(gtx, th, &s.hideRail) })
		hideBars = rowW(i18n.T("set.hidebars"), i18n.T("set.hidebars.sub"), func(gtx C) D { return toggle(gtx, th, &s.hideBars) })
	}
	items := []layout.Widget{
		section(i18n.T("set.appearance")),
		func(gtx C) D {
			return th.Col(gtx,
				rigid(func(gtx C) D { return th.Text(gtx, 13, i18n.T("set.language"), th.P.TextSec, false) }),
				spacerH(6),
				rigid(func(gtx C) D {
					return segmented(gtx, th, s.lang[:], []string{i18n.T("set.system"), "English", "العربية"}, sel(langs, u.prefs.Language))
				}),
			)
		},
		func(gtx C) D {
			return th.Col(gtx,
				rigid(func(gtx C) D { return th.Text(gtx, 13, i18n.T("set.theme"), th.P.TextSec, false) }),
				spacerH(6),
				rigid(func(gtx C) D {
					return segmented(gtx, th, s.theme[:], []string{i18n.T("set.system"), i18n.T("set.light"), i18n.T("set.dark")}, sel(themes, u.prefs.Theme))
				}),
			)
		},
		sysTitle,
		hideRail,
		hideBars,
		section(i18n.T("set.terminal")),
		rowW(i18n.T("set.fontsize"), fontSub, stepper(&s.fontDec, &s.fontInc, itoa(st.TermFontSize))),
		func(gtx C) D {
			return th.Col(gtx,
				rigid(func(gtx C) D { return th.Text(gtx, 13, i18n.T("set.termcolors"), th.P.TextSec, false) }),
				spacerH(6),
				rigid(func(gtx C) D { return termPreview(gtx, th, u.termColors()) }),
			)
		},
		s.paletteRows(u),
		func(gtx C) D {
			return th.Col(gtx,
				rigid(func(gtx C) D { return th.Text(gtx, 13, i18n.T("termcol.palette"), th.P.TextSec, false) }),
				spacerH(6),
				rigid(func(gtx C) D { return s.paletteGrid(gtx, u) }),
			)
		},
		section(i18n.T("set.files")),
		rowW(i18n.T("files.showhidden"), "", func(gtx C) D { return toggle(gtx, th, &s.hidden) }),
		rowW(i18n.T("set.confirmdelete"), "", func(gtx C) D { return toggle(gtx, th, &s.confirmDel) }),
		rowW(i18n.T("set.parallel"), i18n.T("set.parallel.sub"), stepper(&s.parDec, &s.parInc, itoa(st.Parallel))),
		func(gtx C) D {
			return th.Col(gtx,
				rigid(func(gtx C) D { return th.Text(gtx, 13, i18n.T("set.counts"), th.P.TextSec, false) }),
				spacerH(6),
				rigid(func(gtx C) D {
					return segmented(gtx, th, s.counts[:len(countModes)], countLabels, sel(countModes, st.FolderCounts))
				}),
			)
		},
	}
	if !u.mobile() {
		items = append(items, rowW(i18n.T("set.oneclick"), i18n.T("set.oneclick.sub"), func(gtx C) D { return toggle(gtx, th, &s.oneClick) }))
	}
	if !u.mobile() {
		items = append(items, rowW(i18n.T("set.dlauto"), i18n.T("set.dlauto.sub"), func(gtx C) D { return toggle(gtx, th, &s.dlAuto) }))
	}
	if u.plat.ChooseFolder != nil && !u.mobile() {
		items = append(items, clickRow(&s.dlDir, i18n.T("set.downloads"), i18n.Keep(u.downloadDir())))
	}
	items = append(items,
		section(i18n.T("set.connection")),
		rowW(i18n.T("set.reopen"), i18n.T("set.reopen.sub"), func(gtx C) D { return toggle(gtx, th, &s.reopen) }),
		rowW(i18n.T("set.keepalive"), i18n.T("set.keepalive.sub"), stepper(&s.kaDec, &s.kaInc, i18n.F("set.seconds", st.KeepAliveSec))),
		rowW(i18n.T("set.bgclose"), i18n.T("set.bgclose.sub"), stepperW(&s.bgDec, &s.bgInc, bgLabel, stepVal)),
		clickRow(&s.knownHosts, i18n.T("set.knownhosts"), i18n.Plural("set.knownhosts.n", len(u.data.KnownHosts))),
		section(i18n.T("set.sync")),
		clickRow(&s.syncRow, i18n.T("sync.setup"), u.syncStatus()),
	)
	bought := u.proOffered() && u.plat.ProState().Bought
	if u.proOffered() && !bought { // beside what it unlocks; once bought it goes to the end
		items = append(items, clickRow(&s.proRow, i18n.T("pro.title"), u.proStatus()))
	}
	items = append(items,
		section(i18n.T("set.security")),
		rowW(i18n.T("set.autolock"), i18n.T("set.autolock.sub"), stepperW(&s.lockDec, &s.lockInc, lockLabel, stepVal)),
		clickRow(&s.changePw, i18n.T("set.changepw"), i18n.T("set.changepw.sub")),
	)
	if u.bio.ready || u.bio.on {
		items = append(items, rowW(i18n.T("bio.setting"), i18n.T("bio.setting.sub"), func(gtx C) D {
			return th.Inset(0, 0, 0, 10).Layout(gtx, func(gtx C) D { return toggle(gtx, th, &s.bio) })
		}))
	}
	items = append(items,
		clickRow(&s.lockNow, i18n.T("action.lock"), i18n.T("set.lock.sub")),
		section(i18n.T("set.about")),
		rowW(i18n.T("app.name"), aboutVersion(), none),
	)
	if u.plat.OpenURL != nil { // Google Play wants the link inside the app too
		items = append(items, clickRow(&s.privacy, i18n.T("set.privacy"), i18n.T("set.privacy.sub")))
	}
	if u.plat.UpdateURL != "" {
		if r := u.upd.release; r != nil {
			items = append(items, func(gtx C) D {
				return pressable(gtx, th, &s.updateRow, 16, func(gtx C) D {
					return rowW(i18n.F("update.available", r.Version), i18n.T("update.available.sub"), func(gtx C) D {
						return drawIcon(gtx, icDownload, 22, th.P.Primary)
					})(gtx)
				})
			})
		}
		items = append(items,
			rowW(i18n.T("update.auto"), i18n.T("update.auto.sub"), func(gtx C) D { return toggle(gtx, th, &s.updateAuto) }),
			clickRow(&s.checkNow, i18n.T("update.checknow"), ""),
		)
	}
	items = append(items,
		func(gtx C) D {
			return layout.Inset{Top: 8}.Layout(gtx, func(gtx C) D {
				return button(gtx, th, &s.resetApp, btnDangerText, icDelete, i18n.T("lock.reset.ok"))
			})
		},
	)
	if bought { // the supporter's badge
		items = append(items, rowW(i18n.T("pro.title"), u.proStatus(), func(gtx C) D { return drawIcon(gtx, icStar, 24, th.P.Primary) }))
	}
	items = slices.DeleteFunc(items, func(w layout.Widget) bool { return w == nil })
	return u.pageScaffold(gtx, &s.bar, &s.list, i18n.T("nav.settings"), "", items, nil)
}

// lockOpts are the auto-lock choices in minutes; 0 means never.
var lockOpts = []int{0, 1, 5, 15, 30}

// lockIndex returns the choice closest to min (at or above it), so a value
// stored by an older build still lands on a step.
func lockIndex(min int) int {
	for i, v := range lockOpts {
		if v >= min {
			return i
		}
	}
	return len(lockOpts) - 1
}

// icRemove draws a minus sign.
type icRemove struct{}

func (icRemove) Layout(gtx C, c colorNRGBA) D {
	sz := gtx.Constraints.Min.X
	t := max(2, sz/12)
	fill(gtx, imageRect(sz/5, sz/2-t/2, sz-sz/5, sz/2-t/2+t), c)
	return D{Size: imagePt(sz, sz)}
}

func (u *UI) changePasswordDialog() {
	old := newField(i18n.T("set.oldpw"), true)
	nw := newField(i18n.T("set.newpw"), true)
	cf := newField(i18n.T("lock.confirm"), true)
	for _, f := range []*Field{old, nw, cf} {
		f.Secret, f.LTR = true, true
	}
	busy := false
	d := &Dialog{Title: i18n.T("set.changepw"), Icon: icLock, Fields: []*Field{old, nw, cf}}
	d.Buttons = []DialogBtn{
		{Label: i18n.T("action.cancel"), Kind: btnText},
		{Label: i18n.T("action.save"), Kind: btnFilled, Action: func(*Dialog) bool {
			if busy {
				return false
			}
			nw.Err, cf.Err, old.Err = "", "", ""
			if utf8.RuneCountInString(nw.Editor.Text()) < minPassword {
				nw.Err = i18n.F("lock.tooshort", minPassword)
				return false
			}
			if nw.Editor.Text() != cf.Editor.Text() {
				cf.Err = i18n.T("lock.mismatch")
				return false
			}
			busy = true
			o, n := old.Editor.Text(), nw.Editor.Text()
			v := u.vault
			go func() {
				finish, err := v.PrepareChange(o, n)
				u.post(func() {
					busy = false
					if v != u.vault {
						return
					}
					if err == nil {
						err = finish()
					}
					if u.storeGone(err) {
						return
					}
					if err == store.ErrWrongPassword {
						old.Err = i18n.T("lock.wrong")
						return
					}
					if err != nil {
						u.toastErr(errText(err))
						return
					}
					if u.modal == Modal(d) {
						u.modal = nil
					}
					u.toastMsg(i18n.T("set.pwchanged"))
					if u.bio.on {
						u.enableBio() // the fingerprint opens the old key
					}
				})
			}()
			return false
		}},
	}
	u.openModal(d)
}

func (u *UI) knownHostsMenu() {
	m := &Menu{Title: i18n.T("set.knownhosts"), Subtitle: i18n.T("set.knownhosts.tap")}
	for _, k := range u.data.KnownHosts {
		k := k
		m.Items = append(m.Items, MenuItem{Icon: icFingerpr, Label: u.keyHost(k.Host), Action: func() {
			u.confirm(i18n.T("set.forget"), i18n.F("set.forgetmsg", u.keyHost(k.Host))+"\n\n"+i18n.Keep(k.Fingerprint), i18n.T("set.forget"), true, func() {
				u.data.DeleteKnownHost(k.Host)
				u.save()
			})
		}})
	}
	if len(m.Items) == 0 {
		m.Items = append(m.Items, MenuItem{Icon: icInfo, Label: i18n.T("set.knownhosts.none")})
	}
	u.openModal(m)
}

// --- editor ------------------------------------------------------------------------------

type editorScreen struct {
	bar     appBarState
	saveBtn widget.Clickable
	b       *Browser
	e       sftpx.Entry
	ed      widget.Editor
	orig    string
	loading bool
	saving  bool
	then    func() // once it is saved (saveThen)
	err     string
	gen     int
	menu    editMenu
	cur     editText
	find    editFind
	scroll  widget.Scrollbar
	guessed bool // opened with a double-click: another app may know it better
	focus   bool // put the caret in the text once it is loaded (desktop)
}

func (es *editorScreen) open(u *UI, b *Browser, e sftpx.Entry) {
	es.b, es.e, es.err, es.loading = b, e, "", true
	es.guessed, es.then = false, nil
	es.gen++
	gen := es.gen
	es.ed, es.cur, es.find.on = widget.Editor{}, editText{}, false
	es.focus = !u.mobile()
	es.ed.SetText("")
	u.navigate(PageEditor)
	f := b.fs
	go func() {
		var data []byte
		r, err := f.Open(e.Path)
		if err == nil {
			data, err = io.ReadAll(io.LimitReader(r, 2<<20+1))
			r.Close()
		}
		u.post(func() {
			if gen != es.gen {
				return
			}
			es.loading = false
			switch {
			case err != nil:
				es.err = errText(err)
			case len(data) > 2<<20:
				es.err = i18n.T("edit.toolarge")
			case !utf8.Valid(data):
				es.err = i18n.T("edit.binary")
				if es.guessed && u.page == PageEditor && u.modal == nil && u.over == nil && !u.locked && u.canOpen(e) && !e.Exec {
					u.goBack() // its name looked like text
					u.openExternal(b, e)
				}
			default:
				es.orig = string(data)
				es.ed.SetText(es.orig)
			}
		})
	}()
}

// indent is the Tab key: it indents the selected lines, or types one step at
// the caret.
func (es *editorScreen) indent() {
	text := []rune(es.ed.Text())
	step := indentStep(es.e.Name, string(text))
	from, to := es.ed.Selection()
	from, to = min(from, to), max(from, to)
	if from >= len(text) || !slices.Contains(text[from:to], '\n') {
		es.ed.Insert(step)
		return
	}
	for from > 0 && text[from-1] != '\n' {
		from--
	}
	if text[to-1] == '\n' {
		to-- // nothing of the last line is selected
	}
	lines := strings.Split(string(text[from:to]), "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "" {
			lines[i] = step + l
		}
	}
	block := strings.Join(lines, "\n")
	es.ed.SetCaret(to, from)
	es.ed.Insert(block)
	es.ed.SetCaret(from+utf8.RuneCountInString(block), from)
}

// indentStep is what one press of Tab adds: what the file's first indented
// line begins with, else a tab, which YAML doesn't allow.
func indentStep(name, text string) string {
	for l := range strings.Lines(text) {
		switch n := len(l) - len(strings.TrimLeft(l, " ")); {
		case l[0] == '\t':
			return "\t"
		case n >= 2 && n <= 8 && strings.TrimSpace(l) != "" && l[n] != '*': // not a comment's " * "
			return l[:n]
		}
	}
	if ext := strings.ToLower(filepath.Ext(name)); ext == ".yaml" || ext == ".yml" {
		return "  "
	}
	return "\t"
}

func (es *editorScreen) dirty() bool { return !es.loading && es.err == "" && es.text() != es.orig }

func (es *editorScreen) Layout(gtx C, u *UI) D {
	return u.underCritical(gtx, es.b.sess, func(gtx C) D { return es.layoutPage(gtx, u) })
}

func (es *editorScreen) layoutPage(gtx C, u *UI) D {
	th := u.th
	if es.saveBtn.Clicked(gtx) && es.dirty() && !es.saving {
		es.saveThen(u, nil)
	}
	for {
		ev, ok := gtx.Event(keyFilterSave())
		if !ok {
			break
		}
		if isPress(ev) && es.dirty() && !es.saving {
			es.saveThen(u, nil)
		}
	}
	for { // Shift+Tab still leaves the text
		ev, ok := gtx.Event(key.Filter{Focus: &es.ed, Name: key.NameTab})
		if !ok {
			break
		}
		if isPress(ev) && !es.saving {
			es.indent()
		}
	}
	if !es.loading && es.err == "" {
		es.findKeys(gtx)
	}
	sub := es.e.Path
	if es.dirty() {
		sub = "● " + sub
	}
	if es.bar.lead.Clicked(gtx) {
		u.goBack() // asks if there are unsaved changes
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		rigid(func(gtx C) D {
			return th.Inset(8, 10, 4, 6).Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.Y = gtx.Dp(56)
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D {
						return th.Mirror(gtx, func(gtx C) D { return iconButton(gtx, th, &es.bar.lead, icBack, th.P.Text) })
					}),
					spacerW(6),
					flexed(1, func(gtx C) D {
						return th.Col(gtx,
							rigid(func(gtx C) D { return th.Text(gtx, 18, es.e.Name, th.P.Text, true) }),
							rigid(func(gtx C) D {
								return th.Name(gtx, 12, sub, th.P.TextSec, false)
							}),
						)
					}),
					rigid(func(gtx C) D {
						if es.loading || es.err != "" {
							return D{}
						}
						return th.Inset(0, 6, 0, 0).Layout(gtx, func(gtx C) D {
							return tipButton(gtx, th, &es.find.btn, icSearch, 22, 40, th.P.TextSec, i18n.T("tip.find"))
						})
					}),
					rigid(func(gtx C) D {
						if es.loading || es.err != "" {
							return D{}
						}
						kind := btnTonal
						if es.dirty() {
							kind = btnFilled
						}
						label := i18n.T("action.save")
						if es.saving {
							label = i18n.T("edit.saving")
						}
						return button(gtx, th, &es.saveBtn, kind, icSave, label)
					}),
				)
			})
		}),
		rigid(func(gtx C) D { return divider(gtx, th) }),
		rigid(func(gtx C) D {
			if es.loading || es.err != "" || !es.find.on {
				return D{}
			}
			return th.Col(gtx,
				rigid(func(gtx C) D { return es.layoutFind(gtx, th) }),
				rigid(func(gtx C) D { return divider(gtx, th) }),
			)
		}),
		flexed(1, func(gtx C) D {
			switch {
			case es.loading:
				return layout.Center.Layout(gtx, func(gtx C) D {
					gtx.Constraints.Max = imagePt(gtx.Dp(36), gtx.Dp(36))
					l := material.Loader(th.Theme)
					l.Color = th.P.Primary
					return l.Layout(gtx)
				})
			case es.err != "":
				return emptyState(gtx, th, icError, i18n.T("edit.cannot"), es.err, nil, "")
			}
			fill(gtx, imageRect(0, 0, gtx.Constraints.Max.X, gtx.Constraints.Max.Y), th.P.Surface)
			return layout.UniformInset(14).Layout(gtx, func(gtx C) D {
				gtx.Locale = ltrLocale
				gtx.Constraints.Min = gtx.Constraints.Max
				if es.focus {
					es.focus = false
					gtx.Execute(key.FocusCmd{Tag: &es.ed})
				}
				return es.layoutText(gtx, th)
			})
		}),
	)
}

func ptr[T any](v T) *T { return &v }

// paletteRows are the main terminal colours, one row each.
func (s *settingsScreen) paletteRows(u *UI) layout.Widget {
	return func(gtx C) D {
		th := u.th
		cols := u.termColors()
		rows := make([]layout.FlexChild, 0, palANSI+1)
		for i := 0; i < palANSI; i++ {
			i := i
			c := *palSlot(&cols, i)
			rows = append(rows, rigid(func(gtx C) D {
				return pressable(gtx, th, &s.palette[i], 0, func(gtx C) D {
					return th.Inset(8, 12, 8, 16).Layout(gtx, func(gtx C) D {
						return th.Row(gtx, layout.Middle,
							rigid(func(gtx C) D { return swatch(gtx, th, c, 26) }),
							spacerW(12),
							flexed(1, func(gtx C) D { return th.Text(gtx, 15, palName(i), th.P.Text, false) }),
							rigid(func(gtx C) D { return th.Name(gtx, 13, hexColor(c), th.P.TextSec, false) }),
						)
					})
				})
			}))
		}
		if u.data.Settings.TermPalette != nil {
			rows = append(rows, rigid(func(gtx C) D {
				return th.Inset(4, 8, 4, 8).Layout(gtx, func(gtx C) D {
					return th.Start().Layout(gtx, func(gtx C) D {
						return button(gtx, th, &s.paletteReset, btnText, icRefresh, i18n.T("termcol.reset"))
					})
				})
			}))
		}
		return card(gtx, th, func(gtx C) D { return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...) })
	}
}

// paletteGrid is the 16 ANSI colours: the normal ones, and the bright ones
// under them. Their order doesn't follow the language.
func (s *settingsScreen) paletteGrid(gtx C, u *UI) D {
	th := u.th
	cols := u.termColors()
	gtx.Locale = ltrLocale
	row := func(from int) layout.FlexChild {
		return rigid(func(gtx C) D {
			cells := make([]layout.FlexChild, 0, 8)
			for i := from; i < from+8; i++ {
				i := i
				cells = append(cells, flexed(1, func(gtx C) D {
					return layout.Center.Layout(gtx, func(gtx C) D {
						size := unit.Dp(min(40, gtx.Metric.PxToDp(gtx.Constraints.Max.X)-6))
						dims := pressable(gtx, th, &s.palette[i], 10, func(gtx C) D {
							return layout.UniformInset(3).Layout(gtx, func(gtx C) D { return swatch(gtx, th, cols.ANSI[i-palANSI], size) })
						})
						tooltip(gtx, th, &s.palette[i], dims.Size, palName(i), false)
						return dims
					})
				}))
			}
			return layout.Flex{}.Layout(gtx, cells...)
		})
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, row(palANSI), row(palANSI+8))
}

// termPreview is a few lines of a terminal in colours c: a prompt, a listing
// in the usual colours, a selected word and the cursor.
func termPreview(gtx C, th *Theme, c term.Colors) D {
	gtx.Locale = ltrLocale
	type span struct {
		txt    string
		fg, bg color.NRGBA
	}
	a := c.ANSI
	selFg := c.SelectionFg
	if selFg.A == 0 {
		selFg = a[4]
	}
	lines := [][]span{
		{{"demo@server", a[2], color.NRGBA{}}, {":", c.Fg, color.NRGBA{}}, {"~", a[4], color.NRGBA{}}, {"$ ls", c.Fg, color.NRGBA{}}},
		{{"docs", a[4], color.NRGBA{}}, {"  ", c.Fg, color.NRGBA{}}, {"run.sh", a[2], color.NRGBA{}}, {"  ", c.Fg, color.NRGBA{}},
			{"notes.txt", c.Fg, color.NRGBA{}}, {"  ", c.Fg, color.NRGBA{}}, {"old.log", selFg, c.Selection}},
		{{"error", a[1], color.NRGBA{}}, {" warning", a[3], color.NRGBA{}}, {" info", a[6], color.NRGBA{}}, {" debug", a[5], color.NRGBA{}}, {" dim", a[8], color.NRGBA{}}},
		{{"demo@server", a[2], color.NRGBA{}}, {":", c.Fg, color.NRGBA{}}, {"~", a[4], color.NRGBA{}}, {"$ ", c.Fg, color.NRGBA{}}, {" ", c.Bg, c.Cursor}},
	}
	return box(gtx, 12, c.Bg, th.P.Border, func(gtx C) D {
		return layout.UniformInset(12).Layout(gtx, func(gtx C) D {
			rows := make([]layout.FlexChild, 0, len(lines))
			for _, l := range lines {
				l := l
				rows = append(rows, rigid(func(gtx C) D {
					cells := make([]layout.FlexChild, 0, len(l))
					for _, sp := range l {
						sp := sp
						cells = append(cells, rigid(func(gtx C) D {
							lbl := th.Label(13, sp.txt, sp.fg, false)
							lbl.Font.Typeface = th.Mono
							if sp.bg.A == 0 {
								return lbl.Layout(gtx)
							}
							m := op.Record(gtx.Ops)
							dims := lbl.Layout(gtx)
							call := m.Stop()
							fill(gtx, image.Rectangle{Max: dims.Size}, sp.bg)
							call.Add(gtx.Ops)
							return dims
						}))
					}
					return layout.Flex{}.Layout(gtx, cells...)
				}))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
		})
	})
}
