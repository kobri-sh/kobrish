package ui

import (
	"image"
	"image/color"
	"slices"
	"strings"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/term"
)

type terminalScreen struct {
	servers                                                        widget.Clickable
	back, files, ports, more, addTab, pick, kb, paste, retry, edit widget.Clickable
	closeBtn                                                       widget.Clickable
	dockAdd, dockHide                                              widget.Clickable
	dockOpen                                                       widget.Clickable
	unzoom, dockPos, dockMaxBtn                                    widget.Clickable
	keys                                                           [24]widget.Clickable
	keyList, tabList                                               widget.List
	search                                                         findBar
}

type extraKey struct {
	label string
	code  rune   // special key, or 0
	text  string // literal text
	latch int    // 1 = ctrl, 2 = alt
}

var extraKeys = []extraKey{
	{label: "ESC", code: uv.KeyEscape},
	{label: "TAB", code: uv.KeyTab},
	{label: "CTRL", latch: 1},
	{label: "ALT", latch: 2},
	{label: "←", code: uv.KeyLeft},
	{label: "↑", code: uv.KeyUp},
	{label: "↓", code: uv.KeyDown},
	{label: "→", code: uv.KeyRight},
	{label: "|", text: "|"},
	{label: "/", text: "/"},
	{label: "-", text: "-"},
	{label: "~", text: "~"},
	{label: "$", text: "$"},
	{label: ";", text: ";"},
	{label: ":", text: ":"},
	{label: "HOME", code: uv.KeyHome},
	{label: "END", code: uv.KeyEnd},
	{label: "PGUP", code: uv.KeyPgUp},
	{label: "PGDN", code: uv.KeyPgDown},
}

func (ts *terminalScreen) Layout(gtx C, u *UI) D {
	return u.underCritical(gtx, u.active, func(gtx C) D { return ts.layoutPage(gtx, u) })
}

func (ts *terminalScreen) layoutPage(gtx C, u *UI) D {
	th := u.th
	p := th.P
	s := u.active
	fill(gtx, image.Rectangle{Max: gtx.Constraints.Max}, u.termColors().Bg)
	if ts.back.Clicked(gtx) {
		u.goBack()
	}
	if ts.pick.Clicked(gtx) {
		u.openConnect(u.connectTerminal)
	}
	if ts.retry.Clicked(gtx) && s != nil {
		s.reopen()
	}
	if ts.edit.Clicked(gtx) {
		u.editSession(s)
	}
	if ts.closeBtn.Clicked(gtx) && s != nil {
		u.askClose(s)
		s = u.active
	}
	// The other servers are a tap away where that leaves the text enough lines:
	// not with the keyboard open.
	strip := len(u.sessions) > 1 && !u.tabsOnTop() && gtx.Constraints.Max.Y >= gtx.Dp(520)
	if s == nil || len(s.Terms) == 0 {
		if s != nil && s.connected() && ts.addTab.Clicked(gtx) {
			s.openTerminal("", true)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			rigid(func(gtx C) D { return ts.header(gtx, u, s, strip) }),
			rigid(func(gtx C) D { return ts.serverTabs(gtx, u, strip) }),
			flexed(1, func(gtx C) D {
				return layout.Center.Layout(gtx, func(gtx C) D {
					return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
						rigid(func(gtx C) D { return drawIcon(gtx, icTerminal, 56, p.TermChromeMuted) }),
						spacerH(12),
						rigid(func(gtx C) D {
							return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx C) D {
								return centered(gtx, th, 16, terminalNote(s), p.TermChromeText, false)
							})
						}),
						spacerH(16),
						rigid(func(gtx C) D {
							switch {
							case s != nil && s.connected():
								return darkButton(gtx, th, &ts.addTab, icAdd, i18n.T("term.newtab"))
							case s != nil && s.State == sConnecting:
								return D{}
							case s != nil:
								return th.Row(gtx, layout.Middle,
									rigid(func(gtx C) D { return darkButton(gtx, th, &ts.retry, icRefresh, i18n.T("action.retry")) }),
									rigid(func(gtx C) D {
										if !u.canEdit(s) {
											return D{}
										}
										return th.Inset(0, 0, 0, 10).Layout(gtx, func(gtx C) D {
											return darkButtonOn(gtx, th, &ts.edit, p.TermChromeBorder, p.TermChromeText, icEdit, i18n.T("action.edit"))
										})
									}),
									rigid(func(gtx C) D {
										return th.Inset(0, 0, 0, 10).Layout(gtx, func(gtx C) D {
											return tipButton(gtx, th, &ts.closeBtn, icClose, 22, 44, p.TermChromeText, i18n.T("action.close"))
										})
									}),
								)
							}
							return darkButton(gtx, th, &ts.pick, icServer, i18n.T("term.pickhost"))
						}),
					)
				})
			}),
		)
	}
	t := s.activeTerm()
	ts.handleActions(gtx, u, s, t)
	showKeys := u.mobile() // a computer has these keys
	// On its side a phone has little height, and with the keyboard open the
	// bars alone would fill it: the text goes first.
	h := gtx.Constraints.Max.Y
	noStats, textOnly := h < gtx.Dp(420), h < gtx.Dp(250)
	unless := func(hide bool, w layout.Widget) layout.FlexChild {
		return rigid(func(gtx C) D {
			if hide {
				return D{}
			}
			return w(gtx)
		})
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		unless(textOnly, func(gtx C) D { return ts.header(gtx, u, s, strip) }),
		unless(textOnly, func(gtx C) D { return ts.serverTabs(gtx, u, strip) }),
		unless(textOnly, func(gtx C) D { return ts.tabs(gtx, u, s) }),
		unless(noStats || !s.connected(), func(gtx C) D { return ts.statsStrip(gtx, u, s) }),
		flexed(1, func(gtx C) D { return u.layoutTerms(gtx, s) }),
		rigid(func(gtx C) D { return ts.lostBar(gtx, u, s) }),
		rigid(func(gtx C) D {
			if !showKeys || !s.connected() {
				return D{}
			}
			return ts.keyRow(gtx, u, t, true)
		}),
	)
}

