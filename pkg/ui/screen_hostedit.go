package ui

import (
	"slices"
	"strconv"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

type hostEditScreen struct {
	bar                                    appBarState
	id                                     string
	focusFirst                             bool
	orig                                   store.Host
	name, addr, port, user, pass, startDir *Field
	auth                                   string
	authClicks                             [3]widget.Clickable
	keyID                                  string
	keyBtn                                 widget.Clickable
	fav, critical                          widget.Bool
	category                               string
	catBtn, viaBtn                         widget.Clickable
	via                                    string
	save, saveConnect, del, genKey, imKey  widget.Clickable
	list                                   widget.List
	howMany                                [2]widget.Clickable
	many                                   bool // adding several, from a file
	example, choose, export                widget.Clickable

	was string // form() when nothing was changed
}

// form is what the user would lose by leaving: all of it, or for a new server
// what was typed. The separator can't be typed.
func (e *hostEditScreen) form() string {
	f := []string{e.name.Editor.Text(), e.addr.Editor.Text(), e.port.Editor.Text(), e.user.Editor.Text(),
		e.pass.Editor.Text(), e.startDir.Editor.Text()}
	if e.id != "" {
		f = append(f, e.auth, e.keyID, e.category, e.via, strconv.FormatBool(e.fav.Value), strconv.FormatBool(e.critical.Value))
	}
	return strings.Join(f, "\x00")
}

func (u *UI) startNewHost() {
	if u.roomToSave() {
		u.editHost(store.Host{Port: 22, Auth: store.AuthPassword})
	}
}

func (u *UI) editHost(h store.Host) {
	if u.keepEditor(func() { u.editHost(h) }) {
		return
	}
	e := &u.hostEdit
	*e = hostEditScreen{via: h.Net, id: h.ID, orig: h, auth: h.Auth, keyID: h.KeyID}
	if e.auth == "" {
		e.auth = store.AuthPassword
	}
	mk := func(label, val, hint string) *Field {
		f := newField(label, true)
		f.Editor.SetText(val)
		f.Hint = hint
		f.LTR = true
		return f
	}
	e.name = mk(i18n.T("host.name"), h.Name, "prod-api")
	e.name.LTR = false
	e.addr = mk(i18n.T("host.addr"), h.Addr, "10.0.0.12 / example.com")
	e.addr.Editor.InputHint = key.HintURL
	port := ""
	if h.Port != 0 {
		port = strconv.Itoa(h.Port)
	}
	e.port = mk(i18n.T("host.port"), port, "22")
	e.port.Editor.InputHint = key.HintNumeric
	e.user = mk(i18n.T("host.user"), h.User, "root / deploy")
	e.pass = mk(i18n.T("host.password"), h.Password, "")
	e.pass.Secret = true
	e.startDir = mk(i18n.T("host.startdir"), h.StartDir, "/var/www")
	e.fav.Value, e.critical.Value = h.Favorite, h.Critical
	e.category = h.Category
	e.was = e.form()
	e.focusFirst = h.ID == "" && !u.mobile() // phones would cover half the form with the keyboard
	u.navigate(PageHostEdit)
}

// validHost reports whether the Host field holds only a host: a name, an
// IPv4 address or a bare IPv6 address. User and port have their own fields.
func validHost(h string) bool {
	if strings.ContainsAny(h, "@/ ") {
		return false
	}
	// One colon is "host:port"; IPv6 addresses have at least two.
	return strings.Count(h, ":") != 1
}

func (e *hostEditScreen) collect(u *UI) (store.Host, bool) {
	h := e.orig
	h.ID = e.id
	h.Name = e.name.Text()
	h.Addr = strings.Trim(strings.TrimSpace(e.addr.Text()), "[]")
	h.User = e.user.Text()
	h.Port = 22
	ok := true
	for _, f := range []*Field{e.addr, e.port, e.user} {
		f.Err = ""
	}
	if p := e.port.Text(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			e.port.Err = i18n.T("host.badport")
			ok = false
		}
		h.Port = n
	}
	if h.Addr == "" {
		e.addr.Err = i18n.T("err.required")
		ok = false
	} else if !validHost(h.Addr) {
		e.addr.Err = i18n.T("host.badhost")
		ok = false
	}
	if h.User == "" {
		e.user.Err = i18n.T("err.required")
		ok = false
	}
	h.Auth = e.auth
	h.Password = e.pass.Editor.Text()
	h.KeyID = e.keyID
	h.Net = e.via
	if h.Auth == store.AuthKey && h.KeyID == "" {
		u.toastErr(i18n.T("host.pickkey"))
		ok = false
	}
	h.StartDir = e.startDir.Text()
	h.Favorite, h.Critical = e.fav.Value, e.critical.Value
	h.Category = e.category
	return h, ok
}

