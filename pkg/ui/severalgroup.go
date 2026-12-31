package ui

import (
	"image"
	"image/color"
	"slices"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// Groups: other files for other servers, or another command there, all started
// together. With one group, as mostly, nothing of this shows but the button for
// another one. Groups live in memory only, like commands.

// maxGroups keeps the list short enough to be read before it starts.
const maxGroups = 5

// severalGroup is what is done on some of the servers.
type severalGroup struct {
	pick     *hostPicker
	cmd      *Field
	dir      *Field
	files    []pickedFile
	picked   string // the folder with copies of files, on phones
	pickGen  int
	reading  bool
	filesBtn widget.Clickable

	card, del widget.Clickable // once there are several
}

func newWork(send bool, hosts []store.Host) *severalGroup {
	g := &severalGroup{pick: newHostPicker(hosts)}
	g.pick.send = send
	g.cmd = newField(i18n.T("many.cmd"), true)
	g.cmd.LTR, g.cmd.Mono, g.cmd.Hint = true, true, "systemctl is-active nginx"
	g.dir = newField(i18n.T("many.dir"), true)
	g.dir.LTR, g.dir.Hint = true, "/var/www/my-website"
	return g
}

// clear lets go of the files, also of those that a picker is still getting.
func (g *severalGroup) clear() {
	g.clearPicked()
	g.pickGen++
	g.reading = false
}

// empty: a new command starts with the servers of the one before it.
func (g *severalGroup) empty(send bool) bool {
	if !send {
		return g.cmd.Text() == ""
	}
	return len(g.files) == 0 && !g.reading && g.dir.Text() == "" && len(g.pick.sel) == 0
}

// missing is what has to be chosen before the group can start, "" for nothing.
func (g *severalGroup) missing(send bool) string {
	switch {
	case send && g.reading:
		return i18n.T("many.reading")
	case send && len(g.files) == 0:
		return i18n.T("many.nofiles")
	case len(g.pick.picked) == 0:
		return i18n.T("many.none")
	}
	return ""
}

// lacks is missing for a group in the list, where the command can't be typed.
func (g *severalGroup) lacks(send bool) string {
	if !send && g.cmd.Text() == "" {
		return i18n.T("many.nocmd")
	}
	return g.missing(send)
}

func filesTitle(files []pickedFile) string {
	if len(files) > 3 {
		return filesLabel(files)
	}
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = f.name
	}
	return strings.Join(names, ", ")
}

// where says which servers were chosen: their names, or their category.
func (g *severalGroup) where(u *UI) string {
	n := len(g.pick.picked)
	if n <= 3 {
		names := make([]string, n)
		for i, h := range g.pick.picked {
			names[i] = h.Title()
		}
		return strings.Join(names, ", ")
	}
	cat, cats := "", 0
	for _, c := range g.pick.groups {
		if g.pick.count(c.hosts) > 0 {
			cat, cats = c.ID, cats+1
		}
	}
	if cats == 1 && len(g.pick.groups) > 1 {
		return i18n.Dots(u.categoryLabel(cat), i18n.Plural("many.srv", n))
	}
	return i18n.Plural("many.srv", n)
}

// severalJob is a group and its servers, about to start.
type severalJob struct {
	g     *severalGroup
	hosts []store.Host
}

// distinct is how many servers there are in all lists together.
func distinct(lists ...[]store.Host) int {
	if len(lists) == 1 {
		return len(lists[0])
	}
	seen := map[string]bool{}
	for _, l := range lists {
		for _, h := range l {
			seen[h.ID] = true
		}
	}
	return len(seen)
}

// splitTrial leaves one server of each group to start with; the others are the
// rest. A server in more than one group still gets everything in the order of
// the groups, so where it is tried for one, it is for those before too.
func splitTrial(lists [][]store.Host) (first, rest [][]store.Host) {
	in, took := make([]map[string]bool, len(lists)), make([]map[string]bool, len(lists))
	for i, l := range lists {
		in[i], took[i] = map[string]bool{}, map[string]bool{}
		if len(lists) > 1 {
			for _, h := range l {
				in[i][h.ID] = true
			}
		}
	}
	for i, l := range lists {
		if len(l) == 0 {
			continue
		}
		k := slices.IndexFunc(l, func(h store.Host) bool {
			for j := range i {
				if in[j][h.ID] && !took[j][h.ID] {
					return false
				}
			}
			return true
		})
		id := l[max(k, 0)].ID
		took[i][id] = true
		for j := range i {
			if in[j][id] {
				took[j][id] = true
			}
		}
	}
	first, rest = make([][]store.Host, len(lists)), make([][]store.Host, len(lists))
	for i, l := range lists {
		for _, h := range l {
			if took[i][h.ID] {
				first[i] = append(first[i], h)
			} else {
				rest[i] = append(rest[i], h)
			}
		}
	}
	return first, rest
}

