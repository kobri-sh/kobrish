package ui

import (
	"image"
	"image/color"
	"time"

	"gioui.org/gesture"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
)

type shellState struct {
	nav        [9]widget.Clickable
	railList   layout.List
	railPage   Page // page and rail height railList was last scrolled for
	railH      int
	topTabs    [3]widget.Clickable
	newConn    widget.Clickable
	settings   widget.Clickable
	sessBtn    widget.Clickable
	dockBtn    widget.Clickable
	dockOpen   bool
	dockInit   bool
	dockMax    bool         // terminal fills the content area
	dockDrag   gesture.Drag // the edge between the page and the terminal
	dockDragAt float32      // pointer position when the drag started
	dockDragSz int          // panel size (px) when the drag started
	dockOff    int          // the edge's offset in the content area last frame (px)
	search     *Field
	searchPage Page // where the search was typed
}

type navItem struct {
	icon  Icon
	label string
	page  Page
	act   func()
}

func (u *UI) layoutShell(gtx C) D {
	switch u.class {
	case compact:
		return u.layoutCompact(gtx)
	case medium:
		return u.layoutMedium(gtx)
	default:
		return u.layoutExpanded(gtx)
	}
}

// fullScreenPage reports pages that hide the bottom navigation on phones.
func fullScreenPage(p Page) bool {
	switch p {
	case PageTerminal, PageEditor, PageHostEdit:
		return true
	}
	return false
}

func (u *UI) layoutCompact(gtx C) D {
	th := u.th
	items := []navItem{
		{icon: icLinkNodes{}, label: i18n.T("nav.connections"), page: PageHome},
		{icon: icFolderOpen, label: i18n.T("nav.files"), page: PageFiles},
		{icon: icTerminal, label: i18n.T("nav.terminals"), page: PageTerminal, act: u.openTerminalPage},
		{icon: icSettings, label: i18n.T("nav.settings"), page: PageSettings},
	}
	for i, it := range items {
		if u.shell.nav[i].Clicked(gtx) {
			if it.act != nil {
				it.act()
			} else {
				u.navigateRoot(it.page)
			}
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		flexed(1, func(gtx C) D { return u.layoutPage(gtx, u.page) }),
		rigid(func(gtx C) D {
			if fullScreenPage(u.page) || u.phoneSelecting() {
				return D{}
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				rigid(func(gtx C) D { return divider(gtx, th) }),
				rigid(func(gtx C) D {
					fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, gtx.Dp(68)), th.P.Surface)
					children := make([]layout.FlexChild, len(items))
					for i, it := range items {
						i, it := i, it
						children[i] = flexed(1, func(gtx C) D {
							sel := u.page == it.page || (it.page == PageHome && !isRootPage(u.page))
							return bottomNavItem(gtx, th, &u.shell.nav[i], it.icon, it.label, sel)
						})
					}
					return th.Row(gtx, layout.Middle, children...)
				}),
			)
		}),
	)
}

func isRootPage(p Page) bool { return p == PageHome || p == PageFiles || p == PageSettings }

func bottomNavItem(gtx C, th *Theme, click *widget.Clickable, ic Icon, label string, sel bool) D {
	c := th.P.TextSec
	if sel {
		c = th.P.Primary
	}
	return click.Layout(gtx, func(gtx C) D {
		pointer.CursorPointer.Add(gtx.Ops)
		gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, gtx.Dp(68))
		return layout.Center.Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				rigid(func(gtx C) D { return drawIcon(gtx, ic, 26, c) }),
				spacerH(4),
				rigid(func(gtx C) D { return th.Text(gtx, 13, label, c, sel) }),
			)
		})
	})
}

func (u *UI) railItems() []navItem {
	return []navItem{
		{icon: icDashboard, label: i18n.T("nav.home"), page: PageHome},
		{icon: icTerminal, label: i18n.T("nav.terminals"), page: PageTerminal},
		{icon: icFolderOpen, label: i18n.T("nav.sftp"), page: PageFiles},
		{icon: icKey, label: i18n.T("nav.keys"), page: PageKeys},
		{icon: icSwap, label: i18n.T("nav.tunnels"), page: PageTunnels},
		{icon: icStar, label: i18n.T("nav.favorites"), page: PageFavorites},
		{icon: icAdd, label: i18n.T("nav.addhost"), act: u.startNewHost},
	}
}

