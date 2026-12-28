package ui

import (
	"context"
	"gioui.org/io/key"
	"image"
	"image/color"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// pageScaffold draws an app bar and a centered, scrolling column of items.
func (u *UI) pageScaffold(gtx C, bar *appBarState, list *widget.List, title, sub string, items []layout.Widget, fabClick *widget.Clickable, actions ...barAction) D {
	back := u.class == compact && !isRootPage(u.page)
	return u.pageWithBar(gtx, list, items, fabClick, func(gtx C) D { return u.appBar(gtx, bar, back, title, sub, actions...) })
}

// pageWithBar is pageScaffold with a bar of its own.
func (u *UI) pageWithBar(gtx C, list *widget.List, items []layout.Widget, fabClick *widget.Clickable, bar layout.Widget) D {
	th := u.th
	list.Axis = layout.Vertical
	return layout.Stack{}.Layout(gtx,
		layout.Stacked(func(gtx C) D {
			gtx.Constraints.Min = gtx.Constraints.Max
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				rigid(bar),
				flexed(1, func(gtx C) D {
					return th.List(gtx, list, len(items)+1, func(gtx C, i int) D {
						if i == len(items) {
							return layout.Spacer{Height: 96}.Layout(gtx)
						}
						return layout.Center.Layout(gtx, func(gtx C) D {
							gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(820))
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return layout.Inset{Left: 16, Right: 16, Bottom: 10}.Layout(gtx, items[i])
						})
					})
				}),
			)
		}),
		layout.Expanded(func(gtx C) D {
			if fabClick == nil {
				return D{}
			}
			return th.Corner().Layout(gtx, func(gtx C) D {
				return layout.UniformInset(20).Layout(gtx, func(gtx C) D { return fab(gtx, th, fabClick, icAdd) })
			})
		}),
	)
}

// listCard renders a standard row card: leading disc, title, subtitle, trailing.
func listCard(gtx C, th *Theme, click *widget.Clickable, lead Icon, leadBg, leadFg [2]uint32, title, sub string, mono bool, trailing layout.Widget) D {
	return listCardW(gtx, th, click, lead, leadBg, leadFg, title, func(gtx C) D {
		l := th.Label(13, sub, th.P.TextSec, false)
		l.MaxLines = 2
		if mono {
			l.MaxLines = 1
			l.Font.Typeface = th.Mono
			l.TextSize = 12
			gtx.Locale = ltrLocale
			if th.RTL {
				l.Alignment = text.End // below the name
			}
		}
		return l.Layout(gtx)
	}, trailing)
}

// listCardW is listCard with a subtitle of its own.
func listCardW(gtx C, th *Theme, click *widget.Clickable, lead Icon, leadBg, leadFg [2]uint32, title string, sub, trailing layout.Widget) D {
	body := func(gtx C) D {
		return card(gtx, th, func(gtx C) D {
			return th.Inset(12, 6, 12, 14).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D {
						s := gtx.Dp(40)
						bg := rgb(leadBg[0])
						if th.Dark {
							bg = rgb(leadBg[1])
						}
						fillRRect(gtx, image.Rect(0, 0, s, s), gtx.Dp(12), bg)
						gtx.Constraints = layout.Exact(image.Pt(s, s))
						return layout.Center.Layout(gtx, func(gtx C) D { return drawIcon(gtx, lead, 22, rgb(leadFg[0])) })
					}),
					spacerW(12),
					flexed(1, func(gtx C) D {
						return th.Col(gtx,
							rigid(func(gtx C) D { return th.Text(gtx, 16, title, th.P.Text, true) }),
							spacerH(2),
							rigid(sub),
						)
					}),
					spacerW(8),
					rigid(trailing),
				)
			})
		})
	}
	if click == nil {
		return body(gtx)
	}
	return pressable(gtx, th, click, 16, body)
}

// --- keys ----------------------------------------------------------------------------

type keysScreen struct {
	bar          appBarState
	list         widget.List
	fab, gen, im widget.Clickable
	more         map[string]*moreBtn
}

// moreBtn is the ⋮ button of a card; a right-click on the card does the same.
type moreBtn struct {
	widget.Clickable
	ctx bool
}

func (b *moreBtn) asked(gtx C) bool {
	right := rightClicked(gtx, &b.ctx)
	return b.Clicked(gtx) || right
}

func (k *keysScreen) btn(id string) *moreBtn {
	if k.more == nil {
		k.more = map[string]*moreBtn{}
	}
	b, ok := k.more[id]
	if !ok {
		b = new(moreBtn)
		k.more[id] = b
	}
	return b
}

