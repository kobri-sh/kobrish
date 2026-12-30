package ui

import (
	"hash/maphash"
	"image"
	"slices"
	"strings"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// hostPicker is the list where the servers for an upload or a command are
// ticked: all saved ones, by category, with a search once they are many. They
// needn't be open. It has to stay quick with thousands of them.
type hostPicker struct {
	sel     map[string]bool // by the server's ID
	groups  []catGroup
	sig     uint64
	n       int // servers in groups
	query   string
	shown   []catGroup // what the search finds
	picked  []store.Host
	dirty   bool   // sel changed
	ver     int    // counts the changes
	send    bool   // for an upload, where only more than one is part of Pro; else for a command
	net     string // for the servers of this network (gateways.go), without those that can't be in it
	foldAll widget.Clickable
	find    *Field
	all     widget.Clickable
	hosts   map[string]*widget.Clickable
	cats    map[string]*pickClicks
}

type pickClicks struct{ tick, fold widget.Clickable }

// fewServers is up to how many servers are chosen by looking.
const fewServers = 12

func newHostPicker(hosts []store.Host) *hostPicker {
	p := &hostPicker{sel: map[string]bool{}, hosts: map[string]*widget.Clickable{}, cats: map[string]*pickClicks{}, find: newField("", true)}
	for _, h := range hosts {
		p.sel[h.ID] = true
	}
	return p
}

var pickSeed = maphash.MakeSeed()

// update follows changes of the servers and categories.
func (p *hostPicker) update(u *UI) {
	var m maphash.Hash
	m.SetSeed(pickSeed)
	for _, h := range u.data.Hosts {
		for _, s := range []string{h.ID, h.Name, h.Addr, h.User, h.Category, h.Net} {
			m.WriteString(s)
			m.WriteByte(0)
		}
		m.WriteByte(byte(h.Port))
		m.WriteByte(byte(h.Port >> 8))
		m.WriteByte(b2b(h.Favorite) | b2b(h.Critical)<<1)
	}
	for _, c := range u.data.Categories {
		m.WriteString(c.ID + "\x00" + c.Name)
		m.WriteByte(byte(c.Order))
	}
	if p.net != "" {
		for _, n := range u.data.Networks {
			m.WriteString(strings.Join(n.Gates, "\x00"))
		}
	}
	m.WriteByte(b2b(u.proFeatures()))
	query := p.find.Text()
	sig := m.Sum64()
	if sig == p.sig && query == p.query && !p.dirty && p.groups != nil {
		return
	}
	if sig != p.sig || p.groups == nil {
		hosts := append([]store.Host{}, u.data.Hosts...)
		if p.net != "" {
			hosts = slices.DeleteFunc(hosts, func(h store.Host) bool { return h.Net != p.net && !u.data.CanPut(h.ID, p.net, "") })
		}
		p.n = len(hosts)
		p.groups = u.groupHosts(hosts, false)
		p.sig = sig
	}
	p.query, p.dirty = query, false
	p.ver++
	p.shown = p.groups
	if query != "" {
		p.shown = nil
		for _, g := range p.groups {
			f := catGroup{Category: g.Category}
			for _, h := range g.hosts {
				if containsFold(h.Name, query) || containsFold(h.Label(), query) {
					f.hosts = append(f.hosts, h)
				}
			}
			if len(f.hosts) > 0 {
				p.shown = append(p.shown, f)
			}
		}
	}
	p.picked = nil
	for _, g := range p.groups {
		for _, h := range g.hosts {
			if p.sel[h.ID] {
				p.picked = append(p.picked, h)
			}
		}
	}
}

func b2b(v bool) byte {
	if v {
		return 1
	}
	return 0
}

// folds are the categories the user folded or unfolded on this page. They stay
// so until the user changes it.
func (p *hostPicker) folds(u *UI) *map[string]bool {
	switch st := &u.data.Settings; {
	case p.net != "":
		return &st.GatewayFolds
	case p.send:
		return &st.UploadFolds
	default:
		return &st.CommandFolds
	}
}

func (p *hostPicker) folded(u *UI, cat string) bool { return store.FoldedIn(*p.folds(u), cat) }

func (p *hostPicker) fold(u *UI, fold bool, cats ...string) {
	f := p.folds(u)
	*f = u.data.FoldIn(*f, fold, cats...)
	u.save()
}

func (p *hostPicker) many() bool { return p.n > fewServers }

// count is how many of hosts are ticked.
func (p *hostPicker) count(hosts []store.Host) (n int) {
	for _, h := range hosts {
		if p.sel[h.ID] {
			n++
		}
	}
	return n
}

// turn ticks all of hosts, or none if they all were.
func (p *hostPicker) turn(u *UI, hosts []store.Host) {
	on := p.count(hosts) < len(hosts)
	if on && p.send && len(p.picked)+len(hosts)-p.count(hosts) > 1 && !u.severalAllowed() {
		return
	}
	if on && p.net != "" && !p.roomInNet(u, hosts) {
		return
	}
	for _, h := range hosts {
		if on {
			p.sel[h.ID] = true
		} else {
			delete(p.sel, h.ID)
		}
	}
	p.dirty = true
	p.update(u)
}

// roomInNet reports whether hosts may be added to the network, or offers Pro.
func (p *hostPicker) roomInNet(u *UI, hosts []store.Host) bool {
	if u.proFeatures() {
		return true
	}
	all := map[string]bool{}
	for _, h := range hosts {
		all[h.ID] = true
	}
	for _, h := range u.data.Hosts {
		if p.sel[h.ID] || h.Net != "" && h.Net != p.net {
			all[h.ID] = true
		}
	}
	if len(all) <= 1 {
		return true
	}
	u.proFor(i18n.T("pro.whyvia"))
	return false
}

func (p *hostPicker) allShown() (out []store.Host) {
	for _, g := range p.shown {
		out = append(out, g.hosts...)
	}
	return out
}

// items are the rows of the page. The clicks were seen before anything of it is drawn.
func (p *hostPicker) items(gtx C, u *UI) []layout.Widget {
	th := u.th
	for {
		if _, ok := p.find.Editor.Update(gtx); !ok {
			break
		}
	}
	p.update(u)
	if p.all.Clicked(gtx) {
		p.turn(u, p.allShown())
	}
	for _, g := range p.shown {
		if c := p.cats[g.ID]; c != nil {
			if c.tick.Clicked(gtx) {
				p.turn(u, g.hosts)
			}
			if c.fold.Clicked(gtx) {
				p.fold(u, !p.folded(u, g.ID), g.ID)
			}
		}
		for i := range g.hosts {
			if c := p.hosts[g.hosts[i].ID]; c != nil && c.Clicked(gtx) {
				p.turn(u, g.hosts[i:i+1])
			}
		}
	}
	out := []layout.Widget{func(gtx C) D {
		return th.RowSpacing(gtx, layout.Middle, layout.SpaceBetween,
			flexed(1, func(gtx C) D {
				return sectionHeader(gtx, th, i18n.F("many.chosen", len(p.picked), p.n), "", nil)
			}),
			rigid(func(gtx C) D {
				label := i18n.T("files.selectall")
				if n := p.allShown(); len(n) > 0 && p.count(n) == len(n) {
					label = i18n.T("tip.clearsel")
				}
				// In line with the title, which has more room above than below.
				return layout.Inset{Top: 10}.Layout(gtx, func(gtx C) D { return button(gtx, th, &p.all, btnText, nil, label) })
			}),
		)
	}}
	if p.many() {
		p.find.Hint = i18n.T("many.search")
		out = append(out, func(gtx C) D { return p.find.Layout(gtx, th) })
	}
	switch {
	case p.n == 0:
		return append(out, func(gtx C) D { return th.Wrap(gtx, 14, i18n.T("many.nohosts"), th.P.TextMuted) })
	case len(p.shown) == 0:
		return append(out, func(gtx C) D { return th.Wrap(gtx, 14, i18n.T("many.nomatch"), th.P.TextMuted) })
	}
	heads := len(p.groups) > 1 || len(u.data.Categories) > 0 && u.proFeatures() // as on the home page
	if heads && p.query == "" {
		all := !slices.ContainsFunc(p.groups, func(g catGroup) bool { return !p.folded(u, g.ID) })
		if p.foldAll.Clicked(gtx) {
			var ids []string
			for _, g := range p.groups {
				ids = append(ids, g.ID)
			}
			p.fold(u, !all, ids...)
			all = !all
		}
		out = append(out, func(gtx C) D {
			return th.Start().Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				return foldAllButton(gtx, th, &p.foldAll, all)
			})
		})
	}
	for _, g := range p.shown {
		open := true
		if heads {
			open = p.query != "" || !p.folded(u, g.ID)
			out = append(out, func(gtx C) D { return p.head(gtx, u, g, open) })
		}
		if !open {
			continue
		}
		for _, h := range g.hosts {
			out = append(out, func(gtx C) D { return p.row(gtx, u, h) })
		}
	}
	return out
}

