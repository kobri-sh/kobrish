package ui

import (
	"image"
	"image/color"
	"slices"

	"gioui.org/io/event"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// gatewaysScreen lists the networks with their gateways and the servers behind
// them (via.go). Choosing the servers of one is a page of its own.
type gatewaysScreen struct {
	bar        appBarState
	list       widget.List
	add, empty widget.Clickable
	rows       map[string]*gatewayRow

	picker *hostPicker // the servers of the network net are being chosen
	net    string
	pbar   appBarState
	plist  widget.List
	done   widget.Clickable
}

type gatewayRow struct {
	fold, add, choose widget.Clickable
	more              moreBtn
	auto              widget.Bool
	gates             map[string]*moreBtn // by Host.ID
	drag              folderDrag
}

func (s *gatewaysScreen) row(id string) *gatewayRow {
	if s.rows == nil {
		s.rows = map[string]*gatewayRow{}
	}
	r := s.rows[id]
	if r == nil {
		r = &gatewayRow{gates: map[string]*moreBtn{}}
		s.rows[id] = r
	}
	return r
}

// pick opens the page where the servers of n are chosen.
func (s *gatewaysScreen) pick(u *UI, n store.Network) {
	s.picker, s.net, s.plist = newHostPicker(u.inNet(n.ID)), n.ID, widget.List{}
	s.picker.net = n.ID
}

// choose ends the choice of servers, if one is under way: what is ticked counts.
func (s *gatewaysScreen) choose(u *UI) bool {
	p := s.picker
	if p == nil {
		return false
	}
	s.picker = nil
	if _, ok := u.data.Network(s.net); !ok { // deleted in another window
		return true
	}
	var in, out []string
	for _, h := range u.data.Hosts {
		switch on := p.sel[h.ID]; {
		case on && h.Net != s.net && u.data.CanPut(h.ID, s.net, ""):
			in = append(in, h.ID)
		case !on && h.Net == s.net:
			out = append(out, h.ID)
		}
	}
	if len(in) > 0 {
		u.setNet(s.net, in...)
	}
	if len(out) > 0 {
		u.setNet("", out...)
	}
	return true
}

func (s *gatewaysScreen) Layout(gtx C, u *UI) D {
	th := u.th
	if s.picker != nil {
		if s.done.Clicked(gtx) {
			s.choose(u)
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	if s.picker != nil {
		n, _ := u.data.Network(s.net)
		return u.actionPage(gtx, &s.pbar, &s.plist, i18n.T("gw.servers.title"), n.Name, s.picker.items(gtx, u), func(gtx C) D {
			return button(gtx, th, &s.done, btnFilled, icCheck, i18n.T("gw.done"))
		})
	}
	if s.add.Clicked(gtx) || s.empty.Clicked(gtx) {
		u.newNetwork("", nil)
	}
	nets := u.data.SortedNetworks()
	for _, n := range nets {
		s.clicks(gtx, u, n)
	}
	if s.picker != nil {
		gtx.Execute(op.InvalidateCmd{})
	}
	nets = u.data.SortedNetworks() // the clicks may have changed them
	if len(nets) == 0 {
		return u.pageScaffold(gtx, &s.bar, &s.list, i18n.T("nav.gateways"), "", []layout.Widget{func(gtx C) D {
			gtx.Constraints.Min.Y = gtx.Dp(340)
			return emptyState(gtx, th, icVia, i18n.T("gw.empty"), i18n.T("gw.emptyhint"), &s.empty, i18n.T("gw.add"))
		}}, nil)
	}
	items := []layout.Widget{
		func(gtx C) D { return th.Wrap(gtx, 14, i18n.T("gw.about"), th.P.TextSec) },
		addRow(th, addBtn{&s.add, icAdd, i18n.T("gw.add")}),
	}
	for _, n := range nets {
		items = append(items, func(gtx C) D { return s.card(gtx, u, n) })
	}
	return u.pageScaffold(gtx, &s.bar, &s.list, i18n.T("nav.gateways"), "", items, nil)
}

// clicks handles the card of n before anything of it is drawn.
func (s *gatewaysScreen) clicks(gtx C, u *UI, n store.Network) {
	r := s.row(n.ID)
	if r.fold.Clicked(gtx) {
		u.data.OpenNetwork(n.ID, !u.data.NetworkOpen(n.ID))
		u.save()
	}
	if r.more.asked(gtx) {
		u.openModal(&Menu{Title: i18n.Keep(n.Name), Subtitle: i18n.Plural("many.srv", len(u.inNet(n.ID))), Items: []MenuItem{
			{Icon: icRename, Label: i18n.T("action.rename"), Action: func() {
				u.networkName(i18n.T("gw.rename"), n.Name, i18n.T("action.rename"), n.ID, func(name string) {
					u.data.EditNetwork(n.ID, func(n *store.Network) { n.Name = name })
					u.save()
				})
			}},
			{Icon: icDelete, Label: i18n.T("action.delete"), Danger: true, Action: func() { u.deleteNetwork(n) }},
		}})
	}
	r.auto.Value = n.Auto
	if r.auto.Update(gtx) {
		on := r.auto.Value
		u.data.EditNetwork(n.ID, func(n *store.Network) { n.Auto = on })
		u.save()
	}
	if r.add.Clicked(gtx) {
		u.addGate(n)
	}
	if r.choose.Clicked(gtx) {
		s.pick(u, n)
	}
	for i, id := range n.Gates {
		if b := r.gates[id]; b != nil && b.asked(gtx) {
			u.gateMenu(n, i)
		}
	}
}

// networkName asks for the name of the network id ("" = a new one).
func (u *UI) networkName(title, name, ok, id string, then func(string)) {
	u.nameDialog(title, name, ok, icVia, func(name string) string {
		if n, taken := u.data.NetworkNamed(name); taken && n.ID != id {
			return i18n.T("gw.taken")
		}
		return ""
	}, then)
}

// newNetwork asks for a name and the first gateway, which can't be the server self
// ("" = any). then may be nil.
func (u *UI) newNetwork(self string, then func(id string)) {
	if len(u.gateChoices("", self)) == 0 {
		u.toastMsg(i18n.T("gw.nohosts"))
		return
	}
	u.networkName(i18n.T("gw.add"), "", i18n.T("action.next"), "", func(name string) {
		u.post(func() { // this dialog is still being closed
			u.pickGate(i18n.F("gw.pick.new", name), "", self, func(id string) {
				n := u.data.AddNetwork(name, id)
				u.data.OpenNetwork(n.ID, true)
				u.save()
				if then != nil {
					then(n.ID)
				}
			})
		})
	})
}

func (u *UI) deleteNetwork(n store.Network) {
	msg := i18n.F("gw.delete.msg", n.Name)
	if c := len(u.inNet(n.ID)); c > 0 {
		msg += "\n\n" + i18n.Plural("gw.delete.direct", c)
	}
	u.confirm(i18n.T("gw.delete"), msg, i18n.T("action.delete"), true, func() {
		if _, ok := u.data.Network(n.ID); !ok {
			return
		}
		u.setNet("", idsOf(u.inNet(n.ID))...)
		u.data.DeleteNetwork(n.ID)
		u.save()
	})
}

// gateChoices lists the servers that can become a gateway of the network net, all
// but its gateways, self (which is to be in it) and those that are behind too many
// already. One that is behind another gateway says so.
func (u *UI) gateChoices(net, self string) []pickItem {
	n, _ := u.data.Network(net)
	var hosts []store.Host
	for _, h := range u.data.Hosts {
		if !slices.Contains(n.Gates, h.ID) && u.data.CanPut(self, net, h.ID) {
			hosts = append(hosts, h)
		}
	}
	var out []pickItem
	for _, g := range u.groupHosts(hosts, false) {
		for _, h := range g.hosts {
			sub := h.Label()
			if in, ok := u.data.Network(h.Net); ok {
				sub = i18n.Dots(sub, i18n.F("via.short", i18n.Keep(in.Name)))
			}
			out = append(out, pickItem{h.ID, h.Title(), sub})
		}
	}
	return out
}

func (u *UI) pickGate(msg, net, self string, then func(id string)) {
	all := u.gateChoices(net, self)
	if len(all) == 0 {
		u.toastMsg(i18n.T("gw.nohosts"))
		return
	}
	u.pickOne(pickServers, icVia, i18n.T("gw.pick"), msg, "", all, func(id string) {
		if _, ok := u.data.Host(id); ok { // not deleted by a sync meanwhile
			then(id)
		}
	})
}

// addGate adds one that is tried if the others don't answer; part of Pro on phones.
func (u *UI) addGate(n store.Network) {
	if !u.proFeatures() {
		u.proFor(i18n.T("pro.whyvia"))
		return
	}
	u.pickGate(i18n.F("gw.pick.more", n.Name), n.ID, "", func(id string) {
		u.data.EditNetwork(n.ID, func(n *store.Network) {
			if len(n.Gates) < store.MaxGates && !slices.Contains(n.Gates, id) {
				n.Gates = append(n.Gates, id)
			}
		})
		u.save()
	})
}

// moveGate puts a gateway of the network net at another place.
func (u *UI) moveGate(net, id string, to int) {
	u.data.EditNetwork(net, func(n *store.Network) {
		if i := slices.Index(n.Gates, id); i >= 0 {
			shift(n.Gates, i, min(to, len(n.Gates)-1))
		}
	})
	u.save()
}

func (u *UI) gateMenu(n store.Network, i int) {
	id := n.Gates[i]
	h, _ := u.data.Host(id)
	m := &Menu{Title: i18n.Keep(h.Title()), Subtitle: i18n.Keep(h.Label())}
	m.Items = append(m.Items, MenuItem{Icon: icSwap, Label: i18n.T("gw.swap"), Action: func() {
		u.pickGate(i18n.F("gw.swap.msg", h.Title()), n.ID, "", func(with string) {
			u.data.EditNetwork(n.ID, func(n *store.Network) {
				if i := slices.Index(n.Gates, id); i >= 0 && !slices.Contains(n.Gates, with) {
					n.Gates[i] = with
				}
			})
			u.save()
		})
	}})
	if i > 0 {
		m.Items = append(m.Items, MenuItem{Icon: icUp, Label: i18n.T("gw.first"), Action: func() { u.moveGate(n.ID, id, 0) }})
	}
	if len(n.Gates) > 1 {
		m.Items = append(m.Items, MenuItem{Icon: icClose, Label: i18n.T("gw.remove"), Danger: true, Action: func() {
			u.data.EditNetwork(n.ID, func(n *store.Network) {
				if i := slices.Index(n.Gates, id); i >= 0 && len(n.Gates) > 1 {
					n.Gates = slices.Delete(n.Gates, i, i+1)
				}
			})
			u.save()
		}})
	}
	u.openModal(m)
}

func (s *gatewaysScreen) card(gtx C, u *UI, n store.Network) D {
	th, r, open := u.th, s.row(n.ID), u.data.NetworkOpen(n.ID)
	count := i18n.Plural("many.srv", len(u.inNet(n.ID)))
	head := func(gtx C) D {
		gtx.Constraints.Min.Y = gtx.Dp(40)
		return th.Row(gtx, layout.Middle,
			rigid(func(gtx C) D { return foldArrow(gtx, th, open) }),
			rigid(func(gtx C) D {
				gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(40), gtx.Dp(40)))
				return layout.Center.Layout(gtx, func(gtx C) D { return drawIcon(gtx, icVia, 22, th.P.Primary) })
			}),
			spacerW(8),
			flexed(1, func(gtx C) D {
				gtx.Constraints.Min.Y = 0
				return Fill(gtx, func(gtx C) D {
					return th.Col(gtx,
						rigid(func(gtx C) D { return th.Name(gtx, 15, n.Name, th.P.Text, true) }),
						rigid(func(gtx C) D { return th.Text(gtx, 12, count, th.P.TextSec, false) }),
						rigid(func(gtx C) D {
							names := u.gateNames(n)
							if open || names == "" {
								return D{}
							}
							return th.Name(gtx, 12, names, th.P.TextSec, false)
						}),
					)
				})
			}),
		)
	}
	return contextArea(gtx, &r.more.ctx, func(gtx C) D {
		return card(gtx, th, func(gtx C) D {
			return th.Inset(8, 4, 8, 8).Layout(gtx, func(gtx C) D {
				ch := []layout.FlexChild{rigid(func(gtx C) D {
					return th.Row(gtx, layout.Middle,
						flexed(1, func(gtx C) D { return pressable(gtx, th, &r.fold, 10, head) }),
						rigid(func(gtx C) D { return iconButton(gtx, th, &r.more.Clickable, icMore, th.P.TextSec) }),
					)
				})}
				if open {
					ch = append(ch, spacerH(8), rigid(func(gtx C) D {
						return th.Inset(0, 14, 0, 6).Layout(gtx, func(gtx C) D { return s.body(gtx, u, r, n) })
					}))
				}
				return th.Col(gtx, ch...)
			})
		})
	})
}

func (s *gatewaysScreen) body(gtx C, u *UI, r *gatewayRow, n store.Network) D {
	th := u.th
	ch := []layout.FlexChild{
		rigid(func(gtx C) D { return th.Text(gtx, 13, i18n.T("gw.order"), th.P.TextSec, false) }),
		spacerH(6),
		rigid(func(gtx C) D { return s.gates(gtx, u, r, n) }),
	}
	if len(n.Gates) < store.MaxGates {
		label := i18n.T("gw.another")
		if len(n.Gates) == 0 {
			label = i18n.T("gw.pick")
		}
		ch = append(ch, rigid(addRow(th, addBtn{&r.add, icAdd, label})))
	}
	hosts := u.inNet(n.ID)
	line := func(title string, sub string, end layout.Widget) layout.FlexChild {
		return rigid(func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				flexed(1, func(gtx C) D {
					return Fill(gtx, func(gtx C) D {
						return th.Col(gtx,
							rigid(func(gtx C) D { return th.Text(gtx, 15, title, th.P.Text, false) }),
							rigid(func(gtx C) D {
								if sub == "" {
									return D{}
								}
								return th.Text(gtx, 12, sub, th.P.TextSec, false)
							}),
						)
					})
				}),
				spacerW(10), rigid(end),
			)
		})
	}
	names := "" // as many as may fit
	for i, h := range hosts {
		if i == 12 {
			break
		}
		if i > 0 {
			names += i18n.T("gw.comma")
		}
		names += i18n.Keep(h.Title())
	}
	ch = append(ch, spacerH(6), rigid(func(gtx C) D { return divider(gtx, th) }), spacerH(10),
		line(i18n.T("gw.auto"), i18n.T("gw.auto.sub"), func(gtx C) D { return toggle(gtx, th, &r.auto) }),
		spacerH(10), rigid(func(gtx C) D { return divider(gtx, th) }), spacerH(8),
		line(i18n.F("gw.servers", len(hosts)), names, func(gtx C) D {
			return smallButton(gtx, th, &r.choose, icSelectAll, i18n.T("gw.choose"), th.P.Primary)
		}),
		spacerH(4),
	)
	return th.Col(gtx, ch...)
}

