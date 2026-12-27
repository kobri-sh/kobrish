package ui

import (
	"image"
	"image/color"
	"path"
	"slices"
	"time"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/store"
	"github.com/kobri-sh/kobrish/pkg/version"
)

type storeHost = store.Host

var timeZero time.Time

func versionString() string { return version.Short() }

// privacyURL is the privacy policy on the website, in the app's language.
func privacyURL() string {
	if i18n.Lang() == "ar" {
		return version.Site + "ar/privacy-policy.html"
	}
	return version.Site + "privacy-policy.html"
}

// aboutVersion is the version as Settings > About spells it out.
func aboutVersion() string {
	if version.Beta() {
		return i18n.F("set.version.beta", i18n.Keep(version.Short()))
	}
	return i18n.F("set.version", version.Version, version.Build)
}

func (u *UI) layoutPage(gtx C, p Page) D {
	if u.hostSel.page != p || !u.hostsSelectable() { // a selection ends with its page
		u.hostSel.clear()
		u.hostSel.page = p
	}
	switch p {
	case PageFiles:
		return u.files.Layout(gtx, u)
	case PageTerminal:
		return u.termScr.Layout(gtx, u)
	case PageKeys:
		return u.keysScr.Layout(gtx, u)
	case PageTunnels:
		return u.tunScr.Layout(gtx, u)
	case PageFavorites:
		return u.favScr.Layout(gtx, u)
	case PageTransfers:
		return u.xferScr.Layout(gtx, u)
	case PageSettings:
		return u.setScr.Layout(gtx, u)
	case PageHostEdit:
		return u.hostEdit.Layout(gtx, u)
	case PageEditor:
		return u.editorScr.Layout(gtx, u)
	case PageServices:
		return u.svcScr.Layout(gtx, u)
	case PageService:
		return u.svcScr.layoutOne(gtx, u)
	}
	return u.home.Layout(gtx, u)
}

// --- app bar -----------------------------------------------------------------------

type barAction struct {
	click *widget.Clickable
	icon  Icon
}

type appBarState struct {
	lead widget.Clickable
}

// appBar draws the top bar. lead is the menu (root pages) or back button.
func (u *UI) appBar(gtx C, st *appBarState, back bool, title, subtitle string, actions ...barAction) D {
	th := u.th
	if st.lead.Clicked(gtx) {
		if back {
			u.goBack()
		} else {
			u.drawerMenu()
		}
	}
	showLead := back || u.class == compact
	return th.Inset(8, 6, 4, 6).Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.Y = gtx.Dp(56)
		children := []layout.FlexChild{
			rigid(func(gtx C) D {
				if !showLead {
					return layout.Spacer{Width: 10}.Layout(gtx)
				}
				ic := Icon(icMenu)
				if back {
					ic = icBack
				}
				return th.Mirror(gtx, func(gtx C) D { return iconButton(gtx, th, &st.lead, ic, th.P.Text) })
			}),
			spacerW(6),
			flexed(1, func(gtx C) D {
				// Start() centers the title block vertically in the bar.
				return th.Start().Layout(gtx, func(gtx C) D {
					gtx.Constraints.Min.Y = 0
					return th.Col(gtx,
						rigid(func(gtx C) D {
							size := unit.Sp(23)
							if subtitle != "" {
								size = 19
							}
							return th.Text(gtx, size, title, th.P.Text, true)
						}),
						rigid(func(gtx C) D {
							if subtitle == "" {
								return D{}
							}
							return th.Text(gtx, 13, subtitle, th.P.TextSec, false)
						}),
					)
				})
			}),
		}
		for _, a := range actions {
			a := a
			children = append(children, rigid(func(gtx C) D { return iconButton(gtx, th, a.click, a.icon, th.P.Text) }))
		}
		return th.Row(gtx, layout.Middle, children...)
	})
}