func (k *keysScreen) Layout(gtx C, u *UI) D {
	th := u.th
	if k.fab.Clicked(gtx) {
		u.openModal(&Menu{Title: i18n.T("nav.keys"), Items: []MenuItem{
			{Icon: icAdd, Label: i18n.T("keys.generate"), Action: func() { u.generateKeyDialog(nil) }},
			{Icon: icDownload, Label: i18n.T("keys.import"), Action: func() { u.importKeyDialog(nil) }},
		}})
	}
	if k.gen.Clicked(gtx) {
		u.generateKeyDialog(nil)
	}
	if k.im.Clicked(gtx) {
		u.importKeyDialog(nil)
	}
	var items []layout.Widget
	if len(u.data.Keys) == 0 {
		items = append(items, func(gtx C) D {
			gtx.Constraints.Min.Y = gtx.Dp(340)
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				rigid(func(gtx C) D {
					return emptyState(gtx, th, icKey, i18n.T("keys.empty"), i18n.T("keys.emptyhint"), &k.gen, i18n.T("keys.generate"))
				}),
				rigid(func(gtx C) D { return button(gtx, th, &k.im, btnText, nil, i18n.T("keys.import")) }),
			)
		})
	}
	for _, key := range u.data.Keys {
		key := key
		more := k.btn(key.ID)
		if more.asked(gtx) {
			u.keyMenu(key)
		}
		items = append(items, func(gtx C) D {
			return contextArea(gtx, &more.ctx, func(gtx C) D {
				return listCard(gtx, th, nil, icKey, [2]uint32{0xFFF6DB, 0x33301C}, [2]uint32{0xE0A40E, 0}, key.Name,
					key.Type+"  "+key.Fingerprint, true, func(gtx C) D { return iconButton(gtx, th, &more.Clickable, icMore, th.P.TextSec) })
			})
		})
	}
	sub := "" // the empty page says it already
	if len(u.data.Keys) > 0 {
		sub = i18n.Plural("keys.count", len(u.data.Keys))
	}
	return u.pageScaffold(gtx, &k.bar, &k.list, i18n.T("nav.keys"), sub, items, &k.fab)
}

func (u *UI) keyMenu(k store.Key) {
	m := &Menu{Title: k.Name, Subtitle: i18n.Dots(k.Type, shortFP(k.Fingerprint)), Items: []MenuItem{
		{Icon: icCopy, Label: i18n.T("keys.copypub"), Action: func() { u.pendingCopy = k.Public }},
		{Icon: icUpload, Label: i18n.T("keys.install"), Action: func() { u.installKey(k) }},
		{Icon: icRename, Label: i18n.T("action.rename"), Action: func() {
			u.prompt(i18n.T("action.rename"), i18n.T("keys.name"), k.Name, i18n.T("action.rename"), false, func(n string) {
				if cur, ok := u.data.Key(k.ID); ok {
					k = cur
				}
				k.Name = n
				u.data.PutKey(k)
				u.save()
			})
		}},
		{Icon: icWarning, Label: i18n.T("keys.exportpriv"), Action: func() {
			u.confirm(i18n.T("keys.exportpriv"), i18n.T("keys.exportwarn"), i18n.T("action.copy"), true, func() { u.pendingCopy = k.PrivatePEM })
		}},
		{Icon: icDelete, Label: i18n.T("action.delete"), Danger: true, Action: func() {
			u.confirm(i18n.T("keys.deletetitle"), i18n.F("keys.deletemsg", k.Name), i18n.T("action.delete"), true, func() {
				u.data.DeleteKey(k.ID)
				u.save()
			})
		}},
	}}
	u.openModal(m)
}

// installKey appends the public key to ~/.ssh/authorized_keys on a server.
func (u *UI) installKey(k store.Key) {
	u.pickHost(i18n.T("keys.installon"), func(h store.Host) {
		u.connect(h, func(s *Session) {
			conn := s.Conn
			go func() {
				_, err := conn.Run(context.Background(), sshx.InstallKeyCommand(k.Public))
				u.post(func() {
					if err != nil {
						u.toastErr(i18n.F("keys.installfail", errText(err)))
						return
					}
					u.tryKey(k, s.Host)
				})
			}()
		})
	})
}

