package ui

import (
	"image"
	"slices"
	"strings"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// Selecting several servers on the Servers tab and the Favorites page: hold
// one, Ctrl+click, Shift+click or "Select" in its menu. It ends when the page
// is left. Free on phones too, but for moving to a category.

type hostSelection struct {
	page   Page            // the one that is selected on
	on     map[string]bool // by ID
	anchor string          // where Shift+click starts

	// Of the last frame: the servers a selection of all takes, and the ones
	// drawn, without folded categories. Both in the order of the page.
	all, order []string

	closeBtn, allBtn, moreBtn widget.Clickable
	connBtn, discBtn, delBtn  widget.Clickable
}

func (s *hostSelection) clear() { clear(s.on); s.anchor = "" }

func (s *hostSelection) set(on bool, ids ...string) {
	if s.on == nil {
		s.on = map[string]bool{}
	}
	for _, id := range ids {
		if on {
			s.on[id] = true
		} else {
			delete(s.on, id)
		}
	}
}

// hostsSelectable reports whether the page shows saved servers to select.
func (u *UI) hostsSelectable() bool {
	return u.page == PageHome
}

// chosenHosts are the selected servers, in the order of the page. Ones that
// were deleted or left the page meanwhile, by sync or another window, are out.
func (u *UI) chosenHosts() []store.Host {
	if !u.selectingHosts() {
		return nil
	}
	s := &u.hostSel
	var out []store.Host
	for _, h := range u.data.Hosts {
		if u.hostChosen(h) {
			out = append(out, h)
		}
	}
	place := make(map[string]int, len(s.all))
	for i, id := range s.all {
		place[id] = i
	}
	at := func(h store.Host) int {
		if i, ok := place[h.ID]; ok {
			return i
		}
		return len(s.all) // left out by the search
	}
	slices.SortStableFunc(out, func(a, b store.Host) int { return at(a) - at(b) })
	return out
}

func (u *UI) hostChosen(h store.Host) bool {
	return u.hostSel.on[h.ID]
}

func (u *UI) selectingHosts() bool {
	return len(u.hostSel.on) > 0 && u.hostSel.page == u.page && u.hostsSelectable() &&
		slices.ContainsFunc(u.data.Hosts, u.hostChosen)
}

// hostRowClicks handles the clicks on a server's card: they connect, or
// select while a selection is on.
func (u *UI) hostRowClicks(gtx C, r *hostRowW, host store.Host) {
	s := &u.hostSel
	can := u.hostsSelectable()
	for {
		c, ok := r.click.Update(gtx)
		if !ok {
			break
		}
		if r.held {
			continue // the release after holding
		}
		switch {
		case can && c.Modifiers.Contain(key.ModShift):
			from, to := slices.Index(s.order, s.anchor), slices.Index(s.order, host.ID)
			if from < 0 || to < 0 {
				s.set(true, host.ID)
				s.anchor = host.ID
				break
			}
			s.set(true, s.order[min(from, to):max(from, to)+1]...)
		case can && (c.Modifiers.Contain(key.ModShortcut) || u.selectingHosts()):
			s.set(!s.on[host.ID], host.ID)
			s.anchor = host.ID
		default:
			u.browse(host, "")
		}
		gtx.Execute(op.InvalidateCmd{}) // the bars were drawn before
	}
	if !r.click.Pressed() {
		r.held = false
		return
	}
	if h := r.click.History(); can && !r.held && len(h) > 0 {
		if at := h[len(h)-1].Start.Add(450 * time.Millisecond); gtx.Now.Before(at) {
			gtx.Execute(op.InvalidateCmd{At: at.Add(10 * time.Millisecond)})
		} else {
			r.held = true
			s.set(!s.on[host.ID], host.ID)
			s.anchor = host.ID
			gtx.Execute(op.InvalidateCmd{})
		}
	}
}

// liveSession is the open session to a server, if any.
func (u *UI) liveSession(id string) *Session {
	for _, s := range u.sessions {
		if s.Host.ID == id && (s.State == sConnected || s.State == sConnecting) {
			return s
		}
	}
	return nil
}

func (u *UI) offline(hosts []store.Host) []store.Host {
	var out []store.Host
	for _, h := range hosts {
		if u.liveSession(h.ID) == nil {
			out = append(out, h)
		}
	}
	return out
}

func (u *UI) hostSelClicks(gtx C, chosen []store.Host) {
	s := &u.hostSel
	if s.closeBtn.Clicked(gtx) {
		s.clear()
	}
	if s.allBtn.Clicked(gtx) {
		s.set(true, s.all...)
	}
	if len(chosen) == 0 {
		return
	}
	if s.connBtn.Clicked(gtx) {
		s.clear()
		u.connectChosen(u.offline(chosen))
	}
	if s.discBtn.Clicked(gtx) {
		s.clear()
		var open []*Session
		for _, h := range chosen {
			if x := u.liveSession(h.ID); x != nil {
				open = append(open, x)
			}
		}
		u.askCloseAll(open)
	}
	if s.delBtn.Clicked(gtx) {
		u.deleteHosts(chosen)
	}
	if s.moreBtn.Clicked(gtx) {
		u.chosenMenu(chosen)
	}
}

func (u *UI) hostSelActions(chosen []store.Host) []selAction {
	s := &u.hostSel
	var out []selAction
	off := len(u.offline(chosen))
	if off > 0 {
		out = append(out, selAction{&s.connBtn, icLink, i18n.T("hosts.connect"), false})
	}
	if off < len(chosen) {
		out = append(out, selAction{&s.discBtn, icPower, i18n.T("hosts.disconnect"), true})
	}
	return append(out, selAction{&s.delBtn, icDelete, i18n.T("action.delete"), true})
}

// chosenMenu has what is used less often than the buttons.
func (u *UI) chosenMenu(chosen []store.Host) {
	m := &Menu{Title: i18n.F("files.selected", len(chosen))}
	fav := 0
	cat := chosen[0].Category
	for _, h := range chosen {
		if h.Favorite {
			fav++
		}
		if u.categoryLabel(h.Category) != u.categoryLabel(cat) {
			cat = mixedCategories
		}
	}
	edit := func(change func(*store.Host)) {
		for _, c := range chosen {
			if h, ok := u.data.Host(c.ID); ok {
				edited := h
				change(&edited)
				u.data.EditHost(h, edited)
			}
		}
		u.hostSel.clear()
		u.save()
	}
	if u.proFeatures() {
		m.Items = append(m.Items, MenuItem{Icon: icLabel, Label: i18n.T("cat.move"), Action: func() {
			u.pickCategory(i18n.F("files.selected", len(chosen)), cat, func(id string) {
				edit(func(h *store.Host) { h.Category = id })
			})
		}})
	}
	if u.plat.CreateFile != nil {
		m.Items = append(m.Items, MenuItem{Icon: icUpload, Label: i18n.T("exp.menu"), Action: func() { u.exportHosts("", chosen) }})
	}
	if fav < len(chosen) {
		ic, label := favItem(false)
		m.Items = append(m.Items, MenuItem{Icon: ic, Label: label, Action: func() { edit(func(h *store.Host) { h.Favorite = true }) }})
	}
	if fav > 0 {
		ic, label := favItem(true)
		m.Items = append(m.Items, MenuItem{Icon: ic, Label: label, Action: func() { edit(func(h *store.Host) { h.Favorite = false }) }})
	}
	u.openModal(m)
}

// connectChosen connects to hosts, without terminals and staying on the page.
// Over the free number of servers it asks once, before connecting to any.
func (u *UI) connectChosen(hosts []store.Host) {
	hosts = u.offline(hosts) // perhaps connected while the question was open
	room := max(0, freeConns-len(u.otherConns("")))
	if u.proFeatures() || len(hosts) <= room {
		u.connectMany(hosts)
		return
	}
	m := &Menu{Title: i18n.F("limit.free", freeConns), Subtitle: i18n.F("limit.chosen", len(hosts), room)}
	if u.plat.BuyPro != nil {
		m.Items = append(m.Items, MenuItem{Icon: icStar, Label: i18n.T("pro.get"), Selected: true, Action: u.proMenu})
	}
	if room > 0 {
		m.Items = append(m.Items, MenuItem{Icon: icLink, Label: i18n.F("limit.first", room), Action: func() { u.connectMany(hosts[:room]) }})
	} else {
		for _, s := range u.otherConns("") {
			m.Items = append(m.Items, MenuItem{Icon: icPower, Label: i18n.F("sess.disconnect", s.Host.Title()), Action: func() {
				s.close()
				u.connectChosen(hosts)
			}})
		}
	}
	u.openModal(m)
}

// deleteHosts deletes saved servers after asking, naming them.
func (u *UI) deleteHosts(hosts []store.Host) {
	const most = 6
	var names []string
	for i, h := range hosts {
		if i == most-1 && len(hosts) > most {
			names = append(names, i18n.F("hosts.andmore", len(hosts)-i))
			break
		}
		name := "• " + i18n.Keep(h.Title())
		if h.Critical {
			name = i18n.Dots(name, i18n.T("host.critical"))
		}
		names = append(names, name)
	}
	msg := i18n.Plural("hosts.deletemany", len(hosts)) + "\n" + strings.Join(names, "\n") + "\n\n" + i18n.T("hosts.deletetoo")
	title := i18n.T("hosts.deletetitles")
	if len(hosts) == 1 {
		title, msg = i18n.T("hosts.deletetitle"), i18n.F("hosts.deletemsg", hosts[0].Title())
	}
	gone := func(id string) bool { return slices.ContainsFunc(hosts, func(x store.Host) bool { return x.ID == id }) }
	if n := u.cutOff(gone); n > 0 {
		msg += "\n\n" + i18n.Plural("via.behind.many", n)
	}
	if u.data.Sync.On() {
		msg += " " + i18n.T("hosts.deletesync")
	}
	del := func() {
		for _, h := range hosts {
			u.data.DeleteHost(h.ID)
			for _, s := range slices.Clone(u.sessions) {
				if s.Host.ID == h.ID && s.State != sConnected {
					s.close() // nothing is left to retry
				}
			}
		}
		u.hostSel.clear()
		u.save()
	}
	if i := slices.IndexFunc(hosts, func(h store.Host) bool { return h.Critical }); i >= 0 {
		u.confirmTyped(title, msg, i18n.T("action.delete"), hosts[i].Title(), del)
		return
	}
	u.confirm(title, msg, i18n.T("action.delete"), true, del)
	u.modal.(*Dialog).NoEnter = true
}

// hostSelBar is the row with the count and the buttons at the bottom of a
// desktop page; phones show them like the ones for files.
func (u *UI) hostSelBar(gtx C, chosen []store.Host) D {
	th, s := u.th, &u.hostSel
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		rigid(func(gtx C) D { return divider(gtx, th) }),
		rigid(func(gtx C) D {
			h := gtx.Dp(52)
			fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, h), th.P.Surface)
			gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = h, h
			return th.Inset(0, 16, 0, 12).Layout(gtx, func(gtx C) D {
				row := []layout.FlexChild{
					rigid(func(gtx C) D {
						return tipButton(gtx, th, &s.closeBtn, icClose, 18, 32, th.P.TextSec, i18n.T("tip.clearsel"))
					}),
					spacerW(4),
					flexed(1, func(gtx C) D {
						gtx.Constraints.Min.Y = 0
						return Fill(gtx, func(gtx C) D { return th.Text(gtx, 14, i18n.F("files.selected", len(chosen)), th.P.Text, true) })
					}),
					rigid(func(gtx C) D {
						return smallButton(gtx, th, &s.allBtn, icSelectAll, i18n.T("files.selectall"), th.P.Text)
					}),
				}
				for _, a := range u.hostSelActions(chosen) {
					c := th.P.Text
					if a.danger {
						c = th.P.Danger
					}
					row = append(row, spacerW(8), rigid(func(gtx C) D { return smallButton(gtx, th, a.click, a.icon, a.label, c) }))
				}
				row = append(row, spacerW(4), rigid(func(gtx C) D {
					return tipButton(gtx, th, &s.moreBtn, icMore, 20, 36, th.P.TextSec, i18n.T("tip.more"))
				}))
				return th.Row(gtx, layout.Middle, row...)
			})
		}),
	)
}

// hostSelBottom is what a page with servers has below its list.
func (u *UI) hostSelBottom(gtx C, chosen []store.Host) D {
	switch {
	case len(chosen) == 0:
		return D{}
	case u.class == expanded:
		return u.hostSelBar(gtx, chosen)
	}
	return selActionRow(gtx, u.th, u.hostSelActions(chosen), u.size.Y < gtx.Dp(480) && u.size.X > u.size.Y)
}

// hostSelTop takes the place of the app bar on phones and tablets.
func (u *UI) hostSelTop(gtx C, chosen []store.Host) D {
	s := &u.hostSel
	all := !slices.ContainsFunc(s.all, func(id string) bool { return !s.on[id] })
	return selCountBar(gtx, u.th, &s.closeBtn, &s.allBtn, &s.moreBtn, len(chosen), all)
}
