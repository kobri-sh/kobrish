package ui

import (
	"cmp"
	"context"
	"errors"
	"image"
	"image/color"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"gioui.org/layout"
	"gioui.org/widget"
	"golang.org/x/crypto/ssh"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// Connecting through another saved server, a gateway: for networks where only some
// servers can be reached from outside (store.Network, sshx.Route). Several gateways
// are alternatives, and one may be behind another (store.MaxHops). Servers behind the same one share
// a connection to it, which has no tab and doesn't count as a connected server.
// The page is in gateways.go. On phones one server behind one gateway is free
// (decided 2026-12-30).

// viaGate is a server that others are reached through, as it was last set up.
type viaGate struct {
	key    store.Key
	signer ssh.Signer
	gate   *sshx.Gate

	mu      sync.Mutex // the rest is read while connecting
	host    store.Host
	cfg     sshx.Config
	err     error  // why it can't be used
	typedPw string // asked for; in memory only
}

func atGate(err error) bool {
	var gate *sshx.GateError
	return errors.As(err, &gate)
}

// throughNet has cfg, for h, go through a gateway of the network h.Net.
func (u *UI) throughNet(cfg *sshx.Config, h store.Host, cache *dialCache) error {
	n, ok := u.data.Network(h.Net)
	if !ok {
		return plainErr(i18n.T("via.gone"))
	}
	var hosts []store.Host
	chain := ""
	for _, id := range n.Gates {
		switch g, ok := u.data.Host(id); {
		case !ok || id == h.ID:
		case g.Net != "" && cache.hops+1 >= store.MaxHops: // two devices may have made this
			chain = g.Title()
		default:
			hosts = append(hosts, g)
		}
	}
	if len(hosts) == 0 {
		if chain != "" {
			return plainErr(i18n.F("via.chain", chain))
		}
		if !n.Auto { // else it may still be reached directly, as the user chose
			return sshx.ErrNoGate
		}
	}
	r := &sshx.Route{ID: n.ID, Direct: n.Auto}
	cache.hops++ // a gateway may be behind another
	for _, g := range hosts {
		r.Gates = append(r.Gates, u.viaGate(g, len(hosts) > 1, cache))
	}
	cache.hops--
	// The same as before: it knows what answered a moment ago.
	if old := u.routes[n.ID]; old != nil && old.Direct == r.Direct && slices.Equal(old.Gates, r.Gates) {
		r = old
	}
	if u.routes == nil {
		u.routes = map[string]*sshx.Route{}
	}
	u.routes[n.ID] = r
	cfg.Via = r
	return nil
}

// viaGate is the gateway via; others says that there are more to try after it.
func (u *UI) viaGate(via store.Host, others bool, cache *dialCache) *sshx.Gate {
	key, _ := u.data.Key(via.KeyID)
	g := u.gates[via.ID]
	if g == nil || !sameLogin(g.host, via) || g.host.Title() != via.Title() || g.key.PrivatePEM != key.PrivatePEM {
		g = &viaGate{key: key}
		at := sshx.Config{Addr: via.Addr, Port: via.Port}
		addr := ""
		if via.Net == "" {
			addr = at.HostPort()
		}
		g.gate = &sshx.Gate{Name: via.Title(), Addr: addr, Open: g.opener(u), Changed: func() { u.post(func() {}) }}
		if s := u.liveSession(via.ID); s != nil && sameLogin(s.Host, via) {
			g.typedPw = s.typedPw
		}
	} else if g.signer != nil { // unlocking a key takes time
		if cache.signers == nil {
			cache.signers = map[string]ssh.Signer{}
		}
		cache.signers[key.ID] = g.signer
	}
	c, err := u.hostConfigFor(context.Background(), via, cache)
	if others {
		c.Timeout = 8 * time.Second
	}
	g.signer = c.Signer
	g.mu.Lock()
	g.host, g.cfg, g.err = via, c, err
	g.mu.Unlock()
	if u.gates == nil {
		u.gates = map[string]*viaGate{}
	}
	u.gates[via.ID] = g
	return g.gate
}

// opener connects to the server itself, off the UI goroutine.
func (g *viaGate) opener(u *UI) func(ctx context.Context, quiet bool) (*sshx.Conn, error) {
	return func(ctx context.Context, quiet bool) (*sshx.Conn, error) {
		g.mu.Lock()
		host, cfg, typed, err := g.host, g.cfg, g.typedPw, g.err
		g.mu.Unlock()
		if err != nil {
			return nil, err
		}
		cfg.ConfirmHostKey = u.confirmKey(ctx)
		if cfg.Signer != nil || cfg.UseAgent {
			return sshx.Dial(ctx, cfg)
		}
		cfg.Password = cmp.Or(typed, cfg.Password)
		var got passwordAnswer
		if cfg.Password == "" || !quiet {
			cfg.AskPassword = func(again bool) (string, bool) {
				reply := make(chan passwordAnswer, 1)
				u.post(func() { u.askConn(ctx, func() { u.showLoginDialog(host, again, reply) }) })
				select {
				case got = <-reply:
					return got.pw, got.ok
				case <-ctx.Done():
					return "", false
				}
			}
		}
		c, err := sshx.Dial(ctx, cfg)
		if err != nil && got.ok && !refused(err) && !errors.Is(err, sshx.ErrNoPassword) && ctx.Err() == nil {
			cfg.Password, cfg.AskPassword = got.pw, nil // the server had hung up before the answer was there
			c, err = sshx.Dial(ctx, cfg)
		}
		switch {
		case err != nil && refused(err):
			typed = ""
		case err == nil && got.ok:
			typed = got.pw
		}
		g.mu.Lock()
		g.typedPw = typed
		g.mu.Unlock()
		if err == nil && got.ok && got.save {
			u.post(func() {
				if h, ok := u.data.Host(host.ID); ok && sameLogin(h, host) {
					edited := h
					edited.Password = got.pw
					u.data.EditHost(h, edited)
					u.save()
				}
			})
		}
		return c, err
	}
}

// dropGates forgets the gateways, with passwords typed for them, that no open
// server is behind any more. Their connections close by themselves.
func (u *UI) dropGates() {
	nets, used := map[string]bool{}, map[string]bool{}
	for _, s := range u.sessions {
		nets[s.Host.Net] = true
	}
	for range store.MaxHops {
		for id := range maps.Clone(nets) {
			n, _ := u.data.Network(id)
			for _, g := range n.Gates {
				used[g] = true
				if h, ok := u.data.Host(g); ok {
					nets[h.Net] = true // that of a gateway behind another
				}
			}
		}
	}
	maps.DeleteFunc(u.gates, func(id string, _ *viaGate) bool { return !used[id] })
	maps.DeleteFunc(u.routes, func(id string, _ *sshx.Route) bool { return !nets[id] })
}

// inNet lists the servers in the network id.
func (u *UI) inNet(id string) (out []store.Host) {
	for _, h := range u.data.Hosts {
		if id != "" && h.Net == id {
			out = append(out, h)
		}
	}
	return out
}

// behind counts the servers in networks that have the server id as a gateway.
func (u *UI) behind(id string) (n int) {
	for _, x := range u.data.Networks {
		if slices.Contains(x.Gates, id) {
			n += len(u.inNet(x.ID))
		}
	}
	return n
}

// cutOff counts the servers that would have no gateway left without those gone
// reports, but for these themselves.
func (u *UI) cutOff(gone func(id string) bool) (n int) {
	for _, x := range u.data.Networks {
		if len(x.Gates) == 0 || slices.ContainsFunc(x.Gates, func(id string) bool { return !gone(id) }) {
			continue
		}
		for _, h := range u.inNet(x.ID) {
			if !gone(h.ID) {
				n++
			}
		}
	}
	return n
}

// setNet puts servers in the network net, or takes them out ("" = directly). Open
// ones stay connected as they are until their next connection; an attempt under
// way starts again.
func (u *UI) setNet(net string, ids ...string) {
	for _, id := range ids {
		h, ok := u.data.Host(id)
		if !ok || h.Net == net {
			continue
		}
		edited := h
		edited.Net = net
		u.data.EditHost(h, edited)
		for _, s := range u.sessions {
			if s.Host.ID != id {
				continue
			}
			s.Host.Net = net
			if s.State == sConnecting {
				s.cancel()
				s.State = sClosed
				s.reconnect()
			}
		}
	}
	u.save()
}

// roomVia reports whether the server id may be in a network, or offers Pro.
// Servers that sync brought stay as they are.
func (u *UI) roomVia(id string) bool {
	if u.proFeatures() || !slices.ContainsFunc(u.data.Hosts, func(h store.Host) bool { return h.Net != "" && h.ID != id }) {
		return true
	}
	u.proFor(i18n.T("pro.whyvia"))
	return false
}

// viaLabel says how h, which is in a network, is connected now; "" if it isn't.
func (u *UI) viaLabel(h store.Host) string {
	s := u.liveSession(h.ID)
	if s == nil || !s.connected() || s.Conn == nil {
		return ""
	}
	if g := s.Conn.Gate(); g != nil {
		return i18n.F("via.short", i18n.Keep(g.Name))
	}
	if h.Net == "" {
		return ""
	}
	return i18n.T("via.short.direct")
}

// gateNames are the gateways of n in one line.
func (u *UI) gateNames(n store.Network) string {
	var names []string
	for _, id := range n.Gates {
		if h, ok := u.data.Host(id); ok {
			names = append(names, h.Title())
		}
	}
	return strings.Join(names, " › ")
}

// keyHost is the name a key is kept under (sshx.Config.KnownAs) for the user: with
// the network's name instead of its ID.
func (u *UI) keyHost(name string) string {
	hp, id := store.SplitNetHost(name)
	if n, ok := u.data.Network(id); ok {
		return i18n.Keep(hp) + " (" + i18n.Keep(n.Name) + ")"
	}
	return i18n.Keep(hp)
}

// viaRow is the choice in the form of the server self.
func (u *UI) viaRow(gtx C, click *widget.Clickable, id, self string) D {
	th := u.th
	name, sub, col := i18n.T("via.direct"), i18n.T("via.hint"), th.P.TextSec
	if n, ok := u.data.Network(id); ok {
		name, sub = n.Name, i18n.Keep(u.gateNames(n))
		if len(n.Gates) == 0 {
			sub, col = i18n.T("via.nogate"), th.P.Danger
		}
	} else if id != "" {
		name, sub, col = i18n.T("via.gone.short"), i18n.T("via.gone"), th.P.Danger
	} else if n := u.behind(self); n > 0 {
		sub = i18n.Plural("via.isgate", n)
	}
	return u.chooserRow(gtx, click, icVia, i18n.T("via.title"), name, sub, col)
}

// hostVia chooses how the saved server id is reached, without its form.
func (u *UI) hostVia(id string) {
	h, ok := u.data.Host(id)
	if !ok {
		return
	}
	u.pickNet(i18n.Keep(h.Title()), h.Net, id, func(net string) { u.pickedHostVia(id, net) })
}

func (u *UI) pickedHostVia(id, net string) {
	h, ok := u.data.Host(id)
	if !ok || net == h.Net {
		return
	}
	u.setNet(net, id)
	if n, ok := u.data.Network(net); ok {
		u.toastMsg(i18n.F("via.set.host", h.Title(), n.Name))
	} else {
		u.toastMsg(i18n.F("via.unset.host", h.Title()))
	}
}

// categoryVia chooses how all servers of a category are reached, but for those
// that are gateways themselves.
func (u *UI) categoryVia(c store.Category) {
	hosts := u.viaMembers(c)
	if len(hosts) == 0 {
		u.toastMsg(i18n.T("via.allgates"))
		return
	}
	cur := hosts[0].Net
	if slices.ContainsFunc(hosts, func(h store.Host) bool { return h.Net != cur }) {
		cur = mixedCategories
	}
	u.pickNet(i18n.F("via.cat", u.categoryLabel(c.ID), len(hosts)), cur, "", func(id string) { u.pickedVia(c, id) })
}

func (u *UI) pickedVia(c store.Category, id string) {
	u.setNet(id, idsOf(u.viaMembers(c))...)
	if n, ok := u.data.Network(id); ok {
		u.toastMsg(i18n.F("via.set", n.Name))
	} else {
		u.toastMsg(i18n.T("via.unset"))
	}
}

// viaMembers lists the servers of c that aren't gateways.
func (u *UI) viaMembers(c store.Category) (hosts []store.Host) {
	for _, h := range u.data.Hosts {
		if h.Category == c.ID && !u.data.IsGate(h.ID) {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

// pickNet chooses the network of the server self ("" = a new one, or several);
// cur is the present one. Those that would lead in a circle, or make the way too
// long, aren't there (store.CanPut).
func (u *UI) pickNet(msg, cur, self string, then func(id string)) {
	items := []pickItem{{"", i18n.T("via.direct"), i18n.T("via.direct.sub")}, {newItem, i18n.T("gw.add"), ""}}
	for _, n := range u.data.SortedNetworks() {
		if n.ID == cur || self == "" || u.data.CanPut(self, n.ID, "") {
			items = append(items, pickItem{n.ID, n.Name, u.gateNames(n)})
		}
	}
	u.pickOne(pickNetworks, icVia, i18n.T("via.title"), msg, cur, items, func(id string) {
		switch {
		case id != "" && id != cur && !u.roomVia(self):
		case id == newItem:
			u.newNetwork(self, then)
		default:
			then(id)
		}
	})
}

// newItem stands for one that is still to be made: a button beside Cancel.
const newItem = "\x00new"

// fewPicks is how many choices a dialog shows at once; more fold and get a search.
const fewPicks = 6

// pickItem is a choice of pickOne; one without an ID stands for none of the rest.
type pickItem struct{ id, name, sub string }

// above says that it stands above the list, where it is found however long that is.
func (it pickItem) above() bool { return it.id == "" || it.id == store.NoCategory }

// pickKind is what is chosen from. A long list of it folds; fold is the name under
// which that is kept in Settings.SwitchFolds, for all pickers of the kind.
type pickKind struct{ fold, title, hint string }

var (
	pickServers    = pickKind{"@pick.servers", "home.servers", "via.search"}
	pickNetworks   = pickKind{"@pick.networks", "pick.networks", "via.search.net"}
	pickCategories = pickKind{"@pick.categories", "pick.categories", "cat.search"}
	pickFolders    = pickKind{"@pick.folders", "fold.title", "fold.search"}
	pickKeys       = pickKind{"@pick.keys", "pick.keys", "keys.search"}
)

// pickOne has one of all chosen. If they are many they are behind an arrow, below
// the current one, with a search that finds them there too.
func (u *UI) pickOne(kind pickKind, icon Icon, title, msg, cur string, all []pickItem, then func(id string)) *Dialog {
	const head = "\x00head"
	add := ""
	if i := slices.IndexFunc(all, func(it pickItem) bool { return it.id == newItem }); i >= 0 {
		add = all[i].name
		all = slices.Delete(slices.Clone(all), i, i+1)
	}
	many := len(all) > fewPicks
	folded := func() bool { return many && store.FoldedIn(u.data.Settings.SwitchFolds, kind.fold) }
	var top, rest []pickItem
	now := -1
	for _, it := range all {
		if it.above() {
			top = append(top, it)
			continue
		}
		if it.id == cur {
			now = len(rest)
		}
		rest = append(rest, it)
	}
	build := func() []pickItem {
		if !many {
			return all
		}
		rows := slices.Clone(top)
		if folded() && now >= 0 {
			rows = append(rows, rest[now])
		}
		rows = append(rows, pickItem{id: head})
		if !folded() {
			rows = append(rows, rest...)
		}
		return rows
	}
	rows := build()
	clicks := map[string]*widget.Clickable{}
	list := widget.List{List: layout.List{Axis: layout.Vertical}}
	list.Position.BeforeEnd = true
	if i := slices.IndexFunc(rows, func(it pickItem) bool { return it.id == cur }); i > 3 {
		list.Position.First = i // in view
	}
	d := &Dialog{Title: title, Message: msg, Icon: icon, NoEnter: true,
		Buttons: []DialogBtn{{Label: i18n.T("action.cancel"), Kind: btnText, Action: func(*Dialog) bool {
			u.closeModal() // so that OnDismiss is called
			return true
		}}}}
	pick := func(id string) {
		if u.modal == d {
			u.closeModal()
		}
		then(id)
	}
	if add != "" {
		d.Buttons = append(d.Buttons, DialogBtn{Icon: icAdd, Label: add, Kind: btnTonal, Action: func(*Dialog) bool {
			pick(newItem)
			return true
		}})
	}
	if many {
		d.First = newField("", true)
		d.First.Hint = i18n.T(kind.hint)
	}
	d.Rows = &list
	was := ""
	d.Body = func(gtx C) D {
		th := u.th
		enter, query := false, ""
		if d.First != nil {
			for {
				ev, ok := d.First.Editor.Update(gtx)
				if !ok {
					break
				}
				if _, ok := ev.(widget.SubmitEvent); ok {
					enter = true
				}
			}
			query = d.First.Text()
		}
		if c := clicks[head]; c != nil && c.Clicked(gtx) {
			st := &u.data.Settings
			st.SwitchFolds = u.data.FoldIn(st.SwitchFolds, !folded(), kind.fold)
			u.save()
			rows, list.Position = build(), layout.Position{}
		}
		if query != was {
			was, list.Position = query, layout.Position{}
			if query == "" {
				rows = build()
			} else {
				rows = nil
				for _, it := range all {
					if it.id != "" && (containsFold(it.name, query) || containsFold(it.sub, query)) {
						rows = append(rows, it)
					}
				}
			}
		}
		if enter && query != "" && len(rows) > 0 {
			pick(rows[0].id)
		}
		// Only the rows on screen are drawn. The height doesn't follow the search.
		rowH := gtx.Dp(68)
		listH := min(rowH*len(all), max(rowH*2, u.size.Y-gtx.Dp(320)), gtx.Dp(420))
		return th.Col(gtx,
			rigid(func(gtx C) D {
				if d.First == nil {
					return D{}
				}
				return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx C) D { return d.First.Layout(gtx, th) })
			}),
			rigid(func(gtx C) D {
				gtx.Constraints.Max.Y = min(listH, gtx.Constraints.Max.Y)
				gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
				if query == "" && folded() {
					gtx.Constraints.Min.Y = 0
				}
				if len(rows) == 0 {
					return th.Text(gtx, 14, i18n.T("via.nomatch"), th.P.TextMuted, false)
				}
				return th.List(gtx, &list, len(rows), func(gtx C, i int) D {
					it := rows[i]
					c := clicks[it.id]
					if c == nil {
						c = new(widget.Clickable)
						clicks[it.id] = c
					}
					gtx.Constraints.Min.Y = 0
					if it.id == head {
						return pickHead(gtx, th, c, i18n.T(kind.title), len(rest), !folded())
					}
					if c.Clicked(gtx) {
						pick(it.id)
					}
					return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx C) D { return optionRow(gtx, th, c, it.name, it.sub, it.id == cur) })
				})
			}),
		)
	}
	u.openModal(d)
	return d
}

