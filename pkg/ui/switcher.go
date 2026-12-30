package ui

import (
	"cmp"
	"image"
	"image/color"
	"path"
	"slices"
	"strings"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// Moving between the open servers: tabs in the top bar (a strip over the files
// on phones), a list with a search for more than fit there, and Ctrl+Tab.

// serverTabs is what the tabs remember. Closed sessions are taken out by
// Session.close, so that they can be freed.
type serverTabs struct {
	slots []*Session // the ones shown; a tab keeps its place

	seq  uint64   // counts changes of the front server, for Session.used
	last *Session // the front one when seq was raised

	// While Ctrl is held after Ctrl+Tab: the servers by last use, and the one reached.
	cycle   []*Session
	cycleAt int
	cycled  time.Time

	drag      tabDrag
	all, lost widget.Clickable
	strip     widget.List
	stripFor  *Session // the strip was scrolled to it
}

func (b *serverTabs) forget(s *Session) {
	b.slots = slices.DeleteFunc(b.slots, func(x *Session) bool { return x == s })
	b.cycle = nil
	if b.drag.s == s {
		b.drag.stop()
	}
	if b.last == s {
		b.last = nil
	}
	if b.stripFor == s {
		b.stripFor = nil
	}
}

// noteUse keeps the order of use. Servers passed with Ctrl+Tab don't count
// until Ctrl is released.
func (u *UI) noteUse() {
	b := &u.tabs
	if b.cycle != nil && (u.active != b.cycle[b.cycleAt] || u.now.Sub(b.cycled) > 5*time.Second) {
		b.cycle = nil
	}
	if b.cycle != nil || u.active == b.last {
		return
	}
	b.last = u.active
	if u.active != nil {
		b.seq++
		u.active.used = b.seq
	}
}

// byUse is the open servers, the last used one first.
func (u *UI) byUse() []*Session {
	out := slices.Clone(u.sessions)
	slices.SortStableFunc(out, func(a, b *Session) int { return cmp.Compare(b.used, a.used) })
	return out
}

// cycleServers goes to the server used before this one (by = 1), and further
// back with each call until Ctrl is released.
func (u *UI) cycleServers(by int) {
	b := &u.tabs
	if len(u.sessions) < 2 {
		return
	}
	if b.cycle == nil {
		b.cycle, b.cycleAt = u.byUse(), 0
	}
	at := (b.cycleAt + by + len(b.cycle)) % len(b.cycle)
	b.cycled = u.now
	if u.switchTo(b.cycle[at]) {
		b.cycleAt = at
	}
}

// switchTo brings an open server to the front on the page in use, and reports
// whether it could: unsaved text is asked about first.
func (u *UI) switchTo(s *Session) bool {
	if u.active == s && (u.page == PageFiles || u.page == PageTerminal) {
		return true
	}
	if u.keepEditor(func() { u.switchTo(s) }) {
		return false
	}
	t := u.frontTerm()
	typing := t != nil && t.Focused()
	switch u.page {
	case PageFiles, PageTerminal:
	case PageServices:
		if s.connected() && u.proFeatures() {
			u.openServices(s)
			return true
		}
		fallthrough
	default:
		u.navigateRoot(PageFiles)
	}
	u.active = s
	if u.mobile() {
		return true
	}
	if t := s.activeTerm(); typing && t != nil {
		t.RequestFocus(false)
	} else if s.Remote != nil && u.page == PageFiles {
		s.Remote.focusPane()
	}
	return true
}

// down reports that s has no working connection now.
func (s *Session) down() bool {
	switch s.State {
	case sFailed, sClosed:
		return true
	case sConnecting:
		return s.retrying
	}
	return s.waiting()
}

func (u *UI) downCount() int {
	n := 0
	for _, s := range u.sessions {
		if s.down() {
			n++
		}
	}
	return n
}

// busyHosts are the servers with transfers under way, by the name jobs have.
func (u *UI) busyHosts() map[string]bool {
	out := map[string]bool{}
	if n, _ := u.queue.Active(); n == 0 {
		return out
	}
	for _, j := range u.queue.Jobs() {
		if j.State == sftpx.Queued || j.State == sftpx.Running {
			out[j.Host] = true
		}
	}
	return out
}

// busyCopy counts a paste under way with s (nil: local files) until done is called.
func (s *Session) busyCopy() (done func()) {
	if s == nil {
		return func() {}
	}
	s.copying.Add(1)
	return func() { s.copying.Add(-1) }
}

func (s *Session) transferring(busy map[string]bool) bool {
	return s.copying.Load() > 0 || busy[s.Host.Title()]
}

// askClose disconnects from s, after asking if that would cut something off.
func (u *UI) askClose(s *Session) {
	if u.page == PageEditor && u.editorScr.b != nil && u.editorScr.b.sess == s && u.keepEditor(func() { u.askClose(s) }) {
		return
	}
	why := u.inUse(s, u.busyHosts())
	if len(why) == 0 {
		s.close()
		return
	}
	u.confirm(i18n.F("sess.disconnect", s.Host.Title()), strings.Join(why, "\n"), i18n.T("hosts.disconnect"), true, func() {
		if u.hasSession(s) {
			s.close()
		}
	})
}

// askCloseAll closes several servers with their tabs. It asks once if something
// goes on in some of them, naming those.
func (u *UI) askCloseAll(list []*Session) {
	if e := u.editorScr.b; u.page == PageEditor && e != nil && slices.Contains(list, e.sess) && u.keepEditor(func() { u.askCloseAll(list) }) {
		return
	}
	const most = 5
	var why []string
	busy, n := u.busyHosts(), 0
	for _, s := range list {
		if w := u.inUse(s, busy); len(w) > 0 {
			if n++; n <= most {
				why = append(why, "• "+i18n.Keep(s.Host.Title())+": "+strings.Join(w, " "))
			}
		}
	}
	shut := func() {
		for _, s := range list {
			if u.hasSession(s) {
				s.close()
			}
		}
	}
	if n == 0 {
		shut()
		return
	}
	if n > most {
		why = append(why, i18n.F("hosts.andmore", n-most))
	}
	u.confirm(i18n.F("cat.disconnectall", len(list)), strings.Join(why, "\n"), i18n.T("hosts.disconnect"), true, shut)
}

// inUse is what closing s would stop, in words.
func (u *UI) inUse(s *Session, busy map[string]bool) (why []string) {
	if s.down() {
		return nil
	}
	if s.transferring(busy) {
		why = append(why, i18n.T("close.transfers"))
	}
	for _, tab := range s.Terms {
		if cmd, _ := tab.t.LeftOff(); cmd != "" && tab.t.Alive() {
			why = append(why, i18n.F("close.running", i18n.Keep(cutAt(cmd, 60))))
			break
		}
	}
	for _, rt := range u.tunnels {
		if rt.sess == s {
			why = append(why, i18n.T("close.tunnel"))
			break
		}
	}
	return why
}

func cutAt(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// --- tabs ---------------------------------------------------------------------

// fitTabs brings slots to room places: every server if they fit, else the ones
// used last. Tabs stay where they are; one that comes takes the place of the
// one that wasn't used for longest.
func (u *UI) fitTabs(room int) []*Session {
	b := &u.tabs
	room = min(max(room, 1), len(u.sessions))
	oldest := func() int {
		at := -1
		for i, s := range b.slots {
			if s == u.active {
				continue
			}
			if at < 0 || s.pinned != b.slots[at].pinned && !s.pinned || s.pinned == b.slots[at].pinned && s.used < b.slots[at].used {
				at = i
			}
		}
		return at
	}
	for len(b.slots) > room {
		i := oldest()
		if i < 0 {
			break
		}
		b.slots = slices.Delete(b.slots, i, i+1)
	}
	if u.active != nil && !slices.Contains(b.slots, u.active) && len(b.slots) >= room {
		if i := oldest(); i >= 0 {
			b.slots[i] = u.active
		}
	}
	if len(b.slots) < room {
		in := make(map[*Session]bool, len(b.slots))
		for _, s := range b.slots {
			in[s] = true
		}
		var rest []*Session
		for _, s := range u.sessions {
			if !in[s] {
				rest = append(rest, s)
			}
		}
		if len(b.slots)+len(rest) > room { // not all: the ones used last, and what is pinned
			slices.SortStableFunc(rest, func(a, b *Session) int {
				if a.pinned != b.pinned {
					if a.pinned {
						return -1
					}
					return 1
				}
				return cmp.Compare(b.used, a.used)
			})
			if i := slices.Index(rest, u.active); i > 0 {
				rest = slices.Insert(slices.Delete(rest, i, i+1), 0, u.active)
			}
			rest = rest[:room-len(b.slots)]
		}
		b.slots = append(b.slots, rest...)
	}
	return b.slots
}

func (u *UI) tabClicks(gtx C, tabs []*Session) {
	for _, s := range slices.Clone(tabs) {
		if s.tabSel.Clicked(gtx) && !u.tabs.drag.moved { // the end of a drag is no click
			if s == u.active && u.page == PageFiles && u.tabsOnTop() {
				u.serverMenu(s)
			} else {
				u.switchTo(s)
			}
			gtx.Execute(op.InvalidateCmd{})
		}
		if rightClicked(gtx, &s.tabCtx) {
			u.serverMenu(s)
		}
		if s.tabCls.Clicked(gtx) {
			u.askClose(s)
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	b := &u.tabs
	if b.all.Clicked(gtx) {
		u.openSwitcher(swAll)
	}
	if b.lost.Clicked(gtx) {
		u.openSwitcher(swLost)
	}
}

// Widths of a tab in the top bar (dp).
const tabMinW, tabMaxW = 132, 220

// topTabs are the open servers in the bar at the top of a desktop window.
func (u *UI) topTabs(gtx C) D {
	th, b := u.th, &u.tabs
	b.drag.events(gtx, u)
	u.tabClicks(gtx, b.slots)
	if len(u.sessions) == 0 {
		return D{Size: gtx.Constraints.Min}
	}
	avail, gap := gtx.Constraints.Max.X, gtx.Dp(4)
	n := len(u.sessions)
	minW := gtx.Dp(tabMinW) + gap
	h := gtx.Constraints.Max.Y
	tail := func(C) D { return D{} }
	if n*minW > avail {
		down := u.downCount()
		tail = func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				rigid(func(gtx C) D { return allChip(gtx, th, &b.all, n, th.P.SurfaceAlt, th.P.Text) }),
				rigid(func(gtx C) D {
					if down == 0 {
						return D{}
					}
					return th.Inset(0, 0, 0, 4).Layout(gtx, func(gtx C) D { return lostChip(gtx, th, &b.lost, down) })
				}),
			)
		}
	}
	gtx.Constraints.Min = image.Point{}
	m := op.Record(gtx.Ops)
	td := tail(gtx)
	call := m.Stop()
	room := max(1, (avail-td.Size.X)/minW)
	tabs := u.fitTabs(room)
	w := min(gtx.Dp(tabMaxW), (avail-td.Size.X)/len(tabs)-gap)
	gtx.Constraints.Min.X = avail // or what follows would move up to the last tab
	return th.Row(gtx, layout.Middle,
		rigid(func(gtx C) D { return u.tabRow(gtx, image.Pt(w, h), gap) }),
		rigid(func(C) D {
			call.Add(gtx.Ops)
			return td
		}),
	)
}

func tabColors(th *Theme, active, critical bool) (bg, border, fg color.NRGBA) {
	switch {
	case critical && active:
		return th.P.DangerSoft, th.P.Danger, th.P.Danger
	case critical:
		return color.NRGBA{}, withAlpha(th.P.Danger, 0x80), th.P.Danger
	case active:
		return th.P.PrimarySoft, th.P.Primary, th.P.Text
	}
	return color.NRGBA{}, th.P.Border, th.P.TextSec
}

func (u *UI) serverTab(gtx C, s *Session, size image.Point) D {
	th := u.th
	critical, open := u.critical(s), false // open: the page shows this server
	if s == u.active {
		switch u.page {
		case PageFiles, PageTerminal, PageServices, PageService, PageEditor:
			open = true
		}
	}
	bg, fg := color.NRGBA{}, th.P.TextSec
	switch {
	case critical && open:
		bg, fg = th.P.DangerSoft, th.P.Danger
	case critical:
		fg = th.P.Danger
	case open:
		bg, fg = th.P.Bg, th.P.Text
	case s == u.tabs.drag.s: // over the others
		bg = th.P.Surface
	case s.tabSel.Hovered():
		bg = withAlpha(th.P.Text, 0x10)
	}
	top := gtx.Dp(tabTop)
	defer op.Offset(image.Pt(0, top)).Push(gtx.Ops).Pop()
	size.Y -= top // the rest above moves the window
	gtx.Constraints = layout.Exact(size)
	contextArea(gtx, &s.tabCtx, func(gtx C) D {
		if bg.A > 0 {
			topTab(gtx, image.Rectangle{Max: size}, bg)
		}
		d := clickUnder(gtx, &s.tabSel, func(gtx C) D {
			return th.Inset(0, 4, 0, 12).Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min = gtx.Constraints.Max
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D { return dot(gtx, sessColor(th, s), 8) }),
					spacerW(8),
					flexed(1, func(gtx C) D { return th.Name(gtx, 13, s.Host.Title(), fg, open) }),
					rigid(func(gtx C) D {
						switch {
						case critical:
							return drawIcon(gtx, icWarning, 14, th.P.Danger)
						case s.pinned:
							return drawIcon(gtx, icPin, 14, th.P.TextMuted)
						}
						return D{}
					}),
					rigid(func(gtx C) D {
						return tipButton(gtx, th, &s.tabCls, icClose, 14, 26, th.P.TextSec, i18n.T("hosts.disconnect"))
					}),
				)
			})
		})
		focusRing(gtx, th, &s.tabSel, d.Size, 10)
		return d
	})
	tooltip(gtx, th, &s.tabSel, size, hostLabel(s.Host), false)
	return D{Size: image.Pt(size.X, size.Y+top)}
}

