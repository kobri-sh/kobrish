package ui

import (
	"cmp"
	"context"
	"errors"
	"image"
	"net"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/netcheck"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// "Check connection" (decided 2026-12-31, free on phones): why a server can't be
// reached, for somebody who doesn't know networks. Address, ping and SSH port from
// this device; behind a gateway, the gateway and the port as seen from there. The
// server gets no login, and nothing runs once the dialog is closed.

type checkState int

const (
	checkWaits checkState = iota
	checkRuns
	checkGood
	checkBad
	checkUnsure
)

type checkStep struct {
	state     checkState
	name, val string
	lines     []string // what the ping command would print
	copy      widget.Clickable
}

// hostCheck is one check with its dialog. Only the frame goroutine touches it.
type hostCheck struct {
	u      *UI
	d      *Dialog
	host   store.Host
	ctx    context.Context
	cancel context.CancelFunc
	steps  []*checkStep
	tip    string
	good   bool
	done   bool
	ping   bool       // only the ping, as a server's menu has it
	many   *pingMany  // "Ping all"
	back   *hostCheck // the "Ping all" that this was opened from
	check  widget.Clickable
}

// checkHost opens the dialog and starts.
func (u *UI) checkHost(h store.Host) {
	u.stopCheck()
	u.openCheck(h, false, nil)
}

// pingHost is "Ping" in a server's menu.
func (u *UI) pingHost(h store.Host) {
	u.stopCheck()
	u.openCheck(h, true, nil)
}

func (u *UI) openCheck(h store.Host, ping bool, back *hostCheck) {
	if now, ok := u.data.Host(h.ID); ok {
		h = now
	}
	c := &hostCheck{u: u, host: h, ping: ping, back: back}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	title := i18n.T("ck.title")
	if ping {
		title = i18n.T("ping.title")
	}
	c.d = &Dialog{Title: title, Message: i18n.Keep(h.Label()), Icon: icPing, Body: c.layout, OnDismiss: c.leave,
		Buttons: []DialogBtn{{Label: i18n.T("action.close"), Kind: btnText, Action: func(*Dialog) bool { c.leave(); return true }}}}
	u.check = c
	u.openModal(c.d)
	c.start()
}

// leave closes this one and goes back to the "Ping all" it was opened from.
func (c *hostCheck) leave() {
	if c.back == nil || c.u.check != c {
		c.u.stopCheck()
		return
	}
	c.cancel()
	c.u.check = c.back
	c.u.openModal(c.back.d)
}

// instead looks at the same server again.
func (c *hostCheck) instead(ping bool) {
	c.cancel()
	c.u.openCheck(c.host, ping, c.back)
}

func (u *UI) checkSession(s *Session) {
	if s != nil {
		u.checkHost(s.Host)
	}
}

// stopCheck ends the check, if there is one.
func (u *UI) stopCheck() {
	if c := u.check; c != nil {
		u.check = nil
		c.cancel()
		if c.back != nil {
			c.back.cancel()
		}
		u.dropGates()
	}
}

// showCheck brings the check back after a question of its gateway took its place.
func (u *UI) showCheck() {
	if u.check != nil && u.modal == nil && !u.locked {
		u.openModal(u.check.d)
	}
}

// post runs f on the frame goroutine unless the check is over.
func (c *hostCheck) post(f func()) {
	c.u.post(func() {
		if c.ctx.Err() == nil {
			f()
			c.u.showCheck()
		}
	})
}

func (c *hostCheck) step(state checkState, name string) *checkStep {
	s := &checkStep{state: state, name: name}
	c.steps = append(c.steps, s)
	return s
}

func (c *hostCheck) start() {
	here := c.fromHere
	if c.ping {
		here = c.pingHere
	}
	if c.host.Net == "" {
		here(func(tip string, good bool) { c.finish(tip, good) })
		return
	}
	var cfg sshx.Config
	err := c.u.throughNet(&cfg, c.host, &dialCache{})
	if err == nil && len(cfg.Via.Gates) == 0 {
		err = sshx.ErrNoGate
	}
	if err != nil { // whatever this device reaches, that is what to put right
		here(func(_ string, good bool) { c.finish(friendlyErr(err), c.ping && good) })
		return
	}
	gates := func() { c.throughGates(cfg.Via.Gates) }
	if !cfg.Via.Direct {
		gates()
		return
	}
	here(func(tip string, good bool) {
		if good {
			c.finish(tip, good)
			return
		}
		gates()
	})
}

func (c *hostCheck) finish(tip string, good bool) {
	c.tip, c.good, c.done = tip, good, true
	if c.ping {
		if good {
			c.tip = "" // about signing in
		}
		c.d.Buttons = append(c.d.Buttons, DialogBtn{Label: i18n.T("ping.again"), Kind: btnFilled, Action: func(*Dialog) bool {
			c.instead(true)
			return true
		}})
		return
	}
	if _, saved := c.u.data.Host(c.host.ID); saved {
		c.d.Buttons = append(c.d.Buttons, DialogBtn{Label: i18n.T("action.edit"), Kind: btnOutline, Action: func(*Dialog) bool {
			c.u.stopCheck()
			c.u.modal = nil
			if h, ok := c.u.data.Host(c.host.ID); ok {
				c.u.editHost(h)
			}
			return true
		}})
	}
	c.d.Buttons = append(c.d.Buttons, DialogBtn{Label: i18n.T("ck.again"), Kind: btnFilled, Action: func(*Dialog) bool {
		c.instead(false)
		return true
	}})
}

func (c *hostCheck) hostPort() string {
	return sshx.Config{Addr: c.host.Addr, Port: c.host.Port}.HostPort()
}

func (c *hostCheck) portStep(state checkState) *checkStep {
	_, port, _ := net.SplitHostPort(c.hostPort())
	return c.step(state, i18n.F("ck.port", port))
}

// fromHere looks at the server from this device. The ping and the port run at the
// same time; then is called when both are through.
func (c *hostCheck) fromHere(then func(tip string, good bool)) {
	addr := c.step(checkRuns, i18n.T("ck.addr"))
	ping := c.step(checkWaits, "Ping")
	port := c.portStep(checkWaits)
	ctx, host, hostPort := c.ctx, c.host.Addr, c.hostPort()
	go func() {
		ip, err := netcheck.Lookup(ctx, host)
		if err != nil {
			c.post(func() {
				addr.state, addr.val = checkBad, friendlyErr(err)
				c.steps = c.steps[:1]
				then(i18n.T("ck.tip.name"), false)
			})
			return
		}
		c.post(func() {
			addr.state, addr.val = checkGood, i18n.Keep(ip.String())
			ping.state, port.state = checkRuns, checkRuns
		})
		ports := make(chan netcheck.Port, 1)
		go func() {
			p := netcheck.TryPort(ctx, hostPort, nil)
			ports <- p
			c.post(func() { port.showPort(p) })
		}()
		sum, pingErr := netcheck.Ping(ctx, ip, func(r netcheck.Reply) {
			c.post(func() {
				ping.lines = append(ping.lines, r.String())
				ping.val = i18n.F("ck.ping.sent", r.Seq, netcheck.Tries)
			})
		})
		if ctx.Err() != nil {
			return
		}
		if pingErr == nil {
			c.post(func() { ping.showPing(sum) })
		} else {
			c.post(func() { ping.state, ping.val, ping.lines = checkUnsure, i18n.T("ck.ping.off"), nil })
		}
		p := <-ports
		c.post(func() {
			if ping.state == checkBad && (p.Err == nil || refusedPort(p.Err)) {
				ping.state, ping.val = checkUnsure, i18n.T("ck.ping.blocked")
			}
			then(checkTip(sum, p))
		})
	}()
}

// pingHere is the ping alone.
func (c *hostCheck) pingHere(then func(tip string, good bool)) {
	s := c.step(checkRuns, i18n.Keep(c.host.Addr))
	ctx, host := c.ctx, c.host.Addr
	go func() {
		ip, err := netcheck.Lookup(ctx, host)
		if err != nil {
			c.post(func() {
				s.state, s.val = checkBad, friendlyErr(err)
				then("", false)
			})
			return
		}
		if ip.String() != host {
			c.post(func() { s.name = i18n.Keep(host + " (" + ip.String() + ")") })
		}
		sum, err := netcheck.Ping(ctx, ip, func(r netcheck.Reply) {
			c.post(func() {
				s.lines = append(s.lines, r.String())
				s.val = i18n.F("ck.ping.sent", r.Seq, netcheck.Tries)
			})
		})
		c.post(func() {
			if err != nil {
				s.state, s.val, s.lines = checkUnsure, i18n.T("ck.ping.off"), nil
			} else {
				s.showPing(sum)
			}
			then("", sum.Answered > 0)
		})
	}()
}

func (s *checkStep) showPing(sum netcheck.Summary) {
	s.lines = append(s.lines, sum.String())
	switch {
	case sum.Answered > 0:
		s.state, s.val = checkGood, i18n.F("ck.ping.ok", sum.Answered, sum.Sent, millis(sum.Average))
	case sum.Unreachable > 0:
		s.state, s.val = checkBad, i18n.T("ck.unreachable")
	default:
		s.state, s.val = checkBad, i18n.T("ck.noanswer")
	}
}

func (s *checkStep) showPort(p netcheck.Port) {
	switch {
	case p.Err != nil:
		s.state, s.val = checkBad, portErr(p.Err)
	case p.SSH:
		s.state, s.val = checkGood, i18n.F("ck.open", millis(p.Took))
	default:
		s.state, s.val = checkUnsure, i18n.T("ck.notssh")
	}
}

func millis(d time.Duration) int { return max(1, int(d.Round(time.Millisecond)/time.Millisecond)) }

func refusedPort(err error) bool { return netErrKey(err, err.Error()) == "err.refused" }

// portErr is short: what it means is in the tip.
func portErr(err error) string {
	switch netErrKey(err, err.Error()) {
	case "err.refused":
		return i18n.T("ck.refused")
	case "err.timeout":
		return i18n.T("ck.noanswer")
	case "err.unreachable":
		return i18n.T("ck.unreachable")
	}
	return friendlyErr(err)
}

// checkTip says what it all means. good: the server can be reached.
func checkTip(sum netcheck.Summary, p netcheck.Port) (tip string, good bool) {
	switch {
	case p.Err == nil && p.SSH:
		return i18n.T("ck.tip.ok"), true
	case p.Err == nil:
		return i18n.T("ck.tip.notssh"), false
	case refusedPort(p.Err):
		return i18n.T("ck.tip.refused"), false
	case sum.Answered > 0:
		return i18n.T("ck.tip.firewall"), false
	case sum.From.IsValid():
		return i18n.F("ck.tip.router", i18n.Keep(sum.From.String())), false
	case strings.Contains(p.Err.Error(), "network is unreachable") || strings.Contains(p.Err.Error(), "unreachable network"):
		return i18n.T("ck.tip.offline"), false
	case sum.Unreachable > 0:
		return i18n.T("ck.tip.nothing"), false
	}
	return i18n.T("ck.tip.silent"), false
}

// throughGates tries the gateways in order until one reaches the server.
func (c *hostCheck) throughGates(gates []*sshx.Gate) {
	ctx, hostPort := c.ctx, c.hostPort()
	go func() {
		var worst error // the one that says most
		for _, g := range gates {
			var gate, port *checkStep
			c.post(func() {
				gate = c.step(checkRuns, i18n.F("ck.gate", i18n.Keep(g.Name)))
				port = c.portStep(checkWaits)
			})
			p := netcheck.TryPort(ctx, hostPort, g.Dial)
			if ctx.Err() != nil {
				return
			}
			ge := (*sshx.GateError)(nil)
			atGate := errors.As(p.Err, &ge) && !ge.Beyond
			c.post(func() {
				if atGate {
					gate.state, gate.val = checkBad, portErr(ge.Err)
					if ge.Name != g.Name || errors.Is(ge.Err, sshx.ErrNoForwarding) {
						gate.val = friendlyErr(ge)
					}
					c.steps = c.steps[:len(c.steps)-1] // the port was never tried
					return
				}
				gate.state, gate.val = checkGood, i18n.T("ck.gate.up")
				if d := g.Latency(); d > 0 {
					gate.val = i18n.F("ck.gate.ok", millis(d))
				}
				if ge != nil {
					port.state, port.val = checkBad, portErr(ge.Err)
					return
				}
				port.showPort(p)
			})
			if p.Err == nil {
				c.post(func() { c.finish(checkTip(netcheck.Summary{}, p)) })
				return
			}
			if worst == nil || !atGate {
				worst = p.Err
			}
		}
		c.post(func() {
			ge := (*sshx.GateError)(nil)
			switch {
			case errors.As(worst, &ge) && ge.Beyond && refusedPort(ge.Err):
				c.finish(i18n.T("ck.tip.refused"), false)
			case ge != nil && ge.Beyond:
				c.finish(i18n.F("ck.tip.beyond", i18n.Keep(ge.Name)), false)
			case ge != nil && !ge.Direct:
				c.finish(friendlyErr(ge), false)
			case ge != nil:
				c.finish(i18n.F("ck.tip.gate", i18n.Keep(ge.Name)), false)
			default:
				c.finish(friendlyErr(cmp.Or(worst, sshx.ErrNoGate)), false)
			}
		})
	}()
}

func (c *hostCheck) layout(gtx C) D {
	th := c.u.th
	var rows []layout.FlexChild
	for _, s := range c.steps {
		rows = append(rows, rigid(func(gtx C) D { return s.layout(gtx, c.u) }))
	}
	if c.tip != "" {
		rows = append(rows, spacerH(10), rigid(func(gtx C) D {
			col := th.P.Warning
			if c.good {
				col = th.P.Success
			}
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return box(gtx, 12, withAlpha(col, 28), withAlpha(col, 60), func(gtx C) D {
				return layout.UniformInset(12).Layout(gtx, func(gtx C) D { return th.Wrap(gtx, 14, c.tip, th.P.Text) })
			})
		}))
	}
	if c.ping && c.done && !c.good && c.tip == "" { // what a ping can't tell
		if c.check.Clicked(gtx) {
			c.u.post(func() {
				if c.u.check == c {
					c.instead(false)
				}
			})
		}
		rows = append(rows, spacerH(4), rigid(func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return button(gtx, th, &c.check, btnOutline, icPing, i18n.T("ck.title"))
		}))
	}
	return th.Col(gtx, rows...)
}