// groupsView is what the list of groups says about all of them, made again only
// when servers were chosen or changed.
type groupsView struct {
	ver, groups int
	all, try    int    // servers, and those that are tried first
	twice       string // about servers in more than one group
}

func (sc *severalScreen) groupsSum(u *UI) *groupsView {
	v, ver := &sc.sum, 0
	for _, g := range sc.groups {
		g.pick.update(u)
		ver += g.pick.ver
	}
	if v.ver == ver && v.groups == len(sc.groups) {
		return v
	}
	lists := make([][]store.Host, len(sc.groups))
	times := map[string]int{}
	twice, one := 0, ""
	for i, g := range sc.groups {
		lists[i] = g.pick.picked
		for _, h := range lists[i] {
			if times[h.ID]++; times[h.ID] == 2 {
				twice, one = twice+1, h.Title()
			}
		}
	}
	*v = groupsView{ver: ver, groups: len(sc.groups), all: len(times)}
	switch {
	case twice == 1:
		v.twice = i18n.F("many.group.twice1", one)
	case twice > 1:
		v.twice = i18n.Plural("many.group.twice", twice)
	}
	if first, rest := splitTrial(lists); distinct(rest...) > 0 {
		v.try = distinct(first...)
	}
	return v
}

// addGroup opens a new one on the page, which folds the others.
func (sc *severalScreen) addGroup(u *UI) bool {
	if len(sc.groups) >= maxGroups || !u.severalAllowed() {
		return false
	}
	var hosts []store.Host
	if !sc.send { // other commands are mostly for the same servers
		last := sc.groups[len(sc.groups)-1].pick
		last.update(u)
		hosts = last.picked
	}
	g := newWork(sc.send, hosts)
	sc.groups = append(sc.groups, g)
	sc.openGroup(g)
	return true
}

// addClicked opens a new one, ready to be typed.
func (sc *severalScreen) addClicked(gtx C, u *UI) bool {
	if !sc.addBtn.Clicked(gtx) || !sc.addGroup(u) {
		return false
	}
	if !sc.send && !u.mobile() {
		gtx.Execute(key.FocusCmd{Tag: &sc.cmd.Editor})
	}
	return true
}

func (sc *severalScreen) openGroup(g *severalGroup) {
	sc.severalGroup, sc.shut = g, false
	// What is folded above it takes little room, so all of it is seen again.
	at := max(0, slices.Index(sc.groups, g)-2)
	if sc.send {
		at++ // the tabs
	}
	if sc.run != nil {
		at += 2 // the way to the last results
	}
	sc.list.Position = layout.Position{BeforeEnd: true, First: at}
	if at <= 1 {
		sc.list.Position.First = 0
	}
}

func (sc *severalScreen) removeGroup(g *severalGroup) {
	g.clear()
	sc.groups = slices.DeleteFunc(sc.groups, func(x *severalGroup) bool { return x == g })
	if g == sc.severalGroup {
		sc.severalGroup, sc.shut = sc.groups[0], len(sc.groups) > 1
	}
	sc.sum = groupsView{}
}

// leaveResults goes from the results back to what was chosen.
func (sc *severalScreen) leaveResults() bool {
	if sc.open && sc.run != nil && sc.run.ended && !sc.aside {
		sc.aside, sc.list = true, widget.List{}
		return true
	}
	return false
}

// dropEmpty forgets those of several where nothing was chosen yet.
func (sc *severalScreen) dropEmpty() {
	for _, g := range slices.Clone(sc.groups) {
		if len(sc.groups) > 1 && g.empty(sc.send) {
			sc.removeGroup(g)
		}
	}
}