// tryKey signs in to h with the key alone, over a connection of its own, and
// offers to use it from then on. Nothing changes before it has worked: a server
// may refuse keys, or this kind of key.
func (u *UI) tryKey(k store.Key, h store.Host) {
	if h.Auth == store.AuthKey && h.KeyID == k.ID {
		u.toastMsg(i18n.F("keys.installed", h.Title()))
		return
	}
	alone := h
	alone.Auth, alone.KeyID, alone.Password = store.AuthKey, k.ID, ""
	cfg, err := u.hostConfig(context.Background(), alone)
	if err != nil {
		u.toastErr(friendlyErr(err))
		return
	}
	cfg.ConfirmHostKey = nil // it was accepted a moment ago; another one is refused
	cfg.Patient, cfg.OnSilent = false, nil
	go func() {
		conn, err := sshx.Dial(context.Background(), cfg)
		if err == nil {
			conn.Close()
		}
		u.post(func() {
			if err != nil {
				u.toastErr(i18n.F("keys.notaccepted", h.Title(), friendlyErr(err)))
				return
			}
			u.offerKey(k, h)
		})
	}()
}

func (u *UI) offerKey(k store.Key, h store.Host) {
	cur, ok := u.savedHost(h)
	if !ok || u.locked || u.modal != nil { // locked or busy meanwhile: don't get in the way
		u.toastMsg(i18n.F("keys.installed", h.Title()))
		return
	}
	msg := i18n.T("keys.usemsg")
	if cur.Password != "" {
		msg += " " + i18n.T("keys.usekeeps")
	}
	u.openModal(&Dialog{Title: i18n.F("keys.use", h.Title()), Message: msg, Icon: icKey, Buttons: []DialogBtn{
		{Label: i18n.T("open.notnow"), Kind: btnText},
		{Label: i18n.T("keys.usebtn"), Kind: btnFilled, Action: func(*Dialog) bool {
			cur, ok := u.savedHost(h)
			if _, still := u.data.Key(k.ID); !ok || !still {
				return true
			}
			edited := cur
			edited.Auth, edited.KeyID = store.AuthKey, k.ID
			edited = u.data.EditHost(cur, edited)
			for _, s := range u.sessions { // for its next connection
				if s.Host.ID == h.ID && sameLogin(s.Host, cur) {
					s.Host = edited
				}
			}
			u.save()
			u.toastMsg(i18n.F("keys.useon", h.Title()))
			return true
		}},
	}})
}

// savedHost is h as saved now, if its login is still the one h had.
func (u *UI) savedHost(h store.Host) (store.Host, bool) {
	if u.data == nil {
		return h, false
	}
	cur, ok := u.data.Host(h.ID)
	return cur, ok && sameLogin(cur, h)
}