// drawerMenu exposes secondary destinations on phones.
func (u *UI) drawerMenu() {
	m := &Menu{Title: i18n.T("app.name"), Subtitle: versionString(), Lead: drawIconW(icTerminal, 30)}
	m.Items = []MenuItem{
		{Icon: icKey, Label: i18n.T("nav.keys"), Action: func() { u.navigate(PageKeys) }},
		{Icon: icSwap, Label: i18n.T("nav.tunnels"), Action: func() { u.navigate(PageTunnels) }},
		{Icon: icStar, Label: i18n.T("nav.favorites"), Action: func() { u.navigate(PageFavorites) }},
		{Icon: icHistory, Label: i18n.T("nav.transfers"), Action: func() { u.navigate(PageTransfers) }},
		{Icon: icTerminal, Label: i18n.T("nav.terminals"), Action: u.openTerminalPage},
		{Icon: icLock, Label: i18n.T("action.lock"), Action: u.lock},
	}
	u.openModal(m)
}

type iconW struct {
	ic   Icon
	size unit.Dp
}

func (w iconW) Layout(gtx C, c color.NRGBA) D { return drawIcon(gtx, w.ic, w.size, c) }

func drawIconW(ic Icon, size unit.Dp) Icon { return iconW{ic, size} }

// --- home ------------------------------------------------------------------------------

type homeScreen struct {
	bar       appBarState
	tabs      [2]widget.Clickable
	tab       int
	tiles     [4]widget.Clickable
	searchBtn widget.Clickable
	setBtn    widget.Clickable
	fab       widget.Clickable
	viewAll   widget.Clickable
	addBtn    widget.Clickable
	list      widget.List
	search    *Field
	searching bool
	hosts     map[string]*hostRowW
	cats      catState
	xfers     widgetClicks
}

type hostRowW struct {
	click, more, term widget.Clickable
	ctx               bool // for right-clicks
	held              bool // pressed long enough to select; its release is no click
}

func (h *homeScreen) hostRow(id string) *hostRowW {
	if h.hosts == nil {
		h.hosts = map[string]*hostRowW{}
	}
	r, ok := h.hosts[id]
	if !ok {
		r = &hostRowW{}
		h.hosts[id] = r
	}
	return r
}

func (h *homeScreen) Layout(gtx C, u *UI) D {
	th := u.th
	for i := range h.tabs {
		if h.tabs[i].Clicked(gtx) {
			h.tab = i
		}
	}
	if h.searchBtn.Clicked(gtx) {
		h.searching = !h.searching
		if h.search == nil {
			h.search = newField("", true)
		}
		h.search.Hint = i18n.T("home.searchhosts")
		if h.searching {
			h.tab = 1
		} else {
			h.search.Editor.SetText("")
		}
	}
	if h.setBtn.Clicked(gtx) {
		u.navigateRoot(PageSettings)
	}
	if h.fab.Clicked(gtx) || h.addBtn.Clicked(gtx) {
		u.startNewHost()
	}
	if h.viewAll.Clicked(gtx) {
		u.navigate(PageTransfers)
	}
	for i, act := range []func(){u.openTerminalPage, func() { u.navigate(PageKeys) }, func() { u.navigate(PageTunnels) }, func() { u.navigate(PageFavorites) }} {
		if h.tiles[i].Clicked(gtx) {
			act()
		}
	}

	u.hostSelClicks(gtx, u.chosenHosts())
	items := h.items(u)
	chosen := u.chosenHosts()
	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				rigid(func(gtx C) D {
					if u.class == expanded {
						return D{}
					}
					if len(chosen) > 0 {
						return u.hostSelTop(gtx, chosen)
					}
					return u.appBar(gtx, &h.bar, false, i18n.T("app.name"), "",
						barAction{&h.searchBtn, icSearch}, barAction{&h.setBtn, icSettings})
				}),
				flexed(1, func(gtx C) D {
					h.list.Axis = layout.Vertical
					return th.List(gtx, &h.list, len(items), func(gtx C, i int) D {
						return layout.Center.Layout(gtx, func(gtx C) D {
							gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(920))
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return th.Inset(0, 16, 0, 16).Layout(gtx, items[i])
						})
					})
				}),
				rigid(func(gtx C) D { return u.hostSelBottom(gtx, chosen) }),
			)
		}),
		layout.Stacked(func(gtx C) D { return D{Size: gtx.Constraints.Max} }),
		layout.Expanded(func(gtx C) D {
			if len(chosen) > 0 {
				return D{}
			}
			return th.Corner().Layout(gtx, func(gtx C) D {
				return layout.UniformInset(20).Layout(gtx, func(gtx C) D { return fab(gtx, th, &h.fab, icAdd) })
			})
		}),
	)
}