// clearAll empties the page: what was chosen, and how it ended. Nothing on a
// server or in the history changes.
func (sc *severalScreen) clearAll(u *UI) {
	if sc.busy() {
		return
	}
	for _, g := range sc.groups {
		g.clear()
	}
	sc.groups = nil
	sc.reset(u, sc.send, nil)
}

// severalNow is the page about several servers that the user sees, or nil.
func (u *UI) severalNow() *severalScreen {
	for _, sc := range []*severalScreen{&u.sendScr, &u.runScr} {
		if sc.open && sc.onScreen(u) {
			return sc
		}
	}
	return nil
}

// numberBadge is the number of a group.
func numberBadge(gtx C, th *Theme, n int) D {
	return box(gtx, 9, withAlpha(th.P.Primary, 36), color.NRGBA{}, func(gtx C) D {
		return layout.Inset{Left: 10, Right: 10, Top: 5, Bottom: 5}.Layout(gtx, func(gtx C) D { return th.Text(gtx, 15, itoa(n), th.P.Primary, true) })
	})
}

// overview is the page with all groups, once there is more than one. One at a
// time is open, to be changed; the others are a line each.
func (sc *severalScreen) overview(gtx C, u *UI) D {
	th := u.th
	for {
		if _, ok := sc.number.Editor.Update(gtx); !ok {
			break
		}
	}
	for _, g := range slices.Clone(sc.groups) {
		// The button lies on the row that folds, which gets its clicks too.
		if del, card := g.del.Clicked(gtx), g.card.Clicked(gtx); del {
			sc.removeGroup(g)
		} else if card && !sc.shut && g == sc.severalGroup {
			sc.shut = true
		} else if card {
			sc.openGroup(g)
		}
	}
	sc.addClicked(gtx, u)
	if len(sc.groups) == 1 {
		return sc.form(gtx, u)
	}
	for _, f := range []*Field{sc.cmd, sc.dir} {
		for {
			if _, ok := f.Editor.Update(gtx); !ok {
				break
			}
		}
	}
	if sc.filesBtn.Clicked(gtx) {
		sc.pickFiles(u)
	}
	var list []layout.Widget
	if !sc.shut {
		list = sc.pick.items(gtx, u)
	}
	if sc.takenBtn.Clicked(gtx) {
		sc.takenMenu(u)
	}
	sum := sc.groupsSum(u)
	lacks := ""
	for i, g := range sc.groups {
		if s := g.lacks(sc.send); s != "" && lacks == "" {
			lacks = i18n.F("many.group", i+1) + ": " + s
		}
	}
	if sc.goBtn.Clicked(gtx) && lacks == "" {
		var jobs []severalJob
		for _, g := range sc.groups {
			jobs = append(jobs, severalJob{g, g.pick.picked})
		}
		sc.beginJobs(u, jobs)
		if sc.run != nil && !sc.aside {
			return sc.results(gtx, u)
		}
	}
	title := i18n.T("nav.commands")
	var items []layout.Widget
	if sc.send {
		title = i18n.T("nav.transfers")
		items = append(items, u.xferScr.tabs(u))
	}
	items = append(items, sc.last(u)...)
	for i, g := range sc.groups {
		open := !sc.shut && g == sc.severalGroup
		items = append(items, func(gtx C) D { return sc.groupCard(gtx, u, i, g, open) })
		if open {
			for _, w := range list {
				items = append(items, func(gtx C) D { return th.Inset(0, 0, 0, 16).Layout(gtx, w) })
			}
		}
	}
	if len(sc.groups) >= maxGroups {
		items = append(items, func(gtx C) D { return th.Wrap(gtx, 13, i18n.F("many.group.most", maxGroups), th.P.TextMuted) })
	}
	if sum.twice != "" {
		items = append(items, func(gtx C) D { return th.Wrap(gtx, 13, sum.twice, th.P.TextSec) })
	}
	number := func(gtx C) D { return sc.numberRow(gtx, u, sum.all) }
	items = append(items, func(gtx C) D { return sectionHeader(gtx, th, i18n.T("many.group.all"), "", nil) },
		func(gtx C) D {
			return formCard(gtx, th, func(gtx C) D {
				return u.sideBySide(gtx, func(gtx C) D {
					if sc.send {
						return choiceRow(gtx, th, &sc.takenBtn, icCopy, i18n.T("many.taken"), i18n.T(sc.taken.label()))
					}
					return settingLine(gtx, th, i18n.T("many.group.first"), i18n.T("many.group.first.sub"), func(gtx C) D { return toggle(gtx, th, &sc.first) })
				}, number)
			})
		})
	return u.actionPage(gtx, &sc.bar, &sc.list, title, "", items, func(gtx C) D {
		start := func(gtx C) D {
			switch {
			case lacks != "":
				return layout.UniformInset(10).Layout(gtx, func(gtx C) D { return th.Wrap(gtx, 14, lacks, th.P.TextSec) })
			case sc.send:
				return button(gtx, th, &sc.goBtn, btnFilled, icUpload, i18n.Plural("many.send.go", sum.all))
			case sc.first.Value && sum.try > 0:
				return button(gtx, th, &sc.goBtn, btnFilled, icTerminal, i18n.Plural("many.group.try", sum.try))
			}
			return button(gtx, th, &sc.goBtn, btnFilled, icTerminal, i18n.Plural("many.run.go", sum.all))
		}
		if len(sc.groups) >= maxGroups {
			return start(gtx)
		}
		return th.Row(gtx, layout.Middle,
			rigid(func(gtx C) D { return button(gtx, th, &sc.addBtn, btnText, icAdd, sc.addLabel(u)) }), spacerW(6), rigid(start))
	})
}