// terminalNote is what the page says when s has no terminal to show.
func terminalNote(s *Session) string {
	switch {
	case s != nil && s.waiting():
		return i18n.F("conn.silent", s.Host.Title())
	case s == nil || s.connected():
		return i18n.T("term.none")
	case s.retrying:
		return i18n.F("conn.lost", s.Host.Title())
	case s.State == sConnecting:
		return i18n.F("conn.connectingto", s.Host.Title())
	case s.State == sFailed && s.Err != "":
		return i18n.F("conn.failed", s.Host.Title(), s.Err)
	}
	return i18n.F("conn.closed", s.Host.Title())
}

// lostBar is shown under a terminal whose connection was lost: its output can
// still be read, and it starts again when the server is back.
func (ts *terminalScreen) lostBar(gtx C, u *UI, s *Session) D {
	if s.connected() && !s.waiting() {
		return D{}
	}
	th, p := u.th, u.th.P
	return box(gtx, 0, p.TermChrome, color.NRGBA{}, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return th.Inset(8, 12, 8, 16).Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min.Y = gtx.Dp(40)
			return th.Row(gtx, layout.Middle,
				flexed(1, func(gtx C) D { return th.Wrap(gtx, 13, terminalNote(s), p.TermChromeText) }),
				spacerW(8),
				rigid(func(gtx C) D {
					if s.State != sFailed || !u.canEdit(s) {
						return D{}
					}
					gtx.Constraints.Min.Y = 0
					return tipButton(gtx, th, &ts.edit, icEdit, 24, 44, p.TermChromeText, i18n.T("action.edit"))
				}),
				rigid(func(gtx C) D {
					if s.State == sConnecting {
						return D{}
					}
					gtx.Constraints.Min.Y = 0
					return darkButton(gtx, th, &ts.retry, icRefresh, i18n.T("action.retry"))
				}),
			)
		})
	})
}

func (ts *terminalScreen) handleActions(gtx C, u *UI, s *Session, t *term.Terminal) {
	if ts.files.Clicked(gtx) {
		if s.Remote != nil {
			if cwd := t.Cwd(); cwd != "" {
				s.Remote.open(cwd)
			}
		}
		u.navigateRoot(PageFiles)
	}
	if ts.ports.Clicked(gtx) {
		u.showPorts(s)
	}
	if ts.addTab.Clicked(gtx) || ts.dockAdd.Clicked(gtx) {
		if !s.connected() {
			s.reopen()
			return
		}
		s.openTerminal(u.newTabDir(s, t), false)
	}
	if ts.more.Clicked(gtx) {
		u.terminalMenu(s, t)
	}
}