// store saves the form, if it is filled in right.
func (e *hostEditScreen) store(u *UI) (store.Host, bool) {
	h, ok := e.collect(u)
	if !ok {
		return h, false
	}
	if h.Net != "" && (h.Net != e.orig.Net || h.ID == "") && !u.roomVia(h.ID) {
		return h, false
	}
	h = u.data.EditHost(e.orig, h)
	u.save()
	e.was = e.form()
	for _, s := range u.sessions {
		if s.Host.ID == h.ID && (s.State == sFailed || s.State == sClosed) {
			s.setHost(h)
		}
	}
	return h, true
}

func (e *hostEditScreen) Layout(gtx C, u *UI) D {
	th := u.th
	if e.focusFirst {
		e.focusFirst = false
		gtx.Execute(key.FocusCmd{Tag: &e.name.Editor})
	}
	auths := []string{store.AuthPassword, store.AuthKey, store.AuthAgent}
	authLabels := []string{i18n.T("auth.password"), i18n.T("auth.key"), i18n.T("auth.agent")}
	if u.plat.Mobile && e.auth != store.AuthAgent {
		// Phones have no SSH agent to use.
		auths, authLabels = auths[:2], authLabels[:2]
	}
	// Enter (the keyboard's action key) moves to the next field; in the last one it closes the
	// keyboard. On a desktop it connects from the password and from the last field.
	enter := false
	chain := []*Field{e.name, e.addr, e.port, e.user}
	if e.auth != store.AuthAgent {
		chain = append(chain, e.pass)
	}
	chain = append(chain, e.startDir)
	for i, f := range chain {
		for {
			ev, ok := f.Editor.Update(gtx)
			if !ok {
				break
			}
			if _, ok := ev.(widget.SubmitEvent); !ok {
				continue
			}
			if !u.mobile() && (f == e.pass || i+1 == len(chain)) {
				enter = true
			} else if i+1 < len(chain) {
				gtx.Execute(key.FocusCmd{Tag: &chain[i+1].Editor})
			} else {
				gtx.Execute(key.FocusCmd{})
				gtx.Execute(key.SoftKeyboardCmd{Show: false})
			}
		}
	}
	for i := range auths {
		if e.authClicks[i].Clicked(gtx) {
			e.auth = auths[i]
		}
	}
	if e.keyBtn.Clicked(gtx) {
		u.pickKey(e.keyID, func(id string) { e.keyID = id })
	}
	if e.genKey.Clicked(gtx) {
		u.generateKeyDialog(func(k store.Key) { e.keyID, e.auth = k.ID, store.AuthKey })
	}
	if e.imKey.Clicked(gtx) {
		u.importKeyDialog(func(k store.Key) { e.keyID, e.auth = k.ID, store.AuthKey })
	}
	if e.viaBtn.Clicked(gtx) {
		u.pickNet("", e.via, e.id, func(id string) { e.via = id })
	}
	if e.catBtn.Clicked(gtx) {
		u.pickCategory(e.name.Text(), e.category, func(id string) { e.category = id })
	}
	saveClicked, connectClicked := e.save.Clicked(gtx), e.saveConnect.Clicked(gtx) || enter
	if saveClicked || connectClicked {
		if h, ok := e.store(u); ok {
			u.goBack()
			if connectClicked {
				u.browseEdited(h)
			} else {
				u.toastMsg(i18n.F("host.saved", h.Title()))
			}
		}
	}
	if e.del.Clicked(gtx) && e.id != "" {
		h := e.orig
		if now, ok := u.data.Host(e.id); ok {
			h = now
		}
		u.confirmDeleteHost(h, func() {
			u.data.DeleteHost(e.id)
			u.save()
			for _, s := range slices.Clone(u.sessions) {
				if s.Host.ID == e.id && !s.connected() {
					s.close() // nothing is left to retry
				}
			}
			e.was = e.form()
			u.goBack()
		})
	}

	title := i18n.T("hosts.add")
	if e.id != "" {
		title = i18n.T("host.edit")
	}
	items := []layout.Widget{
		func(gtx C) D { return e.name.Layout(gtx, th) },
		func(gtx C) D {
			return th.fields(gtx, []float32{3, 1}, e.addr, e.port)
		},
		func(gtx C) D { return u.viaRow(gtx, &e.viaBtn, e.via, e.id) },
		func(gtx C) D { return e.user.Layout(gtx, th) },
		func(gtx C) D {
			return th.Col(gtx,
				rigid(func(gtx C) D {
					return th.Inset(0, 2, 0, 2).Layout(gtx, func(gtx C) D { return th.Text(gtx, 13, i18n.T("host.auth"), th.P.TextSec, false) })
				}),
				spacerH(6),
				rigid(func(gtx C) D {
					labels := authLabels
					sel := 0
					for i, a := range auths {
						if a == e.auth {
							sel = i
						}
					}
					return segmented(gtx, th, e.authClicks[:len(labels)], labels, sel)
				}),
			)
		},
	}
	switch e.auth {
	case store.AuthKey:
		if len(u.data.Keys) > 0 {
			items = append(items, func(gtx C) D { return u.keyRow(gtx, &e.keyBtn, e.keyID) })
		}
		items = append(items, func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				flexed(1, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return button(gtx, th, &e.genKey, btnTonal, icAdd, i18n.T("keys.generate"))
				}),
				spacerW(10),
				flexed(1, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return button(gtx, th, &e.imKey, btnTonal, icDownload, i18n.T("keys.import"))
				}),
			)
		})
		items = append(items, func(gtx C) D {
			e.pass.Label = i18n.T("host.passwordopt")
			return e.pass.Layout(gtx, th)
		})
	case store.AuthAgent:
		items = append(items, func(gtx C) D { return th.Wrap(gtx, 13, i18n.T("host.agenthint"), th.P.TextSec) })
	default:
		items = append(items, func(gtx C) D {
			e.pass.Label = i18n.T("host.passwordask")
			return e.pass.Layout(gtx, th)
		})
	}
	items = append(items, func(gtx C) D { return e.startDir.Layout(gtx, th) })
	if u.proFeatures() {
		items = append(items, func(gtx C) D {
			return pressable(gtx, th, &e.catBtn, 10, func(gtx C) D {
				return th.Inset(8, 0, 8, 2).Layout(gtx, func(gtx C) D {
					return th.Row(gtx, layout.Middle,
						flexed(1, func(gtx C) D {
							return Fill(gtx, func(gtx C) D { return th.Text(gtx, 15, i18n.T("cat.title"), th.P.Text, false) })
						}),
						spacerW(12),
						rigid(func(gtx C) D {
							gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(200))
							return th.Text(gtx, 14, u.categoryLabel(e.category), th.P.TextSec, false)
						}),
						rigid(func(gtx C) D {
							return th.Mirror(gtx, func(gtx C) D { return drawIcon(gtx, icChevron, 22, th.P.TextMuted) })
						}),
					)
				})
			})
		})
	}
	items = append(items,
		func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				spacerW(2),
				flexed(1, func(gtx C) D {
					return Fill(gtx, func(gtx C) D { return th.Text(gtx, 15, i18n.T("hosts.favorite"), th.P.Text, false) })
				}),
				rigid(func(gtx C) D { return toggle(gtx, th, &e.fav) }),
			)
		},
		func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				spacerW(2),
				flexed(1, func(gtx C) D {
					return Fill(gtx, func(gtx C) D {
						return th.Col(gtx,
							rigid(func(gtx C) D { return th.Text(gtx, 15, i18n.T("host.critical"), th.P.Text, false) }),
							spacerH(2),
							rigid(func(gtx C) D { return th.Wrap(gtx, 13, i18n.T("host.critical.sub"), th.P.TextSec) }),
						)
					})
				}),
				spacerW(12),
				rigid(func(gtx C) D { return toggle(gtx, th, &e.critical) }),
			)
		},
		func(gtx C) D {
			return layout.Inset{Top: 8}.Layout(gtx, func(gtx C) D {
				save := func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return button(gtx, th, &e.save, btnOutline, nil, i18n.T("action.save"))
				}
				connect := func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return button(gtx, th, &e.saveConnect, btnFilled, nil, i18n.T("host.saveconnect"))
				}
				half := gtx
				half.Constraints.Max.X = (gtx.Constraints.Max.X - gtx.Dp(10+2*36)) / 2 // less the button's margins
				if !th.Fits(half, 14, i18n.T("host.saveconnect")) {
					return th.Col(gtx, rigid(connect), spacerH(10), rigid(save))
				}
				return th.Row(gtx, layout.Middle, flexed(1, save), spacerW(10), flexed(1, connect))
			})
		},
	)
	if e.id == "" && u.plat.ChooseFiles != nil {
		for i := range e.howMany {
			if e.howMany[i].Clicked(gtx) && e.many != (i == 1) {
				e.many = i == 1
				e.list.Position = layout.Position{}
				gtx.Execute(key.FocusCmd{}) // the field that had it is gone
			}
		}
		sel := 0
		if e.many {
			sel, items = 1, u.importSteps(gtx, &e.example, &e.choose, &e.export)
		}
		items = append([]layout.Widget{func(gtx C) D {
			return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx C) D {
				return segmented(gtx, th, e.howMany[:], []string{i18n.T("csv.one"), i18n.T("csv.several")}, sel)
			})
		}}, items...)
	}
	var tools []barAction // away from Save, where it could be hit by mistake
	if e.id != "" {
		tools = append(tools, barAction{&e.del, icDelete})
	}
	e.list.Axis = layout.Vertical
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		rigid(func(gtx C) D { return u.appBar(gtx, &e.bar, true, title, "", tools...) }),
		flexed(1, func(gtx C) D {
			return th.List(gtx, &e.list, len(items), func(gtx C, i int) D {
				return layout.Center.Layout(gtx, func(gtx C) D {
					gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(640))
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.Inset{Left: 18, Right: 18, Top: 7, Bottom: 7}.Layout(gtx, items[i])
				})
			})
		}),
	)
}

func shortFP(fp string) string {
	if len(fp) > 22 {
		return fp[:22] + "…"
	}
	return fp
}