func (p *hostPicker) row(gtx C, u *UI, h store.Host) D {
	th := u.th
	c := p.hosts[h.ID]
	if c == nil {
		c = new(widget.Clickable)
		p.hosts[h.ID] = c
	}
	tag, col := "", th.P.Success
	if n, ok := u.data.Network(h.Net); ok && p.net != "" && n.ID != p.net {
		tag, col = i18n.F("gw.moves", n.Name), th.P.TextMuted
		if p.sel[h.ID] {
			col = th.P.Warning
		}
	} else if h.Critical {
		tag, col = i18n.T("host.critical"), th.P.Danger
	} else if s := u.liveSession(h.ID); s != nil && s.connected() {
		tag = i18n.T("many.open")
	}
	return pressable(gtx, th, c, 16, func(gtx C) D {
		return severalRow(gtx, th, func(gtx C) D { return checkMark(gtx, th, p.sel[h.ID]) }, h.Title(), h.Label(), tag, col, nil)
	})
}

// partMark is the check mark of a category of which some are ticked.
func partMark(gtx C, th *Theme, n, of int) D {
	if n == 0 || n == of {
		return checkMark(gtx, th, n > 0)
	}
	d := checkMark(gtx, th, false)
	s, m, t := d.Size.X, gtx.Dp(5), gtx.Dp(2)
	fillRRect(gtx, image.Rect(m, s/2-t/2, s-m, s/2-t/2+t), 0, th.P.Primary)
	return d
}