func allChip(gtx C, th *Theme, click *widget.Clickable, n int, bg, fg color.NRGBA) D {
	return pressable(gtx, th, click, 10, func(gtx C) D {
		return box(gtx, 10, bg, color.NRGBA{}, func(gtx C) D {
			return th.Inset(9, 6, 9, 10).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D { return th.Text(gtx, 13, i18n.F("sw.alln", n), fg, false) }),
					rigid(func(gtx C) D { return drawIcon(gtx, icExpand, 16, th.P.TextMuted) }),
				)
			})
		})
	})
}

func lostChip(gtx C, th *Theme, click *widget.Clickable, n int) D {
	return pressable(gtx, th, click, 10, func(gtx C) D {
		return box(gtx, 10, th.P.DangerSoft, color.NRGBA{}, func(gtx C) D {
			return th.Inset(9, 10, 9, 10).Layout(gtx, func(gtx C) D {
				return th.Text(gtx, 13, i18n.F("sw.lostn", n), th.P.Danger, true)
			})
		})
	})
}

// stripTabs is how many servers the strip of a phone has room for, scrolling.
const stripTabs = 8

// serverStrip shows the open servers in a row on phones and tablets; dark is
// for the terminal page.
func (u *UI) serverStrip(gtx C, dark bool) D {
	th, b := u.th, &u.tabs
	if len(u.sessions) == 0 || u.tabsOnTop() {
		return D{}
	}
	u.tabClicks(gtx, b.slots)
	tabs := u.fitTabs(stripTabs)
	n := len(tabs)
	if len(u.sessions) > n {
		n++
	}
	if b.stripFor != u.active {
		b.stripFor = u.active
		if i := slices.Index(tabs, u.active); i >= 0 {
			if p := b.strip.Position; i < p.First || i >= p.First+p.Count-1 {
				b.strip.ScrollTo(max(0, i-1))
			}
		}
	}
	h := gtx.Dp(44)
	gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = 0, h
	d := th.HList(gtx, &b.strip, n, func(gtx C, i int) D {
		start := unit.Dp(0)
		if i == 0 {
			start = 16
		}
		return th.Inset(0, 8, 8, start).Layout(gtx, func(gtx C) D {
			if i == len(tabs) {
				if dark {
					return allChip(gtx, th, &b.all, len(u.sessions), th.P.TermChromeHi, th.P.TermChromeText)
				}
				return allChip(gtx, th, &b.all, len(u.sessions), th.P.SurfaceAlt, th.P.Text)
			}
			s := tabs[i]
			critical := u.critical(s)
			open := s == u.active && u.page != PageHome // the page shows this server
			bg, border, fg := tabColors(th, open, critical)
			closeC := th.P.TextSec
			if dark {
				closeC = th.P.TermChromeText
				if bg, fg = (color.NRGBA{}), th.P.TermChromeMuted; open {
					bg, fg = th.P.TermChromeHi, th.P.TermChromeText
				}
				if !open && !critical {
					border = th.P.TermChromeBorder
				}
			}
			return pressable(gtx, th, &s.tabSel, 18, func(gtx C) D {
				return box(gtx, 18, bg, border, func(gtx C) D {
					gtx.Constraints.Min = image.Pt(0, gtx.Dp(36))
					gtx.Constraints.Max.X = gtx.Dp(190)
					// Not on every tab: a tap that switches must not close by mistake.
					closes := s == u.active || s.down()
					end := unit.Dp(14)
					if closes {
						end = 2
					}
					return th.Inset(0, end, 0, 12).Layout(gtx, func(gtx C) D {
						return th.Row(gtx, layout.Middle,
							rigid(func(gtx C) D { return dot(gtx, sessColor(th, s), 8) }),
							spacerW(7),
							rigid(func(gtx C) D {
								gtx.Constraints.Max.X = gtx.Dp(130)
								return th.Text(gtx, 13, i18n.Keep(s.Host.Title()), fg, open)
							}),
							rigid(func(gtx C) D { return criticalMark(gtx, th, critical) }),
							rigid(func(gtx C) D {
								if !closes {
									return D{}
								}
								return iconButtonSized(gtx, th, &s.tabCls, icClose, 16, 36, closeC)
							}),
						)
					})
				})
			})
		})
	})
	return D{Size: image.Pt(gtx.Constraints.Max.X, max(d.Size.Y, h))}
}

