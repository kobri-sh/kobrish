package ui

import (
	"cmp"
	"image"
	"slices"
	"strings"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// Categories group the saved servers on the home page.
// They are part of Pro on phones (decided 2026-12-22), seeing them too: a
// phone without Pro shows the plain list, and keeps the categories that sync
// brought for when Pro is unlocked.

// proFeatures reports whether what Pro unlocks beside sync is there:
// categories and any number of connections. The free trial is for sync only.
func (u *UI) proFeatures() bool { return u.plat.ProState == nil || u.plat.ProState().Bought }

// catGroup is a category with the servers to show in it; the last group has
// no category.
type catGroup struct {
	store.Category
	hosts []store.Host
}

// catState is what a page keeps for its category headers.
type catState struct {
	rows    map[string]*catRowW
	add     widget.Clickable
	offer   widget.Clickable
	foldAll widget.Clickable
}

type catRowW struct{ click, more widget.Clickable }

// groupHosts sorts hosts into the categories, in order. empty keeps
// categories without a server. Without categories there is one group.
func (u *UI) groupHosts(hosts []store.Host, empty bool) []catGroup {
	sortHosts(hosts)
	if len(u.data.Categories) == 0 || !u.proFeatures() {
		return []catGroup{{hosts: hosts}}
	}
	var out []catGroup
	index := map[string]int{}
	for i, c := range u.data.SortedCategories() {
		out = append(out, catGroup{Category: c})
		index[c.ID] = i
	}
	rest := catGroup{}
	for _, h := range hosts {
		if i, ok := index[h.Category]; ok {
			out[i].hosts = append(out[i].hosts, h)
		} else {
			rest.hosts = append(rest.hosts, h)
		}
	}
	if !empty {
		out = slices.DeleteFunc(out, func(g catGroup) bool { return len(g.hosts) == 0 })
	}
	if len(rest.hosts) > 0 {
		out = append(out, rest)
	}
	return out
}

// groupItems draws groups: headers, unless there is only the plain list, and
// each server with row. fold is off for the results of a search, which are all shown.
func (c *catState) groupItems(u *UI, groups []catGroup, fold bool, row func(gtx C, h store.Host) D) []layout.Widget {
	if c.rows == nil {
		c.rows = map[string]*catRowW{}
	}
	on := map[string]bool{}
	for _, s := range u.sessions {
		if s.connected() {
			on[s.Host.ID] = true
		}
	}
	sel := &u.hostSel
	sel.all, sel.order = sel.all[:0], sel.order[:0]
	var out []layout.Widget
	if fold && (len(groups) > 1 || u.proFeatures()) {
		out = append(out, func(gtx C) D { return c.topRow(gtx, u, groups) })
	}
	for _, g := range groups {
		for _, h := range g.hosts {
			sel.all = append(sel.all, h.ID)
		}
		if len(groups) > 1 || g.ID != "" {
			r := c.rows[g.ID]
			if r == nil {
				r = &catRowW{}
				c.rows[g.ID] = r
			}
			out = append(out, func(gtx C) D { return c.header(gtx, u, r, g, groups, on, fold) })
			if fold && u.data.Folded(g.ID) {
				continue
			}
		}
		for _, h := range g.hosts {
			sel.order = append(sel.order, h.ID)
			out = append(out, func(gtx C) D {
				return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx C) D { return row(gtx, h) })
			})
		}
	}
	return out
}

// topRow is the line above the groups: hide or show the servers of all of them,
// and beside it "New category". It lines up with the headers below.
func (c *catState) topRow(gtx C, u *UI, groups []catGroup) D {
	th := u.th
	action := func(click *widget.Clickable, ic Icon, label string) layout.FlexChild {
		return rigid(func(gtx C) D {
			return pressable(gtx, th, click, 10, func(gtx C) D {
				return th.Inset(8, 8, 8, 0).Layout(gtx, func(gtx C) D {
					return th.Row(gtx, layout.Middle,
						rigid(func(gtx C) D { return drawIcon(gtx, ic, 22, th.P.Primary) }),
						spacerW(4),
						rigid(func(gtx C) D { return th.Text(gtx, 14, label, th.P.Primary, true) }),
					)
				})
			})
		})
	}
	var row []layout.FlexChild
	if len(groups) > 1 {
		var ids []string
		all := true
		for _, g := range groups {
			ids = append(ids, g.ID)
			all = all && u.data.Folded(g.ID)
		}
		if c.foldAll.Clicked(gtx) {
			u.data.Fold(!all, ids...)
			u.save()
		}
		if all {
			row = append(row, action(&c.foldAll, icUnfoldAll, i18n.T("cat.unfoldall")), spacerW(12))
		} else {
			row = append(row, action(&c.foldAll, icFoldAll, i18n.T("cat.foldall")), spacerW(12))
		}
	}
	if u.proFeatures() {
		if c.add.Clicked(gtx) {
			u.newCategory(nil)
		}
		row = append(row, action(&c.add, icAdd, i18n.T("cat.new")))
	}
	return th.Start().Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min = image.Point{}
		return th.Row(gtx, layout.Middle, row...)
	})
}