// gates are the gateways of n, which the mouse can put in another order.
func (s *gatewaysScreen) gates(gtx C, u *UI, r *gatewayRow, n store.Network) D {
	var hosts []store.Host
	for _, id := range n.Gates {
		if h, ok := u.data.Host(id); ok {
			hosts = append(hosts, h)
		}
	}
	if len(hosts) == 0 {
		return u.th.Wrap(gtx, 14, i18n.T("via.nogate"), u.th.P.Danger)
	}
	gtx.Constraints.Min.Y = 0
	gap, h := gtx.Dp(6), 1 // h: of all rows
	for i, g := range hosts {
		m := op.Record(gtx.Ops)
		h = max(h, s.gate(gtx, u, r, n.ID, i, g).Size.Y)
		m.Stop()
	}
	h += gap
	size := image.Pt(gtx.Constraints.Max.X, h*len(hosts))
	r.drag.events(gtx, u)
	at, y := placeRow(gtx, &r.drag, hosts, func(h store.Host) string { return h.ID }, h, func(id string, to int) { u.moveGate(n.ID, id, to) })
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &r.drag.tag)
	draw := func(i, y int) {
		defer op.Offset(image.Pt(0, y)).Push(gtx.Ops).Pop()
		s.gate(gtx, u, r, n.ID, i, hosts[i])
	}
	for i := range hosts {
		if i != at {
			draw(i, i*h)
		}
	}
	if at >= 0 {
		draw(at, y)
	}
	return D{Size: size}
}