func (u *UI) termStyle() term.Style {
	size := unit.Sp(14)
	if u.data != nil && u.data.Settings.TermFontSize > 0 {
		size = unit.Sp(u.data.Settings.TermFontSize)
	}
	return term.Style{Shaper: u.th.Shaper, Face: u.th.Mono, TextSize: size, Colors: u.termColors(), Padding: 10, NoBar: u.th.NoBars}
}

func (u *UI) layoutTerm(gtx C, t *term.Terminal) D {
	if t == nil {
		return D{Size: gtx.Constraints.Max}
	}
	gtx.Constraints.Min = gtx.Constraints.Max
	u.drawing = append(u.drawing, t)
	s := u.active
	t.OnMenu = func(url string) { u.termMenu(s, t, url) }
	t.OnAction = func(a term.Action, arg string) bool { return u.termAction(s, t, a, arg) }
	t.OnPaste = nil
	if s != nil && u.critical(s) {
		t.OnPaste = func(text string, send func()) bool { u.confirmPaste(s, t, text, send); return true }
	}
	dims := t.Layout(gtx, u.termStyle())
	u.termScr.layoutFind(gtx, u, t)
	if !t.Alive() && (s == nil || s.connected() && s.reviving == 0) { // a lost connection has its own bar
		// Overlay a hint once the remote shell exited.
		th := u.th
		layout.S.Layout(gtx, func(gtx C) D {
			return layout.UniformInset(14).Layout(gtx, func(gtx C) D {
				return box(gtx, 12, th.P.TermChromeHi, color.NRGBA{}, func(gtx C) D {
					return layout.UniformInset(10).Layout(gtx, func(gtx C) D {
						return th.Text(gtx, 13, i18n.T("term.exited"), th.P.TermChromeText, false)
					})
				})
			})
		})
	}
	return dims
}

// serverTabs are the open servers under the page's header.
func (ts *terminalScreen) serverTabs(gtx C, u *UI, strip bool) D {
	if !strip {
		return D{}
	}
	m := op.Record(gtx.Ops)
	d := u.serverStrip(gtx, true)
	call := m.Stop()
	fill(gtx, image.Rectangle{Max: d.Size}, u.th.P.TermChrome)
	call.Add(gtx.Ops)
	return d
}

func (ts *terminalScreen) header(gtx C, u *UI, s *Session, strip bool) D {
	th := u.th
	many := len(u.sessions) > 1 && !strip && !u.tabsOnTop() // the name leads to the others
	if ts.servers.Clicked(gtx) {
		u.openSwitcher(swAll)
	}
	p := th.P
	fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, gtx.Dp(66)), p.TermChrome)
	return th.Inset(8, 6, 8, 6).Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.Y = gtx.Dp(50)
		return th.Row(gtx, layout.Middle,
			rigid(func(gtx C) D {
				if u.class == compact || len(u.back) > 0 {
					return th.Mirror(gtx, func(gtx C) D { return iconButton(gtx, th, &ts.back, icBack, p.TermChromeText) })
				}
				return layout.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx C) D { return drawIcon(gtx, icTerminal, 28, p.TermChromeText) })
			}),
			spacerW(4),
			flexed(1, func(gtx C) D {
				name := func(gtx C) D {
					title := i18n.T("app.name")
					if s != nil {
						title = i18n.Keep(s.Host.Title())
					}
					return th.Text(gtx, 17, title, p.TermChromeText, true)
				}
				titles := func(gtx C) D {
					return th.Col(gtx,
						rigid(func(gtx C) D {
							if !many {
								return name(gtx)
							}
							arrow := gtx.Dp(20)
							return th.Row(gtx, layout.Middle,
								rigid(func(gtx C) D {
									gtx.Constraints.Max.X = max(0, gtx.Constraints.Max.X-arrow)
									return name(gtx)
								}),
								rigid(func(gtx C) D { return drawIcon(gtx, icExpand, 20, p.TermChromeMuted) }),
							)
						}),
						rigid(func(gtx C) D {
							if s == nil {
								return th.Text(gtx, 12, i18n.T("conn.none"), p.TermChromeMuted, false)
							}
							return th.Row(gtx, layout.Middle,
								rigid(func(gtx C) D { return dot(gtx, sessColor(th, s), 8) }),
								spacerW(6),
								flexed(1, func(gtx C) D {
									return th.Text(gtx, 12, s.Host.Label(), p.TermChromeMuted, false)
								}),
							)
						}),
					)
				}
				if !many {
					return titles(gtx)
				}
				return pressable(gtx, th, &ts.servers, 8, titles)
			}),
			rigid(func(gtx C) D {
				if s == nil || !s.connected() {
					return D{}
				}
				if ts.unzoom.Clicked(gtx) {
					s.zoomPart()
					gtx.Execute(op.InvalidateCmd{})
				}
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D { return u.zoomChip(gtx, s) }),
					rigid(func(gtx C) D {
						return chromeButton(gtx, th, &ts.files, icFolderOpen, labelIf(u.class != compact, i18n.T("term.filemanager")))
					}),
					spacerW(6),
					rigid(func(gtx C) D {
						if u.class == compact { // in the menu: the server's name needs the room
							return D{}
						}
						return chromeButton(gtx, th, &ts.ports, icSwap, i18n.T("term.ports"))
					}),
					rigid(func(gtx C) D {
						return tipButton(gtx, th, &ts.more, icMore, 24, 44, p.TermChromeText, i18n.T("tip.more"))
					}),
				)
			}),
		)
	})
}

