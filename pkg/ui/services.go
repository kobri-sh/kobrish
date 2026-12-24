package ui

import (
	"context"
	"errors"
	"image"
	"image/color"
	"slices"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/crypto/ssh"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/store"
	"github.com/kobri-sh/kobrish/pkg/systemd"
)

// The services of a server (systemd): a list, and a page for each with its log
// and what can be done to it. Part of Pro on phones. Nothing is polled: the
// list is read when the page opens, on refresh and after an action.

type servicesScreen struct {
	s       *Session
	gen     int // of the server shown; answers for another one are dropped
	all     []systemd.Service
	loading bool
	loaded  bool
	err     string

	bar, oneBar appBarState
	search      *Field
	refresh     widget.Clickable
	list        widget.List
	rows        map[string]*widget.Clickable

	name    string // of the one on its own page
	busy    bool
	log     []string
	hidden  bool // journalctl left entries out
	rootLog bool // read with sudo
	logErr  string
	logGen  int
	logBusy bool
	logList widget.List
	logFits bool // all of it is on screen, so it starts at the top

	start, stop, restart             widget.Clickable
	logRefresh, logRoot, copy, follo widget.Clickable
}

// hostServices is openServices for a server that may not be connected yet:
// without Pro it says so before connecting and asking for a password.
func (u *UI) hostServices(h store.Host) {
	if !u.proFeatures() {
		u.proMenu()
		return
	}
	u.connect(h, u.openServices)
}

// openServices shows the services of s, or offers Pro.
func (u *UI) openServices(s *Session) {
	if !u.proFeatures() {
		u.proMenu()
		return
	}
	if !s.connected() {
		return
	}
	sc := &u.svcScr
	if sc.s != s {
		*sc = servicesScreen{s: s, gen: sc.gen + 1, logGen: sc.logGen + 1, rows: map[string]*widget.Clickable{}, search: newField("", true)}
	}
	u.active = s
	sc.load(u)
	if u.page != PageService {
		u.navigate(PageServices)
	}
}

// load reads the list.
func (sc *servicesScreen) load(u *UI) {
	if sc.loading || !sc.s.connected() {
		return
	}
	sc.loading = true
	conn, gen := sc.s.Conn, sc.gen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out, err := conn.Run(ctx, systemd.ListCommand)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		var exit *ssh.ExitError
		none := errors.As(err, &exit) && exit.ExitStatus() == systemd.NoSystemd
		var all []systemd.Service
		if err == nil {
			all = systemd.Parse(string(out))
		}
		u.post(func() {
			if gen != sc.gen {
				return
			}
			sc.loading, sc.err = false, ""
			switch {
			case none:
				sc.all, sc.err = nil, i18n.T("svc.nosystemd")
			case err != nil:
				sc.err = rootErrText(err)
			default:
				sc.all = all
			}
			sc.loaded = true
		})
	}()
}

// gone leaves the pages of a server that was disconnected for good.
func (sc *servicesScreen) gone(u *UI) bool {
	if sc.s != nil && slices.Contains(u.sessions, sc.s) {
		return false
	}
	u.post(func() {
		if u.page == PageServices || u.page == PageService {
			u.navigateRoot(PageHome)
		}
	})
	return true
}

func (sc *servicesScreen) one() (systemd.Service, bool) {
	i := slices.IndexFunc(sc.all, func(x systemd.Service) bool { return x.Name == sc.name })
	if i < 0 {
		return systemd.Service{Name: sc.name, State: systemd.Stopped}, false
	}
	return sc.all[i], true
}

func svcState(th *Theme, s systemd.Service) (string, color.NRGBA) {
	switch s.State {
	case systemd.Failed:
		return i18n.T("svc.failed"), th.P.Danger
	case systemd.Running:
		return i18n.T("svc.running"), th.P.Success
	case systemd.Changing:
		return i18n.T("svc.changing"), th.P.Warning
	case systemd.Done:
		return i18n.T("svc.done"), th.P.Info
	}
	return i18n.T("svc.stopped"), th.P.TextMuted
}