// serverItems is what can be done with an open server; titled: its name is the
// menu's title.
func (u *UI) serverItems(s *Session, titled bool) []MenuItem {
	var out []MenuItem
	if s.down() {
		out = append(out, MenuItem{Icon: icRefresh, Label: i18n.T("sw.reconnect"), Action: s.reopen})
	}
	if s.connected() {
		out = append(out, MenuItem{Icon: icBolt, Label: i18n.T("svc.title"), Action: func() { u.openServices(s) }})
	}
	if h, ok := u.data.Host(s.Host.ID); ok && u.proFeatures() {
		out = append(out, MenuItem{Icon: icLabel, Label: i18n.T("cat.move"), Action: func() {
			u.pickCategory(h.Title(), h.Category, func(id string) { u.setCategory(h.ID, id) })
		}})
	}
	if len(u.sessions) > 1 {
		label := i18n.T("sw.pin")
		if s.pinned {
			label = i18n.T("sw.unpin")
		}
		out = append(out, MenuItem{Icon: icPin, Label: label, Selected: s.pinned, Action: func() { s.pinned = !s.pinned }})
	}
	leave := i18n.T("hosts.disconnect")
	if !titled {
		leave = i18n.F("sess.disconnect", s.Host.Title())
	}
	return append(out, MenuItem{Icon: icPower, Label: leave, Danger: true, Action: func() { u.askClose(s) }})
}