func (u *UI) layoutRail(gtx C, items []navItem, withSettings bool) D {
	th := u.th
	for i, it := range items {
		if u.shell.nav[i].Clicked(gtx) {
			if it.act != nil {
				it.act()
			} else if it.page == PageTerminal {
				u.openTerminalPage()
			} else {
				u.navigateRoot(it.page)
			}
		}
	}
	setIdx := len(u.shell.nav) - 1
	if withSettings && u.shell.nav[setIdx].Clicked(gtx) {
		u.navigateRoot(PageSettings)
	}
	low := gtx.Constraints.Max.Y < gtx.Dp(railItemH)*(len(items)+1)+gtx.Dp(20)
	pad := unit.Dp(10)
	if low {
		pad = 4
	}
	w := gtx.Dp(92)
	gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
	fill(gtx, image.Rect(0, 0, w, gtx.Constraints.Max.Y), th.P.Surface)
	return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
		spacerH(pad),
		flexed(1, func(gtx C) D {
			gtx.Constraints.Min.X = 0 // centered, not at the start
			// Scrolls in a low window or on a phone on its side.
			l := &u.shell.railList
			l.Axis, l.Alignment = layout.Vertical, layout.Middle
			d := l.Layout(gtx, len(items), func(gtx C, i int) D {
				it := items[i]
				return railItem(gtx, th, low, &u.shell.nav[i], it.icon, it.label, it.act == nil && u.page == it.page)
			})
			u.revealRail(gtx, items)
			return D{Size: image.Pt(d.Size.X, gtx.Constraints.Max.Y)}
		}),
		rigid(func(gtx C) D {
			if !withSettings {
				return D{}
			}
			return railItem(gtx, th, low, &u.shell.nav[setIdx], icSettings, i18n.T("nav.settings"), u.page == PageSettings)
		}),
		spacerH(pad),
	)
}

// railItemH is the usual height (dp) of a rail item.
const railItemH = 71

// revealRail scrolls the rail to the open page when that or the height changed and its item is out of sight.
func (u *UI) revealRail(gtx C, items []navItem) {
	s := &u.shell
	if h := gtx.Constraints.Max.Y; s.railPage == u.page && s.railH == h {
		return
	} else {
		s.railPage, s.railH = u.page, h
	}
	for i, it := range items {
		if it.act != nil || it.page != u.page {
			continue
		}
		p := s.railList.Position
		if i < p.First || i == p.First && p.Offset > 0 {
			s.railList.ScrollTo(i)
		} else if last := p.First + p.Count - 1; i > last || i == last && p.OffsetLast < 0 {
			s.railList.ScrollTo(max(i-p.Count+2, 0))
		} else {
			return
		}
		gtx.Execute(op.InvalidateCmd{})
		return
	}
}

func railItem(gtx C, th *Theme, low bool, click *widget.Clickable, ic Icon, label string, sel bool) D {
	return click.Layout(gtx, func(gtx C) D {
		pointer.CursorPointer.Add(gtx.Ops)
		gap, top, mid, bottom := unit.Dp(4), unit.Dp(10), unit.Dp(5), unit.Dp(8)
		if low {
			gap, top, mid, bottom = 1, 5, 2, 4
		}
		return layout.Inset{Top: gap, Bottom: gap}.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Dp(80)
			gtx.Constraints.Max.X = gtx.Dp(80)
			bg := color.NRGBA{}
			c := th.P.TextSec
			if sel {
				bg, c = th.P.PrimarySoft, th.P.Primary
			} else if click.Hovered() {
				bg = th.P.Hover
			}
			return box(gtx, 14, bg, color.NRGBA{}, func(gtx C) D {
				return layout.Inset{Top: top, Bottom: bottom}.Layout(gtx, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
						rigid(func(gtx C) D { return drawIcon(gtx, ic, 24, c) }),
						spacerH(mid),
						rigid(func(gtx C) D {
							l := th.Label(11, label, c, sel)
							l.Alignment = text.Middle
							l.MaxLines = 2
							return l.Layout(gtx)
						}),
					)
				})
			})
		})
	})
}