// askGroups shows once more which command goes to how many servers.
func (sc *severalScreen) askGroups(u *UI, parts []*fleetPart, rest bool, then func()) {
	var lists [][]store.Host
	for _, p := range parts {
		lists = append(lists, p.next)
	}
	n := distinct(lists...)
	title := i18n.Plural("many.group.ask", n)
	if rest {
		title = i18n.Plural("many.group.askrest", n)
	}
	msg := ""
	if min(u.atOnce(sc.send), n) > manyAtOnce {
		msg = i18n.T("many.all.run.msg")
	}
	u.confirm(title, msg, i18n.T("many.st.go"), false, then)
	u.modal.(*Dialog).Body = func(gtx C) D {
		th := u.th
		var ch []layout.FlexChild
		for i, p := range parts {
			if len(p.next) == 0 {
				continue
			}
			cmd, _ := pastePreview(p.cmd)
			ch = append(ch, rigid(func(gtx C) D {
				return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx C) D {
					return th.Row(gtx, layout.Middle, rigid(func(gtx C) D { return numberBadge(gtx, th, i+1) }), spacerW(10),
						flexed(1, func(gtx C) D {
							return th.Start().Layout(gtx, func(gtx C) D { // beside its number, in Arabic too
								gtx.Constraints.Min = image.Point{}
								gtx.Locale = ltrLocale
								return monoWrap(gtx, th, cmd, th.P.Text)
							})
						}), spacerW(8),
						rigid(func(gtx C) D { return th.Text(gtx, 13, i18n.Plural("many.srv", len(p.next)), th.P.TextSec, false) }))
				})
			}))
		}
		return th.Col(gtx, ch...)
	}
}

// partHead is above the results of a group.
func (sc *severalScreen) partHead(gtx C, u *UI, i int, p *fleetPart) D {
	th, n := u.th, p.view.n
	left, open := n.running+n.waiting, sc.partShown(p)
	head := func(gtx C) D {
		return th.Row(gtx, layout.Middle,
			rigid(func(gtx C) D { return foldArrow(gtx, th, open) }), spacerW(6),
			rigid(func(gtx C) D { return numberBadge(gtx, th, i+1) }), spacerW(10),
			flexed(1, func(gtx C) D {
				return Fill(gtx, func(gtx C) D {
					s := n.String()
					if sc.send {
						s = i18n.Dots(s, i18n.Keep(p.folder()))
					}
					return th.Col(gtx, rigid(func(gtx C) D { return th.Name(gtx, 15, p.title(), th.P.Text, true) }),
						rigid(func(gtx C) D { return th.Name(gtx, 13, s, th.P.TextSec, false) }))
				})
			}),
			rigid(func(gtx C) D {
				switch {
				case left > 0 && !sc.run.ended:
					if p.stopAsked || sc.stopAsked {
						return th.Text(gtx, 13, i18n.T("many.stopping"), th.P.TextSec, false)
					}
					return button(gtx, th, &p.stop, btnText, icClose, i18n.T("many.stop"))
				case n.failed+n.stopped > 0 && !p.gone:
					if sc.stopAsked && !sc.run.ended || sc.run.lookAll.Load() > 0 {
						return D{}
					}
					return button(gtx, th, &p.retry, btnText, icRefresh, i18n.T("many.group.retry"))
				}
				if n.failed+n.stopped > 0 {
					return drawIcon(gtx, icError, 22, th.P.Danger)
				}
				return drawIcon(gtx, icCheckCirc, 22, th.P.Success)
			}))
	}
	return pressable(gtx, th, &p.fold.click, 16, func(gtx C) D {
		return card(gtx, th, func(gtx C) D { return th.Inset(12, 8, 12, 12).Layout(gtx, head) })
	})
}