func labelIf(ok bool, s string) string {
	if ok {
		return s
	}
	return ""
}

// chromeButton is an outlined button on the dark terminal chrome.
func chromeButton(gtx C, th *Theme, click *widget.Clickable, ic Icon, label string) D {
	p := th.P
	gtx.Constraints.Min = image.Point{}
	return pressable(gtx, th, click, 10, func(gtx C) D {
		return box(gtx, 10, p.TermChromeHi, p.TermChromeBorder, func(gtx C) D {
			return th.Inset(7, 10, 7, 9).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D { return drawIcon(gtx, ic, 17, p.TermChromeText) }),
					rigid(func(gtx C) D {
						if label == "" {
							return D{}
						}
						return th.Inset(0, 0, 0, 6).Layout(gtx, func(gtx C) D { return th.Text(gtx, 13, label, p.TermChromeText, false) })
					}),
				)
			})
		})
	})
}

func darkButton(gtx C, th *Theme, click *widget.Clickable, ic Icon, label string) D {
	return darkButtonOn(gtx, th, click, th.P.Primary, rgb(0xFFFFFF), ic, label)
}

func darkButtonOn(gtx C, th *Theme, click *widget.Clickable, bg, fg color.NRGBA, ic Icon, label string) D {
	return pressable(gtx, th, click, 12, func(gtx C) D {
		return box(gtx, 12, bg, color.NRGBA{}, func(gtx C) D {
			return th.Inset(10, 16, 10, 14).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D { return drawIcon(gtx, ic, 18, fg) }),
					spacerW(8),
					rigid(func(gtx C) D { return th.Text(gtx, 14, label, fg, true) }),
				)
			})
		})
	})
}

func (ts *terminalScreen) tabs(gtx C, u *UI, s *Session) D {
	th := u.th
	p := th.P
	groups := s.groups()
	for _, g := range groups {
		tab := g.chip()
		// Holding a tab (touch) opens its menu.
		if tab.sel.Pressed() && !tab.held {
			if h := tab.sel.History(); len(h) > 0 {
				if start := h[len(h)-1].Start; gtx.Now.Sub(start) >= longPress {
					tab.held = true
					u.tabMenu(s, tab)
				} else {
					gtx.Execute(op.InvalidateCmd{At: start.Add(longPress + 10*time.Millisecond)})
				}
			}
		}
		for {
			if _, ok := tab.sel.Update(gtx); !ok {
				break
			}
			if tab.held {
				tab.held = false
				continue
			}
			s.setFront(g.front)
			g.front.t.RequestFocus(false)
			if !th.Touch && gtx.Now.Sub(tab.lastTap) < doubleClick {
				tab.lastTap = time.Time{}
				u.renameTab(s, tab)
			} else {
				tab.lastTap = gtx.Now
			}
		}
		if !tab.sel.Pressed() {
			// The menu usually takes the release, so no click comes to reset
			// this, and the next tap would be lost.
			tab.held = false
		}
		if rightClicked(gtx, &tab.ctx) {
			s.setFront(g.front)
			u.tabMenu(s, tab)
		}
		if tab.cls.Clicked(gtx) {
			s.closeGroup(g)
			return D{}
		}
	}
	fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, gtx.Dp(52)), p.TermChrome)
	return layout.Inset{Top: 2, Bottom: 8}.Layout(gtx, func(gtx C) D {
		n := len(groups) + 1
		return th.HList(gtx, &ts.tabList, n, func(gtx C, i int) D {
			l := unit.Dp(0)
			if i == 0 {
				l = 10
			}
			return layout.Inset{Left: l, Right: 8}.Layout(gtx, func(gtx C) D {
				if i == len(groups) {
					return pressable(gtx, th, &ts.addTab, 10, func(gtx C) D {
						return box(gtx, 10, color.NRGBA{}, p.TermChromeBorder, func(gtx C) D {
							return layout.UniformInset(8).Layout(gtx, func(gtx C) D { return drawIcon(gtx, icAdd, 20, p.TermChromeMuted) })
						})
					})
				}
				tab := groups[i].chip()
				return contextArea(gtx, &tab.ctx, func(gtx C) D {
					return termTabChip(gtx, th, tab, s.tabLabel(tab), groups[i] == s.frontGroup())
				})
			})
		})
	})
}