func (u *UI) layoutMedium(gtx C) D {
	th := u.th
	items := u.railItems()
	return th.Row(gtx, layout.Start,
		rigid(func(gtx C) D { return u.layoutRail(gtx, items, true) }),
		rigid(func(gtx C) D {
			gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
			return vdivider(gtx, th)
		}),
		flexed(1, func(gtx C) D { return u.layoutPage(gtx, u.page) }),
	)
}

// layoutExpanded is the desktop window from the mockup: status line, top
// tabs, left rail, content, docked terminal and a status bar.
func (u *UI) layoutExpanded(gtx C) D {
	th := u.th
	if !u.shell.dockInit {
		u.shell.dockOpen, u.shell.dockInit = true, true
	}
	if u.shell.dockBtn.Clicked(gtx) {
		u.shell.dockOpen = !u.shell.dockOpen
	}
	u.launchLayout()
	showDock := u.shell.dockOpen && u.page == PageFiles && u.active != nil &&
		(u.active.connected() || len(u.active.Terms) > 0)
	if !showDock {
		u.shell.dockMax = false
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		rigid(func(gtx C) D { return u.desktopTopBar(gtx) }),
		rigid(func(gtx C) D { return divider(gtx, th) }),
		flexed(1, func(gtx C) D {
			return th.Row(gtx, layout.Start,
				rigid(func(gtx C) D { return u.layoutRail(gtx, u.railItems(), true) }),
				rigid(func(gtx C) D {
					gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
					return vdivider(gtx, th)
				}),
				flexed(1, func(gtx C) D {
					if !showDock {
						return u.layoutPage(gtx, u.page)
					}
					return u.layoutWithDock(gtx)
				}),
			)
		}),
		rigid(func(gtx C) D { return divider(gtx, th) }),
		rigid(func(gtx C) D { return u.statusBar(gtx) }),
	)
}

// Terminal panel sizes (dp).
const (
	dockMinW, dockDefW = 280, 460
	dockMinH, dockDefH = 160, 300
	dockGap            = 14
	dockHandle         = 6 // drag area between the page and the panel
)