func (sc *servicesScreen) shown() []systemd.Service {
	q := strings.ToLower(sc.search.Text())
	if q == "" {
		return sc.all
	}
	var out []systemd.Service
	for _, s := range sc.all {
		if strings.Contains(strings.ToLower(s.Name), q) || strings.Contains(strings.ToLower(s.Description), q) {
			out = append(out, s)
		}
	}
	return out
}

// lostNote says that the server is out of reach; what was read stays.
func (sc *servicesScreen) lostNote(gtx C, u *UI) D {
	if sc.s.connected() && !sc.s.waiting() {
		return D{}
	}
	return u.th.Inset(0, 20, 8, 20).Layout(gtx, func(gtx C) D {
		return u.th.Wrap(gtx, 13, terminalNote(sc.s), u.th.P.Danger)
	})
}

// column keeps the page readable in a wide window.
func column(gtx C, w layout.Widget) D {
	return layout.N.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(900))
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return w(gtx)
	})
}

func spinner(gtx C, th *Theme) D {
	return layout.Center.Layout(gtx, func(gtx C) D {
		gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(36), gtx.Dp(36)))
		l := material.Loader(th.Theme)
		l.Color = th.P.Primary
		return l.Layout(gtx)
	})
}

func (sc *servicesScreen) Layout(gtx C, u *UI) D {
	th := u.th
	if sc.gone(u) {
		return D{Size: gtx.Constraints.Max}
	}
	if sc.refresh.Clicked(gtx) {
		sc.load(u)
	}
	sc.search.Hint = i18n.T("svc.search")
	view := sc.shown() // one length for the whole frame
	return u.underCritical(gtx, sc.s, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			rigid(func(gtx C) D {
				return u.appBar(gtx, &sc.bar, true, i18n.T("svc.title"), sc.summary(), barAction{&sc.refresh, icRefresh})
			}),
			rigid(func(gtx C) D { return sc.lostNote(gtx, u) }),
			rigid(func(gtx C) D {
				if len(sc.all) == 0 {
					return D{}
				}
				return column(gtx, func(gtx C) D {
					return th.Inset(4, 16, 8, 16).Layout(gtx, func(gtx C) D { return sc.search.Layout(gtx, th) })
				})
			}),
			flexed(1, func(gtx C) D {
				switch {
				case sc.err != "" && len(sc.all) == 0:
					return emptyState(gtx, th, icError, i18n.T("svc.title"), sc.err, nil, "")
				case !sc.loaded:
					return spinner(gtx, th)
				case len(sc.all) == 0:
					return emptyState(gtx, th, icBolt, i18n.T("svc.none"), "", nil, "")
				case len(view) == 0:
					return emptyState(gtx, th, icSearch, i18n.T("svc.nomatch"), "", nil, "")
				}
				return column(gtx, func(gtx C) D {
					return th.List(gtx, &sc.list, len(view), func(gtx C, i int) D { return sc.row(gtx, u, view[i]) })
				})
			}),
		)
	})
}

func (sc *servicesScreen) summary() string {
	running, failed := 0, 0
	for _, s := range sc.all {
		switch s.State {
		case systemd.Running:
			running++
		case systemd.Failed:
			failed++
		}
	}
	parts := []string{sc.s.Host.Title()}
	if len(sc.all) > 0 {
		parts = append(parts, i18n.F("svc.count.running", running))
	}
	if failed > 0 {
		parts = append(parts, i18n.F("svc.count.failed", failed))
	}
	return i18n.Dots(parts...)
}