func termTabChip(gtx C, th *Theme, tab *termTab, label string, active bool) D {
	p := th.P
	bg, border, fg := color.NRGBA{}, p.TermChromeBorder, p.TermChromeMuted
	if active {
		bg, border, fg = withAlpha(p.Primary, 0x38), p.Primary, p.TermChromeText
	}
	if !tab.t.Alive() {
		fg = p.TermChromeMuted
	}
	return pressable(gtx, th, &tab.sel, 10, func(gtx C) D {
		return box(gtx, 10, bg, border, func(gtx C) D {
			return th.Inset(5, 4, 5, 10).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D {
						c := p.Success
						if !tab.t.Alive() {
							c = p.TermChromeMuted
						}
						return dot(gtx, c, 8)
					}),
					spacerW(7),
					rigid(func(gtx C) D {
						gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(220)) // a long name doesn't take the row
						return th.Name(gtx, 14, label, fg, active)
					}),
					rigid(func(gtx C) D {
						if !active {
							return layout.Spacer{Width: 6, Height: 26}.Layout(gtx) // as tall as the close button
						}
						return tipButton(gtx, th, &tab.cls, icClose, 15, 26, p.TermChromeMuted, i18n.T("action.close"))
					}),
				)
			})
		})
	})
}

func (ts *terminalScreen) statsStrip(gtx C, u *UI, s *Session) D {
	th := u.th
	p := th.P
	s.watchStats(gtx.Now)
	st := s.Stats
	h := gtx.Dp(34)
	fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, h), p.TermChrome)
	fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, 1), p.TermChromeBorder)
	fill(gtx, image.Rect(0, h-1, gtx.Constraints.Max.X, h), p.TermChromeBorder)
	gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = h, h
	item := func(ic Icon, txt string, end unit.Dp) layout.FlexChild {
		return rigid(func(gtx C) D {
			return th.Inset(0, end, 0, 0).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D { return drawIcon(gtx, ic, 15, p.TermChromeMuted) }),
					spacerW(6),
					rigid(func(gtx C) D { return th.Text(gtx, 12, txt, p.TermChromeMuted, false) }),
				)
			})
		})
	}
	// The longest form that fits: Arabic and big servers need more room.
	rams := []string{"—"}
	if st.MemTotal > 0 {
		pct := itoa(int(st.MemPercent()+0.5)) + "%"
		used := i18n.Size(int64(st.MemUsed))
		rams = []string{used + " / " + i18n.Size(int64(st.MemTotal)) + " (" + pct + ")", used + " (" + pct + ")", pct}
	}
	return th.Inset(0, 12, 0, 12).Layout(gtx, func(gtx C) D {
		return th.Start().Layout(gtx, func(gtx C) D {
			max := gtx.Constraints.Max.X
			for i, ram := range rams {
				free := gtx
				free.Constraints.Max.X = 1 << 16
				m := op.Record(gtx.Ops)
				d := th.Row(free, layout.Middle,
					item(icDashboard, i18n.F("strip.cpu", cpuText(st)), 16),
					item(icStorage, i18n.F("strip.ram", ram), 16),
					item(icHistory, i18n.F("conn.latency", ms(s.Conn.Latency())), 0),
				)
				call := m.Stop()
				if d.Size.X <= max || i == len(rams)-1 {
					call.Add(gtx.Ops)
					return d
				}
			}
			return D{}
		})
	})
}

