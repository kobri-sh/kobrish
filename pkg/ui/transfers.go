package ui

import (
	"cmp"
	"image/color"
	"os"
	"slices"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// transfersScreen has two tabs: uploading to servers, open or not (sendScr), and
// the history with what is under way.
type transfersScreen struct {
	tab     int
	entered bool // tab was looked at since the page came up
	tabBtns [2]widget.Clickable

	bar      appBarState
	list     widget.List
	clearBtn widget.Clickable
	clearQ   widget.Clickable
	find     *Field
	filter   recordFilter
	chips    [4]widget.Clickable
	rows     widgetClicks
	again    widgetClicks
}

const (
	tabUpload = iota
	tabHistory
)

type recordFilter int

const (
	recordsAll recordFilter = iota
	recordsUp
	recordsDown
	recordsFailed
)

func (f recordFilter) has(r store.TransferRecord) bool {
	switch f {
	case recordsUp:
		return r.Upload
	case recordsDown:
		return !r.Upload
	case recordsFailed:
		return !r.OK
	}
	return true
}

// tabs is the switch at the top of both.
func (t *transfersScreen) tabs(u *UI) layout.Widget {
	return func(gtx C) D {
		return segmented(gtx, u.th, t.tabBtns[:], []string{i18n.T("many.up"), i18n.T("xfer.history")}, t.tab)
	}
}

func (t *transfersScreen) Layout(gtx C, u *UI) D {
	if u.plat.ChooseFiles == nil {
		t.tab = tabHistory
	} else if !t.entered {
		// Who comes while something is under way wants to see that.
		if n, _ := u.queue.Active(); n > 0 && !u.sendScr.busy() {
			t.tab = tabHistory
		}
	}
	t.entered = true
	for i := range t.tabBtns {
		if t.tabBtns[i].Clicked(gtx) {
			t.tab = i
		}
	}
	if t.tab == tabUpload {
		return u.sendScr.Layout(gtx, u)
	}
	return t.history(gtx, u)
}

// back leaves the results of an upload for the history, where their record is.
func (t *transfersScreen) back(u *UI) bool {
	sc := &u.sendScr
	if t.tab != tabUpload || sc.run == nil {
		return false
	}
	if sc.run.ended {
		sc.run = nil
	}
	t.tab = tabHistory
	return true
}

func (t *transfersScreen) history(gtx C, u *UI) D {
	th := u.th
	if t.find == nil {
		t.find = newField("", true)
	}
	for {
		if _, ok := t.find.Editor.Update(gtx); !ok {
			break
		}
	}
	if t.clearBtn.Clicked(gtx) {
		u.confirm(i18n.T("xfer.clear"), i18n.T("xfer.clearmsg"), i18n.T("xfer.clear"), true, func() {
			u.data.Transfers = nil
			u.save()
		})
	}
	if t.clearQ.Clicked(gtx) {
		u.queue.ClearFinished()
	}
	for i := range t.chips {
		if t.chips[i].Clicked(gtx) {
			t.filter = recordFilter(i)
		}
	}
	var items []layout.Widget
	if u.plat.ChooseFiles != nil {
		items = append(items, t.tabs(u))
	}
	for _, sc := range []*severalScreen{&u.sendScr, &u.runScr} {
		if sc.run != nil && !(sc.run.ended && sc.seen) {
			items = append(items, func(gtx C) D { return sc.link(gtx, u) })
		}
	}
	jobs := u.queue.Jobs()
	n, rate := u.queue.Active()
	if len(jobs) > 0 {
		items = append(items, func(gtx C) D {
			return th.RowSpacing(gtx, layout.Middle, layout.SpaceBetween,
				flexed(1, func(gtx C) D {
					return sectionHeader(gtx, th, i18n.F("queue.title", n, i18n.Rate(rate)), "", nil)
				}),
				rigid(func(gtx C) D { return button(gtx, th, &t.clearQ, btnText, nil, i18n.T("queue.clear")) }),
			)
		})
		for _, j := range jobs {
			items = append(items, func(gtx C) D {
				return card(gtx, th, func(gtx C) D {
					return layout.UniformInset(12).Layout(gtx, func(gtx C) D { return u.jobRow(gtx, &u.files, j, false) })
				})
			})
		}
	}
	records := u.data.Transfers
	var tools []barAction
	if len(records) == 0 {
		t.filter = recordsAll
		items = append(items, func(gtx C) D { return th.Wrap(gtx, 14, i18n.T("home.notransfers"), th.P.TextMuted) })
	} else {
		tools = []barAction{{&t.clearBtn, icDelete}}
		t.find.Hint = i18n.T("xfer.search")
		items = append(items, func(gtx C) D { return t.find.Layout(gtx, th) }, func(gtx C) D {
			var row []layout.FlexChild
			cols := [...]color.NRGBA{th.P.Primary, th.P.TextSec, th.P.TextSec, th.P.Danger}
			for i, k := range [...]string{"xfer.all", "xfer.ups", "xfer.downs", "many.st.failed"} {
				row = append(row, rigid(func(gtx C) D {
					return chip(gtx, th, &t.chips[i], i18n.T(k), int(t.filter) == i, cols[i])
				}))
			}
			return th.Row(gtx, layout.Middle, row...)
		})
	}
	q, found := t.find.Text(), 0
	for i, r := range records {
		if !t.filter.has(r) || q != "" && !containsFold(r.Name, q) && !containsFold(r.HostName, q) && !containsFold(r.Remote, q) {
			continue
		}
		found++
		items = append(items, func(gtx C) D { return t.record(gtx, u, i, r) })
	}
	if len(records) > 0 && found == 0 {
		items = append(items, func(gtx C) D { return th.Wrap(gtx, 14, i18n.T("xfer.nomatch"), th.P.TextMuted) })
	}
	return u.pageScaffold(gtx, &t.bar, &t.list, i18n.T("nav.transfers"), "", items, nil, tools...)
}

func recordName(r store.TransferRecord) string {
	if r.Items > 1 {
		return r.Name + " (+" + itoa(r.Items-1) + ")"
	}
	return r.Name
}

func (t *transfersScreen) record(gtx C, u *UI, i int, r store.TransferRecord) D {
	th := u.th
	click, again := t.rows.at(i), t.again.at(i)
	if click.Clicked(gtx) {
		u.showRecord(r)
	}
	ic := Icon(icDownload)
	if r.Upload {
		ic = icUpload
	}
	host, size := r.HostName, i18n.Size(r.Size)
	if r.Servers > 0 {
		host, size = i18n.Plural("many.srv", r.Servers), ""
	}
	parts := []string{host, size, i18n.Ago(r.Time, u.now)}
	parts = slices.DeleteFunc(parts, func(s string) bool { return s == "" })
	tag, col := i18n.T("many.st.done"), th.P.Success
	switch {
	case r.Servers > 0 && r.Failed > 0:
		tag, col = i18n.F("many.chip.failed", r.Failed), th.P.Danger
	case r.Servers > 0 && r.Stopped > 0:
		tag, col = i18n.T("many.st.stopped"), th.P.TextMuted
	case !r.OK:
		tag, col = i18n.T("many.st.failed"), th.P.Danger
	}
	var below layout.Widget
	if left := r.Failed + r.Stopped; r.Servers > 0 && left > 0 && len(r.Left) > 0 && u.plat.ChooseFiles != nil {
		if again.Clicked(gtx) {
			u.sendAgain(r)
		}
		below = func(gtx C) D {
			return th.Inset(0, 8, 4, 48).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D {
						return button(gtx, th, again, btnTonal, icRefresh, i18n.Plural("many.again", len(r.Left)))
					}),
					spacerW(14),
					rigid(func(gtx C) D {
						return th.Text(gtx, 13, i18n.F("many.chip.done", r.Servers-left), th.P.Success, false)
					}),
				)
			})
		}
	}
	return pressable(gtx, th, click, 16, func(gtx C) D {
		return severalRow(gtx, th, func(gtx C) D { return drawIcon(gtx, ic, 24, th.P.Primary) }, recordName(r), i18n.Dots(parts...), tag, col, below)
	})
}