func (u *UI) generateKeyDialog(done func(store.Key)) {
	name := newField(i18n.T("keys.name"), true)
	name.Editor.SetText("kobrish-" + time.Now().Format("20060102"))
	kinds := []string{sshx.KeyEd25519, sshx.KeyMLDSA, sshx.KeyECDSA, sshx.KeyRSA}
	labels := []string{i18n.T("keys.ed25519"), i18n.T("keys.pq"), "ECDSA P-256", "RSA 4096"}
	needs := []string{"", "OpenSSH 10.6+", "", ""} // what the server has to run
	sel := 0
	var clicks [4]widget.Clickable
	busy := false
	d := &Dialog{Title: i18n.T("keys.generate"), Icon: icKey, Fields: []*Field{name}}
	d.Body = func(gtx C) D {
		th := u.th
		for i := range clicks {
			if clicks[i].Clicked(gtx) {
				sel = i
			}
		}
		children := []layout.FlexChild{}
		for i := range labels {
			i := i
			children = append(children, rigid(func(gtx C) D {
				return layout.Inset{Bottom: 8}.Layout(gtx, func(gtx C) D { return optionRow(gtx, th, &clicks[i], labels[i], needs[i], sel == i) })
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	}
	d.Buttons = []DialogBtn{
		{Label: i18n.T("action.cancel"), Kind: btnText},
		{Label: i18n.T("keys.generatebtn"), Kind: btnFilled, Action: func(*Dialog) bool {
			if busy {
				return false
			}
			busy = true
			d.Buttons[1].Label = i18n.T("keys.generating") // RSA takes seconds on a phone
			n, kind := name.Text(), kinds[sel]
			if n == "" {
				n = kind
			}
			go func() {
				pemStr, info, err := sshx.GenerateKey(kind, n)
				u.post(func() {
					if u.modal != Modal(d) || u.data == nil {
						return // canceled or locked meanwhile
					}
					busy = false
					d.Buttons[1].Label = i18n.T("keys.generatebtn")
					if err != nil {
						u.toastErr(errText(err))
						return
					}
					k := u.data.PutKey(store.Key{Name: n, Type: info.Type, PrivatePEM: pemStr, Public: info.Authorized,
						Fingerprint: info.Fingerprint, Created: time.Now()})
					u.save()
					u.modal = nil
					u.toastMsg(i18n.F("keys.generated", n))
					if done != nil {
						done(k)
					}
				})
			}()
			return false
		}},
	}
	u.openModal(d)
}

// importKeyDialog imports a private key by pasting it, loading a file, or (on
// desktop) one click on a key found in ~/.ssh. done, if set, gets the new key
// (or the existing one when the same key was imported before).
//
// The key itself isn't shown: once there is one, its kind and fingerprint take
// the place of the text.
func (u *UI) importKeyDialog(done func(store.Key)) {
	name := newField(i18n.T("keys.name"), true)
	pemF := newField(i18n.T("keys.pem"), false)
	pemF.Mono = true
	pemF.Hint = "-----BEGIN OPENSSH PRIVATE KEY-----"
	var in struct {
		pem    string // "" while there is none
		info   sshx.KeyInfo
		locked bool
		err    error
	}
	var clearKey widget.Clickable
	pass := newField(i18n.T("keys.passphrase"), true)
	pass.Secret, pass.LTR = true, true
	var pick widget.Clickable
	var found []sshx.LocalKey
	var foundClicks widgetClicks
	chosen := -1
	if dir := u.plat.SSHDir; dir != "" {
		go func() {
			keys := sshx.FindLocalKeys(dir)
			u.post(func() { found = keys })
		}()
	}
	d := &Dialog{Title: i18n.T("keys.import"), Icon: icKey, Wide: true, Fields: []*Field{name, pemF}}
	take := func(text string) {
		in.pem = strings.TrimSpace(text)
		in.info, in.locked, in.err = sshx.PeekKey(in.pem)
		pemF.Editor = widget.Editor{} // with what could be undone
		pass.Editor.SetText("")
		pemF.Err, pass.Err = "", ""
		d.Fields = []*Field{name}
		if in.locked {
			d.Fields = append(d.Fields, pass)
		}
	}
	drop := func() {
		in.pem, chosen = "", -1
		pass.Editor.SetText("")
		d.Fields = []*Field{name, pemF}
	}
	d.Body = func(gtx C) D {
		th := u.th
		for i, k := range found {
			if foundClicks.at(i).Clicked(gtx) {
				if chosen == i {
					drop()
					continue
				}
				take(k.PEM)
				chosen = i
				name.Editor.SetText(k.Name)
				if in.locked && !u.mobile() {
					gtx.Execute(key.FocusCmd{Tag: &pass.Editor})
				}
			}
		}
		if clearKey.Clicked(gtx) {
			drop()
		}
		if t := pemF.Editor.Text(); in.pem == "" && holdsKey(t) {
			take(t)
			next := &name.Editor
			if in.locked {
				next = &pass.Editor
			}
			if !u.mobile() {
				gtx.Execute(key.FocusCmd{Tag: next})
			}
		}
		if pick.Clicked(gtx) && u.plat.ChooseFiles != nil {
			go func() {
				fs, err := u.plat.ChooseFiles()
				if err != nil || len(fs) == 0 {
					return
				}
				b, _ := io.ReadAll(io.LimitReader(fs[0], 64<<10))
				for _, f := range fs {
					f.Close()
				}
				nm, _ := pickedInfo(fs[0], 0)
				u.post(func() {
					chosen = -1
					take(string(b))
					if name.Text() == "" {
						name.Editor.SetText(nm)
					}
				})
			}()
		}
		var rows []layout.FlexChild
		if len(found) > 0 {
			rows = append(rows, rigid(func(gtx C) D {
				return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx C) D {
					return Fill(gtx, func(gtx C) D { return th.Text(gtx, 13, i18n.T("keys.found"), th.P.TextSec, false) })
				})
			}))
			for i, k := range found {
				i, k := i, k
				rows = append(rows, rigid(func(gtx C) D {
					sub := k.Type
					if k.Fingerprint != "" {
						if _, ok := u.keyByFingerprint(k.Fingerprint); ok {
							sub = i18n.T("keys.already")
						} else {
							sub = i18n.Dots(sub, shortFP(k.Fingerprint))
						}
					}
					return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx C) D {
						return optionRow(gtx, th, foundClicks.at(i), k.Name, sub, chosen == i)
					})
				}))
			}
			rows = append(rows, spacerH(4))
		}
		if u.plat.ChooseFiles != nil {
			rows = append(rows, rigid(func(gtx C) D {
				return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx C) D {
					return button(gtx, th, &pick, btnTonal, icAttach, i18n.T("keys.fromfile"))
				})
			}))
		}
		if in.pem != "" && (chosen < 0 || in.err != nil) { // a chosen one is marked in the list
			rows = append(rows, rigid(func(gtx C) D {
				return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx C) D { return u.keyCard(gtx, in.info, in.err, &clearKey) })
			}))
		}
		return th.Col(gtx, rows...)
	}
	d.Buttons = []DialogBtn{
		{Label: i18n.T("action.cancel"), Kind: btnText},
		{Label: i18n.T("keys.importbtn"), Kind: btnFilled, Action: func(*Dialog) bool {
			if in.pem == "" {
				if pemF.Err = i18n.T("err.required"); pemF.Text() != "" {
					pemF.Err = i18n.T("keys.notkey")
				}
				return false
			}
			if in.err != nil {
				return false // the card says it
			}
			pemStr := in.pem
			info, err := sshx.InspectKey(pemStr, pass.Editor.Text(), "")
			if err != nil {
				if pass.Err = i18n.T("keys.badpass"); err == sshx.ErrPassphraseNeeded {
					pass.Err = i18n.T("err.passphrase")
				}
				return false
			}
			// The same key twice would only confuse the key picker.
			if k, ok := u.keyByFingerprint(info.Fingerprint); ok {
				u.toastMsg(i18n.F("keys.exists", k.Name))
				if done != nil {
					done(k)
				}
				return true
			}
			n := name.Text()
			if n == "" {
				n = info.Type
			}
			k := u.data.PutKey(store.Key{Name: n, Type: info.Type, PrivatePEM: pemStr, Passphrase: pass.Editor.Text(),
				Public: info.Authorized, Fingerprint: info.Fingerprint, Created: time.Now()})
			u.save()
			u.toastMsg(i18n.F("keys.imported", n))
			if done != nil {
				done(k)
			}
			return true
		}},
	}
	u.openModal(d)
}