// keyRow is the on-screen modifier/arrow row above the soft keyboard.
func (ts *terminalScreen) keyRow(gtx C, u *UI, t *term.Terminal, withKeyboard bool) D {
	th := u.th
	p := th.P
	for i, k := range extraKeys {
		if ts.keys[i].Clicked(gtx) {
			switch {
			case k.latch == 1:
				t.CtrlLatch = !t.CtrlLatch
			case k.latch == 2:
				t.AltLatch = !t.AltLatch
			case k.code != 0:
				t.SendKey(k.code, 0)
			default:
				t.SendText(k.text)
			}
			t.RequestFocus(u.mobile() && t.Focused())
		}
	}
	if ts.paste.Clicked(gtx) {
		t.RequestPaste(gtx)
	}
	if ts.kb.Clicked(gtx) {
		if t.Focused() && u.mobile() {
			gtx.Execute(key.SoftKeyboardCmd{Show: false})
			gtx.Execute(key.FocusCmd{})
		} else {
			t.RequestFocus(true)
		}
	}
	h := gtx.Dp(50)
	fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, h), p.TermChrome)
	fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, 1), p.TermChromeBorder)
	gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = h, h
	// Keys keep LTR order even in Arabic: they mirror a physical keyboard.
	gtx.Locale = ltrLocale
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		flexed(1, func(gtx C) D {
			ts.keyList.Axis = layout.Horizontal
			return ts.keyList.Layout(gtx, len(extraKeys), func(gtx C, i int) D {
				k := extraKeys[i]
				active := (k.latch == 1 && t.CtrlLatch) || (k.latch == 2 && t.AltLatch)
				l := unit.Dp(0)
				if i == 0 {
					l = 8
				}
				return layout.Inset{Left: l, Right: 6, Top: 8, Bottom: 8}.Layout(gtx, func(gtx C) D {
					return keyCap(gtx, th, &ts.keys[i], k.label, active)
				})
			})
		}),
		rigid(func(gtx C) D {
			return layout.Inset{Left: 4, Right: 2}.Layout(gtx, func(gtx C) D {
				return iconButtonSized(gtx, th, &ts.paste, icPaste, 20, 40, p.TermChromeText)
			})
		}),
		rigid(func(gtx C) D {
			if !withKeyboard {
				return D{}
			}
			ic := Icon(icKeyboard)
			if t.Focused() {
				ic = icKbHide
			}
			return layout.Inset{Right: 6}.Layout(gtx, func(gtx C) D {
				return iconButtonSized(gtx, th, &ts.kb, ic, 22, 40, p.TermChromeText)
			})
		}),
	)
}

func keyCap(gtx C, th *Theme, click *widget.Clickable, label string, active bool) D {
	p := th.P
	bg, fg, border := p.TermChromeHi, p.TermChromeText, p.TermChromeBorder
	if active {
		bg, fg, border = p.Primary, rgb(0xFFFFFF), p.Primary
	}
	size := unit.Sp(13)
	if strings.ContainsAny(label, "←↑↓→") {
		size = 20 // the font draws arrows small
	}
	return click.Layout(gtx, func(gtx C) D {
		pointer.CursorPointer.Add(gtx.Ops)
		if click.Pressed() {
			bg = mix(bg, rgb(0xFFFFFF), 0.15)
		}
		gtx.Constraints.Min = image.Pt(gtx.Dp(38), gtx.Constraints.Max.Y)
		return box(gtx, 7, bg, border, func(gtx C) D {
			return layout.Center.Layout(gtx, func(gtx C) D {
				return layout.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx C) D { return th.Text(gtx, size, label, fg, true) })
			})
		})
	})
}

// showPorts opens the tunnels of s's server.
func (u *UI) showPorts(s *Session) {
	u.tunScr.hostFilter = s.Host.ID
	u.navigate(PageTunnels)
}

// newTabDir is where a tab opened with "+" or "New tab" starts: on a desktop in
// the folder shown beside the terminal, elsewhere in that of the tab it came
// from (the folder its shell reported, else the one it started in).
func (u *UI) newTabDir(s *Session, t *term.Terminal) string {
	if s.Remote != nil && u.class == expanded {
		return s.Remote.Path
	}
	if t != nil {
		return s.termDir(t)
	}
	return ""
}