func (u *UI) serverMenu(s *Session) {
	m := &Menu{Title: s.Host.Title(), Subtitle: i18n.Dots(i18n.Keep(s.Host.Label()), sessStateText(s)), Items: u.serverItems(s, true)}
	u.openModal(m)
}

func (u *UI) switchItem() MenuItem {
	return MenuItem{Icon: icServer, Label: i18n.T("sw.title"), Keys: keyLabel("Shift+K"), Action: func() { u.openSwitcher(swAll) }}
}

// --- list -----------------------------------------------------------------------

const (
	swAll = iota
	swLost
	swXfer
	swTerm
)

// switcher is the search: the open servers, and below them the saved ones and
// the favorite folders.
type switcher struct {
	field  *Field
	filter int
	chips  [4]widget.Clickable
	list   widget.List
	folds  map[string]*widget.Clickable
	rows   map[swKey]*swRowW
	cur    swKey // the row Enter opens
	query  string
	moved  bool // by the keys: scroll to it
	ready  bool // the field got the keyboard
	begun  bool // rows were built once

	reconnect, closeBtn widget.Clickable

	pick func(storeHost) // what to do with a server, nil = show its files
}

// swKey is a row: a server can be in more than one section.
type swKey struct {
	s   *Session
	sec int
	id  string // of a saved server or a favorite folder, if s is nil
}

func (k swKey) item() bool { return k.s != nil || k.id != "" }

type swRowW struct{ sel, cls widget.Clickable }

type swRow struct {
	swKey
	title string // of a section, or of a saved server or folder
	sub   string // its address or path
	n     int
	cat   string // of a section that folds
	fold  bool   // it is folded
	can   bool   // it folds
}

const (
	secLost = iota
	secRecent
	secAll
	secSaved
	secPlaces
)

func (u *UI) openSwitcher(filter int) {
	if len(u.sessions) == 0 {
		if len(u.data.Hosts) == 0 {
			return
		}
		filter = swAll
	}
	u.openModal(newSwitcher(filter))
}

func newSwitcher(filter int) *switcher {
	sw := &switcher{field: newField("", true), filter: filter, rows: map[swKey]*swRowW{}, folds: map[string]*widget.Clickable{}}
	sw.field.Hint = i18n.T("sw.search")
	return sw
}

// openConnect chooses a server to connect to, in the same list.
func (u *UI) openConnect(pick func(storeHost)) {
	if len(u.data.Hosts) == 0 {
		u.startNewHost()
		return
	}
	u.openSwitcher(swAll)
	u.modal.(*switcher).pick = pick
}

func (u *UI) connectTerminal(h storeHost) {
	u.connect(h, func(s *Session) { s.openTerminal("", true) })
}

func (sw *switcher) row(k swKey) *swRowW {
	r := sw.rows[k]
	if r == nil {
		r = new(swRowW)
		sw.rows[k] = r
	}
	return r
}

// build is the rows to show.
func (sw *switcher) build(u *UI, busy map[string]bool, counts *[4]int) []swRow {
	rows := sw.openRows(u, busy, counts)
	if sw.filter != swAll {
		return rows
	}
	saved := sw.savedRows(u)
	if len(saved) > 0 && len(rows) > 0 && rows[0].item() {
		head := swRow{swKey: swKey{sec: secAll}, title: i18n.T("sw.open"), n: len(rows)}
		if sw.section(u, &head, store.FoldOpen) {
			rows = nil
		}
		rows = append([]swRow{head}, rows...)
	}
	return append(rows, saved...)
}

// section makes head one that folds, and reports whether it is folded. While
// something is typed, all that is found shows.
func (sw *switcher) section(u *UI, head *swRow, id string) bool {
	if strings.TrimSpace(sw.field.Text()) != "" {
		return false
	}
	head.cat, head.can, head.fold = id, true, store.FoldedIn(u.data.Settings.SwitchFolds, id)
	return head.fold
}

// savedRows are the servers that aren't open, and the saved folders.
func (sw *switcher) savedRows(u *UI) []swRow {
	words := strings.Fields(strings.ToLower(sw.field.Text()))
	match := func(texts ...string) bool {
		if len(words) == 0 {
			return true
		}
		text := strings.ToLower(strings.Join(texts, " "))
		return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
	}
	open := make(map[string]bool, len(u.sessions))
	for _, s := range u.sessions {
		open[s.Host.ID] = true
	}
	pro, names := u.proFeatures(), make(map[string]string, len(u.data.Hosts))
	var out []swRow
	section := func(sec int, title, fold string, rows []swRow) {
		if len(rows) == 0 {
			return
		}
		head := swRow{swKey: swKey{sec: sec}, title: title, n: len(rows)}
		folded := sw.section(u, &head, fold)
		if out = append(out, head); !folded {
			out = append(out, rows...)
		}
	}
	var rows []swRow
	for _, h := range u.data.Hosts {
		names[h.ID] = h.Title()
		if open[h.ID] {
			continue
		}
		cat := ""
		if c, ok := u.data.Category(h.Category); ok && pro {
			cat = c.Name
		}
		if match(h.Title(), h.Label(), cat) {
			rows = append(rows, swRow{swKey: swKey{sec: secSaved, id: h.ID}, title: h.Title(), sub: h.Label()})
		}
	}
	if len(words) > 0 || !store.FoldedIn(u.data.Settings.SwitchFolds, store.FoldSaved) {
		slices.SortStableFunc(rows, func(a, b swRow) int { return nameCmp(a.title, b.title) })
	}
	section(secSaved, i18n.T("sw.saved"), store.FoldSaved, rows)
	rows = nil
	for _, b := range u.data.Bookmarks {
		if host, ok := names[b.HostID]; ok && pro && match(b.Name, b.Path, host) {
			rows = append(rows, swRow{swKey: swKey{sec: secPlaces, id: b.ID}, title: path.Base(b.Path), sub: i18n.Dots(i18n.Keep(b.Path), i18n.Keep(host))})
		}
	}
	section(secPlaces, i18n.T("fold.title"), store.FoldFolders, rows)
	return out
}