// holdsKey reports text that is a whole private key, readable or not.
func holdsKey(s string) bool {
	return strings.Contains(s, "-----BEGIN ") && strings.Contains(s, "-----END ") ||
		strings.Contains(s, "PuTTY-User-Key-File-") && strings.Contains(s, "Private-MAC:")
}

// keyCard shows a key that is about to be imported, without the key itself.
func (u *UI) keyCard(gtx C, info sshx.KeyInfo, err error, clear *widget.Clickable) D {
	th := u.th
	title, sub, c := info.Type, shortFP(info.Fingerprint), th.P.Primary
	switch {
	case err != nil:
		title, sub, c = i18n.T("keys.notkey"), "", th.P.Danger
	case info.Type == "": // the format says nothing before the passphrase
		title, sub = i18n.T("keys.locked"), ""
	default:
		if _, ok := u.keyByFingerprint(info.Fingerprint); ok {
			sub = i18n.T("keys.already")
		}
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return box(gtx, 12, th.P.SurfaceAlt, color.NRGBA{}, func(gtx C) D {
		return th.Inset(8, 4, 8, 14).Layout(gtx, func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				rigid(func(gtx C) D { return drawIcon(gtx, icKey, 22, c) }),
				spacerW(12),
				flexed(1, func(gtx C) D {
					return th.Col(gtx,
						rigid(func(gtx C) D { return Fill(gtx, func(gtx C) D { return th.Wrap(gtx, 15, title, th.P.Text) }) }),
						rigid(func(gtx C) D {
							if sub == "" {
								return D{}
							}
							return Fill(gtx, func(gtx C) D { return th.Name(gtx, 12, sub, th.P.TextSec, false) })
						}),
					)
				}),
				rigid(func(gtx C) D { return iconButton(gtx, th, clear, icClose, th.P.TextSec) }),
			)
		})
	})
}

// keyByFingerprint finds a saved key by its SHA256 fingerprint.
func (u *UI) keyByFingerprint(fp string) (store.Key, bool) {
	for _, k := range u.data.Keys {
		if k.Fingerprint == fp {
			return k, true
		}
	}
	return store.Key{}, false
}

// --- tunnels -----------------------------------------------------------------------------