func (u *UI) terminalMenu(s *Session, t *term.Terminal) {
	m := &Menu{Title: s.Host.Title(), Subtitle: s.Host.Label(), Items: []MenuItem{
		{Icon: icAdd, Label: i18n.T("term.newtab"), Action: func() { s.openTerminal(u.newTabDir(s, t), false) }},
		{Icon: icCopy, Label: i18n.T("term.copyscreen"), Action: func() { u.pendingCopy = t.ScreenText() }},
		{Icon: icBolt, Label: i18n.T("svc.title"), Action: func() { u.openServices(s) }},
		{Icon: icAdd, Label: i18n.T("term.fontbigger"), Action: func() { u.termFont(1) }},
		{Icon: icClose, Label: i18n.T("term.fontsmaller"), Action: func() { u.termFont(-1) }},
		{Icon: icClose, Label: i18n.T("term.closetab"), Action: func() { s.closeTerm(s.ActiveTerm) }},
		{Icon: icPower, Label: i18n.F("sess.disconnect", s.Host.Title()), Danger: true, Action: s.close},
	}}
	if u.class == compact {
		m.Items = slices.Insert(m.Items, 1, MenuItem{Icon: icSwap, Label: i18n.T("term.ports"), Action: func() { u.showPorts(s) }})
	}
	u.openModal(m)
}

func (u *UI) termFont(delta int) {
	if u.data == nil {
		return
	}
	n := u.data.Settings.TermFontSize + delta
	if n < 9 || n > 28 {
		return
	}
	u.data.Settings.TermFontSize = n
	u.save()
}

// layoutTermDock is the desktop terminal panel on the right.
func (u *UI) layoutTermDock(gtx C) D {
	th := u.th
	p := th.P
	ts := &u.termScr
	s := u.active
	// These change the layout around this panel, which was already decided
	// for this frame: draw another one at once.
	if ts.dockHide.Clicked(gtx) {
		u.shell.dockOpen, u.shell.dockMax = false, false
		gtx.Execute(op.InvalidateCmd{})
	}
	if ts.dockMaxBtn.Clicked(gtx) || doubleClicked(gtx, &u.shell.dockTitle) {
		u.shell.dockMax = !u.shell.dockMax
		gtx.Execute(op.InvalidateCmd{})
	}
	if ts.unzoom.Clicked(gtx) && s != nil {
		s.zoomPart()
		gtx.Execute(op.InvalidateCmd{})
	}
	if ts.retry.Clicked(gtx) && s != nil {
		s.reopen()
	}
	if ts.edit.Clicked(gtx) {
		u.editSession(s)
		gtx.Execute(op.InvalidateCmd{})
	}
	bottom := u.data.Settings.TermDock == "bottom"
	if ts.dockPos.Clicked(gtx) {
		if bottom {
			u.data.Settings.TermDock = "right"
		} else {
			u.data.Settings.TermDock = "bottom"
		}
		bottom = !bottom
		u.shell.dockMax = false
		u.save()
		gtx.Execute(op.InvalidateCmd{})
	}
	maxIcon, maxTip := Icon(icFullscreen), i18n.T("tip.maximize")
	if u.shell.dockMax {
		maxIcon, maxTip = icFullscreenExit, i18n.T("tip.restore")
	}
	if s != nil && s.connected() && len(s.Terms) == 0 && (ts.dockAdd.Clicked(gtx) || ts.dockOpen.Clicked(gtx)) {
		dir := ""
		if s.Remote != nil {
			dir = s.Remote.Path
		}
		s.openTerminal(dir, false)
	}
	return box(gtx, 14, u.termColors().Bg, p.TermChromeBorder, func(gtx C) D {
		gtx.Constraints.Min = gtx.Constraints.Max
		// The terminal fills its area; keep the panel's round corners and border.
		bw := gtx.Dp(1)
		defer clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Max}.Inset(bw), gtx.Dp(14)-bw).Push(gtx.Ops).Pop()
		var t *term.Terminal
		if s != nil {
			t = s.activeTerm()
		}
		if t != nil {
			ts.handleActions(gtx, u, s, t)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			rigid(func(gtx C) D {
				if u.files.shared { // it is above the files and the terminal already
					return D{}
				}
				return u.criticalBar(gtx, s)
			}),
			rigid(func(gtx C) D {
				return th.Inset(8, 6, 6, 12).Layout(gtx, func(gtx C) D {
					title := i18n.T("term.session")
					if s != nil {
						name := s.Host.Title()
						if len(s.Terms) > 0 {
							name = s.tabLabel(s.frontGroup().chip())
						}
						title = i18n.F("dock.title", name)
					}
					return th.Row(gtx, layout.Middle,
						rigid(func(gtx C) D { return drawIcon(gtx, icTerminal, 18, p.TermChromeText) }),
						spacerW(8),
						flexed(1, func(gtx C) D {
							return titleArea(gtx, &u.shell.dockTitle, func(gtx C) D {
								gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, gtx.Dp(32))
								return layout.W.Layout(gtx, func(gtx C) D {
									gtx.Constraints.Min.X = gtx.Constraints.Max.X
									return th.Text(gtx, 13, title, p.TermChromeText, true)
								})
							})
						}),
						rigid(func(gtx C) D { return u.zoomChip(gtx, s) }),
						rigid(func(gtx C) D {
							if s != nil && len(s.groups()) > 1 {
								return D{} // the row of tabs has one
							}
							return tipButton(gtx, th, &ts.dockAdd, icAdd, 18, 32, p.TermChromeMuted, i18n.T("term.newtab"))
						}),
						rigid(func(gtx C) D {
							if u.shell.dockMax {
								return D{}
							}
							// Shows where the panel would go: at the bottom, or at the side.
							tip := i18n.T("tip.dockbottom")
							if bottom {
								tip = i18n.T("tip.dockright")
							}
							return tipButton(gtx, th, &ts.dockPos, dockIcon{bottom: !bottom, rtl: th.RTL}, 18, 32, p.TermChromeMuted, tip)
						}),
						rigid(func(gtx C) D {
							return tipButton(gtx, th, &ts.dockHide, icMinimize, 18, 32, p.TermChromeMuted, i18n.T("tip.minimize"))
						}),
						rigid(func(gtx C) D { return tipButton(gtx, th, &ts.dockMaxBtn, maxIcon, 18, 32, p.TermChromeMuted, maxTip) }),
					)
				})
			}),
			rigid(func(gtx C) D {
				if s == nil || len(s.groups()) < 2 {
					return D{}
				}
				return ts.tabs(gtx, u, s)
			}),
			rigid(func(gtx C) D {
				fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, 1), p.TermChromeBorder)
				return D{Size: image.Pt(0, 1)}
			}),
			flexed(1, func(gtx C) D {
				if t == nil {
					return layout.Center.Layout(gtx, func(gtx C) D {
						if s != nil && s.connected() {
							return button(gtx, th, &ts.dockOpen, btnFilled, icTerminal, i18n.T("hosts.terminal"))
						}
						return th.Text(gtx, 13, i18n.T("dock.hint"), p.TermChromeMuted, false)
					})
				}
				return u.layoutTerms(gtx, s)
			}),
			rigid(func(gtx C) D {
				if t == nil {
					return D{}
				}
				return ts.lostBar(gtx, u, s)
			}),
			rigid(func(gtx C) D {
				if t == nil || !u.mobile() { // a computer has these keys
					return D{}
				}
				return ts.keyRow(gtx, u, t, false)
			}),
		)
	})
}