// header is the row above a group; on has the servers that are connected.
func (c *catState) header(gtx C, u *UI, r *catRowW, g catGroup, groups []catGroup, on map[string]bool, fold bool) D {
	th := u.th
	if fold && r.click.Clicked(gtx) {
		u.data.Fold(!u.data.Folded(g.ID), g.ID)
		u.save()
	}
	if r.more.Clicked(gtx) {
		u.categoryMenu(g.Category, groups)
	}
	count, col, n := itoa(len(g.hosts)), th.P.TextMuted, 0
	for _, h := range g.hosts {
		if on[h.ID] {
			n++
		}
	}
	if n > 0 {
		count, col = i18n.F("cat.online", n, len(g.hosts)), th.P.Success
	}
	name := g.Name
	if g.ID == "" {
		name = i18n.T("cat.none")
	}
	title := func(gtx C) D {
		return th.Inset(8, 4, 8, 0).Layout(gtx, func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				rigid(func(gtx C) D {
					switch {
					case !fold:
						return D{}
					case u.data.Folded(g.ID):
						return th.Mirror(gtx, func(gtx C) D { return drawIcon(gtx, icChevron, 22, th.P.TextMuted) })
					}
					return drawIcon(gtx, icExpand, 22, th.P.TextMuted)
				}),
				spacerW(4),
				flexed(1, func(gtx C) D {
					return Fill(gtx, func(gtx C) D { return th.Text(gtx, 16, name, th.P.Text, true) })
				}),
				spacerW(8),
				rigid(func(gtx C) D { return th.Text(gtx, 13, count, col, false) }),
			)
		})
	}
	return layout.Inset{Top: 4, Bottom: 2}.Layout(gtx, func(gtx C) D {
		return th.Row(gtx, layout.Middle,
			flexed(1, func(gtx C) D {
				if !fold {
					return title(gtx)
				}
				return pressable(gtx, th, &r.click, 10, title)
			}),
			rigid(func(gtx C) D {
				return tipButton(gtx, th, &r.more, icMore, 24, 44, th.P.TextSec, i18n.T("tip.more"))
			}),
		)
	})
}

// footer is the last row of the Servers list on a phone without Pro: one line
// about categories.
func (c *catState) footer(gtx C, u *UI) D {
	th := u.th
	if u.proFeatures() || u.plat.BuyPro == nil {
		return D{}
	}
	if c.offer.Clicked(gtx) {
		u.proMenu()
	}
	msg := i18n.T("cat.pro")
	if len(u.data.Categories) > 0 {
		msg = i18n.T("cat.pro.kept")
	}
	return pressable(gtx, th, &c.offer, 10, func(gtx C) D {
		return layout.UniformInset(10).Layout(gtx, func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				rigid(func(gtx C) D { return drawIcon(gtx, icStar, 18, th.P.Primary) }),
				spacerW(8),
				flexed(1, func(gtx C) D { return Fill(gtx, func(gtx C) D { return th.Wrap(gtx, 13, msg, th.P.TextSec) }) }),
			)
		})
	})
}