type tunnelsScreen struct {
	bar        appBarState
	list       widget.List
	fab, empty widget.Clickable
	rows       map[string]*tunRowW
	hostFilter string
}

type tunRowW struct {
	sw   widget.Bool
	more moreBtn
}

func (t *tunnelsScreen) row(id string) *tunRowW {
	if t.rows == nil {
		t.rows = map[string]*tunRowW{}
	}
	r, ok := t.rows[id]
	if !ok {
		r = &tunRowW{}
		t.rows[id] = r
	}
	return r
}

func (t *tunnelsScreen) Layout(gtx C, u *UI) D {
	th := u.th
	if t.fab.Clicked(gtx) || t.empty.Clicked(gtx) {
		u.tunnelDialog(store.Tunnel{Kind: store.TunnelLocal, BindAddr: "127.0.0.1", TargetHost: "127.0.0.1", HostID: t.hostFilter})
	}
	var items []layout.Widget
	if len(u.data.Tunnels) == 0 {
		items = append(items, func(gtx C) D {
			gtx.Constraints.Min.Y = gtx.Dp(340)
			return emptyState(gtx, th, icSwap, i18n.T("tun.empty"), i18n.T("tun.emptyhint"), &t.empty, i18n.T("tun.add"))
		})
	}
	for _, tn := range u.data.Tunnels {
		tn := tn
		r := t.row(tn.ID)
		rt, running := u.tunnels[tn.ID]
		r.sw.Value = running
		if r.sw.Update(gtx) {
			if r.sw.Value {
				u.startTunnel(tn)
			} else {
				u.stopTunnel(tn.ID)
			}
		}
		if r.more.asked(gtx) {
			u.tunnelMenu(tn)
		}
		host, _ := u.data.Host(tn.HostID)
		state, short := host.Title(), ""
		if running {
			active, total, bytes := rt.t.Stats()
			state = i18n.F("tun.stats", active, total, i18n.Size(bytes))
			short = i18n.F("tun.stats.short", active, total, i18n.Size(bytes))
		}
		// The ports in full, then a line for the connections and the data.
		sub := func(gtx C) D {
			return th.Col(gtx,
				rigid(func(gtx C) D {
					l := th.Label(13, i18n.Keep(tunnelSpec(tn)), th.P.TextSec, false)
					l.MaxLines = 3
					return l.Layout(gtx)
				}),
				rigid(func(gtx C) D {
					if short != "" && gtx.Constraints.Max.X < gtx.Dp(260) { // by width, so that all rows read alike
						state = short
					}
					l := th.Label(13, state, th.P.TextSec, false)
					l.MaxLines = 2
					return l.Layout(gtx)
				}),
			)
		}
		items = append(items, func(gtx C) D {
			return contextArea(gtx, &r.more.ctx, func(gtx C) D {
				return listCardW(gtx, th, nil, icSwap, [2]uint32{0xE5F0FA, 0x182A3A}, [2]uint32{0x3A8DD6, 0}, tunnelName(tn), sub, func(gtx C) D {
					return th.Row(gtx, layout.Middle,
						rigid(func(gtx C) D { return toggle(gtx, th, &r.sw) }),
						rigid(func(gtx C) D { return iconButton(gtx, th, &r.more.Clickable, icMore, th.P.TextSec) }),
					)
				})
			})
		})
	}
	if len(u.tunnels) > 0 {
		gtx.Execute(opInvalidate(time.Second))
	}
	sub := ""
	if len(u.data.Tunnels) > 0 {
		sub = i18n.F("tun.running", len(u.tunnels))
	}
	return u.pageScaffold(gtx, &t.bar, &t.list, i18n.T("nav.tunnels"), sub, items, &t.fab)
}

func tunnelSpec(t store.Tunnel) string {
	spec := sshx.TunnelSpec{Kind: t.Kind, BindAddr: t.BindAddr, BindPort: t.BindPort, TargetHost: t.TargetHost, TargetPort: t.TargetPort}
	s := strings.ReplaceAll(spec.String(), " ", "\u00a0") // "-L" stays with its address
	if t.Kind == store.TunnelDynamic {
		return s
	}
	// Too long for a line, it breaks before the target and not inside a number.
	target := ":" + net.JoinHostPort(t.TargetHost, strconv.Itoa(t.TargetPort))
	return strings.TrimSuffix(s, target) + ":\u200b" + target[1:]
}

func kindLabel(k string) string {
	switch k {
	case store.TunnelRemote:
		return i18n.T("tun.remote")
	case store.TunnelDynamic:
		return i18n.T("tun.dynamic")
	}
	return i18n.T("tun.local")
}

