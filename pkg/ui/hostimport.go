package ui

import (
	"cmp"
	"errors"
	"net"
	"strings"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/hostcsv"
	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// Adding several servers from a CSV file (decided 2026-12-29: no .xlsx). They
// share one login, typed here: a password in the file isn't read.

type importRow struct {
	hostcsv.Row
	click widget.Clickable
	off   bool // left out by the user
	saved bool // the same address, port and user is saved already
	twice bool // or further up in the file
}

func (r *importRow) usable() bool { return r.Problem == hostcsv.OK && !r.saved && !r.twice }
func (r *importRow) chosen() bool { return r.usable() && !r.off }

type importScreen struct {
	open     bool
	bar      appBarState
	list     widget.List
	name     string // of the file
	hadPw    bool   // the file has a column with passwords
	rows     []*importRow
	user     *Field
	pass     *Field
	auth     string
	auths    [2]widget.Clickable
	keyID    string
	keyBtn   widget.Clickable
	genKey   widget.Clickable
	imKey    widget.Clickable
	add, all widget.Clickable

	checked struct { // what saved and twice were found out with
		user  string
		hosts int
		done  bool
	}
}

// importSteps is the page "Add servers" with "Several servers" chosen. What it
// is for can be read without Pro; the buttons offer it.
func (u *UI) importSteps(gtx C, example, choose, export *widget.Clickable) []layout.Widget {
	th := u.th
	if example.Clicked(gtx) {
		u.saveImportTemplate()
	}
	if choose.Clicked(gtx) {
		u.pickImport()
	}
	if export.Clicked(gtx) {
		u.exportHosts("", u.data.Hosts)
	}
	n := 0
	step := func(s string, below layout.Widget) layout.Widget {
		n++
		no := itoa(n) + "."
		return func(gtx C) D {
			return formCard(gtx, th, func(gtx C) D {
				return th.Row(gtx, layout.Start,
					rigid(func(gtx C) D { return th.Text(gtx, 15, no, th.P.Primary, true) }), spacerW(10),
					flexed(1, func(gtx C) D { return th.Wrap(gtx, 15, s, th.P.Text) }))
			}, below)
		}
	}
	wide := func(c *widget.Clickable, kind btnKind, ic Icon, s string) layout.Widget {
		return func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return button(gtx, th, c, kind, ic, s)
		}
	}
	table := hostcsv.Table(i18n.Lang() == "ar")
	items := []layout.Widget{
		func(gtx C) D { return th.Wrap(gtx, 14, i18n.T("csv.intro"), th.P.TextSec) },
		step(i18n.T("csv.step1"), wide(example, btnTonal, icDownload, i18n.T("csv.template"))),
		step(i18n.T("csv.step2"), func(gtx C) D {
			return th.Col(gtx, rigid(func(gtx C) D { return exampleTable(gtx, th, table) }), spacerH(8),
				rigid(func(gtx C) D { return th.Wrap(gtx, 13, i18n.T("csv.guidenote"), th.P.TextSec) }))
		}),
		step(i18n.T("csv.step3"), wide(choose, btnFilled, icDoc, i18n.T("csv.choose"))),
	}
	if len(u.data.Hosts) > 0 && u.plat.CreateFile != nil { // the other way round
		items = append(items, func(gtx C) D { return formCard(gtx, th, wide(export, btnTonal, icUpload, i18n.T("exp.all"))) })
	}
	return items
}

func exampleTable(gtx C, th *Theme, rows [][]string) D {
	size, pad, wide := unit.Sp(13), unit.Dp(8), []float32{21, 26, 15, 19, 19}
	if gtx.Constraints.Max.X < gtx.Dp(400) {
		size, pad, wide = 11, 3, []float32{21.5, 24, 13.2, 21, 20.3}
	}
	return box(gtx, 10, th.P.SurfaceAlt, th.P.Border, func(gtx C) D {
		var ch []layout.FlexChild
		for i, r := range rows {
			if i > 0 {
				ch = append(ch, rigid(func(gtx C) D { return divider(gtx, th) }))
			}
			ch = append(ch, rigid(func(gtx C) D {
				cells := make([]layout.FlexChild, len(r))
				for k, s := range r {
					cells[k] = flexed(wide[k], func(gtx C) D {
						return layout.Inset{Left: pad, Right: pad, Top: 8, Bottom: 8}.Layout(gtx, func(gtx C) D {
							return Fill(gtx, func(gtx C) D { return th.Name(gtx, size, s, th.P.Text, i == 0) })
						})
					})
				}
				return th.Row(gtx, layout.Middle, cells...)
			}))
		}
		return th.Col(gtx, ch...)
	})
}

