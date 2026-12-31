package ui

import (
	"hash/maphash"
	"image/color"
	"strconv"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
)

// How the work on several servers goes. With many of them, those with the same
// result are one row: 736 done, 9 that gave no answer.

// resultView is what is on screen, made again only when something changed.
type resultView struct {
	made   bool
	ver    uint32
	filter resultFilter
	query  string
	n      fleetCount
	groups []resultGroup
	open   map[string]bool // by key
	clicks map[string]*widget.Clickable
	chips  [4]widget.Clickable
	find   *Field
	shown  resultFilter // that groups were made with
}

type resultFilter int

const (
	resultsAll resultFilter = iota
	resultsFailed
	resultsDone
	resultsLeft // to be done, under way or stopped
)

func (f resultFilter) has(st fleetState) bool {
	switch f {
	case resultsFailed:
		return st == fleetFailed
	case resultsDone:
		return st == fleetDone
	case resultsLeft:
		return st != fleetFailed && st != fleetDone
	}
	return true
}

type resultGroup struct {
	key  string
	st   fleetState
	why  string
	rows []*fleetRow
}

// resultOrder has what needs a look first.
var resultOrder = [...]fleetState{fleetFailed, fleetRunning, fleetStopped, fleetDone, fleetWaiting}

// update looks at rows, whose version is ver.
func (v *resultView) update(ver uint32, rows []*fleetRow) {
	if v.find == nil {
		v.find = newField("", true)
	}
	if v.open == nil {
		v.open, v.clicks = map[string]bool{}, map[string]*widget.Clickable{}
	}
	query := v.find.Text()
	if v.made && ver == v.ver && query == v.query && v.filter == v.shown {
		return
	}
	v.made, v.ver, v.query, v.shown = true, ver, query, v.filter
	v.n, v.groups = countRows(rows), nil
	at := map[string]int{}
	byState := map[fleetState][]*fleetRow{}
	for _, r := range rows {
		st, _, _ := r.get()
		if v.filter.has(st) && (query == "" || containsFold(r.host.Name, query) || containsFold(r.host.Label(), query)) {
			byState[st] = append(byState[st], r)
		}
	}
	for _, st := range resultOrder {
		for _, r := range byState[st] {
			_, res, _ := r.get()
			g := resultGroup{st: st}
			if res.err != nil && st == fleetFailed {
				g.why = severalErr(res.err)
			}
			g.key = strings.Join([]string{itoa(int(st)), itoa(res.code), g.why, strconv.FormatUint(maphash.String(pickSeed, res.out), 36)}, "\x00")
			if st != fleetFailed && st != fleetDone {
				g.key = itoa(int(st))
			}
			if len(rows) <= fewServers { // each by itself
				g.key += "\x00" + r.host.ID
			}
			i, ok := at[g.key]
			if !ok {
				i = len(v.groups)
				at[g.key] = i
				v.groups = append(v.groups, g)
			}
			v.groups[i].rows = append(v.groups[i].rows, r)
		}
	}
}

func (v *resultView) click(key string) *widget.Clickable {
	c := v.clicks[key]
	if c == nil {
		c = new(widget.Clickable)
		v.clicks[key] = c
	}
	return c
}

// chip is a filter above a list.
func chip(gtx C, th *Theme, click *widget.Clickable, label string, on bool, c color.NRGBA) D {
	return th.Inset(0, 8, 0, 0).Layout(gtx, func(gtx C) D {
		return pressable(gtx, th, click, 14, func(gtx C) D {
			bg, fg := withAlpha(c, 28), c
			if on {
				bg, fg = c, th.P.OnPrimary
			}
			return box(gtx, 14, bg, withAlpha(c, 80), func(gtx C) D {
				return layout.Inset{Left: 12, Right: 12, Top: 7, Bottom: 7}.Layout(gtx, func(gtx C) D { return th.Text(gtx, 13, label, fg, on) })
			})
		})
	})
}