// head is a category: the mark ticks all of it, the rest folds it.
func (p *hostPicker) head(gtx C, u *UI, g catGroup, open bool) D {
	th := u.th
	c := p.cats[g.ID]
	if c == nil {
		c = new(pickClicks)
		p.cats[g.ID] = c
	}
	n := p.count(g.hosts)
	mark := func(gtx C) D {
		return c.tick.Layout(gtx, func(gtx C) D {
			pointer.CursorPointer.Add(gtx.Ops)
			gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(40), gtx.Dp(40)))
			return layout.Center.Layout(gtx, func(gtx C) D { return partMark(gtx, th, n, len(g.hosts)) })
		})
	}
	arrow := func(gtx C) D {
		if p.query != "" {
			return D{}
		}
		if !open {
			return th.Mirror(gtx, func(gtx C) D { return drawIcon(gtx, icChevron, 22, th.P.TextMuted) })
		}
		return drawIcon(gtx, icExpand, 22, th.P.TextMuted)
	}
	name := u.categoryLabel(g.ID)
	if !p.many() {
		return pressable(gtx, th, &c.fold, 12, func(gtx C) D {
			return th.Inset(0, 12, 0, 5).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle, rigid(mark), spacerW(4),
					flexed(1, func(gtx C) D { return Fill(gtx, func(gtx C) D { return th.Text(gtx, 16, name, th.P.Text, true) }) }),
					rigid(func(gtx C) D {
						return th.Text(gtx, 13, i18n.F("many.ofn", n, len(g.hosts)), th.P.TextSec, false)
					}), spacerW(8), rigid(arrow))
			})
		})
	}
	tag, col := i18n.F("many.ofn", n, len(g.hosts)), th.P.Primary
	switch n {
	case 0:
		tag, col = i18n.T("many.tag.none"), th.P.TextMuted
	case len(g.hosts):
		tag = i18n.T("many.tag.all")
	}
	return pressable(gtx, th, &c.fold, 16, func(gtx C) D {
		return card(gtx, th, func(gtx C) D {
			return th.Inset(8, 12, 8, 8).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle, rigid(mark), spacerW(8),
					flexed(1, func(gtx C) D {
						return Fill(gtx, func(gtx C) D {
							return th.Col(gtx,
								rigid(func(gtx C) D { return th.Text(gtx, 15, name, th.P.Text, true) }),
								rigid(func(gtx C) D {
									return th.Text(gtx, 12, i18n.Plural("many.srv", len(g.hosts)), th.P.TextSec, false)
								}))
						})
					}),
					spacerW(8),
					rigid(func(gtx C) D { return rowTag(gtx, th, tag, col) }),
					spacerW(8), rigid(arrow))
			})
		})
	})
}