func (sw *switcher) openRows(u *UI, busy map[string]bool, counts *[4]int) []swRow {
	words := strings.Fields(strings.ToLower(sw.field.Text()))
	cats := map[string]string{}
	byCat := u.proFeatures() && len(u.data.Categories) > 0
	if byCat {
		for _, c := range u.data.Categories {
			cats[c.ID] = c.Name
		}
	}
	var found []*Session
	for _, s := range u.sessions {
		is := [4]bool{true, s.down(), s.transferring(busy), len(s.Terms) > 0}
		for i, ok := range is {
			if ok {
				counts[i]++
			}
		}
		if !is[sw.filter] {
			continue
		}
		if len(words) > 0 {
			text := strings.ToLower(s.Host.Title() + " " + s.Host.Label() + " " + cats[u.categoryOf(s)])
			if slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
				continue
			}
		}
		found = append(found, s)
	}
	var out []swRow
	section := func(sec int, title, fold string, list []*Session) {
		if len(list) == 0 {
			return
		}
		head := swRow{swKey: swKey{sec: sec}, title: title, n: len(list)}
		folded := fold != "" && sw.section(u, &head, fold)
		if out = append(out, head); folded {
			return
		}
		for _, s := range list {
			out = append(out, swRow{swKey: swKey{s: s, sec: sec}})
		}
	}
	if sw.filter == swLost && len(words) == 0 {
		section(secLost, i18n.T("sw.attention"), "", found)
		return out
	}
	if len(words) > 0 || sw.filter != swAll {
		for _, s := range found {
			out = append(out, swRow{swKey: swKey{s: s, sec: secAll}})
		}
		return out
	}
	var down []*Session
	for _, s := range found {
		if s.down() {
			down = append(down, s)
		}
	}
	section(secLost, i18n.T("sw.attention"), "", down) // always shown
	if len(found) > 8 {
		var recent []*Session
		for _, s := range u.byUse() {
			if s != u.active && s.used > 0 && !s.down() && len(recent) < 5 {
				recent = append(recent, s)
			}
		}
		section(secRecent, i18n.T("sw.recent"), store.FoldRecent, recent)
	}
	if !byCat {
		if len(out) == 0 {
			for _, s := range found {
				out = append(out, swRow{swKey: swKey{s: s, sec: secAll}})
			}
			return out
		}
		section(secAll, i18n.T("sw.open"), store.FoldOpen, slices.DeleteFunc(found, (*Session).down))
		return out
	}
	groups := map[string][]*Session{}
	for _, s := range found {
		id := u.categoryOf(s)
		groups[id] = append(groups[id], s)
	}
	group := func(id, name string) {
		if len(groups[id]) == 0 {
			return
		}
		fold := store.FoldedIn(u.data.Settings.SwitchFolds, id)
		out = append(out, swRow{swKey: swKey{sec: secAll}, title: name, n: len(groups[id]), cat: id, fold: fold, can: true})
		if fold {
			return
		}
		for _, s := range groups[id] {
			out = append(out, swRow{swKey: swKey{s: s, sec: secAll}})
		}
	}
	group("", i18n.T("cat.none"))
	for _, c := range u.data.SortedCategories() {
		group(c.ID, c.Name)
	}
	return out
}

// categoryOf is the category s is in now, "" if none.
func (u *UI) categoryOf(s *Session) string {
	h, ok := u.data.Host(s.Host.ID)
	if !ok {
		return ""
	}
	if _, ok := u.data.Category(h.Category); !ok {
		return ""
	}
	return h.Category
}

// step moves the marked row by d servers.
func (sw *switcher) step(rows []swRow, d int) {
	at, by := sw.at(rows), 1
	if d < 0 {
		by = -1
	}
	for i := at + by; i >= 0 && i < len(rows) && d != 0; i += by {
		if rows[i].item() {
			sw.cur, sw.moved = rows[i].swKey, true
			d -= by
		}
	}
}

func (sw *switcher) at(rows []swRow) int {
	return slices.IndexFunc(rows, func(r swRow) bool { return r.item() && r.swKey == sw.cur })
}

func (sw *switcher) open(u *UI, k swKey) {
	u.modal = nil
	switch {
	case k.s != nil:
		if sw.pick != nil {
			sw.pick(k.s.Host)
		} else if u.hasSession(k.s) {
			u.switchTo(k.s)
		}
	case k.sec == secSaved:
		if h, ok := u.data.Host(k.id); ok && sw.pick != nil {
			sw.pick(h)
		} else if ok {
			u.browse(h, "")
		}
	case k.sec == secPlaces:
		for _, b := range u.data.Bookmarks {
			if h, ok := u.data.Host(b.HostID); ok && b.ID == k.id {
				u.browse(h, b.Path)
				return
			}
		}
	}
}