func (s *checkStep) layout(gtx C, u *UI) D {
	th := u.th
	if s.copy.Clicked(gtx) {
		u.copyText(gtx, strings.Join(s.lines, "\n"))
		u.toastMsg(i18n.T("toast.copied"))
	}
	return th.Col(gtx,
		rigid(func(gtx C) D {
			gtx.Constraints.Min.Y = gtx.Dp(52)
			return th.Row(gtx, layout.Middle,
				rigid(func(gtx C) D { return s.icon(gtx, th) }), spacerW(12),
				flexed(1, func(gtx C) D {
					gtx.Constraints.Min.Y = 0
					return Fill(gtx, func(gtx C) D {
						return th.Col(gtx,
							rigid(func(gtx C) D {
								l := th.Label(15, s.name, th.P.Text, true)
								l.MaxLines = 2
								return l.Layout(gtx)
							}),
							rigid(func(gtx C) D {
								if s.val == "" {
									return D{}
								}
								return th.Wrap(gtx, 13, s.val, th.P.TextSec)
							}))
					})
				}))
		}),
		rigid(func(gtx C) D {
			if len(s.lines) == 0 {
				return D{}
			}
			return layout.Inset{Top: 2, Bottom: 6}.Layout(gtx, func(gtx C) D { return s.reply(gtx, th) })
		}))
}