func (sc *servicesScreen) row(gtx C, u *UI, s systemd.Service) D {
	th := u.th
	click := sc.rows[s.Name]
	if click == nil {
		click = new(widget.Clickable)
		sc.rows[s.Name] = click
	}
	if click.Clicked(gtx) {
		sc.show(u, s.Name)
	}
	label, col := svcState(th, s)
	return pressable(gtx, th, click, 0, func(gtx C) D {
		return th.Inset(10, 20, 10, 20).Layout(gtx, func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				rigid(func(gtx C) D { return dot(gtx, col, 10) }),
				spacerW(14),
				flexed(1, func(gtx C) D {
					return Fill(gtx, func(gtx C) D {
						return th.Col(gtx,
							rigid(func(gtx C) D { return th.Name(gtx, 15, s.Name, th.P.Text, true) }),
							rigid(func(gtx C) D {
								if s.Description == "" {
									return D{}
								}
								return th.Name(gtx, 13, s.Description, th.P.TextSec, false)
							}),
						)
					})
				}),
				spacerW(12),
				rigid(func(gtx C) D { return th.Text(gtx, 13, label, col, false) }),
			)
		})
	})
}

// show opens a service's own page.
func (sc *servicesScreen) show(u *UI, name string) {
	sc.name, sc.log, sc.hidden, sc.rootLog, sc.logErr = name, nil, false, false, ""
	sc.logList, sc.logFits = widget.List{}, false
	sc.readLog(u, false)
	u.navigate(PageService)
}

// readLog reads the end of the log, with sudo if root is set.
func (sc *servicesScreen) readLog(u *UI, root bool) {
	if !sc.s.connected() {
		return
	}
	sc.logGen++
	sc.logBusy = true
	gen, svc := sc.logGen, systemd.Service{Name: sc.name}
	got := func(out []byte, err error) {
		if gen != sc.logGen {
			return
		}
		sc.logBusy = false
		// journalctl fails when it may show nothing at all.
		lines, hidden := systemd.ParseLog(string(out))
		if err != nil && !hidden {
			if msg := rootErrText(err); msg != "" { // else the user gave up, and what was there stays
				sc.logErr = msg
			}
			return
		}
		sc.log, sc.hidden, sc.rootLog, sc.logErr = lines, hidden && !root, root, ""
		sc.logList.Position, sc.logFits = layout.Position{}, false // to the end
	}
	if root {
		u.runRoot(sc.s, i18n.F("svc.log.title", svc.Name), systemd.LogScript, []string{svc.Unit()}, nil, got)
		return
	}
	conn := sc.s.Conn
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out, err := conn.Run(ctx, systemd.LogCommand(svc.Unit()))
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		u.post(func() { got(out, err) })
	}()
}

// ask runs verb after the questions it needs: stopping always asks, restarting
// only where that could do harm.
func (sc *servicesScreen) ask(u *UI, svc systemd.Service, verb string) {
	run := func() { sc.do(u, svc, verb) }
	life, critical := svc.Lifeline(), u.critical(sc.s)
	var title, msg, ok string
	switch {
	case verb == "stop":
		title, msg, ok = i18n.F("svc.stop.title", svc.Name), i18n.T("svc.stop.msg"), i18n.T("svc.stop")
	case verb == "restart" && (life || critical):
		title, msg, ok = i18n.F("svc.restart.title", svc.Name), i18n.F("svc.restart.msg", sc.s.Host.Title()), i18n.T("svc.restart")
	default:
		run()
		return
	}
	if life {
		msg += "\n\n" + i18n.T("svc.lifeline")
	}
	if critical && (verb == "stop" || life) {
		u.confirmTyped(title, msg, ok, sc.s.Host.Title(), run)
		return
	}
	u.confirm(title, msg, ok, true, run)
	u.modal.(*Dialog).NoEnter = true
}