func (v *resultView) chipRow(gtx C, th *Theme, all int) D {
	labels := [...]string{i18n.F("many.chip.all", all), i18n.F("many.chip.failed", v.n.failed), i18n.F("many.chip.done", v.n.done),
		i18n.F("many.chip.left", v.n.running+v.n.waiting+v.n.stopped)}
	cols := [...]color.NRGBA{th.P.Primary, th.P.Danger, th.P.Success, th.P.TextMuted}
	var row []layout.FlexChild
	for i := range labels {
		row = append(row, rigid(func(gtx C) D {
			return chip(gtx, th, &v.chips[i], labels[i], int(v.filter) == i, cols[i])
		}))
	}
	return th.Row(gtx, layout.Middle, row...)
}

func (sc *severalScreen) resultTitle() string {
	if k := len(sc.run.parts); k > 1 {
		if sc.send {
			return i18n.F("many.group.send", itoa(k))
		}
		return i18n.F("many.group.run", itoa(k))
	}
	n := len(sc.run.rows)
	if n == 1 {
		return i18n.F("many.on.one", sc.run.rows[0].host.Title())
	}
	if sc.send {
		return i18n.Plural("many.send.to", n)
	}
	return i18n.Plural("many.run.to", n)
}

// look brings the view up to date, with several groups that of each.
func (sc *severalScreen) look() {
	v, f := &sc.view, sc.run
	ver := f.ver.Load() // before the rows: what changes meanwhile is seen next time
	if len(f.parts) < 2 {
		v.update(ver, f.rows)
		return
	}
	if v.find == nil {
		v.find = newField("", true)
	}
	v.n = fleetCount{}
	for _, p := range f.parts {
		p.view.find, p.view.filter = v.find, v.filter
		p.view.update(ver, p.rows)
		n := p.view.n
		v.n.done, v.n.failed, v.n.stopped = v.n.done+n.done, v.n.failed+n.failed, v.n.stopped+n.stopped
		v.n.running, v.n.waiting = v.n.running+n.running, v.n.waiting+n.waiting
	}
}