func (h *homeScreen) items(u *UI) []layout.Widget {
	th := u.th
	var out []layout.Widget
	if h.searching && h.search != nil {
		out = append(out, func(gtx C) D {
			return layout.Inset{Top: 4, Bottom: 8}.Layout(gtx, func(gtx C) D { return h.search.Layout(gtx, th) })
		})
	}
	out = append(out, func(gtx C) D {
		return layout.Inset{Top: 6, Bottom: 14}.Layout(gtx, func(gtx C) D {
			return segmented(gtx, th, h.tabs[:], []string{i18n.T("home.recent"), i18n.T("home.servers")}, h.tab)
		})
	})
	if h.tab == 1 {
		return append(out, h.serverItems(u)...)
	}
	// Quick tiles.
	out = append(out, func(gtx C) D {
		labels := []string{i18n.T("tile.terminal"), i18n.T("tile.keys"), i18n.T("tile.tunnel"), i18n.T("tile.favorites")}
		ics := []Icon{icTerminalRaw, icKey, icSwap, icStarBorder}
		cols := [][3]color.NRGBA{th.P.TileTerm, th.P.TileKeys, th.P.TileTunnel, th.P.TileFav}
		children := make([]layout.FlexChild, 0, 7)
		for i := range labels {
			i := i
			if i > 0 {
				children = append(children, spacerW(10))
			}
			children = append(children, flexed(1, func(gtx C) D { return tile(gtx, th, &h.tiles[i], ics[i], labels[i], cols[i]) }))
		}
		return th.Row(gtx, layout.Start, children...)
	})
	if len(u.data.Hosts) == 0 && len(u.sessions) == 0 {
		// First run: point at the one thing to do instead of empty sections.
		out = append(out, func(gtx C) D {
			return layout.Inset{Top: 14}.Layout(gtx, func(gtx C) D {
				return card(gtx, th, func(gtx C) D {
					return layout.UniformInset(16).Layout(gtx, func(gtx C) D {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return emptyState(gtx, th, icServer, i18n.T("hosts.empty"), i18n.T("hosts.emptyhint"), &h.addBtn, i18n.T("hosts.add"))
					})
				})
			})
		})
		return out
	}
	// Active sessions.
	out = append(out, func(gtx C) D {
		return sectionHeader(gtx, th, i18n.F("home.active", len(u.sessions)), "", nil)
	})
	if len(u.sessions) == 0 {
		out = append(out, func(gtx C) D {
			return card(gtx, th, func(gtx C) D {
				return layout.UniformInset(16).Layout(gtx, func(gtx C) D {
					return Fill(gtx, func(gtx C) D { return th.Wrap(gtx, 14, i18n.T("home.nosessions"), th.P.TextSec) })
				})
			})
		})
	}
	inSession := map[string]bool{}
	for _, s := range u.sessions {
		s := s
		inSession[s.Host.ID] = true
		out = append(out, func(gtx C) D {
			return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx C) D { return u.sessionCard(gtx, s) })
		})
	}
	// Recent servers not already open, as one-tap connects.
	var recent []storeHost
	for _, host := range u.data.RecentHosts() {
		if !inSession[host.ID] && len(recent) < 4 {
			recent = append(recent, host)
		}
	}
	if len(recent) > 0 {
		out = append(out, func(gtx C) D { return sectionHeader(gtx, th, i18n.T("home.recent"), "", nil) })
	}
	for _, host := range recent {
		host := host
		out = append(out, func(gtx C) D {
			return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx C) D { return u.hostCard(gtx, h.hostRow(host.ID), host) })
		})
	}
	// Recent transfers.
	out = append(out, func(gtx C) D {
		return sectionHeader(gtx, th, i18n.T("home.transfers"), i18n.T("home.viewall"), &h.viewAll)
	})
	recs := u.data.Transfers
	if len(recs) > 6 {
		recs = recs[:6]
	}
	if len(recs) == 0 {
		out = append(out, func(gtx C) D {
			return th.Inset(4, 4, 8, 0).Layout(gtx, func(gtx C) D {
				return Fill(gtx, func(gtx C) D { return th.Wrap(gtx, 14, i18n.T("home.notransfers"), th.P.TextMuted) })
			})
		})
	}
	for i, r := range recs {
		i, r := i, r
		out = append(out, func(gtx C) D { return u.transferRecordRow(gtx, h.xfers.at(i), r) })
	}
	out = append(out, func(gtx C) D { return layout.Spacer{Height: 96}.Layout(gtx) })
	return out
}