// severalAllowed reports whether what works on several servers may be used,
// or offers Pro.
func (u *UI) severalAllowed() bool {
	if u.proFeatures() {
		return true
	}
	u.proFor(i18n.T("pro.whyseveral"))
	return false
}

func (u *UI) saveImportTemplate() {
	if !u.severalAllowed() || u.plat.CreateFile == nil {
		return
	}
	u.saveCSV("servers.csv", hostcsv.Template(i18n.Lang() == "ar"), i18n.T("csv.templatedone"))
}

// saveCSV asks where to put b, and says done once it is there.
func (u *UI) saveCSV(name string, b []byte, done string) {
	go func() {
		w, err := u.plat.CreateFile(name)
		if err == nil {
			_, err = w.Write(b)
			if cerr := w.Close(); err == nil {
				err = cerr
			}
		}
		u.post(func() {
			switch {
			case err == nil:
				u.toastMsg(done)
			case !isCancel(err):
				u.toastErr(errText(err))
			}
		})
	}()
}

func (u *UI) pickImport() {
	if !u.severalAllowed() {
		return
	}
	go func() {
		fs, err := u.plat.ChooseFiles()
		if err != nil || len(fs) == 0 {
			if err != nil && !isCancel(err) {
				u.post(func() { u.toastErr(errText(err)) })
			}
			return
		}
		name, _ := pickedInfo(fs[0], 0)
		f, err := hostcsv.Read(fs[0])
		for _, x := range fs {
			x.Close()
		}
		u.post(func() {
			if u.locked {
				return
			}
			if err != nil {
				u.toastErr(importErr(err))
				return
			}
			u.showImport(name, f)
		})
	}()
}

func importErr(err error) string {
	switch {
	case errors.Is(err, hostcsv.ErrNotCSV):
		return i18n.T("csv.err.format")
	case errors.Is(err, hostcsv.ErrEncoding):
		return i18n.T("csv.err.encoding")
	case errors.Is(err, hostcsv.ErrTooBig):
		return i18n.T("csv.err.big")
	case errors.Is(err, hostcsv.ErrEmpty):
		return i18n.T("csv.err.empty")
	}
	return errText(err)
}

func (u *UI) showImport(name string, f hostcsv.File) {
	if u.keepEditor(func() { u.showImport(name, f) }) {
		return
	}
	s := &u.impScr
	*s = importScreen{open: true, name: name, hadPw: f.Password, auth: store.AuthPassword}
	for _, r := range f.Rows {
		s.rows = append(s.rows, &importRow{Row: r})
	}
	s.user = newField(i18n.T("csv.user"), true)
	s.user.LTR, s.user.Hint = true, "root / deploy"
	s.pass = newField("", true)
	s.pass.LTR, s.pass.Secret = true, true
	u.navigate(PageHostImport)
}

// loginKey tells servers apart: the same one isn't added twice.
func loginKey(addr string, port int, user string) string {
	if port == 0 {
		port = 22
	}
	if ip := net.ParseIP(addr); ip != nil {
		addr = ip.String()
	}
	return strings.ToLower(addr) + " " + itoa(port) + " " + user
}

func (r *importRow) login(user string) string {
	if r.User != "" {
		user = r.User
	}
	return loginKey(r.Addr, r.Port, user)
}