// layoutWithDock draws the page and the terminal panel beside it (right) or
// under it (bottom), or the terminal alone when maximized. The edge between
// them can be dragged; the size is saved in the settings.
func (u *UI) layoutWithDock(gtx C) D {
	th := u.th
	st := &u.data.Settings
	bottom := st.TermDock == "bottom"
	if u.shell.dockMax {
		gtx.Constraints.Min = gtx.Constraints.Max
		return th.Inset(dockGap, dockGap, dockGap, dockGap).Layout(gtx, func(gtx C) D { return u.layoutTermDock(gtx) })
	}
	axis := gesture.Horizontal
	total := gtx.Constraints.Max.X
	minSz, def, saved := gtx.Dp(dockMinW), gtx.Dp(dockDefW), st.TermDockWidth
	if bottom {
		axis = gesture.Vertical
		total = gtx.Constraints.Max.Y
		minSz, def, saved = gtx.Dp(dockMinH), gtx.Dp(dockDefH), st.TermDockHeight
	}
	size := def
	if saved > 0 {
		size = gtx.Dp(unit.Dp(saved))
	}
	maxSz := total * 3 / 4
	if !bottom {
		maxSz = total * 60 / 100
	}
	clampSz := func(v int) int { return max(minSz, min(v, maxSz)) }
	size = clampSz(size)
	// Dragging: the panel grows toward the page.
	for {
		ev, ok := u.shell.dockDrag.Update(gtx.Metric, gtx.Source, axis)
		if !ok {
			break
		}
		// Events are relative to the edge, which moves while dragging; add
		// where it was drawn to get a fixed origin.
		pos := ev.Position.X
		if bottom {
			pos = ev.Position.Y
		}
		pos += float32(u.shell.dockOff)
		switch ev.Kind {
		case pointer.Press:
			u.shell.dockDragAt, u.shell.dockDragSz = pos, size
		case pointer.Drag:
			d := int(pos - u.shell.dockDragAt)
			if !bottom && !th.RTL {
				d = -d // the panel is at the right: dragging left makes it wider
			}
			if bottom {
				d = -d
			}
			size = clampSz(u.shell.dockDragSz + d)
			v := int(float32(size)/gtx.Metric.PxPerDp + 0.5)
			if bottom {
				st.TermDockHeight = v
			} else {
				st.TermDockWidth = v
			}
		case pointer.Release, pointer.Cancel:
			u.save()
		}
	}
	hw := gtx.Dp(dockHandle)
	switch {
	case bottom || !th.RTL:
		u.shell.dockOff = total - size - hw
	default: // RTL: the panel is at the left
		u.shell.dockOff = size
	}
	handle := func(gtx C) D {
		w := hw
		var sz image.Point
		cursor := pointer.CursorColResize
		if bottom {
			sz = image.Pt(gtx.Constraints.Max.X, w)
			cursor = pointer.CursorRowResize
		} else {
			sz = image.Pt(w, gtx.Constraints.Max.Y)
		}
		defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
		cursor.Add(gtx.Ops)
		u.shell.dockDrag.Add(gtx.Ops)
		if u.shell.dockDrag.Dragging() { // show where the edge is while dragging
			c := th.P.Primary
			if bottom {
				fill(gtx, image.Rect(gtx.Dp(dockGap), w/2-1, sz.X-gtx.Dp(dockGap), w/2+1), c)
			} else {
				fill(gtx, image.Rect(w/2-1, gtx.Dp(dockGap), w/2+1, sz.Y-gtx.Dp(dockGap)), c)
			}
		}
		return D{Size: sz}
	}
	panel := func(gtx C) D {
		gtx.Constraints.Min = gtx.Constraints.Max
		if bottom {
			return th.Inset(0, dockGap, dockGap, dockGap).Layout(gtx, func(gtx C) D { return u.layoutTermDock(gtx) }) // top: the page's own margin
		}
		return th.Inset(dockGap, dockGap, dockGap, 0).Layout(gtx, func(gtx C) D { return u.layoutTermDock(gtx) })
	}
	if bottom {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			flexed(1, func(gtx C) D { return u.layoutPage(gtx, u.page) }),
			rigid(handle),
			rigid(func(gtx C) D {
				gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = size, size
				return panel(gtx)
			}),
		)
	}
	return th.Row(gtx, layout.Start,
		flexed(1, func(gtx C) D { return u.layoutPage(gtx, u.page) }),
		rigid(handle),
		rigid(func(gtx C) D {
			gtx.Constraints.Min.X, gtx.Constraints.Max.X = size, size
			return panel(gtx)
		}),
	)
}

