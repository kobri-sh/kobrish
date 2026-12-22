package ui

import (
	"cmp"
	"slices"
	"strings"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// Categories group the saved servers on the Servers and Favorites pages.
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
	rows   map[string]*catRowW
	add    widget.Clickable
	offer  widget.Clickable
	closed map[string]bool // folded categories; not saved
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
// each server with row. manage adds the menu that changes the categories.
func (c *catState) groupItems(u *UI, groups []catGroup, manage, fold bool, row func(gtx C, h store.Host) D) []layout.Widget {
	if c.rows == nil {
		c.rows, c.closed = map[string]*catRowW{}, map[string]bool{}
	}
	var out []layout.Widget
	for _, g := range groups {
		if len(groups) > 1 || g.ID != "" {
			r := c.rows[g.ID]
			if r == nil {
				r = &catRowW{}
				c.rows[g.ID] = r
			}
			out = append(out, func(gtx C) D { return c.header(gtx, u, r, g, manage && g.ID != "", fold) })
			if fold && c.closed[g.ID] {
				continue
			}
		}
		for _, h := range g.hosts {
			out = append(out, func(gtx C) D {
				return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx C) D { return row(gtx, h) })
			})
		}
	}
	return out
}

func (c *catState) header(gtx C, u *UI, r *catRowW, g catGroup, menu, fold bool) D {
	th := u.th
	if r.click.Clicked(gtx) {
		c.closed[g.ID] = !c.closed[g.ID]
	}
	if menu && r.more.Clicked(gtx) {
		u.categoryMenu(g.Category)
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
					case c.closed[g.ID]:
						return th.Mirror(gtx, func(gtx C) D { return drawIcon(gtx, icChevron, 22, th.P.TextMuted) })
					}
					return drawIcon(gtx, icExpand, 22, th.P.TextMuted)
				}),
				spacerW(4),
				flexed(1, func(gtx C) D {
					return Fill(gtx, func(gtx C) D { return th.Text(gtx, 16, name, th.P.Text, true) })
				}),
				spacerW(8),
				rigid(func(gtx C) D { return th.Text(gtx, 13, itoa(len(g.hosts)), th.P.TextMuted, false) }),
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
				if !menu {
					return D{}
				}
				return tipButton(gtx, th, &r.more, icMore, 24, 44, th.P.TextSec, i18n.T("tip.more"))
			}),
		)
	})
}

// footer is the last row of the Servers list: "New category", or on a phone
// without Pro one line about it.
func (c *catState) footer(gtx C, u *UI) D {
	th := u.th
	if u.proFeatures() {
		if c.add.Clicked(gtx) {
			u.newCategory(nil)
		}
		return th.Start().Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min = layout.Constraints{}.Min
			return button(gtx, th, &c.add, btnText, icAdd, i18n.T("cat.new"))
		})
	}
	if u.plat.BuyPro == nil {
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

func (u *UI) categoryMenu(c store.Category) {
	list := u.data.SortedCategories()
	i := slices.IndexFunc(list, func(x store.Category) bool { return x.ID == c.ID })
	m := &Menu{Title: c.Name, Items: []MenuItem{{Icon: icRename, Label: i18n.T("action.rename"), Action: func() {
		u.categoryName(i18n.T("cat.rename"), c.Name, i18n.T("action.rename"), c.ID, func(name string) {
			u.data.RenameCategory(c.ID, name)
			u.save()
		})
	}}}}
	move := func(by int) func() { return func() { u.data.MoveCategory(c.ID, by); u.save() } }
	if i > 0 {
		m.Items = append(m.Items, MenuItem{Icon: icUp, Label: i18n.T("cat.up"), Action: move(-1)})
	}
	if i < len(list)-1 {
		m.Items = append(m.Items, MenuItem{Icon: icDown, Label: i18n.T("cat.down"), Action: move(1)})
	}
	m.Items = append(m.Items, MenuItem{Icon: icDelete, Label: i18n.T("action.delete"), Danger: true, Action: func() {
		u.confirm(i18n.T("cat.delete"), i18n.F("cat.deletemsg", c.Name), i18n.T("action.delete"), true, func() {
			u.data.DeleteCategory(c.ID)
			u.save()
		})
	}})
	u.openModal(m)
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

// pickCategory chooses the category of a server; cur is the one it has.
func (u *UI) pickCategory(title, cur string, pick func(id string)) {
	if _, ok := u.data.Category(cur); !ok {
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