func (sc *severalScreen) results(gtx C, u *UI) D {
	th, f := u.th, sc.run
	if f.keys != nil {
		return sc.trustPage(gtx, u)
	}
	v, grouped := &sc.view, len(f.parts) > 1
	sc.look()
	for {
		if _, ok := v.find.Editor.Update(gtx); !ok {
			break
		}
	}
	for i := range v.chips {
		if v.chips[i].Clicked(gtx) {
			v.filter, sc.resultList.Position = resultFilter(i), layout.Position{}
		}
	}
	sc.look()
	n := v.n
	if sc.stop.Clicked(gtx) && !f.ended {
		sc.stopAsked = true
		f.cancel()
	}
	if f.ended {
		sc.seen = true
		if sc.retry.Clicked(gtx) && n.failed+n.stopped > 0 {
			sc.seen, sc.stopAsked = false, false
			f.again(nil)
		}
		if sc.rest.Clicked(gtx) && f.ended && f.left() > 0 {
			sc.goOn(u)
		}
	}
	sc.showAll = *u.resultsOpen(sc.send)
	sc.foldClicks(gtx, u)
	for _, p := range f.parts {
		// The buttons lie on the row that folds, which gets their clicks too.
		stop, retry, fold := p.stop.Clicked(gtx), p.retry.Clicked(gtx), p.fold.click.Clicked(gtx)
		if stop && !f.ended {
			p.stopAsked = true
			f.stopPart(p)
		}
		if retry && p.view.n.failed+p.view.n.stopped > 0 {
			sc.seen = false
			if f.ended {
				sc.stopAsked = false
			}
			f.again(p)
		}
		if fold && !stop && !retry {
			p.fold.turn(!sc.partShown(p))
		}
	}
	sc.look()
	n = v.n
	if sc.copyAll.Clicked(gtx) {
		u.copyText(gtx, f.text())
	}
	if sc.send && !f.ended {
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(300 * time.Millisecond)})
	}
	sub := ""
	if p := f.parts[0]; !grouped && sc.send {
		sub = i18n.Dots(filesLabel(p.files), i18n.Keep(p.dir))
	} else if !grouped {
		sub = i18n.Keep(p.cmd)
	}
	var items []layout.Widget
	if !f.ended {
		items = append(items, func(gtx C) D {
			frac := f.fraction()
			if all := f.lookAll.Load(); all > 0 {
				frac = float32(f.looking.Load()) / float32(all)
			}
			return progressBar(gtx, th, frac, 6, th.P.Primary)
		})
	}
	if all := int(f.lookAll.Load()); all > 0 && !f.ended {
		items = append(items, func(gtx C) D {
			return th.Wrap(gtx, 13, i18n.F("many.looking", int(f.looking.Load()), all), th.P.TextSec)
		})
	}
	if len(f.rows) > 1 {
		items = append(items, func(gtx C) D { return v.chipRow(gtx, th, len(f.rows)) })
	}
	foldable := len(f.rows) > 1 && (grouped || len(f.rows) <= fewServers) // many are few rows already
	if foldable || f.ended {
		items = append(items, func(gtx C) D {
			return th.RowSpacing(gtx, layout.Middle, layout.SpaceBetween, rigid(func(gtx C) D {
				switch {
				case !foldable:
					return D{}
				case sc.allFolded():
					return listAction(gtx, th, &sc.foldAll, icUnfoldAll, i18n.T("many.showall"))
				}
				return listAction(gtx, th, &sc.foldAll, icFoldAll, i18n.T("many.hideall"))
			}), rigid(func(gtx C) D {
				if !f.ended {
					return D{}
				}
				return listAction(gtx, th, &sc.wipe, icDelete, i18n.T("many.wipe"))
			}))
		})
	}
	if len(f.rows) > fewServers {
		v.find.Hint = i18n.T("many.search")
		items = append(items, func(gtx C) D { return v.find.Layout(gtx, th) })
	}
	found := len(v.groups)
	if grouped {
		found = 0
		for i, p := range f.parts {
			found += len(p.view.groups)
			items = append(items, func(gtx C) D { return sc.partHead(gtx, u, i, p) })
			if sc.partShown(p) {
				for _, w := range sc.resultItems(gtx, u, &p.view) {
					items = append(items, func(gtx C) D { return th.Inset(0, 0, 0, 16).Layout(gtx, w) })
				}
			}
		}
	} else {
		items = append(items, sc.resultItems(gtx, u, v)...)
	}
	if found == 0 {
		items = append(items, func(gtx C) D { return th.Wrap(gtx, 14, i18n.T("many.nomatch"), th.P.TextMuted) })
	}
	var tools []barAction
	if !sc.send && f.ended {
		tools = append(tools, barAction{&sc.copyAll, icCopy})
	}
	var action layout.Widget
	if !f.ended || f.left() > 0 || n.failed+n.stopped > 0 && !grouped && !f.parts[0].gone {
		action = func(gtx C) D { return sc.resultButtons(gtx, th, n) }
	}
	return u.actionPage(gtx, &sc.bar, &sc.resultList, sc.resultTitle(), sub, items, action, tools...)
}

// resultItems are the rows of v.
func (sc *severalScreen) resultItems(gtx C, u *UI, v *resultView) []layout.Widget {
	th := u.th
	var items []layout.Widget
	for _, g := range v.groups {
		if len(g.rows) == 1 {
			items = append(items, func(gtx C) D { return sc.resultRow(gtx, u, g.rows[0]) })
			continue
		}
		c := v.click(g.key)
		if c.Clicked(gtx) {
			v.open[g.key] = !v.open[g.key]
		}
		open := v.open[g.key]
		items = append(items, func(gtx C) D { return sc.groupRow(gtx, u, g, c, open) })
		if open {
			for _, r := range g.rows {
				items = append(items, func(gtx C) D {
					return th.Inset(0, 0, 0, 24).Layout(gtx, func(gtx C) D { return sc.resultRow(gtx, u, r) })
				})
			}
		}
	}
	return items
}