func (u *UI) desktopTopBar(gtx C) D {
	th := u.th
	tabs := []string{i18n.T("top.recent"), i18n.T("top.remote"), i18n.T("top.transfers")}
	if n, _ := u.queue.Active(); n > 0 {
		tabs[2] = i18n.F("top.transfers.n", n)
	}
	pages := []Page{PageHome, PageFiles, PageTransfers}
	for i := range tabs {
		if u.shell.topTabs[i].Clicked(gtx) {
			u.navigateRoot(pages[i])
		}
	}
	if u.shell.newConn.Clicked(gtx) {
		u.startNewHost()
	}
	if u.shell.settings.Clicked(gtx) {
		u.navigateRoot(PageSettings)
	}
	if u.shell.sessBtn.Clicked(gtx) {
		u.sessionMenu()
	}
	if u.shell.search == nil {
		u.shell.search = newField("", true)
		u.shell.search.Hint = i18n.T("top.search")
	}
	u.shell.search.Hint = i18n.T("top.search")
	u.topSearch(gtx)
	// The box filters the pane in use, and only that one.
	cur := u.currentBrowser()
	for _, b := range u.browsers() {
		if b == cur {
			b.setQuery(u.shell.search.Text())
		} else {
			b.setQuery("")
		}
	}
	sel := -1
	for i, p := range pages {
		if u.page == p {
			sel = i
		}
	}
	fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, gtx.Dp(64)), th.P.Surface)
	return th.Inset(10, 14, 10, 16).Layout(gtx, func(gtx C) D {
		return th.Row(gtx, layout.Middle,
			flexed(1, func(gtx C) D {
				return th.Row(gtx, layout.Middle, rigid(func(gtx C) D {
					return pressable(gtx, th, &u.shell.sessBtn, 10, func(gtx C) D {
						return layout.Inset{Top: 6, Bottom: 6, Left: 6, Right: 6}.Layout(gtx, func(gtx C) D {
							return u.connectionSummary(gtx)
						})
					})
				}))
			}),
			rigid(func(gtx C) D {
				gtx.Constraints.Max.X = gtx.Dp(520)
				return segmentedSmall(gtx, th, u.shell.topTabs[:], tabs, sel)
			}),
			flexed(1, func(gtx C) D {
				return th.RowSpacing(gtx, layout.Middle, layout.SpaceStart,
					rigid(func(gtx C) D { return button(gtx, th, &u.shell.newConn, btnOutline, icAdd, i18n.T("top.newconn")) }),
					spacerW(8),
					rigid(func(gtx C) D {
						gtx.Constraints.Max.X = gtx.Dp(200)
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return u.shell.search.Layout(gtx, th)
					}),
					spacerW(4),
					rigid(func(gtx C) D {
						return tipButton(gtx, th, &u.shell.settings, icSettings, 24, 44, th.P.TextSec, i18n.T("nav.settings"))
					}),
				)
			}),
		)
	})
}

// segmentedSmall is the compact desktop variant of the pill tabs.
func segmentedSmall(gtx C, th *Theme, clicks []widget.Clickable, labels []string, selected int) D {
	return box(gtx, 12, th.P.SurfaceAlt, color.NRGBA{}, func(gtx C) D {
		return pad(gtx, 3, func(gtx C) D {
			children := make([]layout.FlexChild, len(labels))
			for i := range labels {
				i := i
				children[i] = rigid(func(gtx C) D {
					return clicks[i].Layout(gtx, func(gtx C) D {
						pointer.CursorPointer.Add(gtx.Ops)
						sel := i == selected
						bg, c := color.NRGBA{}, th.P.TextSec
						if sel {
							bg, c = th.P.Surface, th.P.Text
						} else if clicks[i].Hovered() {
							bg = th.P.Hover
						}
						return box(gtx, 9, bg, color.NRGBA{}, func(gtx C) D {
							return th.Inset(8, 14, 8, 14).Layout(gtx, func(gtx C) D { return th.Text(gtx, 13, labels[i], c, sel) })
						})
					})
				})
			}
			return th.Row(gtx, layout.Middle, children...)
		})
	})
}

// connectionSummary renders "● prod-api (ubuntu@10.0.0.12) • Connected • 18 ms".
func (u *UI) connectionSummary(gtx C) D {
	th := u.th
	s := u.active
	if s == nil {
		return th.Row(gtx, layout.Middle,
			rigid(func(gtx C) D { return dot(gtx, th.P.TextMuted, 9) }),
			spacerW(8),
			rigid(func(gtx C) D { return th.Text(gtx, 14, i18n.T("conn.none"), th.P.TextSec, false) }),
		)
	}
	col, state := sessColor(th, s), sessStateText(s)
	return th.Row(gtx, layout.Middle,
		rigid(func(gtx C) D { return dot(gtx, col, 9) }),
		spacerW(8),
		rigid(func(gtx C) D { return th.Text(gtx, 14, s.Host.Title(), th.P.Text, true) }),
		spacerW(6),
		rigid(func(gtx C) D {
			gtx.Constraints.Max.X = max(0, min(gtx.Constraints.Max.X-gtx.Dp(18), gtx.Dp(300)))
			// The latency is in the status bar; here it was cut off.
			addr := "(" + s.Host.Label() + ")"
			txt := i18n.Dots(addr, state)
			if !th.Fits(gtx, 13, txt) {
				// The green dot says "connected" already; any other state matters more than the address.
				if txt = addr; s.State != sConnected {
					txt = "• " + state
				}
			}
			return th.Text(gtx, 13, txt, th.P.TextSec, false)
		}),
		rigid(func(gtx C) D { return drawIcon(gtx, icExpand, 18, th.P.TextMuted) }),
	)
}