// pickHead is the row that shows and hides the list, like the header of a category.
func pickHead(gtx C, th *Theme, click *widget.Clickable, title string, n int, open bool) D {
	return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx C) D {
		return pressable(gtx, th, click, 10, func(gtx C) D {
			gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, gtx.Dp(44))
			return th.Row(gtx, layout.Middle,
				rigid(func(gtx C) D { return foldArrow(gtx, th, open) }),
				spacerW(4),
				flexed(1, func(gtx C) D {
					gtx.Constraints.Min.Y = 0
					return Fill(gtx, func(gtx C) D { return th.Text(gtx, 15, title, th.P.Text, true) })
				}),
				spacerW(8),
				rigid(func(gtx C) D { return th.Text(gtx, 13, itoa(n), th.P.TextSec, false) }),
				spacerW(12),
			)
		})
	})
}

// chooserRow is what is chosen of a long list, in a form; a click opens the list.
func (u *UI) chooserRow(gtx C, click *widget.Clickable, icon Icon, title, name, sub string, col color.NRGBA) D {
	th := u.th
	return th.Col(gtx,
		rigid(func(gtx C) D {
			return th.Inset(0, 2, 6, 2).Layout(gtx, func(gtx C) D { return th.Text(gtx, 13, title, th.P.TextSec, false) })
		}),
		rigid(func(gtx C) D {
			return pressable(gtx, th, click, 12, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return box(gtx, 12, th.P.Surface, th.P.Border, func(gtx C) D {
					return th.Inset(10, 12, 10, 14).Layout(gtx, func(gtx C) D {
						return th.Row(gtx, layout.Middle,
							rigid(func(gtx C) D { return drawIcon(gtx, icon, 20, th.P.TextSec) }),
							spacerW(12),
							flexed(1, func(gtx C) D {
								return Fill(gtx, func(gtx C) D {
									return th.Col(gtx,
										rigid(func(gtx C) D { return th.Text(gtx, 15, name, th.P.Text, false) }),
										rigid(func(gtx C) D { return th.Wrap(gtx, 12, sub, col) }),
									)
								})
							}),
							spacerW(8),
							rigid(func(gtx C) D { return drawIcon(gtx, icExpand, 22, th.P.TextSec) }),
						)
					})
				})
			})
		}),
	)
}
