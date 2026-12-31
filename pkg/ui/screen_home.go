package ui

import (
	"cmp"
	"image"
	"image/color"
	"slices"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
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
	if u.impScr.open && p != PageHostImport && !slices.Contains(u.back, PageHostImport) {
		u.impScr = importScreen{} // left: the password goes with it
	}
	u.leaveSeveral(p)
	if p != PageGateways {
		u.gwScr.choose(u)
	}
	if p != PageTransfers {
		u.xferScr.entered = false
	}
	switch p {
	case PageRunMany:
		return u.runScr.Layout(gtx, u)
	case PageHostImport:
		return u.impScr.Layout(gtx, u)
	case PageFiles:
		return u.files.Layout(gtx, u)
	case PageTerminal:
		return u.termScr.Layout(gtx, u)
	case PageKeys:
		return u.keysScr.Layout(gtx, u)
	case PageTunnels:
		return u.tunScr.Layout(gtx, u)
	case PageGateways:
		return u.gwScr.Layout(gtx, u)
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
				if !showLead && u.page == PageHome { // the title where the other pages have theirs
					return layout.Spacer{Width: 44}.Layout(gtx)
				}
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

// drawerMenu has what the bar at the side has elsewhere, in the same order and
// with the same names, and is the only place for it on a phone.
func (u *UI) drawerMenu() {
	m := &Menu{Title: i18n.T("app.name"), Subtitle: versionString(), Lead: drawIconW(icTerminal, 30)}
	m.Items = []MenuItem{
		{Icon: icKey, Label: i18n.T("nav.keys"), Action: func() { u.navigate(PageKeys) }},
		{Icon: icSwap, Label: i18n.T("nav.tunnels"), Action: func() { u.navigate(PageTunnels) }},
		{Icon: icVia, Label: i18n.T("nav.gateways"), Action: func() { u.navigate(PageGateways) }},
		{Icon: icHistory, Label: i18n.T("nav.transfers"), Action: func() { u.navigate(PageTransfers) }},
		{Icon: icTerminal, Label: i18n.T("nav.commands"), Action: func() { u.navigate(PageRunMany) }},
		{Icon: icAdd, Label: i18n.T("nav.addhost"), Action: u.startNewHost},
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
	searchBtn widget.Clickable
	addBtn    widget.Clickable
	list      widget.List
	drag      homeDrag
	search    *Field
	searching bool
	hosts     map[string]*hostRowW
	cats      catState
	view      homeView
}

// homeView is where the item being laid out is on the page, for cards with
// more folders than fit.
type homeView struct {
	h       int // of the page, 0 = not known
	i       int
	y       int  // of the item's top, or of its bottom if up
	up      bool // it is above the ones laid out before
	assumed map[int]int
}

type hostRowW struct {
	click, more, term widget.Clickable
	ctx               bool // for right-clicks
	held              bool // pressed long enough to select; its release is no click

	fold    widget.Clickable // shows the saved folders
	folders map[string]*folderRowW
	drag    folderDrag
	headH   int // of the card without the folders
	rowH    int // of a folder, if there are many
	rowFor  rowMetric
	from    int // the folders drawn last
	to      int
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

func (h *homeScreen) openSearch() {
	if h.search == nil {
		h.search = newField("", true)
	}
	h.search.Hint = i18n.T("home.searchhosts")
	h.searching = true
}

func (h *homeScreen) closeSearch() {
	h.searching = false
	if h.search != nil {
		h.search.Editor.SetText("")
	}
}

func (h *homeScreen) Layout(gtx C, u *UI) D {
	if h.searchBtn.Clicked(gtx) {
		if h.searching {
			h.closeSearch()
		} else {
			h.openSearch()
		}
	}
	if u.tabsOnTop() { // the magnifier up there finds servers too
		h.closeSearch()
	}
	if h.addBtn.Clicked(gtx) {
		u.startNewHost()
	}
	u.hostSelClicks(gtx, u.chosenHosts())
	h.drag.events(gtx, u)
	items := h.items(u)
	h.drag.follow(h)
	chosen := u.chosenHosts()
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		rigid(func(gtx C) D {
			if len(chosen) > 0 && u.class != expanded {
				return u.hostSelTop(gtx, chosen)
			}
			var find []barAction
			if !u.tabsOnTop() {
				find = append(find, barAction{&h.searchBtn, icSearch})
			}
			return u.appBar(gtx, &h.bar, false, i18n.T("home.servers"), "", find...)
		}),
		rigid(func(gtx C) D {
			if len(u.sessions) == 0 || u.tabsOnTop() {
				return D{}
			}
			return layout.Inset{Top: 4}.Layout(gtx, func(gtx C) D { return u.serverStrip(gtx, false) })
		}),
		flexed(1, func(gtx C) D {
			return h.drag.list(gtx, u, h, items)
		}),
		rigid(func(gtx C) D { return u.hostSelBottom(gtx, chosen) }),
	)
}

func (h *homeScreen) items(u *UI) []layout.Widget {
	th := u.th
	var out []layout.Widget
	if h.searching && h.search != nil {
		out = append(out, func(gtx C) D {
			return layout.Inset{Top: 10, Bottom: 8}.Layout(gtx, func(gtx C) D { return h.search.Layout(gtx, th) })
		})
	}
	h.drag.first = len(out)
	return append(out, h.serverItems(u)...)
}

// groups are the servers by category; searching says a search narrows them.
func (h *homeScreen) groups(u *UI) (groups []catGroup, searching bool) {
	q := ""
	if h.searching && h.search != nil {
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
	h.drag.arrange(u, groups)
	if searching && (len(groups) == 0 || len(groups[0].hosts) == 0) {
		return append(out, func(gtx C) D {
			gtx.Constraints.Min.Y = gtx.Dp(360)
			return emptyState(gtx, th, icSearch, i18n.T("hosts.nomatch"), "", nil, "")
		})
	}
	h.drag.first += len(out)
	out = append(out, h.cats.groupItems(u, groups, !searching, func(gtx C, host store.Host) D {
		return u.hostCard(gtx, h.hostRow(host.ID), host)
	})...)
	if !searching {
		out = append(out, func(gtx C) D { return h.cats.footer(gtx, u) })
	}
	return append(out, func(gtx C) D { return layout.Spacer{Height: 24}.Layout(gtx) })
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
	folders := u.homeFolders(host.ID)
	onFolder := u.folderRowClicks(gtx, r, host, folders)
	if right := rightClicked(gtx, &r.ctx) && !onFolder; r.more.Clicked(gtx) || right && !selecting {
		u.hostMenu(host)
	}
	on := selecting && u.hostChosen(host)
	body := func(gtx C) D {
		head := func(gtx C) D {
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
										return th.Inset(0, 0, 0, 6).Layout(gtx, func(gtx C) D { return drawIcon(gtx, icStar, 16, th.P.Star) })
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
								if v := u.viaLabel(host); v != "" && !u.mobile() {
									sub = i18n.Dots(sub, v)
								}
								if th.RTL && !th.Fits(gtx, 13, sub) { // cut within the address, whose end would swap sides
									return th.Name(gtx, 13, sub, th.P.TextSec, false)
								}
								if !host.LastUsed.IsZero() {
									sub = i18n.Dots(sub, i18n.Ago(host.LastUsed, u.now))
								}
								return th.Text(gtx, 13, sub, th.P.TextSec, false)
							}),
							rigid(func(gtx C) D { // no room beside the address on a phone
								v := u.viaLabel(host)
								if v == "" || !u.mobile() {
									return D{}
								}
								return th.Text(gtx, 13, v, th.P.TextSec, false)
							}),
						)
					}),
					rigid(func(gtx C) D {
						if selecting { // the same room, so that nothing moves
							return D{Size: image.Pt(2*gtx.Dp(44), gtx.Dp(44))}
						}
						return th.Row(gtx, layout.Middle,
							rigid(func(gtx C) D { return u.foldersButton(gtx, r, host.ID, len(folders)) }),
							rigid(func(gtx C) D {
								return tipButton(gtx, th, &r.term, icTerminal, 24, 44, th.P.TextSec, i18n.T("tip.terminal"))
							}),
							rigid(func(gtx C) D { return tipButton(gtx, th, &r.more, icMore, 24, 44, th.P.TextSec, i18n.T("tip.more")) }),
						)
					}),
				)
			})
		}
		return card(gtx, th, func(gtx C) D {
			r.headH = 1 << 20
			if len(folders) == 0 {
				return head(gtx)
			}
			parts := []layout.FlexChild{rigid(func(gtx C) D {
				d := head(gtx)
				r.headH = d.Size.Y
				return d
			})}
			if u.class == compact {
				parts = append(parts, rigid(func(gtx C) D { return u.foldersLine(gtx, r, host.ID, len(folders), !selecting) }))
			}
			if u.data.FoldersOpen(host.ID) {
				parts = append(parts, rigid(func(gtx C) D { return u.folderRows(gtx, r, folders, !selecting) }))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, parts...)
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
		{Icon: icPing, Label: i18n.T("ping.title"), Action: func() { u.pingHost(host) }},
		{Icon: icEdit, Label: i18n.T("action.edit"), Action: func() { u.editHost(host) }},
	}}
	m.Items = append(m.Items, MenuItem{Icon: icVia, Label: i18n.T("via.menu"), Action: func() { u.hostVia(host.ID) }})
	if u.proFeatures() {
		m.Items = append(m.Items, MenuItem{Icon: icLabel, Label: i18n.T("cat.move"), Action: func() {
			u.pickCategory(host.Title(), host.Category, func(id string) { u.setCategory(host.ID, id) })
		}})
	}
	m.Items = append(m.Items,
		MenuItem{Icon: icCopy, Label: i18n.T("hosts.duplicate"), Action: func() {
			if !u.roomToSave() || host.Net != "" && !u.roomVia("") {
				return
			}
			c := host
			c.ID, c.Name, c.LastUsed = "", host.Title()+" "+i18n.T("hosts.copysuffix"), timeZero
			u.data.PutHost(c)
			u.save()
		}},
	)
	if u.plat.CreateFile != nil {
		m.Items = append(m.Items, MenuItem{Icon: icUpload, Label: i18n.T("exp.menu"), Action: func() { u.exportHosts(host.Title(), []store.Host{host}) }})
	}
	m.Items = append(m.Items,
		MenuItem{Icon: star, Label: fav, Action: func() { u.setFavorite(host.ID, !host.Favorite) }},
	)
	if u.mobile() { // a finger that drags scrolls the page
		groups, _ := u.home.groups(u)
		m.Items = append(m.Items, u.moveItems(host, groups)...)
	}
	if u.hostsSelectable() {
		m.Items = append(m.Items, MenuItem{Icon: icCheck, Label: i18n.T("hosts.select"), Action: func() {
			u.hostSel.set(true, host.ID)
			u.hostSel.anchor = host.ID
		}})
	}
	// One that tries to come back can be told to stop, too.
	if i := slices.IndexFunc(u.sessions, func(s *Session) bool {
		return s.Host.ID == host.ID && (s.State == sConnected || s.State == sConnecting || s.retrying)
	}); i >= 0 {
		s := u.sessions[i]
		m.Items = append(m.Items, MenuItem{Icon: icPower, Label: i18n.T("hosts.disconnect"), Danger: true, Action: func() {
			if u.hasSession(s) {
				u.askClose(s)
			}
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

// favItem is the icon and label of a menu item that keeps a server at the top
// of its list (Host.Favorite) or no longer.
func favItem(is bool) (Icon, string) {
	if is {
		return icStar, i18n.T("hosts.unfavorite")
	}
	return icStarBorder, i18n.T("hosts.favorite")
}

// setFavorite puts a saved server before the others or back among them.
func (u *UI) setFavorite(id string, fav bool) {
	h, ok := u.data.Host(id)
	if !ok {
		return // deleted meanwhile
	}
	edited := h
	edited.Favorite = fav
	u.data.EditHost(h, edited)
	u.save()
}

func sortHosts(h []store.Host) {
	slices.SortStableFunc(h, func(a, b store.Host) int {
		switch {
		case hostLess(a, b):
			return -1
		case hostLess(b, a):
			return 1
		}
		return 0
	})
}

func hostLess(a, b store.Host) bool {
	if a.Favorite != b.Favorite {
		return a.Favorite
	}
	if a.Order != b.Order {
		return b.Order == 0 || a.Order != 0 && a.Order < b.Order
	}
	return nameCmp(a.Title(), b.Title()) < 0
}

// nameCmp compares names without case, and numbers in them by value: .19 comes
// before .122.
func nameCmp(a, b string) int {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if digit(a[i]) && digit(b[j]) {
			si, sj := i, j
			for i < len(a) && digit(a[i]) {
				i++
			}
			for j < len(b) && digit(b[j]) {
				j++
			}
			x, y := strings.TrimLeft(a[si:i], "0"), strings.TrimLeft(b[sj:j], "0")
			if c := cmp.Or(cmp.Compare(len(x), len(y)), strings.Compare(x, y)); c != 0 {
				return c
			}
			continue
		}
		if c := cmp.Compare(lowByte(a[i]), lowByte(b[j])); c != 0 {
			return c
		}
		i, j = i+1, j+1
	}
	return cmp.Compare(len(a)-i, len(b)-j)
}

func digit(c byte) bool { return c >= '0' && c <= '9' }

func lowByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + 32
	}
	return c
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