// check finds the servers that are there already, when something changed.
func (s *importScreen) check(u *UI) {
	user := s.user.Text()
	if s.checked.done && s.checked.user == user && s.checked.hosts == len(u.data.Hosts) {
		return
	}
	s.checked.done, s.checked.user, s.checked.hosts = true, user, len(u.data.Hosts)
	saved, seen := map[string]bool{}, map[string]bool{}
	for _, h := range u.data.Hosts {
		saved[loginKey(h.Addr, h.Port, h.User)] = true
	}
	for _, r := range s.rows {
		if r.Problem != hostcsv.OK {
			continue
		}
		k := r.login(user)
		r.saved, r.twice = saved[k], seen[k]
		seen[k] = true
	}
}

// store adds the chosen servers.
func (s *importScreen) store(u *UI) {
	s.checked.done = false // sync may have changed the servers without changing how many there are
	s.check(u)
	user := s.user.Text()
	var add []*importRow
	for _, r := range s.rows {
		if !r.chosen() {
			continue
		}
		if r.User == "" && user == "" {
			s.user.Err = i18n.T("err.required")
			s.list.Position = layout.Position{}
			return
		}
		add = append(add, r)
	}
	if _, ok := u.data.Key(s.keyID); s.auth == store.AuthKey && !ok {
		u.toastErr(i18n.T("host.pickkey"))
		return
	}
	if len(add) == 0 {
		return
	}
	for _, r := range add {
		h := store.Host{Name: r.Name, Addr: r.Addr, Port: r.Port, User: r.User, Auth: s.auth, Password: s.pass.Editor.Text()}
		if h.Port == 0 {
			h.Port = 22
		}
		if h.User == "" {
			h.User = user
		}
		if h.Auth == store.AuthKey {
			h.KeyID = s.keyID
		}
		if r.Category != "" {
			h.Category = u.data.AddCategory(r.Category).ID
		}
		u.data.PutHost(h)
	}
	u.save()
	*s = importScreen{}
	u.navigateRoot(PageHome)
	u.toastMsg(i18n.Plural("csv.added", len(add)))
}

