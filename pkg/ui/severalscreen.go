package ui

import (
	"gioui.org/io/key"
	"slices"
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// severalScreen uploads files to one or more servers (the first tab of the
// Transfers page), or runs a command on them: first what to do, then the results.
// The work goes on when the page is left; the history has the way back.
type severalScreen struct {
	*severalGroup // the one on the page

	open bool
	send bool // an upload, else a command
	bar  appBarState
	list widget.List

	groups []*severalGroup // one at least
	shut   bool            // all groups are folded
	wipe   widget.Clickable
	addBtn widget.Clickable
	sum    groupsView

	first      widget.Bool // on one server first
	number     *Field      // how many at the same time
	modes      [2]widget.Clickable
	goBtn      widget.Clickable
	stop       widget.Clickable
	retry      widget.Clickable
	rest       widget.Clickable
	copyAll    widget.Clickable
	linkBtn    widget.Clickable
	taken      takenPolicy
	takenBtn   widget.Clickable
	run        *fleet
	aside      bool // run ended and the user went back to the page
	foldAll    widget.Clickable
	showAll    bool // see resultsOpen
	seen       bool // the user saw how run ended
	stopAsked  bool
	resultList widget.List
	view       resultView
	trustBtn   widget.Clickable
	trustFind  *Field
}

// openSeveral opens the page for an upload or a command with hosts ticked.
func (u *UI) openSeveral(send bool, hosts []store.Host) {
	if (!send || len(hosts) > 1) && !u.severalAllowed() {
		return
	}
	sc, page := &u.runScr, PageRunMany
	if send {
		sc, page = &u.sendScr, PageTransfers
		u.xferScr.tab, u.xferScr.entered = tabUpload, true
	}
	if sc.busy() {
		u.toastMsg(i18n.T("many.busy"))
	} else {
		sc.reset(u, send, hosts)
	}
	u.hostSel.clear()
	u.navigate(page)
}

// reset starts the page anew, with hosts ticked.
func (sc *severalScreen) reset(u *UI, send bool, hosts []store.Host) {
	was := *sc
	for _, g := range was.groups {
		g.clear()
	}
	g := newWork(send, hosts)
	*sc = severalScreen{severalGroup: g, groups: []*severalGroup{g}, open: true, send: send, taken: was.taken}
	sc.first.Value = !send
	sc.number = newField(i18n.T("many.atonce"), true)
	sc.number.LTR = true
	sc.number.Editor.InputHint, sc.number.Editor.Filter, sc.number.Editor.MaxLen = key.HintNumeric, "0123456789", 4
	sc.number.Editor.SetText(itoa(u.manyNumber(send)))
	if len(was.groups) > 0 { // what was typed last is mostly wanted again
		g.cmd.Editor.SetText(was.groups[0].cmd.Editor.Text())
		g.dir.Editor.SetText(was.groups[0].dir.Editor.Text())
	}
}

func (sc *severalScreen) busy() bool { return sc.run != nil && !sc.run.ended }

// drop ends everything at once and forgets it.
func (sc *severalScreen) drop() {
	if sc.busy() {
		sc.run.cancel()
	}
	for _, g := range sc.groups {
		g.clear()
	}
	*sc = severalScreen{}
}

// onScreen reports whether the page of sc is what the user sees.
func (sc *severalScreen) onScreen(u *UI) bool {
	if sc == &u.sendScr {
		return u.page == PageTransfers && u.xferScr.tab == tabUpload
	}
	return u.page == PageRunMany
}

// leaveSeveral forgets the files and results of an upload that was left, once
// nothing is under way there and the user saw how it ended: the history has it.
// What commands wrote is nowhere else, so it stays until the next one.
func (u *UI) leaveSeveral(now Page) {
	for p, sc := range map[Page]*severalScreen{PageTransfers: &u.sendScr, PageRunMany: &u.runScr} {
		if !sc.open || p == now || slices.Contains(u.back, p) {
			continue
		}
		if sc.busy() || sc.run != nil && (!sc.seen || !sc.send) {
			continue
		}
		if (sc.run == nil || sc.aside) && len(sc.groups) > 1 { // too much work to do again
			sc.dropEmpty()
			if len(sc.groups) > 1 {
				continue
			}
		}
		for _, g := range sc.groups {
			g.clear()
			g.pick = nil
		}
		sc.groups = sc.groups[:1]
		sc.severalGroup = sc.groups[0]
		sc.open, sc.shut, sc.aside, sc.run, sc.view = false, false, false, nil, resultView{}
	}
}

// together is how many of n servers work at the same time, as it was chosen.
func (sc *severalScreen) together(u *UI, n int) int {
	if !u.concurrent(sc.send) {
		return min(1, n)
	}
	k, _ := strconv.Atoi(sc.number.Editor.Text())
	return min(k, n)
}

// begin starts the work on hosts, after asking where it has to.
func (sc *severalScreen) begin(u *UI, hosts []store.Host) {
	sc.beginJobs(u, []severalJob{{sc.severalGroup, hosts}})
}

func (sc *severalScreen) beginJobs(u *UI, jobs []severalJob) {
	var all [][]store.Host
	for _, j := range jobs {
		if len(j.hosts) == 0 || sc.send && len(j.g.files) == 0 {
			return
		}
		all = append(all, j.hosts)
	}
	n := distinct(all...)
	if sc.busy() || (n > 1 || len(jobs) > 1 || !sc.send) && !u.severalAllowed() {
		return
	}
	sc.number.Err = ""
	for _, j := range jobs {
		j.g.cmd.Err = ""
		if !sc.send && j.g.cmd.Text() == "" {
			j.g.cmd.Err = i18n.T("err.required")
			return
		}
	}
	if sc.together(u, n) < 1 {
		sc.number.Err = i18n.T("many.atonce.bad")
		return
	}
	if k, _ := strconv.Atoi(sc.number.Editor.Text()); u.concurrent(sc.send) && k != u.manyNumber(sc.send) {
		u.setAtOnce(sc.send, k)
	}
	first, rest := all, make([][]store.Host, len(all))
	if !sc.send && sc.first.Value {
		first, rest = splitTrial(all)
	}
	var parts []*fleetPart
	for i, j := range jobs {
		p := &fleetPart{next: first[i], rest: rest[i]}
		if sc.send {
			p.files, p.copies, p.dir = j.g.files, j.g.picked != "", j.g.dir.Text()
		} else {
			p.cmd = j.g.cmd.Text()
		}
		parts = append(parts, p)
	}
	f := &fleet{u: u, send: sc.send, ended: true, parts: parts}
	start := func() { sc.launch(u, f) }
	switch {
	case sc.send:
		sc.askMany(u, n, start)
	case len(parts) > 1 && f.left() == 0:
		sc.askGroups(u, parts, false, func() { sc.askCritical(u, parts, start) })
	default:
		sc.askMany(u, distinct(first...), func() { sc.askCritical(u, parts, start) })
	}
}

// goOn runs the commands on the servers that were left out at first.
func (sc *severalScreen) goOn(u *UI) {
	f := sc.run
	// They are taken over only once every question was answered.
	parts := make([]*fleetPart, len(f.parts))
	for i, p := range f.parts {
		parts[i] = &fleetPart{cmd: p.cmd, next: p.rest}
	}
	start := func() {
		if sc.run != f || !f.ended {
			return
		}
		for _, p := range f.parts {
			p.next, p.rest = p.rest, nil
		}
		sc.launch(u, f)
	}
	critical := func() { sc.askCritical(u, parts, start) }
	if len(parts) > 1 {
		sc.askGroups(u, parts, true, critical)
		return
	}
	sc.askMany(u, f.left(), critical)
}

// askMany asks before very many servers start together.
func (sc *severalScreen) askMany(u *UI, n int, then func()) {
	k := min(u.atOnce(sc.send), n)
	if k <= manyAtOnce {
		then()
		return
	}
	title, msg, ok := "many.all.run", "many.all.run.msg", "many.st.go"
	if sc.send {
		title, msg, ok = "many.all.send", "many.all.send.msg", "many.up"
	}
	u.confirm(i18n.Plural(title, k), i18n.T(msg), i18n.T(ok), false, then)
}

// askCritical has the name of an important server typed before a command runs there.
func (sc *severalScreen) askCritical(u *UI, parts []*fleetPart, then func()) {
	var blocks []string
	first := ""
	for _, p := range parts {
		var names []string
		for _, h := range p.next {
			if now, ok := u.data.Host(h.ID); ok && now.Critical || !ok && h.Critical {
				names = append(names, h.Title())
			}
		}
		if len(names) == 0 {
			continue
		}
		if first == "" {
			first = names[0]
		}
		shown := slices.Clone(names)
		if len(names) > 6 {
			shown = append(slices.Clone(names[:5]), i18n.F("hosts.andmore", len(names)-5))
		}
		for i, n := range shown {
			shown[i] = "• " + i18n.Keep(n)
		}
		cmd, _ := pastePreview(p.cmd)
		blocks = append(blocks, i18n.Keep(cmd)+"\n\n"+strings.Join(shown, "\n"))
	}
	if first == "" {
		then()
		return
	}
	u.confirmTyped(i18n.T("many.critical.title"), strings.Join(blocks, "\n\n"), i18n.T("many.st.go"), first, then)
}

// launch starts on the servers that are next. What ran before, as a trial, stays
// in the list.
func (sc *severalScreen) launch(u *UI, f *fleet) {
	f.line()
	sc.seen, sc.stopAsked = false, false
	all := &takenAnswer{}
	for _, p := range f.parts {
		if sc.send {
			p.work = u.sendWork(p.files, p.dir, sc.taken, all)
		} else {
			p.work = runWork(p.cmd, len(f.rows))
		}
	}
	f.onEnd = func() {
		if sc.run != f {
			return
		}
		if sc.send {
			f.note(u)
			for _, r := range f.rows {
				for _, s := range u.sessions {
					if s.Host.ID == r.host.ID && s.Remote != nil && r.dir != "" {
						s.Remote.refreshIn(r.dir)
					}
				}
			}
		}
		if !sc.onScreen(u) && !u.locked {
			u.toastMsg(i18n.F("many.ended", f.summary()))
		}
	}
	sc.run, sc.aside = f, false
	sc.resultList, sc.view = widget.List{}, resultView{}
	f.start()
}

// link is the way back to the page while its work goes on.
func (sc *severalScreen) link(gtx C, u *UI) D {
	th := u.th
	if sc.linkBtn.Clicked(gtx) {
		if sc.send {
			u.xferScr.tab = tabUpload
			gtx.Execute(op.InvalidateCmd{})
		} else {
			u.navigate(PageRunMany)
		}
	}
	ic := Icon(icTerminal)
	if sc.send {
		ic = icUpload
	}
	tag := ""
	if sc.run.keys != nil {
		tag = i18n.T("many.trust.wait")
	}
	return pressable(gtx, th, &sc.linkBtn, 16, func(gtx C) D {
		return severalRow(gtx, th, func(gtx C) D { return drawIcon(gtx, ic, 22, th.P.Primary) }, sc.resultTitle(), sc.run.summary(), tag, th.P.Danger, func(gtx C) D {
			return progressBar(gtx, th, sc.run.fraction(), 4, th.P.Primary)
		})
	})
}

// fleetWaits says that new servers have to be looked at before f goes on.
func (u *UI) fleetWaits(f *fleet) {
	for _, sc := range []*severalScreen{&u.sendScr, &u.runScr} {
		if sc.run == f {
			sc.trustFind, sc.resultList = newField("", true), widget.List{}
			if !sc.onScreen(u) && !u.locked {
				u.toastMsg(i18n.Plural("many.trust.title", len(f.keys)))
			}
		}
	}
}

func (sc *severalScreen) Layout(gtx C, u *UI) D {
	if sc.wipe.Clicked(gtx) && sc.run != nil && sc.run.ended {
		sc.clearAll(u)
	}
	if !sc.open {
		sc.reset(u, sc == &u.sendScr, nil)
	}
	if sc.run != nil && !sc.aside {
		return sc.results(gtx, u)
	}
	if sc.lastClicked(gtx) {
		return sc.results(gtx, u)
	}
	if len(sc.groups) > 1 {
		return sc.overview(gtx, u)
	}
	return sc.form(gtx, u)
}

// numberRow is where the user chooses whether the servers work one after the
// other, or types how many work at the same time.
func (sc *severalScreen) numberRow(gtx C, u *UI, chosen int) D {
	th := u.th
	n := sc.together(u, chosen)
	note, col := i18n.T("many.atonce.sub"), th.P.TextSec
	switch {
	case n > manyAtOnce && u.mobile():
		note, col = i18n.T("many.atonce.heavy"), th.P.Danger
	case chosen > 1 && n >= chosen:
		note = i18n.T("many.atonce.all")
	}
	for i := range sc.modes {
		if on := i == 1; sc.modes[i].Clicked(gtx) && on != u.concurrent(sc.send) {
			u.setConcurrent(sc.send, on)
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	title := i18n.T("many.mode.run")
	if sc.send {
		title = i18n.T("many.mode.send")
	}
	mode := 0
	number := func(gtx C) D { return D{} }
	if u.concurrent(sc.send) {
		mode = 1
		number = func(gtx C) D {
			sc.number.Label = i18n.T("many.atonce") // the language may have changed since
			return th.Inset(10, 0, 0, 0).Layout(gtx, func(gtx C) D { return sc.number.Layout(gtx, th) })
		}
	} else {
		note, col = i18n.T("many.mode.one.sub"), th.P.TextSec
	}
	return th.Col(gtx,
		rigid(func(gtx C) D {
			return th.Inset(0, 2, 6, 2).Layout(gtx, func(gtx C) D { return th.Text(gtx, 13, title, th.P.TextSec, false) })
		}),
		rigid(func(gtx C) D {
			return segmented(gtx, th, sc.modes[:], []string{i18n.T("many.mode.one"), i18n.T("many.mode.all")}, mode)
		}),
		rigid(number), spacerH(4),
		rigid(func(gtx C) D {
			return th.Inset(0, 2, 0, 2).Layout(gtx, func(gtx C) D { return th.Wrap(gtx, 13, note, col) })
		}))
}

// form is the page of the only group.
func (sc *severalScreen) form(gtx C, u *UI) D {
	th := u.th
	if sc.addClicked(gtx, u) {
		return sc.overview(gtx, u)
	}
	enter := false
	for _, f := range []*Field{sc.cmd, sc.dir, sc.number} {
		for {
			ev, ok := f.Editor.Update(gtx)
			if !ok {
				break
			}
			if _, ok := ev.(widget.SubmitEvent); ok && f == sc.cmd && !u.mobile() {
				enter = true
			}
		}
	}
	list := sc.pick.items(gtx, u)
	hosts := sc.pick.picked
	if sc.filesBtn.Clicked(gtx) {
		sc.pickFiles(u)
	}
	if sc.takenBtn.Clicked(gtx) {
		sc.takenMenu(u)
	}
	if sc.goBtn.Clicked(gtx) || enter {
		sc.begin(u, hosts)
		if sc.run != nil && !sc.aside {
			return sc.results(gtx, u)
		}
	}

	step := func(gtx C) D { return sc.numberRow(gtx, u, len(hosts)) }
	var form []layout.Widget
	if sc.send {
		if !sc.pick.many() { // who has many servers knows, and needs the room
			form = append(form, func(gtx C) D { return th.Wrap(gtx, 13, i18n.T("many.send.intro"), th.P.TextSec) })
		}
		form = append(form,
			func(gtx C) D {
				return u.sideBySide(gtx, func(gtx C) D {
					label := i18n.T("many.pick")
					if sc.reading {
						label = i18n.T("many.reading")
					} else if len(sc.files) > 0 {
						label = filesLabel(sc.files)
					}
					return choiceRow(gtx, th, &sc.filesBtn, icAttach, i18n.T("many.files"), label)
				}, func(gtx C) D {
					sc.dir.Label = i18n.T("many.dir")
					return sc.dir.Layout(gtx, th)
				})
			},
		)
		form = append(form, func(gtx C) D {
			return u.sideBySide(gtx, func(gtx C) D {
				return choiceRow(gtx, th, &sc.takenBtn, icCopy, i18n.T("many.taken"), i18n.T(sc.taken.label()))
			}, step)
		})
	} else {
		sc.cmd.Label = i18n.T("many.cmd")
		form = []layout.Widget{func(gtx C) D { return sc.cmd.Layout(gtx, th) }}
		if len(hosts) != 1 {
			sub := i18n.T("many.first.none")
			if len(hosts) > 0 {
				sub = i18n.F("many.first.sub", hosts[0].Title())
			}
			form = append(form, func(gtx C) D {
				return u.sideBySide(gtx, func(gtx C) D {
					return settingLine(gtx, th, i18n.T("many.first"), sub, func(gtx C) D { return toggle(gtx, th, &sc.first) })
				}, step)
			})
		}
		if slices.ContainsFunc(hosts, func(h store.Host) bool { return h.Critical }) {
			form = append(form, func(gtx C) D { return importantNote(gtx, th, hosts) })
		}
		form = append(form, func(gtx C) D { return th.Wrap(gtx, 13, i18n.T("many.cmd.note"), th.P.TextSec) })
	}
	items := []layout.Widget{func(gtx C) D { return formCard(gtx, th, form...) }}
	title := i18n.T("nav.commands")
	if sc.send {
		title = i18n.T("nav.transfers")
		items = append([]layout.Widget{u.xferScr.tabs(u)}, items...)
	}
	at := len(items) - 1
	items = append(items[:at:at], append(sc.last(u), items[at])...)
	items = append(items, list...)
	return u.actionPage(gtx, &sc.bar, &sc.list, title, "", items, func(gtx C) D {
		missing := sc.missing(sc.send)
		if missing != "" {
			return layout.UniformInset(10).Layout(gtx, func(gtx C) D { return th.Text(gtx, 14, missing, th.P.TextSec, false) })
		}
		ic, label := Icon(icTerminal), i18n.Plural("many.run.go", len(hosts))
		switch {
		case sc.send:
			ic, label = icUpload, i18n.Plural("many.send.go", len(hosts))
		case sc.first.Value && len(hosts) > 1:
			label = i18n.F("many.run.on", hosts[0].Title())
			if u.class == compact {
				label = i18n.Plural("many.group.try", 1)
			}
		}
		return th.Row(gtx, layout.Middle,
			rigid(func(gtx C) D { return button(gtx, th, &sc.addBtn, btnText, icAdd, sc.addLabel(u)) }), spacerW(6),
			rigid(func(gtx C) D { return button(gtx, th, &sc.goBtn, btnFilled, ic, label) }))
	})
}

func settingLine(gtx C, th *Theme, title, sub string, end layout.Widget) D {
	return th.Row(gtx, layout.Middle,
		flexed(1, func(gtx C) D {
			return Fill(gtx, func(gtx C) D {
				return th.Col(gtx,
					rigid(func(gtx C) D { return th.Wrap(gtx, 15, title, th.P.Text) }),
					rigid(func(gtx C) D { return th.Wrap(gtx, 12, sub, th.P.TextSec) }),
				)
			})
		}),
		spacerW(8),
		rigid(end),
	)
}

// choiceRow shows what is chosen; a click changes it.
func choiceRow(gtx C, th *Theme, click *widget.Clickable, ic Icon, label, value string) D {
	return th.Col(gtx,
		rigid(func(gtx C) D {
			return th.Inset(0, 2, 6, 2).Layout(gtx, func(gtx C) D { return th.Text(gtx, 13, label, th.P.TextSec, false) })
		}),
		rigid(func(gtx C) D {
			return pressable(gtx, th, click, 12, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return box(gtx, 12, th.P.Surface, th.P.Border, func(gtx C) D {
					return layout.UniformInset(12).Layout(gtx, func(gtx C) D {
						return th.Row(gtx, layout.Middle,
							rigid(func(gtx C) D { return drawIcon(gtx, ic, 20, th.P.TextSec) }), spacerW(10),
							flexed(1, func(gtx C) D { return Fill(gtx, func(gtx C) D { return th.Text(gtx, 15, value, th.P.Text, false) }) }),
							rigid(func(gtx C) D { return drawIcon(gtx, icExpand, 22, th.P.TextSec) }),
						)
					})
				})
			})
		}),
	)
}

// importantNote says which of hosts are asked about by name before a command.
func importantNote(gtx C, th *Theme, hosts []store.Host) D {
	important, msg := 0, ""
	for _, h := range hosts {
		if h.Critical {
			important, msg = important+1, i18n.F("many.critical.one", h.Title())
		}
	}
	if important == 0 {
		return D{}
	}
	if important > 1 {
		msg = i18n.F("many.critical.more", important)
	}
	return layout.Inset{Top: 4}.Layout(gtx, func(gtx C) D {
		return th.Row(gtx, layout.Middle,
			rigid(func(gtx C) D { return drawIcon(gtx, icWarning, 20, th.P.Danger) }), spacerW(8),
			flexed(1, func(gtx C) D { return th.Wrap(gtx, 13, msg, th.P.TextSec) }))
	})
}