func (sw *switcher) Layout(gtx C, u *UI) D {
	th := u.th
	phone := u.class == compact
	if sw.closeBtn.Clicked(gtx) {
		u.modal = nil
		return D{}
	}
	rows, counts, busy, ok := sw.update(gtx, u)
	if !ok {
		return D{}
	}

	if phone {
		size := gtx.Constraints.Max
		gtx.Constraints = layout.Exact(size)
		absorb(gtx, size, sw)
		fill(gtx, image.Rectangle{Max: size}, th.P.Bg)
		return sw.content(gtx, u, rows, counts, busy, true)
	}
	return layout.N.Layout(gtx, func(gtx C) D {
		return layout.Inset{Top: 32, Bottom: 24}.Layout(gtx, func(gtx C) D {
			size := image.Pt(min(gtx.Dp(620), gtx.Constraints.Max.X-gtx.Dp(32)), min(gtx.Dp(unit.Dp(190+swRowH*min(len(rows), 20))), gtx.Dp(640), gtx.Constraints.Max.Y))
			gtx.Constraints = layout.Exact(size)
			absorb(gtx, size, sw)
			return box(gtx, 16, th.P.Surface, th.P.Border, func(gtx C) D {
				return sw.content(gtx, u, rows, counts, busy, false)
			})
		})
	})
}

// update handles what was clicked and typed, and gives the rows to draw.
// ok is false when there is nothing to draw any more.
func (sw *switcher) update(gtx C, u *UI) (rows []swRow, counts [4]int, busy map[string]bool, ok bool) {
	for i := range sw.chips {
		if sw.chips[i].Clicked(gtx) {
			sw.filter = i
		}
	}
	for id, c := range sw.folds {
		if c.Clicked(gtx) {
			st := &u.data.Settings
			st.SwitchFolds = u.data.FoldIn(st.SwitchFolds, !store.FoldedIn(st.SwitchFolds, id), id)
			u.save()
		}
	}
	if sw.reconnect.Clicked(gtx) {
		u.reconnectAll()
	}
	var gone []*Session
	for k, r := range sw.rows {
		if r.sel.Clicked(gtx) {
			sw.open(u, k)
			return nil, counts, nil, false
		}
		if r.cls.Clicked(gtx) {
			gone = append(gone, k.s)
		}
	}
	for _, s := range gone {
		u.askClose(s)
		if u.modal != nil && u.modal != Modal(sw) {
			return nil, counts, nil, false // it asks
		}
	}
	for k := range sw.rows {
		if k.s != nil && !u.hasSession(k.s) {
			delete(sw.rows, k)
		}
	}
	if len(u.sessions) == 0 {
		sw.filter = swAll
		if len(u.data.Hosts) == 0 {
			u.modal = nil
			return nil, counts, nil, false
		}
	}
	if !sw.ready {
		sw.ready = true
		if !u.mobile() {
			gtx.Execute(key.FocusCmd{Tag: &sw.field.Editor})
		}
	}
	busy = u.busyHosts()
	rows = sw.build(u, busy, &counts)
	// Without a marked row (all is folded) the list stays where it was scrolled to.
	if q := sw.field.Text(); q != sw.query || !sw.begun || sw.cur.item() && sw.at(rows) < 0 {
		sw.query, sw.cur, sw.begun = q, swKey{}, true
		sw.step(rows, 1)
		if q == "" && len(u.sessions) > 0 && sw.cur.s == nil {
			sw.cur = swKey{} // the open ones are folded: Enter alone doesn't connect to another
		}
		sw.list.Position = layout.Position{BeforeEnd: true}
	}
	focus := &sw.field.Editor
	for {
		ev, ok := gtx.Event(
			key.Filter{Focus: focus, Name: key.NameUpArrow}, key.Filter{Focus: focus, Name: key.NameDownArrow},
			key.Filter{Focus: focus, Name: key.NamePageUp}, key.Filter{Focus: focus, Name: key.NamePageDown},
			key.Filter{Focus: focus, Name: key.NameReturn}, key.Filter{Focus: focus, Name: key.NameEnter})
		if !ok {
			break
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		switch e.Name {
		case key.NameUpArrow:
			sw.step(rows, -1)
		case key.NameDownArrow:
			sw.step(rows, 1)
		case key.NamePageUp:
			sw.step(rows, -8)
		case key.NamePageDown:
			sw.step(rows, 8)
		default:
			// Only what the marked row showed: the text may have changed since.
			if sw.cur.item() && sw.field.Text() == sw.query {
				sw.open(u, sw.cur)
				return nil, counts, nil, false
			}
		}
	}
	if sw.moved {
		sw.moved = false
		i, p := sw.at(rows), sw.list.Position
		if i > 0 && !rows[i-1].item() {
			i-- // with its title
		}
		if i <= p.First {
			sw.list.ScrollTo(i)
		} else if last := p.First + p.Count - 1; i >= last && p.Count > 2 {
			sw.list.ScrollTo(p.First + i - last + 1)
		}
	}
	return rows, counts, busy, true
}

func (sw *switcher) content(gtx C, u *UI, rows []swRow, counts [4]int, busy map[string]bool, phone bool) D {
	th := u.th
	return th.Inset(12, 0, 8, 0).Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			rigid(func(gtx C) D {
				in := th.Inset(4, 8, 8, 16)
				if phone {
					in = th.Inset(0, 14, 8, 6)
				}
				return in.Layout(gtx, func(gtx C) D {
					if phone {
						return th.Row(gtx, layout.Middle,
							rigid(func(gtx C) D {
								return th.Mirror(gtx, func(gtx C) D { return iconButton(gtx, th, &sw.closeBtn, icBack, th.P.Text) })
							}),
							spacerW(4),
							flexed(1, func(gtx C) D { return sw.field.Layout(gtx, th) }),
						)
					}
					return th.Row(gtx, layout.Middle,
						flexed(1, func(gtx C) D { return sw.field.Layout(gtx, th) }),
						spacerW(4),
						rigid(func(gtx C) D {
							return tipButton(gtx, th, &sw.closeBtn, icClose, 20, 40, th.P.TextSec, i18n.T("action.close"))
						}),
					)
				})
			}),
			rigid(func(gtx C) D {
				if sw.filter == swAll && counts[swLost]+counts[swXfer]+counts[swTerm] == 0 {
					return D{} // nothing to choose from
				}
				return sw.chipRow(gtx, th, counts)
			}),
			flexed(1, func(gtx C) D {
				if len(rows) == 0 {
					return layout.Center.Layout(gtx, func(gtx C) D { return th.Text(gtx, 14, i18n.T("sw.nothing"), th.P.TextSec, false) })
				}
				gtx.Constraints.Min = gtx.Constraints.Max
				return th.List(gtx, &sw.list, len(rows), func(gtx C, i int) D {
					in := th.Inset(0, 8, 0, 8)
					if phone && rows[i].item() {
						in = th.Inset(4, 14, 4, 14)
					}
					return in.Layout(gtx, func(gtx C) D {
						switch r := rows[i]; {
						case !r.item():
							return sw.head(gtx, th, r)
						case r.s == nil:
							return sw.saved(gtx, u, r)
						}
						return sw.server(gtx, u, rows[i].swKey, busy)
					})
				})
			}),
			rigid(func(gtx C) D {
				if phone || u.mobile() {
					return D{}
				}
				return th.Inset(6, 12, 0, 20).Layout(gtx, func(gtx C) D {
					return th.Row(gtx, layout.Middle,
						flexed(1, func(gtx C) D {
							return Fill(gtx, func(gtx C) D { return th.Text(gtx, 12, i18n.T("sw.keys"), th.P.TextMuted, false) })
						}),
					)
				})
			}),
		)
	})
}