// servers are the saved servers that match the search, in the order they are
// shown: by category, favorites first, then alphabetical.
func (h *homeScreen) servers(u *UI) []store.Host {
	groups, _ := h.groups(u)
	var out []store.Host
	for _, g := range groups {
		out = append(out, g.hosts...)
	}
	return out
}

// groups are the servers by category; searching says a search narrows them.
func (h *homeScreen) groups(u *UI) (groups []catGroup, searching bool) {
	q := ""
	if u.class == expanded {
		if f := u.shell.search; f != nil {
			q = f.Text()
		}
	} else if h.searching && h.search != nil {
		q = h.search.Text()
	}
	var out []store.Host
	for _, host := range u.data.Hosts {
		if q == "" || containsFold(host.Title()+" "+host.Label(), q) {
			out = append(out, host)
		}
	}
	return u.groupHosts(out, q == ""), q != ""
}

func (h *homeScreen) serverItems(u *UI) []layout.Widget {
	th := u.th
	var out []layout.Widget
	if len(u.data.Hosts) == 0 {
		return append(out, func(gtx C) D {
			gtx.Constraints.Min.Y = gtx.Dp(360)
			return emptyState(gtx, th, icServer, i18n.T("hosts.empty"), i18n.T("hosts.emptyhint"), &h.addBtn, i18n.T("hosts.add"))
		})
	}
	groups, searching := h.groups(u)
	if searching && (len(groups) == 0 || len(groups[0].hosts) == 0) {
		return append(out, func(gtx C) D {
			gtx.Constraints.Min.Y = gtx.Dp(360)
			return emptyState(gtx, th, icSearch, i18n.T("hosts.nomatch"), "", nil, "")
		})
	}
	out = append(out, h.cats.groupItems(u, groups, !searching, func(gtx C, host store.Host) D {
		return u.hostCard(gtx, h.hostRow(host.ID), host)
	})...)
	if !searching {
		out = append(out, func(gtx C) D { return h.cats.footer(gtx, u) })
	}
	return append(out, func(gtx C) D { return layout.Spacer{Height: 96}.Layout(gtx) })
}