func ms(d time.Duration) int { return int(d.Round(time.Millisecond) / time.Millisecond) }

func sessColor(th *Theme, s *Session) color.NRGBA {
	switch s.State {
	case sConnected:
		return th.P.Success
	case sConnecting:
		return th.P.Warning
	case sFailed:
		return th.P.Danger
	}
	return th.P.TextMuted
}

func sessStateText(s *Session) string {
	switch s.State {
	case sConnected:
		return i18n.T("conn.connected")
	case sConnecting:
		return i18n.T("conn.connecting")
	case sFailed:
		return i18n.T("conn.failedshort")
	}
	return i18n.T("conn.disconnected")
}

// sessionMenu switches or manages sessions.
func (u *UI) sessionMenu() {
	m := &Menu{Title: i18n.T("sess.title")}
	for _, s := range u.sessions {
		s := s
		label := s.Host.Title() + " — " + sessStateText(s)
		m.Items = append(m.Items, MenuItem{Icon: icServer, Label: label, Action: func() {
			u.active = s
			if s.State == sFailed || s.State == sClosed {
				s.reopen()
			}
		}})
	}
	m.Items = append(m.Items, MenuItem{Icon: icAdd, Label: i18n.T("sess.connectto"), Action: func() {
		u.pickHost(i18n.T("sess.connectto"), func(h storeHost) { u.connect(h, nil) })
	}})
	if u.active != nil {
		s := u.active
		if s.connected() {
			m.Items = append(m.Items, MenuItem{Icon: icBolt, Label: i18n.T("svc.title"), Action: func() { u.openServices(s) }})
		}
		if h, ok := u.data.Host(s.Host.ID); ok {
			ic, label := favItem(h.Favorite)
			m.Items = append(m.Items, MenuItem{Icon: ic, Label: label, Action: func() { u.setFavorite(h.ID, !h.Favorite) }})
		}
		m.Items = append(m.Items, MenuItem{Icon: icPower, Label: i18n.F("sess.disconnect", s.Host.Title()), Danger: true, Action: s.close})
	}
	u.openModal(m)
}

func (u *UI) statusBar(gtx C) D {
	th := u.th
	h := gtx.Dp(34)
	fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, h), th.P.Surface)
	gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = h, h
	parts := []string{}
	col := th.P.TextMuted
	if s := u.active; s != nil {
		col = sessColor(th, s)
		parts = append(parts, sessStateText(s))
		if s.connected() {
			parts = append(parts,
				i18n.F("conn.latency", ms(s.Conn.Latency())),
				i18n.F("status.port", s.Host.Port),
				i18n.F("status.auth", authName(s.Conn.AuthMethod())))
			if s.Remote != nil {
				parts = append(parts, i18n.F("status.root", s.Remote.Path))
			}
		}
	} else {
		parts = append(parts, i18n.T("conn.none"))
	}
	n, rate := u.queue.Active()
	if n > 0 {
		parts = append(parts, i18n.F("status.transfers", n, i18n.Rate(rate)))
	}
	if len(u.tunnels) > 0 {
		parts = append(parts, i18n.Plural("status.tunnels", len(u.tunnels)))
	}
	txt := ""
	for i, p := range parts {
		if i > 0 {
			txt += "  •  "
		}
		txt += p
	}
	return th.Inset(0, 16, 0, 16).Layout(gtx, func(gtx C) D {
		return th.Row(gtx, layout.Middle,
			rigid(func(gtx C) D { return layout.Center.Layout(gtx, func(gtx C) D { return dot(gtx, col, 8) }) }),
			spacerW(8),
			flexed(1, func(gtx C) D {
				return layout.Center.Layout(gtx, func(gtx C) D {
					return Fill(gtx, func(gtx C) D { return th.Text(gtx, 12, txt, th.P.TextSec, false) })
				})
			}),
			rigid(func(gtx C) D {
				return layout.Center.Layout(gtx, func(gtx C) D {
					return th.Text(gtx, 12, i18n.T("app.name")+" "+versionString(), th.P.TextMuted, false)
				})
			}),
		)
	})
}