func (sw *switcher) chipRow(gtx C, th *Theme, counts [4]int) D {
	labels := [4]string{i18n.T("sw.all"), i18n.T("conn.disconnected"), i18n.T("top.transfers"), i18n.T("nav.terminals")}
	return th.Inset(0, 12, 8, 16).Layout(gtx, func(gtx C) D {
		var row []layout.FlexChild
		for i := range labels {
			if i > 0 && counts[i] == 0 && sw.filter != i {
				continue
			}
			bg, fg := th.P.SurfaceAlt, th.P.TextSec
			if i == swLost && counts[i] > 0 {
				fg = th.P.Danger
			}
			if i == sw.filter {
				bg, fg = th.P.PrimarySoft, th.P.Primary
			}
			row = append(row, rigid(func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				return pressable(gtx, th, &sw.chips[i], 14, func(gtx C) D {
					return box(gtx, 14, bg, color.NRGBA{}, func(gtx C) D {
						return th.Inset(6, 10, 6, 10).Layout(gtx, func(gtx C) D {
							return th.Text(gtx, 12, labels[i]+" "+itoa(counts[i]), fg, i == sw.filter)
						})
					})
				})
			}), spacerW(6))
		}
		return th.Row(gtx, layout.Middle, row...)
	})
}

func (sw *switcher) head(gtx C, th *Theme, r swRow) D {
	draw := func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return th.Inset(10, 12, 6, 12).Layout(gtx, func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				rigid(func(gtx C) D { // where the home page has it
					if !r.can {
						return D{}
					}
					return th.Inset(0, 4, 0, 0).Layout(gtx, func(gtx C) D {
						if r.fold {
							return th.Mirror(gtx, func(gtx C) D { return drawIcon(gtx, icChevron, 22, th.P.TextMuted) })
						}
						return drawIcon(gtx, icExpand, 22, th.P.TextMuted)
					})
				}),
				flexed(1, func(gtx C) D {
					c := th.P.TextSec
					if r.sec == secLost {
						c = th.P.Danger
					}
					return Fill(gtx, func(gtx C) D { return th.Text(gtx, 13, r.title, c, true) })
				}),
				rigid(func(gtx C) D {
					if r.sec != secLost || r.n < 2 {
						return D{}
					}
					return th.Inset(0, 10, 0, 0).Layout(gtx, func(gtx C) D {
						return smallButton(gtx, th, &sw.reconnect, icRefresh, i18n.T("sw.reconnectall"), th.P.Primary)
					})
				}),
				rigid(func(gtx C) D { return th.Text(gtx, 13, itoa(r.n), th.P.TextMuted, false) }),
			)
		})
	}
	if !r.can {
		return draw(gtx)
	}
	c := sw.folds[r.cat]
	if c == nil {
		c = new(widget.Clickable)
		sw.folds[r.cat] = c
	}
	return pressable(gtx, th, c, 10, draw)
}

func (sw *switcher) server(gtx C, u *UI, k swKey, busy map[string]bool) D {
	if u.class == compact {
		return sw.openCard(gtx, u, k, busy)
	}
	th, s, w := u.th, k.s, sw.row(k)
	critical := u.critical(s)
	h := sw.rowH(gtx, u)
	gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))
	return pressable(gtx, th, &w.sel, 10, func(gtx C) D {
		if k == sw.cur && !u.mobile() {
			fillRRect(gtx, image.Rectangle{Max: gtx.Constraints.Max}, gtx.Dp(10), th.P.Selection)
		}
		if critical { // a red edge
			x, bw := 0, gtx.Dp(3)
			if th.RTL {
				x = gtx.Constraints.Max.X - bw
			}
			c := clip.Rect(image.Rect(x, gtx.Dp(8), x+bw, h-gtx.Dp(8))).Push(gtx.Ops)
			fill(gtx, image.Rectangle{Max: gtx.Constraints.Max}, th.P.Danger)
			c.Pop()
		}
		return th.Inset(0, 4, 0, 12).Layout(gtx, func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				rigid(swTile(th, false, 28)),
				spacerW(10),
				flexed(1, func(gtx C) D {
					c := th.P.Text
					if critical {
						c = th.P.Danger
					}
					return sw.names(gtx, u, s.Host.Title(), s.Host.Label(), c, true, critical)
				}),
				rigid(func(gtx C) D {
					txt, c := "", th.P.TextMuted
					switch {
					case s.State != sConnected || s.waiting():
						if txt = sessStateText(s); s.down() {
							c = th.P.Danger
						}
						if s.State == sConnected {
							txt = i18n.T("sw.silent")
						}
					case s == u.active:
						txt = i18n.T("sw.here")
					case len(s.Terms) > 0:
						txt = i18n.Plural("sw.terms", len(s.Terms))
					}
					return th.Inset(0, 8, 0, 8).Layout(gtx, func(gtx C) D { return th.Text(gtx, 12, txt, c, false) })
				}),
				rigid(func(gtx C) D { return dot(gtx, sessColor(th, s), 9) }),
				rigid(func(gtx C) D {
					if !s.transferring(busy) {
						return D{}
					}
					return th.Inset(0, 0, 0, 6).Layout(gtx, func(gtx C) D { return drawIcon(gtx, icSwap, 16, th.P.Primary) })
				}),
				rigid(func(gtx C) D {
					return tipButton(gtx, th, &w.cls, icClose, 16, 40, th.P.TextMuted, i18n.T("hosts.disconnect"))
				}),
			)
		})
	})
}