// categoryMenu is what can be done with c, one of the groups on the page.
// "General" (no ID) is no category that could be renamed, moved or deleted.
func (u *UI) categoryMenu(c store.Category, groups []catGroup) {
	c.Name = u.categoryLabel(c.ID)
	m := &Menu{Title: c.Name}
	var all []store.Host
	var off []store.Host // in the category and not connected
	var open []*Session  // those with a tab, connected or not
	for _, s := range u.sessions {
		if h, ok := u.data.Host(s.Host.ID); ok && h.Category == c.ID {
			open = append(open, s)
		}
	}
	for _, h := range u.data.Hosts {
		if h.Category != c.ID {
			continue
		}
		all = append(all, h)
		if u.liveSession(h.ID) == nil {
			off = append(off, h)
		}
	}
	if len(off) > 0 {
		m.Items = append(m.Items, MenuItem{Icon: icLink, Label: i18n.F("cat.connectall", len(off)), Action: func() { u.connectAll(off) }})
	}
	if len(open) > 0 {
		m.Items = append(m.Items, MenuItem{Icon: icPower, Label: i18n.F("cat.disconnectall", len(open)), Action: func() { u.askCloseAll(open) }})
	}
	if len(all) > 1 {
		m.Items = append(m.Items, u.severalItems(all)...)
	}
	if len(all) < len(u.data.Hosts) {
		m.Items = append(m.Items, MenuItem{Icon: icAdd, Label: i18n.T("cat.addservers"), Action: func() { u.addToCategory(c) }})
	}
	if i := slices.IndexFunc(groups, func(g catGroup) bool { return g.ID == c.ID }); i >= 0 && len(groups[i].hosts) > 0 {
		m.Items = append(m.Items, MenuItem{Icon: icSelectAll, Label: i18n.T("cat.select"), Action: func() {
			for _, h := range groups[i].hosts {
				u.hostSel.set(true, h.ID)
			}
		}})
	}
	if c.ID == "" {
		u.openModal(m)
		return
	}
	m.Items = append(m.Items, MenuItem{Icon: icRename, Label: i18n.T("action.rename"), Action: func() {
		u.categoryName(i18n.T("cat.rename"), c.Name, i18n.T("action.rename"), c.ID, func(name string) {
			u.data.RenameCategory(c.ID, name)
			u.save()
		})
	}})
	list := u.data.SortedCategories()
	place := func(id string) int { return slices.IndexFunc(list, func(x store.Category) bool { return x.ID == id }) }
	at := slices.IndexFunc(groups, func(g catGroup) bool { return g.ID == c.ID })
	move := func(by int) func() { return func() { u.data.MoveCategory(c.ID, by); u.save() } }
	if at > 0 {
		m.Items = append(m.Items, MenuItem{Icon: icUp, Label: i18n.T("cat.up"), Action: move(place(groups[at-1].ID) - place(c.ID))})
	}
	if at >= 0 && at < len(groups)-1 && groups[at+1].ID != "" {
		m.Items = append(m.Items, MenuItem{Icon: icDown, Label: i18n.T("cat.down"), Action: move(place(groups[at+1].ID) - place(c.ID))})
	}
	m.Items = append(m.Items, MenuItem{Icon: icDelete, Label: i18n.T("action.delete"), Danger: true, Action: func() {
		u.confirm(i18n.T("cat.delete"), i18n.F("cat.deletemsg", c.Name), i18n.T("action.delete"), true, func() {
			u.data.DeleteCategory(c.ID)
			u.save()
		})
	}})
	u.openModal(m)
}

// connectAll connects to hosts and stays on the page, where each category
// counts its connected servers. No terminals are opened.
func (u *UI) connectAll(hosts []store.Host) {
	if !u.proFeatures() {
		return
	}
	u.connectMany(hosts)
}

func (u *UI) connectMany(hosts []store.Host) {
	before, first := u.active, (*Session)(nil)
	for _, h := range hosts {
		if s := u.connect(h, nil); first == nil {
			first = s
		}
	}
	u.active = cmp.Or(before, first) // not the last one, which connect leaves
}