func authName(s string) string {
	switch s {
	case "ssh-ed25519":
		return "Ed25519"
	case "ssh-rsa":
		return "RSA"
	case "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521":
		return "ECDSA"
	case "password":
		return i18n.T("auth.password")
	case "agent":
		return i18n.T("auth.agent")
	}
	return s
}

// layoutToast draws the transient message pill.
func (u *UI) layoutToast(gtx C) {
	t := u.toast
	if t.msg == "" || u.now.After(t.until) {
		u.toast = toastState{}
		return
	}
	gtx.Execute(op.InvalidateCmd{At: t.until})
	th := u.th
	bottom := unit.Dp(24)
	if u.class == compact && !fullScreenPage(u.page) {
		bottom = 96
		if u.page == PageFiles && u.active != nil && !u.active.onLocal && !u.phoneSelecting() {
			bottom = 152 // above the terminal button
		}
	}
	if u.class == expanded {
		bottom = 52
	}
	layout.Inset{Bottom: bottom}.Layout(gtx, func(gtx C) D {
		return layout.S.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X-gtx.Dp(32), gtx.Dp(520))
			gtx.Constraints.Min.X = 0 // as wide as the text
			bg, fg := rgb(0x263238), rgb(0xFFFFFF)
			if th.Dark {
				bg, fg = rgb(0xE5EBED), rgb(0x10171A)
			}
			if t.err {
				bg, fg = th.P.Danger, rgb(0xFFFFFF)
			}
			return box(gtx, 22, bg, color.NRGBA{}, func(gtx C) D {
				return th.Inset(11, 18, 11, 16).Layout(gtx, func(gtx C) D {
					textMax := gtx.Constraints.Max.X - gtx.Dp(28) // beside the icon
					return th.Row(gtx, layout.Middle,
						rigid(func(gtx C) D {
							ic := Icon(icInfo)
							if t.err {
								ic = icError
							}
							return th.Inset(0, 10, 0, 0).Layout(gtx, func(gtx C) D { return drawIcon(gtx, ic, 18, fg) })
						}),
						rigid(func(gtx C) D {
							gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, textMax)
							l := th.Label(14, t.msg, fg, false)
							l.MaxLines = 3
							return l.Layout(gtx)
						}),
					)
				})
			})
		})
	})
}

// topSearch looks for servers: on the home page, and from pages that have
// nothing to search by going there. On the file pages the box filters files.
func (u *UI) topSearch(gtx C) {
	f, h := u.shell.search, &u.home
	for {
		ev, ok := f.Editor.Update(gtx)
		if !ok {
			return
		}
		switch ev.(type) {
		case widget.ChangeEvent:
			if f.Text() == "" {
				continue
			}
			switch u.page {
			case PageHome:
				h.tab = 1
			case PageTerminal, PageKeys, PageTunnels, PageFavorites, PageTransfers, PageSettings, PageServices, PageService:
				h.tab = 1
				u.navigateRoot(PageHome)
				u.shell.searchPage = PageHome
			}
		case widget.SubmitEvent: // Enter opens the first server found
			if hosts := h.servers(u); u.page == PageHome && f.Text() != "" && len(hosts) > 0 {
				u.browse(hosts[0], "")
			}
		}
	}
}

