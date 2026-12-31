package ui

import (
	"context"
	"errors"
	"slices"
	"sync"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/netcheck"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// "Ping all" of a category (decided 2026-12-31): a line for each server, those
// without an answer first once it is through. Pressing one pings it alone and shows
// the replies; closing that leads back here.

// pingsAtOnce is how many servers are pinged at the same time: a phone's network
// and battery count more than being through sooner.
const pingsAtOnce = 20

type pingRow struct {
	step  checkStep
	host  store.Host
	gates []*sshx.Gate
	near  bool // this device may reach it by itself
	click widget.Clickable
}

type pingMany struct {
	rows  []*pingRow
	list  widget.List
	ended int
}

func (u *UI) pingAll(name string, hosts []store.Host) {
	u.stopCheck()
	m := &pingMany{list: widget.List{List: layout.List{Axis: layout.Vertical}}}
	c := &hostCheck{u: u, many: m}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	cache := &dialCache{}
	for _, h := range hosts {
		r := &pingRow{host: h, near: true}
		r.step.name = i18n.Keep(h.Title())
		m.rows = append(m.rows, r)
		if h.Net == "" {
			continue
		}
		var cfg sshx.Config
		if u.throughNet(&cfg, h, cache) != nil {
			continue // no gateway to try it from, but a ping from here still says something
		}
		r.gates, r.near = cfg.Via.Gates, cfg.Via.Direct
	}
	c.d = &Dialog{Title: i18n.T("ping.all"), Message: i18n.Keep(name), Icon: icPing, Body: c.layoutMany, Rows: &m.list, OnDismiss: c.leave,
		Buttons: []DialogBtn{{Label: i18n.T("action.close"), Kind: btnText, Action: func(*Dialog) bool { c.leave(); return true }}}}
	again := DialogBtn{Label: i18n.T("ping.again"), Kind: btnFilled, Action: func(*Dialog) bool {
		now := slices.Clone(hosts)
		now = slices.DeleteFunc(now, func(h store.Host) bool { _, ok := u.data.Host(h.ID); return !ok })
		for i := range now {
			now[i], _ = u.data.Host(now[i].ID)
		}
		u.pingAll(name, now)
		return true
	}}
	u.check = c
	u.openModal(c.d)

	todo := make(chan *pingRow, len(m.rows))
	for _, r := range m.rows {
		if r.step.state == checkWaits {
			todo <- r
		}
	}
	close(todo)
	var all sync.WaitGroup
	var lost sync.Map // gateways that can't be reached: not asked for again for each server
	for range min(pingsAtOnce, len(todo)) {
		all.Go(func() {
			for r := range todo {
				if c.ctx.Err() != nil {
					return
				}
				c.post(func() { r.step.state = checkRuns })
				state, val := pingRowNow(c.ctx, r, &lost)
				c.post(func() { c.pinged(r, state, val) })
			}
		})
	}
	go func() {
		all.Wait()
		c.post(func() {
			c.done = true
			c.sortRows()
			c.d.Buttons = append(c.d.Buttons, again)
		})
	}()
}

func (c *hostCheck) sortRows() {
	slices.SortStableFunc(c.many.rows, func(a, b *pingRow) int { return a.step.state.rank() - b.step.state.rank() })
}

// rank puts what needs a look first.
func (s checkState) rank() int {
	switch s {
	case checkBad:
		return 0
	case checkUnsure:
		return 1
	}
	return 2
}

func (c *hostCheck) pinged(r *pingRow, state checkState, val string) {
	r.step.state, r.step.val = state, val
	c.many.ended++
}

// pingRowNow runs in the background. A ping doesn't go through a gateway: there the
// SSH port is tried from it.
func pingRowNow(ctx context.Context, r *pingRow, lost *sync.Map) (checkState, string) {
	state, val := checkBad, ""
	if r.near {
		ip, err := netcheck.Lookup(ctx, r.host.Addr)
		if err != nil {
			val = i18n.T("ping.name")
		} else {
			switch a, err := netcheck.First(ctx, ip); {
			case err != nil:
				state, val = checkUnsure, i18n.T("ck.ping.off")
			case a.Kind == netcheck.Answered:
				return checkGood, i18n.F("ping.ms", millis(a.Time))
			case a.Kind == netcheck.Unreachable:
				val = i18n.T("ck.unreachable")
			default:
				val = i18n.T("ck.noanswer")
			}
		}
	}
	for _, g := range r.gates {
		if _, ok := lost.Load(g); ok {
			state, val = checkBad, i18n.T("ping.gate")
			continue
		}
		p := netcheck.TryPort(ctx, sshx.Config{Addr: r.host.Addr, Port: r.host.Port}.HostPort(), g.Dial)
		if p.Err == nil {
			return checkGood, i18n.F("ping.ms", millis(p.Took))
		}
		var ge *sshx.GateError
		if errors.As(p.Err, &ge) && !ge.Beyond {
			lost.Store(g, true)
			state, val = checkBad, i18n.T("ping.gate")
			continue
		}
		if ge != nil {
			p.Err = ge.Err
		}
		state, val = checkBad, portErr(p.Err)
	}
	return state, val
}

func (c *hostCheck) layoutMany(gtx C) D {
	u, th, m := c.u, c.u.th, c.many
	sum := i18n.F("ping.progress", m.ended, len(m.rows))
	if c.done {
		answered := 0
		for _, r := range m.rows {
			if r.step.state == checkGood {
				answered++
			}
		}
		if sum = i18n.F("ping.sum", answered, len(m.rows)-answered); answered == len(m.rows) {
			sum = i18n.F("ping.sum.all", answered)
		}
	}
	rows := m.rows // one snapshot for this frame
	rowH := gtx.Dp(60)
	listH := min(rowH*len(rows), max(rowH*2, u.size.Y-gtx.Dp(320)), gtx.Dp(420))
	return th.Col(gtx,
		rigid(func(gtx C) D { return th.Wrap(gtx, 14, sum, th.P.Text) }), spacerH(8),
		rigid(func(gtx C) D {
			gtx.Constraints.Max.Y = min(listH, gtx.Constraints.Max.Y)
			gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
			return th.List(gtx, &m.list, len(rows), func(gtx C, i int) D {
				r := rows[i]
				if r.click.Clicked(gtx) {
					h := r.host
					u.post(func() {
						if u.check == c {
							u.openCheck(h, true, c)
						}
					})
				}
				gtx.Constraints.Min.Y = 0
				return pressable(gtx, th, &r.click, 10, func(gtx C) D { return r.layout(gtx, th, rowH) })
			})
		}))
}

func (r *pingRow) layout(gtx C, th *Theme, h int) D {
	gtx.Constraints.Min.Y = h
	sub := i18n.Keep(r.host.Addr)
	if r.host.Net != "" && !r.near && r.step.state != checkBad {
		sub = i18n.Dots(sub, i18n.T("ping.via"))
	}
	return th.Row(gtx, layout.Middle,
		rigid(func(gtx C) D { return r.step.icon(gtx, th) }), spacerW(12),
		flexed(1, func(gtx C) D {
			gtx.Constraints.Min.Y = 0
			return Fill(gtx, func(gtx C) D {
				return th.Col(gtx,
					rigid(func(gtx C) D { return th.Text(gtx, 15, r.step.name, th.P.Text, true) }),
					rigid(func(gtx C) D { return th.Text(gtx, 12, sub, th.P.TextSec, false) }))
			})
		}), spacerW(8),
		rigid(func(gtx C) D {
			gtx.Constraints.Min.Y = 0
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(130))
			col := th.P.TextSec
			if r.step.state == checkBad {
				col = th.P.Danger
			}
			return th.Text(gtx, 13, r.step.val, col, false)
		}))
}