func (s *checkStep) icon(gtx C, th *Theme) D {
	z := gtx.Dp(24)
	gtx.Constraints = layout.Exact(image.Pt(z, z))
	switch s.state {
	case checkRuns:
		l := material.Loader(th.Theme)
		l.Color = th.P.Primary
		return l.Layout(gtx)
	case checkGood:
		return drawIcon(gtx, icCheckCirc, 24, th.P.Success)
	case checkBad:
		return drawIcon(gtx, icError, 24, th.P.Danger)
	case checkUnsure:
		return drawIcon(gtx, icInfo, 24, th.P.TextMuted)
	}
	fillCircle(gtx, image.Pt(z/2, z/2), z/6, th.P.Border)
	return D{Size: image.Pt(z, z)}
}

// reply is what came back, as a terminal shows it: left to right.
func (s *checkStep) reply(gtx C, th *Theme) D {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	gtx.Locale = ltrLocale
	return box(gtx, 10, th.P.Bg, th.P.Border, func(gtx C) D {
		return layout.Flex{}.Layout(gtx,
			flexed(1, func(gtx C) D {
				return layout.Inset{Top: 10, Bottom: 10, Left: 10}.Layout(gtx, func(gtx C) D {
					l := th.Label(12, strings.Join(s.lines, "\n"), th.P.Text, false)
					l.Font.Typeface = th.Mono
					l.MaxLines = 0
					l.Truncator = ""
					l.LineHeightScale = 1.4
					return l.Layout(gtx)
				})
			}),
			rigid(func(gtx C) D {
				if s.state == checkRuns {
					return D{Size: image.Pt(gtx.Dp(36), 0)}
				}
				return tipButton(gtx, th, &s.copy, icCopy, 18, 36, th.P.TextSec, i18n.T("action.copy"))
			}))
	})
}