// hostCard is a saved server row: tap connects and opens files, or selects
// while a selection is on.
func (u *UI) hostCard(gtx C, r *hostRowW, host store.Host) D {
	th := u.th
	u.hostRowClicks(gtx, r, host)
	if r.term.Clicked(gtx) {
		u.connect(host, func(s *Session) { s.showShell("") })
	}
	selecting := u.selectingHosts()
	if right := rightClicked(gtx, &r.ctx); r.more.Clicked(gtx) || right && !selecting {
		u.hostMenu(host)
	}
	on := selecting && u.hostChosen(host)
	body := func(gtx C) D {
		return card(gtx, th, func(gtx C) D {
			return th.Inset(12, 4, 12, 14).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D {
						s := gtx.Dp(40)
						ic, bg, fg := Icon(icServer), th.P.PrimarySoft, th.P.Primary
						if on {
							ic, bg, fg = icCheck, th.P.Primary, th.P.OnPrimary
						}
						fillRRect(gtx, image.Rect(0, 0, s, s), gtx.Dp(12), bg)
						gtx.Constraints = layout.Exact(image.Pt(s, s))
						return layout.Center.Layout(gtx, func(gtx C) D { return drawIcon(gtx, ic, 22, fg) })
					}),
					spacerW(12),
					flexed(1, func(gtx C) D {
						return th.Col(gtx,
							rigid(func(gtx C) D {
								return th.Row(gtx, layout.Middle,
									rigid(func(gtx C) D { return th.Text(gtx, 16, host.Title(), th.P.Text, true) }),
									rigid(func(gtx C) D { return criticalMark(gtx, th, host.Critical) }),
									rigid(func(gtx C) D {
										if !host.Favorite {
											return D{}
										}
										return th.Inset(0, 0, 0, 6).Layout(gtx, func(gtx C) D { return drawIcon(gtx, icStar, 16, th.P.TileFav[2]) })
									}),
									rigid(func(gtx C) D {
										i := slices.IndexFunc(u.sessions, func(s *Session) bool { return s.Host.ID == host.ID })
										if i < 0 {
											return D{}
										}
										return th.Inset(0, 2, 0, 8).Layout(gtx, func(gtx C) D { return dot(gtx, sessColor(th, u.sessions[i]), 9) })
									}),
								)
							}),
							spacerH(2),
							rigid(func(gtx C) D {
								sub := host.Label()
								if !host.LastUsed.IsZero() {
									sub = i18n.Dots(sub, i18n.Ago(host.LastUsed, u.now))
								}
								return th.Text(gtx, 13, sub, th.P.TextSec, false)
							}),
						)
					}),
					rigid(func(gtx C) D {
						if selecting { // the same room, so that nothing moves
							return D{Size: image.Pt(2*gtx.Dp(44), gtx.Dp(44))}
						}
						return th.Row(gtx, layout.Middle,
							rigid(func(gtx C) D {
								return tipButton(gtx, th, &r.term, icTerminal, 24, 44, th.P.TextSec, i18n.T("tip.terminal"))
							}),
							rigid(func(gtx C) D { return tipButton(gtx, th, &r.more, icMore, 24, 44, th.P.TextSec, i18n.T("tip.more")) }),
						)
					}),
				)
			})
		})
	}
	return contextArea(gtx, &r.ctx, func(gtx C) D { return pressable(gtx, th, &r.click, 16, body) })
}

func (u *UI) hostMenu(host store.Host) {
	star, fav := favItem(host.Favorite)
	m := &Menu{Title: host.Title(), Subtitle: host.Label(), Items: []MenuItem{
		{Icon: icFolderOpen, Label: i18n.T("hosts.browse"), Action: func() { u.browse(host, "") }},
		{Icon: icTerminal, Label: i18n.T("hosts.terminal"), Action: func() { u.connect(host, func(s *Session) { s.showShell("") }) }},
		{Icon: icBolt, Label: i18n.T("svc.title"), Action: func() { u.hostServices(host) }},
		{Icon: icEdit, Label: i18n.T("action.edit"), Action: func() { u.editHost(host) }},
		{Icon: icCopy, Label: i18n.T("hosts.duplicate"), Action: func() {
			c := host
			c.ID, c.Name, c.LastUsed = "", host.Title()+" "+i18n.T("hosts.copysuffix"), timeZero
			u.data.PutHost(c)
			u.save()
		}},
		{Icon: star, Label: fav, Action: func() { u.setFavorite(host.ID, !host.Favorite) }},
	}}
	// One that tries to come back can be told to stop, too.
	if i := slices.IndexFunc(u.sessions, func(s *Session) bool {
		return s.Host.ID == host.ID && (s.State == sConnected || s.State == sConnecting || s.retrying)
	}); i >= 0 {
		s := u.sessions[i]
		m.Items = append(m.Items, MenuItem{Icon: icPower, Label: i18n.T("hosts.disconnect"), Action: func() {
			if u.hasSession(s) {
				u.askClose(s)
			}
		}})
	}
	if u.proFeatures() {
		m.Items = append(m.Items, MenuItem{Icon: icLabel, Label: i18n.T("cat.move"), Action: func() {
			u.pickCategory(host.Title(), host.Category, func(id string) { u.setCategory(host.ID, id) })
		}})
	}
	if u.hostsSelectable() {
		m.Items = append(m.Items, MenuItem{Icon: icCheck, Label: i18n.T("hosts.select"), Action: func() {
			u.hostSel.set(true, host.ID)
			u.hostSel.anchor = host.ID
		}})
	}
	m.Items = append(m.Items,
		MenuItem{Icon: icDelete, Label: i18n.T("action.delete"), Danger: true, Action: func() {
			u.confirmDeleteHost(host, func() {
				u.data.DeleteHost(host.ID)
				u.save()
			})
		}},
	)
	u.openModal(m)
}