func (u *UI) tunnelMenu(tn store.Tunnel) {
	u.openModal(&Menu{Title: tunnelName(tn), Subtitle: tunnelSpec(tn), Items: []MenuItem{
		{Icon: icEdit, Label: i18n.T("action.edit"), Action: func() { u.tunnelDialog(tn) }},
		{Icon: icDelete, Label: i18n.T("action.delete"), Danger: true, Action: func() {
			u.stopTunnel(tn.ID)
			u.data.DeleteTunnel(tn.ID)
			u.save()
		}},
	}})
}

func (u *UI) tunnelDialog(tn store.Tunnel) {
	orig := tn
	if len(u.data.Hosts) == 0 {
		u.toastErr(i18n.T("tun.nohosts"))
		return
	}
	if tn.HostID == "" {
		tn.HostID = u.data.RecentHosts()[0].ID
	}
	name := newField(i18n.T("tun.name"), true)
	name.Editor.SetText(tn.Name)
	bindAddr := newField(i18n.T("tun.bindaddr"), true)
	bindAddr.LTR = true
	bindAddr.Editor.SetText(tn.BindAddr)
	bindPort := newField(i18n.T("tun.bindport"), true)
	bindPort.Editor.InputHint = key.HintNumeric
	bindPort.LTR = true
	if tn.BindPort > 0 {
		bindPort.Editor.SetText(strconv.Itoa(tn.BindPort))
	}
	tHost := newField(i18n.T("tun.targethost"), true)
	tHost.LTR = true
	tHost.Editor.SetText(tn.TargetHost)
	tPort := newField(i18n.T("tun.targetport"), true)
	tPort.Editor.InputHint = key.HintNumeric
	tPort.LTR = true
	if tn.TargetPort > 0 {
		tPort.Editor.SetText(strconv.Itoa(tn.TargetPort))
	}
	var kindClicks [3]widget.Clickable
	kinds := []string{store.TunnelLocal, store.TunnelRemote, store.TunnelDynamic}
	var hostClicks widgetClicks
	var auto widget.Bool
	auto.Value = tn.AutoStart
	title := i18n.T("tun.add")
	if tn.ID != "" {
		title = i18n.T("tun.edit")
	}
	d := &Dialog{Title: title, Icon: icSwap, Wide: true, First: name}
	d.Body = func(gtx C) D {
		th := u.th
		for i := range kindClicks {
			if kindClicks[i].Clicked(gtx) {
				tn.Kind = kinds[i]
			}
		}
		hosts := u.data.RecentHosts()
		for i, h := range hosts {
			if hostClicks.at(i).Clicked(gtx) {
				tn.HostID = h.ID
			}
		}
		sel := 0
		for i, k := range kinds {
			if k == tn.Kind {
				sel = i
			}
		}
		rows := []layout.FlexChild{
			rigid(func(gtx C) D {
				return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx C) D { return name.Layout(gtx, th) })
			}),
			rigid(func(gtx C) D {
				return segmented(gtx, th, kindClicks[:], []string{i18n.T("tun.local"), i18n.T("tun.remote"), i18n.T("tun.dynamic")}, sel)
			}),
			rigid(func(gtx C) D {
				return layout.Inset{Top: 8, Bottom: 10}.Layout(gtx, func(gtx C) D {
					return Fill(gtx, func(gtx C) D { return th.Wrap(gtx, 12, i18n.T("tun.help."+tn.Kind), th.P.TextSec) })
				})
			}),
			rigid(func(gtx C) D {
				return Fill(gtx, func(gtx C) D { return th.Text(gtx, 13, i18n.T("tun.via"), th.P.TextSec, false) })
			}),
		}
		for i, h := range hosts {
			i, h := i, h
			rows = append(rows, rigid(func(gtx C) D {
				return layout.Inset{Top: 6}.Layout(gtx, func(gtx C) D { return optionRow(gtx, th, hostClicks.at(i), h.Title(), h.Label(), tn.HostID == h.ID) })
			}))
		}
		rows = append(rows,
			rigid(func(gtx C) D {
				return layout.Inset{Top: 12}.Layout(gtx, func(gtx C) D {
					return th.fields(gtx, []float32{2, 1}, bindAddr, bindPort)
				})
			}),
			rigid(func(gtx C) D {
				if tn.Kind == store.TunnelDynamic {
					return D{}
				}
				return layout.Inset{Top: 12}.Layout(gtx, func(gtx C) D {
					return th.fields(gtx, []float32{2, 1}, tHost, tPort)
				})
			}),
			rigid(func(gtx C) D {
				return layout.Inset{Top: 12}.Layout(gtx, func(gtx C) D {
					return th.Row(gtx, layout.Middle,
						flexed(1, func(gtx C) D {
							return Fill(gtx, func(gtx C) D { return th.Text(gtx, 15, i18n.T("tun.autostart"), th.P.Text, false) })
						}),
						rigid(func(gtx C) D { return toggle(gtx, th, &auto) }),
					)
				})
			}),
		)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
	}
	d.Buttons = []DialogBtn{
		{Label: i18n.T("action.cancel"), Kind: btnText},
		{Label: i18n.T("action.save"), Kind: btnFilled, Action: func(*Dialog) bool {
			ok := true
			parse := func(f *Field, required bool) int {
				f.Err = ""
				n, err := strconv.Atoi(f.Text())
				if f.Text() == "" && !required {
					return 0
				}
				if err != nil || n < 0 || n > 65535 {
					f.Err = i18n.T("host.badport")
					ok = false
				}
				return n
			}
			tn.Name = name.Text()
			tn.BindAddr = bindAddr.Text()
			tn.BindPort = parse(bindPort, true)
			if tn.Kind != store.TunnelDynamic {
				tn.TargetHost = tHost.Text()
				tn.TargetPort = parse(tPort, true)
				if tn.TargetHost == "" {
					tHost.Err = i18n.T("err.required")
					ok = false
				}
			}
			tn.AutoStart = auto.Value
			if !ok {
				return false
			}
			running := u.tunnels[tn.ID] != nil
			tn = u.data.EditTunnel(orig, tn)
			u.save()
			if running {
				u.stopTunnel(tn.ID)
				u.startTunnel(tn)
			}
			return true
		}},
	}
	u.openModal(d)
}

