package ui

import (
	"image"
	"image/color"
	"slices"
	"strings"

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

	card, edit, del widget.Clickable // in the list of groups
}

func newWork(send bool, hosts []store.Host) *severalGroup {
	g := &severalGroup{pick: newHostPicker(hosts)}
	g.pick.proOnly = send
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

func (g *severalGroup) empty() bool {
	return len(g.files) == 0 && !g.reading && g.cmd.Text() == "" && g.dir.Text() == "" && len(g.pick.sel) == 0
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

// addGroup opens the page of a new one.
func (sc *severalScreen) addGroup(u *UI) {
	if len(sc.groups) >= maxGroups || !u.severalAllowed() {
		return
	}
	sc.severalGroup = newWork(sc.send, nil)
	sc.groups = append(sc.groups, sc.severalGroup)
	sc.openGroup(sc.severalGroup)
}

func (sc *severalScreen) openGroup(g *severalGroup) {
	sc.severalGroup, sc.editing, sc.list = g, true, widget.List{}
	g.cmd.Err = ""
}

func (sc *severalScreen) removeGroup(g *severalGroup) {
	g.clear()
	sc.groups = slices.DeleteFunc(sc.groups, func(x *severalGroup) bool { return x == g })
	sc.severalGroup, sc.editing = sc.groups[0], false
	sc.sum = groupsView{}
}

// leaveGroup goes from the page of one group back to all of them. One where
// nothing was chosen is gone.
func (sc *severalScreen) leaveGroup() bool {
	if !sc.open || !sc.editing || sc.run != nil {
		return false
	}
	sc.editing, sc.list = false, widget.List{}
	if len(sc.groups) > 1 && sc.severalGroup.empty() {
		sc.removeGroup(sc.severalGroup)
	}
	return true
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

func (g *severalGroup) lines(gtx C, u *UI, send bool) D {
	th := u.th
	title, dir := g.cmd.Text(), ""
	if send {
		title, dir = filesTitle(g.files), i18n.Keep(g.dir.Text())
		if g.dir.Text() == "" {
			dir = i18n.Keep("~")
		}
	}
	return th.Col(gtx,
		rigid(func(gtx C) D {
			if title == "" {
				return D{}
			}
			return th.Name(gtx, 15, title, th.P.Text, true)
		}),
		rigid(func(gtx C) D {
			if dir == "" {
				return D{}
			}
			return layout.Inset{Top: 3}.Layout(gtx, func(gtx C) D { return th.Name(gtx, 13, dir, th.P.TextSec, false) })
		}),
		rigid(func(gtx C) D {
			return layout.Inset{Top: 6}.Layout(gtx, func(gtx C) D {
				if s := g.lacks(send); s != "" {
					return th.Wrap(gtx, 13, s, th.P.Danger)
				}
				return th.Row(gtx, layout.Middle, rigid(func(gtx C) D { return drawIcon(gtx, icServer, 17, th.P.TextSec) }), spacerW(6),
					flexed(1, func(gtx C) D { return th.Name(gtx, 13, g.where(u), th.P.TextSec, false) }))
			})
		}))
}

// overview is the page with all groups, once there is more than one.
func (sc *severalScreen) overview(gtx C, u *UI) D {
	th := u.th
	for {
		if _, ok := sc.number.Editor.Update(gtx); !ok {
			break
		}
	}
	for _, g := range slices.Clone(sc.groups) {
		if g.del.Clicked(gtx) {
			sc.removeGroup(g)
		} else if g.card.Clicked(gtx) || g.edit.Clicked(gtx) {
			sc.openGroup(g)
		}
	}
	if sc.addBtn.Clicked(gtx) {
		sc.addGroup(u)
	}
	if sc.editing || len(sc.groups) == 1 {
		return sc.form(gtx, u)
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
		if sc.run != nil {
			return sc.results(gtx, u)
		}
	}
	title := i18n.T("nav.commands")
	var items []layout.Widget
	if sc.send {
		title = i18n.T("nav.transfers")
		items = append(items, u.xferScr.tabs(u))
	}
	for i, g := range sc.groups {
		items = append(items, func(gtx C) D {
			return pressable(gtx, th, &g.card, 16, func(gtx C) D {
				return card(gtx, th, func(gtx C) D {
					return th.Inset(12, 6, 12, 12).Layout(gtx, func(gtx C) D {
						return th.Row(gtx, layout.Middle,
							rigid(func(gtx C) D { return numberBadge(gtx, th, i+1) }), spacerW(12),
							flexed(1, func(gtx C) D { return Fill(gtx, func(gtx C) D { return g.lines(gtx, u, sc.send) }) }),
							rigid(func(gtx C) D { return tipButton(gtx, th, &g.edit, icEdit, 20, 40, th.P.TextSec, i18n.T("action.edit")) }),
							rigid(func(gtx C) D {
								return tipButton(gtx, th, &g.del, icClose, 20, 40, th.P.TextSec, i18n.T("many.group.remove"))
							}),
						)
					})
				})
			})
		})
	}
	if len(sc.groups) < maxGroups {
		items = append(items, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return button(gtx, th, &sc.addBtn, btnTonal, icAdd, i18n.T("many.group.add"))
		})
	} else {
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
		switch {
		case lacks != "":
			return layout.UniformInset(10).Layout(gtx, func(gtx C) D { return th.Text(gtx, 14, lacks, th.P.TextSec, false) })
		case sc.send:
			return button(gtx, th, &sc.goBtn, btnFilled, icUpload, i18n.Plural("many.send.go", sum.all))
		case sc.first.Value && sum.try > 0:
			return button(gtx, th, &sc.goBtn, btnFilled, icTerminal, i18n.Plural("many.group.try", sum.try))
		}
		return button(gtx, th, &sc.goBtn, btnFilled, icTerminal, i18n.Plural("many.run.go", sum.all))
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
	if min(u.atOnce(), n) > manyAtOnce {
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
	left := n.running + n.waiting
	return layout.Inset{Top: 10}.Layout(gtx, func(gtx C) D {
		return th.Row(gtx, layout.Middle,
			rigid(func(gtx C) D { return numberBadge(gtx, th, i+1) }), spacerW(10),
			flexed(1, func(gtx C) D {
				return Fill(gtx, func(gtx C) D {
					s := i18n.F("many.ofn", n.done+n.failed+n.stopped, len(p.rows))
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
				case n.failed+n.stopped > 0:
					if sc.stopAsked && !sc.run.ended || sc.run.lookAll.Load() > 0 {
						return D{}
					}
					return button(gtx, th, &p.retry, btnText, icRefresh, i18n.T("many.group.retry"))
				}
				return drawIcon(gtx, icCheckCirc, 22, th.P.Success)
			}))
	})
}