func (sc *servicesScreen) do(u *UI, svc systemd.Service, verb string) {
	if sc.busy {
		return
	}
	sc.busy = true
	gen := sc.gen
	what := map[string]string{"start": "svc.start", "stop": "svc.stop", "restart": "svc.restart"}[verb]
	u.runRoot(sc.s, i18n.T(what)+" "+i18n.Keep(svc.Name), systemd.Script, []string{verb, svc.Unit()}, nil, func(out []byte, err error) {
		if gen != sc.gen {
			return
		}
		sc.busy = false
		said := trimSpace(string(out))
		var re *sshx.RootError
		if errors.As(err, &re) && re.Started && re.Msg == "" && said != "" {
			err = errors.New(said)
			u.info(i18n.F("svc.problem", svc.Name), i18n.Keep(said))
		} else if err != nil {
			msg := rootErrText(err)
			if msg == "" {
				return // given up
			}
			u.info(i18n.F("svc.problem", svc.Name), msg)
		} else if said != "" { // done, with a remark: a socket will start it again, say
			u.info(svc.Name, i18n.Keep(said))
		} else {
			done := map[string]string{"start": "svc.started", "stop": "svc.didstop", "restart": "svc.restarted"}[verb]
			u.toastMsg(i18n.F(done, svc.Name))
		}
		sc.load(u)
		if sc.name == svc.Name && !sc.rootLog { // with sudo it would ask for the password again
			sc.readLog(u, false)
		}
	})
}

func (sc *servicesScreen) layoutOne(gtx C, u *UI) D {
	th := u.th
	if sc.gone(u) {
		return D{Size: gtx.Constraints.Max}
	}
	svc, _ := sc.one()
	for click, verb := range map[*widget.Clickable]string{&sc.start: "start", &sc.stop: "stop", &sc.restart: "restart"} {
		if click.Clicked(gtx) && !sc.busy && sc.s.connected() {
			sc.ask(u, svc, verb)
		}
	}
	if sc.logRefresh.Clicked(gtx) {
		sc.readLog(u, sc.rootLog)
	}
	if sc.logRoot.Clicked(gtx) {
		sc.readLog(u, true)
	}
	if sc.copy.Clicked(gtx) {
		u.pendingCopy = strings.Join(sc.log, "\n")
	}
	if sc.follo.Clicked(gtx) && sc.s.connected() {
		sc.s.openTerminalWith("", systemd.FollowCommand(svc.Unit(), sc.rootLog || sc.hidden), true)
	}
	state, col := svcState(th, svc)
	low := gtx.Constraints.Max.Y < gtx.Dp(420)
	return u.underCritical(gtx, sc.s, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			rigid(func(gtx C) D { return u.appBar(gtx, &sc.oneBar, true, svc.Name, sc.s.Host.Title()) }),
			rigid(func(gtx C) D { return sc.lostNote(gtx, u) }),
			rigid(func(gtx C) D {
				return column(gtx, func(gtx C) D {
					return th.Inset(4, 20, 8, 20).Layout(gtx, func(gtx C) D {
						return th.Col(gtx,
							rigid(func(gtx C) D {
								if low || svc.Description == "" {
									return D{}
								}
								return th.Inset(0, 0, 8, 0).Layout(gtx, func(gtx C) D { return th.Wrap(gtx, 14, svc.Description, th.P.TextSec) })
							}),
							rigid(func(gtx C) D {
								return th.Row(gtx, layout.Middle,
									rigid(func(gtx C) D { return dot(gtx, col, 10) }),
									spacerW(8),
									rigid(func(gtx C) D { return th.Text(gtx, 15, state, col, true) }),
									rigid(func(gtx C) D {
										if !svc.Boot {
											return D{}
										}
										return th.Inset(0, 0, 0, 12).Layout(gtx, func(gtx C) D { return th.Text(gtx, 13, i18n.T("svc.boot"), th.P.TextSec, false) })
									}),
								)
							}),
							spacerH(12),
							rigid(func(gtx C) D { return sc.buttons(gtx, th, svc) }),
						)
					})
				})
			}),
			rigid(func(gtx C) D { return divider(gtx, th) }),
			rigid(func(gtx C) D {
				return column(gtx, func(gtx C) D {
					return th.Inset(2, 8, 2, 20).Layout(gtx, func(gtx C) D {
						return th.Row(gtx, layout.Middle,
							flexed(1, func(gtx C) D { return th.Text(gtx, 15, i18n.T("svc.log"), th.P.Text, true) }),
							rigid(func(gtx C) D {
								return tipButton(gtx, th, &sc.copy, icCopy, 20, 44, th.P.TextSec, i18n.T("svc.log.copy"))
							}),
							rigid(func(gtx C) D {
								return tipButton(gtx, th, &sc.follo, icTerminal, 20, 44, th.P.TextSec, i18n.T("svc.log.follow"))
							}),
							rigid(func(gtx C) D {
								return tipButton(gtx, th, &sc.logRefresh, icRefresh, 20, 44, th.P.TextSec, i18n.T("action.refresh"))
							}),
						)
					})
				})
			}),
			rigid(func(gtx C) D {
				if !sc.hidden {
					return D{}
				}
				return column(gtx, func(gtx C) D {
					return th.Inset(0, 8, 4, 20).Layout(gtx, func(gtx C) D {
						return th.Row(gtx, layout.Middle,
							flexed(1, func(gtx C) D { return th.Wrap(gtx, 13, i18n.T("svc.log.hidden"), th.P.TextSec) }),
							rigid(func(gtx C) D { return button(gtx, th, &sc.logRoot, btnText, icSecurity, i18n.T("svc.log.root")) }),
						)
					})
				})
			}),
			flexed(1, func(gtx C) D { return column(gtx, func(gtx C) D { return sc.logView(gtx, th) }) }),
		)
	})
}