// showRecord has what didn't fit in the row.
func (u *UI) showRecord(r store.TransferRecord) {
	var lines []string
	add := func(key, v string) {
		if v != "" {
			lines = append(lines, i18n.T(key)+": "+v)
		}
	}
	if r.Servers > 0 {
		add("xfer.d.server", i18n.Plural("many.srv", r.Servers))
		add("xfer.d.folder", i18n.Keep(r.Remote))
	} else {
		add("xfer.d.server", i18n.Keep(r.HostName))
		add("xfer.d.path", i18n.Keep(r.Remote))
	}
	add("xfer.d.size", i18n.Size(r.Size))
	add("xfer.d.time", r.Time.Local().Format("2006-01-02 15:04"))
	if r.Error != "" {
		add("many.st.failed", r.Error)
	}
	if len(r.Left) > 0 {
		var names []string
		for _, id := range r.Left {
			if h, ok := u.data.Host(id); ok {
				if len(names) == 8 {
					names = append(names, i18n.F("hosts.andmore", len(r.Left)-8))
					break
				}
				names = append(names, "• "+i18n.Keep(h.Title()))
			}
		}
		if len(names) > 0 {
			lines = append(lines, "", i18n.T("xfer.d.left")+":", strings.Join(names, "\n"))
		}
	}
	u.openModal(&Dialog{Title: recordName(r), Message: strings.Join(lines, "\n"), Buttons: []DialogBtn{{Label: i18n.T("action.close"), Kind: btnText}}})
}