// favItem is the icon and label of a menu item that changes a favorite.
func favItem(is bool) (Icon, string) {
	if is {
		return icStar, i18n.T("hosts.unfavorite")
	}
	return icStarBorder, i18n.T("hosts.favorite")
}

// setFavorite puts a saved server on the Favorites page or takes it off.
func (u *UI) setFavorite(id string, fav bool) {
	h, ok := u.data.Host(id)
	if !ok {
		return // deleted meanwhile
	}
	edited := h
	edited.Favorite = fav
	u.data.EditHost(h, edited)
	u.save()
	if fav {
		u.toastMsg(i18n.F("fav.added", h.Title()))
	}
}

// sessionCard is an "Active Sessions" row from the mockup.
func (u *UI) sessionCard(gtx C, s *Session) D {
	th := u.th
	if s.open.Clicked(gtx) {
		u.active = s
		if s.State == sFailed || s.State == sClosed {
			s.reopen()
		}
		u.navigateRoot(PageFiles)
	}
	if s.termBtn.Clicked(gtx) {
		u.active = s
		if s.connected() {
			if len(s.Terms) == 0 {
				dir := ""
				if s.Remote != nil {
					dir = s.Remote.Path
				}
				s.showShell(dir)
			} else {
				u.showTerminal()
			}
		}
	}
	if s.closeBtn.Clicked(gtx) {
		u.askClose(s)
	}
	if s.editBtn.Clicked(gtx) {
		u.editSession(s)
	}
	host, saved := u.data.Host(s.Host.ID)
	if s.favBtn.Clicked(gtx) {
		u.setFavorite(host.ID, !host.Favorite)
		host, saved = u.data.Host(s.Host.ID)
	}
	if right := rightClicked(gtx, &s.cardCtx); (s.menuBtn.Clicked(gtx) || right) && saved {
		u.hostMenu(host)
	}
	body := func(gtx C) D {
		return card(gtx, th, func(gtx C) D {
			return th.Inset(14, 6, 14, 16).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					flexed(1, func(gtx C) D {
						return th.Col(gtx,
							rigid(func(gtx C) D {
								return th.Row(gtx, layout.Middle,
									rigid(func(gtx C) D { return dot(gtx, sessColor(th, s), 10) }),
									spacerW(10),
									rigid(func(gtx C) D { return th.Text(gtx, 17, s.Host.Title(), th.P.Text, true) }),
									rigid(func(gtx C) D { return criticalMark(gtx, th, u.critical(s)) }),
								)
							}),
							spacerH(4),
							rigid(func(gtx C) D {
								sub := s.Host.Label()
								switch s.State {
								case sConnected:
									parts := []string{sub, i18n.F("conn.latency", ms(s.Conn.Latency()))}
									if s.Remote != nil {
										parts = append(parts, s.Remote.Path)
									}
									sub = i18n.Dots(parts...)
								case sConnecting:
									sub = i18n.Dots(sub, i18n.T("conn.connecting"))
								default:
									msg := s.Err
									if msg == "" {
										msg = i18n.T("conn.disconnected")
									}
									sub = i18n.Dots(sub, i18n.Keep(msg)+" — "+i18n.T("conn.tapreconnect"))
								}
								return th.Text(gtx, 13, sub, th.P.TextSec, false)
							}),
						)
					}),
					rigid(func(gtx C) D {
						if !saved {
							return D{}
						}
						if s.State == sFailed || s.State == sClosed { // the form has the star too
							return tipButton(gtx, th, &s.editBtn, icEdit, 24, 44, th.P.TextSec, i18n.T("action.edit"))
						}
						if host.Favorite {
							return tipButton(gtx, th, &s.favBtn, icStar, 24, 44, th.P.TileFav[2], i18n.T("tip.unfav"))
						}
						return tipButton(gtx, th, &s.favBtn, icStarBorder, 24, 44, th.P.TextSec, i18n.T("tip.fav"))
					}),
					rigid(func(gtx C) D {
						if s.connected() {
							return tipButton(gtx, th, &s.termBtn, icTerminal, 24, 44, th.P.TextSec, i18n.T("tip.terminal"))
						}
						return tipButton(gtx, th, &s.closeBtn, icClose, 24, 44, th.P.TextSec, i18n.T("action.close"))
					}),
					rigid(func(gtx C) D {
						if !saved || !s.connected() {
							return D{}
						}
						return tipButton(gtx, th, &s.menuBtn, icMore, 24, 44, th.P.TextSec, i18n.T("tip.more"))
					}),
				)
			})
		})
	}
	return contextArea(gtx, &s.cardCtx, func(gtx C) D { return pressable(gtx, th, &s.open, 16, body) })
}