// tabMenu is a terminal tab's own menu (right-click, or hold on touch).
func (u *UI) tabMenu(s *Session, tab *termTab) {
	u.openModal(&Menu{Title: s.tabLabel(tab), Items: []MenuItem{
		{Icon: icRename, Label: i18n.T("term.renametab"), Action: func() { u.renameTab(s, tab) }},
		{Icon: icClose, Label: i18n.T("term.closetab"), Action: func() {
			if slices.Contains(s.Terms, tab) {
				s.closeGroup(tab.in)
			}
		}},
	}})
}

// renameTab asks for a tab's name. An empty one brings back server:n. The name
// lasts as long as the tab, through reconnects; tabs aren't saved (decided).
func (u *UI) renameTab(s *Session, tab *termTab) {
	f := newField(i18n.T("term.tabname"), true)
	f.Hint = s.Host.Title() + ":" + itoa(tab.n)
	f.Editor.MaxLen = 40
	f.Editor.SetText(tab.name)
	f.Editor.SetCaret(len([]rune(tab.name)), 0) // all selected: typing replaces it
	u.openModal(&Dialog{Title: i18n.T("term.renametab"), Message: i18n.T("term.tabname.sub"), Fields: []*Field{f},
		Buttons: []DialogBtn{
			{Label: i18n.T("action.cancel"), Kind: btnText},
			{Label: i18n.T("action.rename"), Kind: btnFilled, Action: func(*Dialog) bool {
				tab.name = strings.Join(strings.Fields(f.Text()), " ")
				if t := tab.in.front.t; t.Alive() {
					t.RequestFocus(false)
				}
				return true
			}},
		}})
}