// note puts how an upload ended into the history: one record for each group,
// however many servers. Another try changes the record.
func (f *fleet) note(u *UI) {
	for i, p := range f.parts {
		p.note(u, i)
	}
	u.save()
}

func (p *fleetPart) note(u *UI, i int) {
	n := countRows(p.rows)
	r := &p.record
	if r.Time.IsZero() {
		// Records are told apart by their time.
		*r = store.TransferRecord{Name: p.files[0].name, Remote: p.folder(), Upload: true, Time: time.Now().Add(-time.Duration(i) * time.Microsecond)}
		if len(p.files) > 1 {
			r.Items = len(p.files)
		}
		for _, x := range p.files {
			r.Size += x.size
		}
		if len(p.rows) == 1 {
			r.HostName = p.rows[0].host.Title()
			r.Remote = cmp.Or(p.rows[0].dir, r.Remote)
			if r.Items == 0 {
				r.Remote = strings.TrimSuffix(r.Remote, "/") + "/" + r.Name
			}
		} else {
			r.Servers = len(p.rows)
		}
	}
	r.Failed, r.Stopped, r.Left, r.Files, r.Error = 0, 0, nil, nil, ""
	r.OK = n.failed+n.stopped == 0
	if !r.OK {
		for _, x := range p.rows {
			st, res, _ := x.get()
			if st != fleetFailed && st != fleetStopped {
				continue
			}
			if r.Servers > 0 {
				r.Left = append(r.Left, x.host.ID)
			}
			if r.Error == "" && res.err != nil {
				r.Error = severalErr(res.err)
			}
		}
	}
	if r.Servers > 0 && !r.OK {
		r.Failed, r.Stopped = n.failed, n.stopped
		if !p.copies { // else they are deleted when the page is left
			for _, x := range p.files {
				r.Files = append(r.Files, x.path)
			}
		}
	}
	u.data.SetTransfer(*r)
}

// sendAgain uploads what is missing after r. The files are asked for again if
// they aren't there any more, as always on phones.
func (u *UI) sendAgain(r store.TransferRecord) {
	var hosts []store.Host
	for _, id := range r.Left {
		if h, ok := u.data.Host(id); ok {
			hosts = append(hosts, h)
		}
	}
	sc := &u.sendScr
	switch {
	case len(hosts) == 0:
		u.toastMsg(i18n.T("many.gone"))
		return
	case len(hosts) > 1 && !u.severalAllowed():
		return
	case sc.busy():
		u.toastMsg(i18n.T("many.busy"))
		return
	}
	sc.reset(u, true, hosts)
	dir := r.Remote
	if dir == "~" {
		dir = ""
	}
	sc.dir.Editor.SetText(dir)
	u.xferScr.tab = tabUpload
	for _, p := range r.Files {
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() {
			sc.files = nil
			break
		}
		sc.files = append(sc.files, pickedFile{name: fi.Name(), path: p, size: fi.Size()})
	}
	if len(sc.files) == 0 {
		u.toastMsg(i18n.T("many.pickagain"))
		return
	}
	sc.begin(u, hosts)
	if sc.run != nil { // the same line of the history, whose other servers are done
		sc.run.parts[0].record = r
	}
}