func (sc *servicesScreen) buttons(gtx C, th *Theme, svc systemd.Service) D {
	if sc.busy {
		gtx.Constraints.Min.Y = gtx.Dp(40)
		return th.Row(gtx, layout.Middle, rigid(func(gtx C) D { return th.Text(gtx, 14, i18n.T("svc.working"), th.P.TextSec, false) }))
	}
	if svc.State == systemd.Stopped || svc.State == systemd.Failed {
		return th.Row(gtx, layout.Middle, rigid(func(gtx C) D { return button(gtx, th, &sc.start, btnFilled, icBolt, i18n.T("svc.start")) }))
	}
	return th.Row(gtx, layout.Middle,
		rigid(func(gtx C) D { return button(gtx, th, &sc.restart, btnTonal, icRefresh, i18n.T("svc.restart")) }),
		spacerW(10),
		rigid(func(gtx C) D { return button(gtx, th, &sc.stop, btnOutline, icPower, i18n.T("svc.stop")) }),
	)
}

func (sc *servicesScreen) logView(gtx C, th *Theme) D {
	lines := sc.log
	switch {
	case sc.logErr != "":
		return emptyState(gtx, th, icError, i18n.T("svc.log"), sc.logErr, nil, "")
	case len(lines) == 0 && sc.logBusy:
		return spinner(gtx, th)
	case len(lines) == 0:
		return emptyState(gtx, th, icHistory, i18n.T("svc.log.empty"), "", nil, "")
	}
	sc.logList.ScrollToEnd = !sc.logFits
	dims := th.List(gtx, &sc.logList, len(lines), func(gtx C, i int) D {
		gtx.Locale = ltrLocale
		return layout.Inset{Top: 2, Bottom: 2, Left: 20, Right: 20}.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return monoWrap(gtx, th, lines[i], th.P.Text)
		})
	})
	if !sc.logFits && sc.logList.Position.Count == len(lines) && sc.logList.Position.Offset <= 0 {
		sc.logFits = true
		sc.logList.Position = layout.Position{}
		gtx.Execute(op.InvalidateCmd{})
	}
	return dims
}