// leaveSearch takes the keyboard from the search box when a dialog opens,
// since what is typed next is not meant for it, and ends the search when the
// page changes.
func (u *UI) leaveSearch(gtx C) {
	f := u.shell.search
	if f == nil {
		return
	}
	moved := u.page != u.shell.searchPage
	u.shell.searchPage = u.page
	if moved && f.Editor.Len() > 0 {
		f.Editor.SetText("")
	}
	if (moved || u.modal != nil) && gtx.Focused(&f.Editor) {
		gtx.Execute(key.FocusCmd{})
	}
}

// clearSearch ends a search (Esc).
func (u *UI) clearSearch(gtx C) bool {
	f := u.shell.search
	if u.class != expanded || f == nil || f.Editor.Len() == 0 && !gtx.Focused(&f.Editor) {
		return false
	}
	f.Editor.SetText("")
	gtx.Execute(key.FocusCmd{})
	return true
}

// currentBrowser is the pane that search applies to.
func (u *UI) currentBrowser() *Browser {
	s := u.active
	if s == nil {
		return nil
	}
	if u.class != expanded {
		return u.phonePane()
	}
	if v := s.panes; u.local != nil && u.page == PageFiles &&
		!v.hides(true) && (s.onLocal || v.hides(false)) {
		return u.local
	}
	return s.Remote
}

// phonePane is the file list a phone shows: the server's, or with the switch on
// Local the device's own.
func (u *UI) phonePane() *Browser {
	if s := u.active; s.onLocal && u.local != nil && u.page == PageFiles {
		return u.local
	}
	return u.active.Remote
}

// openTerminalPage shows the terminal for the active session, opening a shell
// if needed, or asks which host to use.
func (u *UI) openTerminalPage() {
	s := u.active
	if s != nil && len(s.Terms) > 0 { // also after a drop: the page has Retry
		u.showTerminal()
		s.activeTerm().RequestFocus(false) // typing goes there now
		return
	}
	if s != nil && s.connected() {
		dir := ""
		if s.Remote != nil {
			dir = s.Remote.Path
		}
		s.showShell(dir)
		return
	}
	if u.class != compact {
		u.navigateRoot(PageTerminal)
		return
	}
	u.pickHost(i18n.T("term.pickhost"), func(h storeHost) {
		u.connect(h, func(s *Session) { s.openTerminal("", true) })
	})
}

// icLinkNodes draws the "connections" glyph from the mockup (two linked nodes).
type icLinkNodes struct{}

func (icLinkNodes) Layout(gtx C, c color.NRGBA) D {
	sz := gtx.Constraints.Min.X
	if sz == 0 {
		sz = gtx.Dp(24)
	}
	s := float32(sz)
	w := s * 0.09
	r := int(s * 0.13)
	strokeRRect(gtx, image.Rect(int(s*0.12), int(s*0.12), int(s*0.12)+2*r, int(s*0.12)+2*r), r, w, c)
	strokeRRect(gtx, image.Rect(int(s*0.88)-2*r, int(s*0.88)-2*r, int(s*0.88), int(s*0.88)), r, w, c)
	// S-shaped connector.
	x0, y0 := int(s*0.12)+2*r, int(s*0.12)+r
	fill(gtx, image.Rect(x0, y0-int(w/2), int(s*0.62), y0+int(w/2)+1), c)
	fill(gtx, image.Rect(int(s*0.62)-int(w/2), y0, int(s*0.62)+int(w/2)+1, int(s*0.5)), c)
	fill(gtx, image.Rect(int(s*0.38), int(s*0.5)-int(w/2), int(s*0.62)+int(w/2), int(s*0.5)+int(w/2)+1), c)
	fill(gtx, image.Rect(int(s*0.38)-int(w/2), int(s*0.5), int(s*0.38)+int(w/2)+1, int(s*0.88)-r), c)
	fill(gtx, image.Rect(int(s*0.38)-int(w/2), int(s*0.88)-r-int(w/2), int(s*0.88)-2*r, int(s*0.88)-r+int(w/2)+1), c)
	return D{Size: image.Pt(sz, sz)}
}