// addToCategory picks servers from elsewhere to move into c.
func (u *UI) addToCategory(c store.Category) {
	type row struct {
		h          store.Host
		click, box widget.Clickable
		on         bool
	}
	var rows []*row
	for _, h := range u.data.Hosts {
		if h.Category != c.ID {
			rows = append(rows, &row{h: h})
		}
	}
	slices.SortStableFunc(rows, func(a, b *row) int {
		return strings.Compare(strings.ToLower(a.h.Title()), strings.ToLower(b.h.Title()))
	})
	list := widget.List{List: layout.List{Axis: layout.Vertical}}
	d := &Dialog{Title: i18n.F("cat.addto", c.Name), Icon: icLabel}
	d.Body = func(gtx C) D {
		th := u.th
		// A list of its own, so that only the rows on screen are drawn.
		rowH := gtx.Dp(56)
		gtx.Constraints.Max.Y = min(rowH*len(rows), max(rowH*2, u.size.Y-gtx.Dp(260)))
		return th.List(gtx, &list, len(rows), func(gtx C, i int) D {
			r := rows[i]
			if a, b := r.click.Clicked(gtx), r.box.Clicked(gtx); a || b {
				r.on = !r.on
			}
			return pressable(gtx, th, &r.click, 10, func(gtx C) D {
				gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = rowH, rowH
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D { return checkbox(gtx, th, &r.box, r.on) }),
					spacerW(6),
					flexed(1, func(gtx C) D {
						gtx.Constraints.Min.Y = 0 // centred beside the box
						return Fill(gtx, func(gtx C) D {
							return th.Col(gtx,
								rigid(func(gtx C) D { return th.Text(gtx, 15, r.h.Title(), th.P.Text, false) }),
								rigid(func(gtx C) D { return th.Text(gtx, 12, u.categoryLabel(r.h.Category), th.P.TextMuted, false) }),
							)
						})
					}),
				)
			})
		})
	}
	d.Buttons = []DialogBtn{
		{Label: i18n.T("action.cancel"), Kind: btnText},
		{Label: i18n.T("cat.add"), Kind: btnFilled, Action: func(*Dialog) bool {
			for _, r := range rows {
				if r.on {
					u.setCategory(r.h.ID, c.ID)
				}
			}
			return true
		}},
	}
	u.openModal(d)
}

// categoryName asks for a name that no other category than id has.
func (u *UI) categoryName(title, name, ok, id string, then func(string)) {
	f := newField(i18n.T("cat.name"), true)
	f.Editor.MaxLen = 40
	f.Editor.SetText(name)
	f.Editor.SetCaret(len([]rune(name)), 0) // all selected: typing replaces it
	u.openModal(&Dialog{Title: title, Icon: icLabel, Fields: []*Field{f}, Buttons: []DialogBtn{
		{Label: i18n.T("action.cancel"), Kind: btnText},
		{Label: ok, Kind: btnFilled, Action: func(*Dialog) bool {
			name := strings.Join(strings.Fields(f.Text()), " ")
			if name == "" {
				f.Err = i18n.T("err.required")
				return false
			}
			if c, taken := u.data.CategoryNamed(name); taken && c.ID != id {
				f.Err = i18n.T("cat.taken")
				return false
			}
			then(name)
			return true
		}},
	}})
}

// newCategory makes a category; then, if set, gets its ID.
func (u *UI) newCategory(then func(id string)) {
	u.categoryName(i18n.T("cat.new"), "", i18n.T("action.create"), "", func(name string) {
		c := u.data.AddCategory(name)
		u.save()
		if then != nil {
			then(c.ID)
		}
	})
}

// mixedCategories is given to pickCategory for servers of several categories.
const mixedCategories = "*"

// pickCategory chooses the category of a server; cur is the one it has.
func (u *UI) pickCategory(title, cur string, pick func(id string)) {
	if _, ok := u.data.Category(cur); !ok && cur != mixedCategories {
		cur = ""
	}
	m := &Menu{Title: i18n.T("cat.title"), Subtitle: title}
	for _, c := range append(u.data.SortedCategories(), store.Category{Name: i18n.T("cat.none")}) {
		it := MenuItem{Icon: icLabel, Label: c.Name, Selected: c.ID == cur, Action: func() { pick(c.ID) }}
		if it.Selected {
			it.Trail = dotIcon{}
		}
		m.Items = append(m.Items, it)
	}
	m.Items = append(m.Items, MenuItem{Icon: icAdd, Label: i18n.T("cat.new"), Action: func() { u.newCategory(pick) }})
	u.openModal(m)
}

func (u *UI) setCategory(hostID, cat string) {
	h, ok := u.data.Host(hostID)
	if !ok {
		return // deleted meanwhile
	}
	edited := h
	edited.Category = cat
	u.data.EditHost(h, edited)
	u.save()
}

// categoryLabel is the name of a category, or "No category".
func (u *UI) categoryLabel(id string) string {
	c, _ := u.data.Category(id)
	return cmp.Or(c.Name, i18n.T("cat.none"))
}