func (sc *severalScreen) addLabel(u *UI) string {
	switch {
	case sc.send:
		return i18n.T("many.add.files")
	case u.class == compact: // beside the main button
		return i18n.T("many.add.cmd.short")
	}
	return i18n.T("many.add.cmd")
}

// partsLabel is how many commands or uploads there are.
func (sc *severalScreen) partsLabel(n int) string {
	if sc.send {
		return i18n.Plural("many.ups", n)
	}
	return i18n.Plural("many.cmds", n)
}

// groupCard is a line about a group, with what can be changed below it when open.
func (sc *severalScreen) groupCard(gtx C, u *UI, i int, g *severalGroup, open bool) D {
	th := u.th
	title, sub, col := g.cmd.Text(), "", th.P.TextSec
	if sc.send {
		title = filesTitle(g.files)
	}
	if lacks := g.lacks(sc.send); lacks != "" && !open {
		sub, col = lacks, th.P.Danger
	} else if lacks == "" {
		sub = g.where(u)
		if sc.send {
			dir := g.dir.Text()
			if dir == "" {
				dir = "~"
			}
			sub = i18n.Dots(sub, i18n.Keep(dir))
		}
	}
	if title == "" {
		title = i18n.T("many.new.cmd")
		if sc.send {
			title = i18n.T("many.new.files")
		}
	}
	head := func(gtx C) D {
		return th.Inset(10, 6, 10, 12).Layout(gtx, func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				rigid(func(gtx C) D { return foldArrow(gtx, th, open) }), spacerW(6),
				rigid(func(gtx C) D { return numberBadge(gtx, th, i+1) }), spacerW(12),
				flexed(1, func(gtx C) D {
					return Fill(gtx, func(gtx C) D {
						return th.Col(gtx, rigid(func(gtx C) D { return th.Name(gtx, 15, title, th.P.Text, true) }),
							rigid(func(gtx C) D {
								if sub == "" {
									return D{}
								}
								return layout.Inset{Top: 2}.Layout(gtx, func(gtx C) D { return th.Name(gtx, 13, sub, col, false) })
							}))
					})
				}),
				rigid(func(gtx C) D {
					return tipButton(gtx, th, &g.del, icClose, 20, 40, th.P.TextSec, i18n.T("many.group.remove"))
				}))
		})
	}
	return card(gtx, th, func(gtx C) D {
		ch := []layout.FlexChild{rigid(func(gtx C) D { return pressable(gtx, th, &g.card, 16, head) })}
		if open {
			ch = append(ch, rigid(func(gtx C) D {
				return th.Inset(2, 14, 14, 14).Layout(gtx, func(gtx C) D {
					if !sc.send {
						g.cmd.Label = i18n.T("many.cmd")
						return th.Col(gtx, rigid(func(gtx C) D { return g.cmd.Layout(gtx, th) }), rigid(func(gtx C) D {
							return importantNote(gtx, th, g.pick.picked)
						}))
					}
					return u.sideBySide(gtx, func(gtx C) D {
						label := i18n.T("many.pick")
						if g.reading {
							label = i18n.T("many.reading")
						} else if len(g.files) > 0 {
							label = filesLabel(g.files)
						}
						return choiceRow(gtx, th, &g.filesBtn, icAttach, i18n.T("many.files"), label)
					}, func(gtx C) D {
						g.dir.Label = i18n.T("many.dir")
						return g.dir.Layout(gtx, th)
					})
				})
			}))
		}
		return th.Col(gtx, ch...)
	})
}