// transferRecordRow is a "Recent SFTP Transfers" item.
func (u *UI) transferRecordRow(gtx C, click *widget.Clickable, r store.TransferRecord) D {
	th := u.th
	kind, _ := sftpx.Classify(r.Name, 0, false)
	if path.Ext(r.Name) == "" && r.Size == 0 {
		kind = sftpx.KindFolder
	}
	return pressable(gtx, th, click, 12, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return th.Inset(10, 4, 10, 4).Layout(gtx, func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				rigid(func(gtx C) D { return fileIcon(gtx, th, kind, 40) }),
				spacerW(14),
				flexed(1, func(gtx C) D {
					return th.Col(gtx,
						rigid(func(gtx C) D { return th.Text(gtx, 16, r.Name, th.P.Text, false) }),
						spacerH(2),
						rigid(func(gtx C) D {
							sub := i18n.Dots(r.HostName, i18n.Ago(r.Time, u.now), i18n.Size(r.Size))
							c := th.P.TextSec
							if !r.OK {
								sub = i18n.Dots(r.HostName, i18n.T("xfer.failedshort"))
								c = th.P.Danger
							}
							return th.Text(gtx, 13, sub, c, false)
						}),
					)
				}),
				rigid(func(gtx C) D {
					ic, c := Icon(icDownload), th.P.TextMuted
					if r.Upload {
						ic = icUpload
					}
					if !r.OK {
						ic, c = icError, th.P.Danger
					}
					return drawIcon(gtx, ic, 20, c)
				}),
			)
		})
	})
}

func sortHosts(h []store.Host) {
	for i := 1; i < len(h); i++ {
		for j := i; j > 0 && hostLess(h[j], h[j-1]); j-- {
			h[j], h[j-1] = h[j-1], h[j]
		}
	}
}

func hostLess(a, b store.Host) bool {
	if a.Favorite != b.Favorite {
		return a.Favorite
	}
	return lower(a.Title()) < lower(b.Title())
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func containsFold(s, sub string) bool {
	ls, lsub := lower(s), lower(sub)
	for i := 0; i+len(lsub) <= len(ls); i++ {
		if ls[i:i+len(lsub)] == lsub {
			return true
		}
	}
	return false
}