// swRowH is the height (dp) of a row on a desktop.
const swRowH = 42

func (sw *switcher) rowH(gtx C, u *UI) int {
	if u.class == compact {
		return gtx.Dp(50)
	}
	return gtx.Dp(swRowH)
}

// names is a server and its address: under it on phones, else at the end.
func (sw *switcher) names(gtx C, u *UI, title, sub string, c color.NRGBA, bold, critical bool) D {
	th := u.th
	name := func(gtx C) D {
		return th.Row(gtx, layout.Middle,
			rigid(func(gtx C) D { return th.Text(gtx, 14, i18n.Keep(title), c, bold) }),
			rigid(func(gtx C) D { return criticalMark(gtx, th, critical) }),
		)
	}
	gtx.Constraints.Min.Y = 0
	if u.class == compact {
		return th.Col(gtx, rigid(name), rigid(func(gtx C) D {
			if sub == "" {
				return D{}
			}
			return th.Text(gtx, 12, i18n.Keep(sub), th.P.TextMuted, false)
		}))
	}
	return th.Row(gtx, layout.Middle,
		flexed(1, func(gtx C) D { return Fill(gtx, name) }),
		spacerW(8),
		rigid(func(gtx C) D {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(260))
			return th.Text(gtx, 12, i18n.Keep(sub), th.P.TextMuted, false)
		}),
	)
}

// swTile is the icon of a server or folder, as on the home page.
func swTile(th *Theme, folder bool, dp unit.Dp) layout.Widget {
	return func(gtx C) D {
		s := gtx.Dp(dp)
		gtx.Constraints = layout.Exact(image.Pt(s, s))
		if folder {
			return layout.Center.Layout(gtx, func(gtx C) D { return fileIcon(gtx, th, sftpx.KindFolder, dp*3/4) })
		}
		fillRRect(gtx, image.Rect(0, 0, s, s), gtx.Dp(dp*3/10), th.P.PrimarySoft)
		return layout.Center.Layout(gtx, func(gtx C) D { return drawIcon(gtx, icServer, dp*11/20, th.P.Primary) })
	}
}

// swCard is a row on a phone: the card of the home page.
func swCard(gtx C, th *Theme, click *widget.Clickable, tile layout.Widget, title, sub string, c color.NRGBA, critical bool, end layout.Widget) D {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return pressable(gtx, th, click, 16, func(gtx C) D {
		return card(gtx, th, func(gtx C) D {
			return th.Inset(12, 4, 12, 14).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(tile), spacerW(12),
					flexed(1, func(gtx C) D {
						return th.Col(gtx,
							rigid(func(gtx C) D {
								return th.Row(gtx, layout.Middle,
									rigid(func(gtx C) D { return th.Text(gtx, 16, i18n.Keep(title), c, true) }),
									rigid(func(gtx C) D { return criticalMark(gtx, th, critical) }),
								)
							}),
							spacerH(2),
							rigid(func(gtx C) D { return th.Text(gtx, 13, sub, th.P.TextSec, false) }),
						)
					}),
					rigid(func(gtx C) D {
						if end == nil {
							return D{Size: image.Pt(gtx.Dp(8), 0)}
						}
						return end(gtx)
					}),
				)
			})
		})
	})
}

func (sw *switcher) openCard(gtx C, u *UI, k swKey, busy map[string]bool) D {
	th, s, w := u.th, k.s, sw.row(k)
	critical, c := u.critical(s), u.th.P.Text
	if critical {
		c = th.P.Danger
	}
	sub := i18n.Keep(s.Host.Label())
	switch { // the green dot says connected
	case s.waiting():
		sub = i18n.Dots(i18n.T("sw.silent"), sub)
	case s.State != sConnected:
		sub = i18n.Dots(sessStateText(s), sub)
	}
	return swCard(gtx, th, &w.sel, swTile(th, false, 40), s.Host.Title(), sub, c, critical, func(gtx C) D {
		return th.Row(gtx, layout.Middle,
			rigid(func(gtx C) D {
				if !s.transferring(busy) {
					return D{}
				}
				return th.Inset(0, 8, 0, 0).Layout(gtx, func(gtx C) D { return drawIcon(gtx, icSwap, 16, th.P.Primary) })
			}),
			rigid(func(gtx C) D { return dot(gtx, sessColor(th, s), 9) }),
			rigid(func(gtx C) D {
				return tipButton(gtx, th, &w.cls, icClose, 18, 44, th.P.TextMuted, i18n.T("hosts.disconnect"))
			}),
		)
	})
}

// saved is the row of a server that isn't open, or of a favorite folder.
func (sw *switcher) saved(gtx C, u *UI, r swRow) D {
	th, w := u.th, sw.row(r.swKey)
	folder := r.sec == secPlaces
	if u.class == compact {
		return swCard(gtx, th, &w.sel, swTile(th, folder, 40), r.title, r.sub, th.P.Text, false, nil)
	}
	gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, sw.rowH(gtx, u)))
	return pressable(gtx, th, &w.sel, 10, func(gtx C) D {
		if r.swKey == sw.cur && !u.mobile() {
			fillRRect(gtx, image.Rectangle{Max: gtx.Constraints.Max}, gtx.Dp(10), th.P.Selection)
		}
		return th.Inset(0, 14, 0, 8).Layout(gtx, func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				rigid(swTile(th, folder, 28)),
				spacerW(10),
				flexed(1, func(gtx C) D { return sw.names(gtx, u, r.title, r.sub, th.P.Text, true, false) }),
			)
		})
	})
}

// reconnectAll tries every server without a connection again at once.
func (u *UI) reconnectAll() {
	for _, s := range slices.Clone(u.sessions) {
		if !s.down() || s.State == sConnecting {
			continue
		}
		if s.waiting() {
			s.giveUp()
			continue
		}
		if !u.roomFor(s.Host, u.reconnectAll) {
			return
		}
		s.reconnect()
	}
}