// --- transfers ----------------------------------------------------------------------------

type transfersScreen struct {
	bar      appBarState
	list     widget.List
	clearBtn widget.Clickable
	clearQ   widget.Clickable
	rows     widgetClicks
}

func (t *transfersScreen) Layout(gtx C, u *UI) D {
	th := u.th
	if t.clearBtn.Clicked(gtx) {
		u.confirm(i18n.T("xfer.clear"), i18n.T("xfer.clearmsg"), i18n.T("xfer.clear"), true, func() {
			u.data.Transfers = nil
			u.save()
		})
	}
	if t.clearQ.Clicked(gtx) {
		u.queue.ClearFinished()
	}
	var items []layout.Widget
	jobs := u.queue.Jobs()
	n, rate := u.queue.Active()
	if len(jobs) > 0 {
		items = append(items, func(gtx C) D {
			return th.RowSpacing(gtx, layout.Middle, layout.SpaceBetween,
				flexed(1, func(gtx C) D { return sectionHeader(gtx, th, i18n.F("queue.title", n, i18n.Rate(rate)), "", nil) }),
				rigid(func(gtx C) D { return button(gtx, th, &t.clearQ, btnText, nil, i18n.T("queue.clear")) }),
			)
		})
		for _, j := range jobs {
			j := j
			items = append(items, func(gtx C) D {
				return card(gtx, th, func(gtx C) D {
					return layout.UniformInset(12).Layout(gtx, func(gtx C) D { return u.jobRow(gtx, &u.files, j, false) })
				})
			})
		}
	}
	items = append(items, func(gtx C) D {
		return th.RowSpacing(gtx, layout.Middle, layout.SpaceBetween,
			flexed(1, func(gtx C) D { return sectionHeader(gtx, th, i18n.T("xfer.history"), "", nil) }),
			rigid(func(gtx C) D {
				if len(u.data.Transfers) == 0 {
					return D{}
				}
				return button(gtx, th, &t.clearBtn, btnText, nil, i18n.T("xfer.clear"))
			}),
		)
	})
	if len(u.data.Transfers) == 0 {
		items = append(items, func(gtx C) D { return th.Wrap(gtx, 14, i18n.T("home.notransfers"), th.P.TextMuted) })
	}
	for i, r := range u.data.Transfers {
		i, r := i, r
		items = append(items, func(gtx C) D { return u.transferRecordRow(gtx, t.rows.at(i), r) })
	}
	return u.pageScaffold(gtx, &t.bar, &t.list, i18n.T("nav.transfers"), "", items, nil)
}

var _ = sftpx.Done