func (s *gatewaysScreen) gate(gtx C, u *UI, r *gatewayRow, net string, i int, h store.Host) D {
	th := u.th
	more := r.gates[h.ID]
	if more == nil {
		more = new(moreBtn)
		r.gates[h.ID] = more
	}
	st, col, bold := i18n.T("gw.idle"), th.P.TextMuted, false
	if g := u.gates[h.ID]; g != nil {
		switch g.gate.State() {
		case sshx.GateUsed:
			st, col, bold = i18n.T("gw.used"), th.P.Success, true
		case sshx.GateGone:
			st, col, bold = i18n.T("gw.down"), th.P.Danger, true
		}
	}
	if h.Net != "" && !u.data.CanPut("", net, "") { // two devices may have made this
		st, col, bold = i18n.T("gw.chain"), th.P.Danger, true
	} else if in, ok := u.data.Network(h.Net); ok {
		st = i18n.Dots(st, i18n.F("via.short", i18n.Keep(in.Name)))
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return contextArea(gtx, &more.ctx, func(gtx C) D {
		return box(gtx, 12, th.P.Surface, th.P.Border, func(gtx C) D {
			return th.Inset(6, 4, 6, 10).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D {
						gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(28), gtx.Dp(28)))
						return box(gtx, 14, th.P.PrimarySoft, color.NRGBA{}, func(gtx C) D {
							return layout.Center.Layout(gtx, func(gtx C) D {
								gtx.Constraints.Min = image.Point{}
								return th.Text(gtx, 14, itoa(i+1), th.P.Primary, true)
							})
						})
					}),
					spacerW(10),
					flexed(1, func(gtx C) D {
						gtx.Constraints.Min.Y = 0
						return Fill(gtx, func(gtx C) D {
							return th.Col(gtx,
								rigid(func(gtx C) D { return th.Name(gtx, 15, h.Title(), th.P.Text, false) }),
								rigid(func(gtx C) D { return th.Name(gtx, 12, h.Label(), th.P.TextSec, false) }),
								rigid(func(gtx C) D { return th.Text(gtx, 12, st, col, bold) }),
							)
						})
					}),
					rigid(func(gtx C) D { return iconButton(gtx, th, &more.Clickable, icMore, th.P.TextSec) }),
				)
			})
		})
	})
}