func (sc *severalScreen) resultButtons(gtx C, th *Theme, n fleetCount) D {
	f, grouped := sc.run, len(sc.run.parts) > 1
	if !f.ended {
		if sc.stopAsked {
			return layout.UniformInset(10).Layout(gtx, func(gtx C) D { return th.Text(gtx, 14, i18n.T("many.stopping"), th.P.TextSec, false) })
		}
		label := i18n.T("many.stop")
		if grouped {
			label = i18n.T("many.group.stop")
		}
		return button(gtx, th, &sc.stop, btnDanger, icClose, label)
	}
	left := f.left()
	var row []layout.FlexChild
	failed := n.failed+n.stopped > 0 && !grouped && !f.parts[0].gone // each group has its own button
	if failed {
		kind := btnFilled
		if left > 0 {
			kind = btnText
		}
		row = append(row, rigid(func(gtx C) D { return button(gtx, th, &sc.retry, kind, icRefresh, i18n.T("many.retry")) }))
	}
	if left > 0 {
		row = append(row, spacerW(8), rigid(func(gtx C) D { return button(gtx, th, &sc.rest, btnFilled, icTerminal, i18n.Plural("many.rest", left)) }))
	}
	return th.Row(gtx, layout.Middle, row...)
}

// look is how a state is shown.
func (th *Theme) fleetLook(st fleetState) (Icon, color.NRGBA, string) {
	switch st {
	case fleetRunning:
		return icRefresh, th.P.Primary, i18n.T("many.st.running")
	case fleetDone:
		return icCheckCirc, th.P.Success, i18n.T("many.st.done")
	case fleetStopped:
		return icHistory, th.P.TextMuted, i18n.T("many.st.stopped")
	case fleetFailed:
		return icError, th.P.Danger, i18n.T("many.st.failed")
	}
	return icHistory, th.P.TextMuted, i18n.T("many.st.waiting")
}

func reasonBox(gtx C, th *Theme, why string) D {
	return th.Inset(0, 8, 4, underName).Layout(gtx, func(gtx C) D { return th.Wrap(gtx, 13, why, th.P.Danger) })
}

// groupRow is the servers with the same result. A click lists them.
func (sc *severalScreen) groupRow(gtx C, u *UI, g resultGroup, c *widget.Clickable, open bool) D {
	th := u.th
	ic, col, tag := th.fleetLook(g.st)
	r := g.rows[0]
	_, res, _ := r.get()
	if g.st == fleetFailed && res.err == nil {
		tag = i18n.F("many.st.code", res.code)
	}
	names := make([]string, 0, 3)
	for _, r := range g.rows[:min(3, len(g.rows))] {
		names = append(names, r.host.Title())
	}
	sub := strings.Join(names, ", ")
	if len(g.rows) > 3 {
		sub += " …"
	}
	var below layout.Widget
	switch {
	case open:
	case res.hasOut:
		below = func(gtx C) D { return outputBox(gtx, u, r, res) }
	case g.why != "":
		below = func(gtx C) D { return reasonBox(gtx, th, g.why) }
	}
	return foldRow(gtx, th, func(gtx C) D { return drawIcon(gtx, ic, 24, col) }, i18n.Plural("many.srv", len(g.rows)), sub, tag, col, c, open, below)
}