func (s *importScreen) Layout(gtx C, u *UI) D {
	th := u.th
	if !s.open {
		u.post(func() {
			if u.page == PageHostImport {
				u.navigateRoot(PageHome)
			}
		})
		return D{Size: gtx.Constraints.Max}
	}
	for _, f := range []*Field{s.user, s.pass} {
		for {
			if _, ok := f.Editor.Update(gtx); !ok {
				break
			}
		}
	}
	for i, a := range []string{store.AuthPassword, store.AuthKey} {
		if s.auths[i].Clicked(gtx) {
			s.auth = a
		}
	}
	chose := func(k store.Key) { s.keyID, s.auth = k.ID, store.AuthKey }
	if s.keyBtn.Clicked(gtx) {
		u.pickKey(s.keyID, func(id string) { s.keyID = id })
	}
	if s.genKey.Clicked(gtx) {
		u.generateKeyDialog(chose)
	}
	if s.imKey.Clicked(gtx) {
		u.importKeyDialog(chose)
	}
	for _, r := range s.rows {
		if r.click.Clicked(gtx) && r.usable() {
			r.off = !r.off
		}
	}
	if s.add.Clicked(gtx) {
		s.store(u)
		if !s.open {
			return D{Size: gtx.Constraints.Max}
		}
	}
	s.check(u)
	n, usable := 0, 0
	for _, r := range s.rows {
		if r.usable() {
			usable++
			if !r.off {
				n++
			}
		}
	}
	if s.all.Clicked(gtx) {
		for _, r := range s.rows {
			r.off = n == usable
		}
		if n == usable {
			n = 0
		} else {
			n = usable
		}
	}

	sel, note := 0, i18n.T("csv.pwnote")
	s.user.Label, s.pass.Label = i18n.T("csv.user"), i18n.T("csv.password")
	if s.auth == store.AuthKey {
		sel, note = 1, i18n.T("csv.keynote")
		s.pass.Label = i18n.T("host.passwordopt")
	}
	if s.hadPw {
		note = i18n.T("csv.filepw") + " " + note
	}
	user := func(gtx C) D { return s.user.Layout(gtx, th) }
	form := []layout.Widget{func(gtx C) D {
		return segmented(gtx, th, s.auths[:], []string{i18n.T("auth.password"), i18n.T("auth.key")}, sel)
	}}
	if s.auth == store.AuthKey {
		if len(u.data.Keys) > 0 {
			form = append(form, func(gtx C) D { return u.keyRow(gtx, &s.keyBtn, s.keyID) })
		} else {
			form = append(form, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					flexed(1, func(gtx C) D {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return button(gtx, th, &s.genKey, btnTonal, icAdd, i18n.T("keys.generate"))
					}),
					spacerW(10),
					flexed(1, func(gtx C) D {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return button(gtx, th, &s.imKey, btnTonal, icDownload, i18n.T("keys.import"))
					}),
				)
			})
		}
	}
	form = append(form, func(gtx C) D {
		if u.class == compact {
			return u.sideBySide(gtx, user, func(gtx C) D { return s.pass.Layout(gtx, th) })
		}
		return th.fields(gtx, []float32{1, 1}, s.user, s.pass)
	}, func(gtx C) D { return th.Wrap(gtx, 13, note, th.P.TextSec) })

	items := []layout.Widget{
		func(gtx C) D { return formCard(gtx, th, form...) },
		func(gtx C) D {
			return th.RowSpacing(gtx, layout.Middle, layout.SpaceBetween,
				flexed(1, func(gtx C) D { return sectionHeader(gtx, th, i18n.Plural("csv.rows", len(s.rows)), "", nil) }),
				rigid(func(gtx C) D {
					if usable < 2 {
						return D{}
					}
					label := i18n.T("files.selectall")
					if n == usable {
						label = i18n.T("tip.clearsel")
					}
					return button(gtx, th, &s.all, btnText, nil, label)
				}),
			)
		},
	}
	for _, r := range s.rows {
		items = append(items, func(gtx C) D { return s.row(gtx, th, r) })
	}
	return u.actionPage(gtx, &s.bar, &s.list, i18n.T("csv.title"), i18n.Keep(s.name), items, func(gtx C) D {
		if n == 0 {
			gtx = gtx.Disabled()
			return th.Text(gtx, 14, i18n.T("csv.nothing"), th.P.TextSec, false)
		}
		return button(gtx, th, &s.add, btnFilled, icAdd, i18n.Plural("csv.add", n))
	})
}

func (s *importScreen) row(gtx C, th *Theme, r *importRow) D {
	name, addr := r.Name, r.Addr
	if r.Port != 0 && r.Port != 22 {
		addr = net.JoinHostPort(addr, itoa(r.Port))
	}
	if user := cmp.Or(r.User, s.user.Text()); user != "" {
		addr = user + "@" + addr
	}
	if name == "" {
		name = r.Addr
	}
	if r.Category != "" {
		addr = i18n.Dots(addr, r.Category)
	}
	tag, col := i18n.T("csv.new"), th.P.Success
	switch {
	case r.Problem == hostcsv.Example:
		tag, col, addr = i18n.T("csv.example"), th.P.TextMuted, i18n.T("csv.examplesub")
	case r.Problem != hostcsv.OK:
		tag, col = i18n.T("csv.skipped"), th.P.Danger
		if name == "" {
			name = i18n.F("csv.line", r.Line)
		}
		addr = i18n.T(map[hostcsv.Problem]string{hostcsv.NoAddr: "csv.noaddr", hostcsv.BadAddr: "csv.badaddr", hostcsv.BadPort: "host.badport", hostcsv.BadText: "csv.badtext"}[r.Problem])
	case r.saved:
		tag, col = i18n.T("csv.saved"), th.P.TextMuted
	case r.twice:
		tag, col = i18n.T("csv.twice"), th.P.TextMuted
	}
	if !r.usable() {
		return severalRow(gtx, th, func(C) D { return D{} }, name, addr, tag, col, nil)
	}
	return pressable(gtx, th, &r.click, 16, func(gtx C) D {
		return severalRow(gtx, th, func(gtx C) D { return checkMark(gtx, th, r.chosen()) }, name, addr, tag, col, nil)
	})
}