func (sc *severalScreen) resultRow(gtx C, u *UI, r *fleetRow) D {
	th := u.th
	st, res, job := r.get()
	ic, col, tag := th.fleetLook(st)
	reason := ""
	switch st {
	case fleetRunning:
		if job != nil {
			if done, total := job.Bytes(); total > 0 {
				tag = itoa(int(min(done*100/total, 100))) + "%"
			}
		}
	case fleetDone:
		if sc.send {
			tag = i18n.Plural("xfer.items", res.files)
			if res.files == 0 {
				tag = i18n.Plural("many.skipped", res.skip)
			} else if res.skip > 0 {
				tag = i18n.Dots(tag, i18n.Plural("many.skipped", res.skip))
			}
		}
	case fleetFailed:
		if res.err != nil {
			reason = severalErr(res.err)
		} else {
			tag = i18n.F("many.st.code", res.code)
		}
	}
	var below layout.Widget
	switch {
	case res.hasOut:
		below = func(gtx C) D { return outputBox(gtx, u, r, res) }
	case reason != "":
		below = func(gtx C) D { return reasonBox(gtx, th, reason) }
	}
	if below == nil && sc.send && st == fleetDone {
		below = func(gtx C) D {
			return th.Inset(0, 8, 4, underName).Layout(gtx, func(gtx C) D {
				return th.Col(gtx, rigid(func(gtx C) D { return th.Wrap(gtx, 13, filesTitle(r.part.files), th.P.TextSec) }),
					rigid(func(gtx C) D { return th.Wrap(gtx, 13, i18n.Keep(r.part.folder()), th.P.TextSec) }))
			})
		}
	}
	lead := func(gtx C) D { return drawIcon(gtx, ic, 24, col) }
	if below == nil {
		return foldRow(gtx, th, lead, r.host.Title(), r.host.Label(), tag, col, &noArrow, false, nil)
	}
	open := sc.rowOpen(r)
	if r.fold.click.Clicked(gtx) {
		open = !open
		r.fold.turn(open)
	}
	if !open {
		below = nil
	}
	return foldRow(gtx, th, lead, r.host.Title(), r.host.Label(), tag, col, &r.fold.click, open, below)
}

// trustPage shows the keys of all new servers before anything is sent to them.
func (sc *severalScreen) trustPage(gtx C, u *UI) D {
	th, f := u.th, sc.run
	keys, n := f.keys, 0
	for {
		if _, ok := sc.trustFind.Editor.Update(gtx); !ok {
			break
		}
	}
	for _, k := range keys {
		if k.click.Clicked(gtx) {
			k.off = !k.off
		}
		if !k.off {
			n++
		}
	}
	if sc.trustBtn.Clicked(gtx) {
		f.trust()
		sc.resultList = widget.List{}
		gtx.Execute(op.InvalidateCmd{})
	}
	if sc.stop.Clicked(gtx) {
		sc.stopAsked, f.keys = true, nil
		f.cancel()
		gtx.Execute(op.InvalidateCmd{})
	}
	items := []layout.Widget{func(gtx C) D {
		return formCard(gtx, th, func(gtx C) D { return th.Wrap(gtx, 13, i18n.T("many.trust.msg"), th.P.TextSec) })
	}}
	if len(keys) > fewServers {
		sc.trustFind.Hint = i18n.T("many.search")
		items = append(items, func(gtx C) D { return sc.trustFind.Layout(gtx, th) })
	}
	q := sc.trustFind.Text()
	for _, k := range keys {
		h := k.rows[0].host
		if q != "" && !containsFold(h.Name, q) && !containsFold(h.Label(), q) && !containsFold(k.req.Fingerprint, q) {
			continue
		}
		items = append(items, func(gtx C) D {
			return pressable(gtx, th, &k.click, 16, func(gtx C) D {
				return severalRow(gtx, th, func(gtx C) D { return checkMark(gtx, th, !k.off) }, h.Title(), h.Label(), "", th.P.Primary, func(gtx C) D {
					return th.Inset(0, 8, 4, 48).Layout(gtx, func(gtx C) D {
						gtx.Locale = ltrLocale
						return monoWrap(gtx, th, k.req.KeyType+"\n"+k.req.Fingerprint, th.P.Text)
					})
				})
			})
		})
	}
	return u.actionPage(gtx, &sc.bar, &sc.resultList, i18n.Plural("many.trust.title", len(keys)), "", items, func(gtx C) D {
		ok := i18n.T("many.trust.none")
		if n > 0 {
			ok = i18n.Plural("many.trust.go", n)
		}
		return th.Row(gtx, layout.Middle,
			rigid(func(gtx C) D { return button(gtx, th, &sc.stop, btnText, nil, i18n.T("many.stop")) }), spacerW(8),
			rigid(func(gtx C) D { return button(gtx, th, &sc.trustBtn, btnFilled, icFingerpr, ok) }))
	})
}
