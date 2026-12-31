package ui

import (
	"image"
	"image/color"
	"io"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"gioui.org/io/clipboard"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/stats"
)

type filesScreen struct {
	pageH int // of this frame

	// Set while underStats draws the page (desktop): what is above it.
	shared bool
	statsH int     // px
	topGap unit.Dp // between that and the panes

	bar        appBarState
	searchBtn  widget.Clickable
	sortBtn    widget.Clickable
	sessBtn    widget.Clickable
	closeBtn   widget.Clickable
	fab        widget.Clickable
	termPill   widget.Clickable
	panes      [2]widget.Clickable // Server, Local
	allow      widget.Clickable
	pickHost   widget.Clickable
	retry      widget.Clickable
	edit       widget.Clickable
	check      widget.Clickable
	search     *Field
	searching  bool
	queueBtns  map[int]*queueRowW
	clearQueue widget.Clickable
	queueFold  widget.Clickable
	stats      widget.Clickable
}

type queueRowW struct{ cancel, retry widget.Clickable }

func opOffset(gtx C, p image.Point) op.TransformStack { return op.Offset(p).Push(gtx.Ops) }

// setClipboard copies text on the next frame.
func (u *UI) copyText(gtx C, s string) {
	gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(s))})
	u.toastMsg(i18n.T("toast.copied"))
}

// serverTabs are the open servers, unless it is only the one in the title.
func (f *filesScreen) serverTabs(gtx C, u *UI) D {
	if len(u.sessions) < 2 {
		return D{}
	}
	return u.serverStrip(gtx, false)
}

func (f *filesScreen) Layout(gtx C, u *UI) D {
	if f.shared {
		return f.layoutPage(gtx, u)
	}
	return u.underCritical(gtx, u.active, func(gtx C) D { return f.layoutPage(gtx, u) })
}

func (f *filesScreen) layoutPage(gtx C, u *UI) D {
	f.pageH = gtx.Constraints.Max.Y
	s := u.active
	if f.pickHost.Clicked(gtx) {
		u.openConnect(nil)
	}
	if f.retry.Clicked(gtx) && s != nil {
		s.reopen()
	}
	if f.edit.Clicked(gtx) {
		u.editSession(s)
	}
	if f.check.Clicked(gtx) {
		u.checkSession(s)
	}
	if f.closeBtn.Clicked(gtx) && s != nil {
		u.askClose(s)
		s = u.active
	}
	if s == nil || s.Remote == nil {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			rigid(func(gtx C) D {
				if u.class == expanded {
					return D{}
				}
				return u.appBar(gtx, &f.bar, false, i18n.T("nav.files"), "")
			}),
			rigid(func(gtx C) D { return f.serverTabs(gtx, u) }),
			flexed(1, func(gtx C) D {
				return u.noServer(gtx, s, icFolderOpen, i18n.T("files.noconnhint"), &f.pickHost, &f.retry, &f.edit, &f.check, &f.closeBtn)
			}),
		)
	}
	if !s.connected() || s.waiting() {
		// The list stays, to read and to come back to.
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			flexed(1, func(gtx C) D { return f.layoutPanes(gtx, u, s) }),
			rigid(func(gtx C) D { return f.lostBar(gtx, u, s) }),
		)
	}
	return f.layoutPanes(gtx, u, s)
}

// lostBar says under the files that the connection was lost.
func (f *filesScreen) lostBar(gtx C, u *UI, s *Session) D {
	th := u.th
	return th.Inset(6, 16, 10, 16).Layout(gtx, func(gtx C) D {
		return card(gtx, th, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return th.Inset(6, 8, 6, 16).Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.Y = gtx.Dp(44)
				return th.Row(gtx, layout.Middle,
					flexed(1, func(gtx C) D { return th.Wrap(gtx, 14, terminalNote(s), th.P.Text) }),
					spacerW(8),
					rigid(func(gtx C) D {
						if s.State != sFailed || !u.canEdit(s) {
							return D{}
						}
						gtx.Constraints.Min.Y = 0
						return tipButton(gtx, th, &f.edit, icEdit, 24, 44, th.P.TextSec, i18n.T("action.edit"))
					}),
					rigid(func(gtx C) D {
						if s.State == sConnecting {
							return D{}
						}
						gtx.Constraints.Min.Y = 0
						return button(gtx, th, &f.retry, btnText, icRefresh, i18n.T("action.retry"))
					}),
				)
			})
		})
	})
}

func (f *filesScreen) layoutPanes(gtx C, u *UI, s *Session) D {
	th := u.th
	b := s.Remote
	if u.class == expanded {
		return u.layoutDualPane(gtx, f, s)
	}

	for i := range f.panes {
		if f.panes[i].Clicked(gtx) && s.onLocal != (i == 1) {
			s.onLocal = i == 1
			b.selected, f.searching = map[string]bool{}, false
			if f.search != nil {
				f.search.Editor.SetText("")
			}
		}
	}
	b = u.phonePane()
	u.selectionClicks(gtx, b)
	if f.allow.Clicked(gtx) && u.plat.AskStorage != nil {
		u.plat.AskStorage()
	}

	// Header actions.
	if f.searchBtn.Clicked(gtx) {
		f.searching = !f.searching
		if f.search == nil {
			f.search = newField("", true)
		}
		if !f.searching {
			f.search.Editor.SetText("")
			b.setQuery("")
		} else {
			gtx.Execute(key.FocusCmd{Tag: &f.search.Editor})
		}
	}
	if f.searching && f.search != nil {
		b.setQuery(f.search.Text())
	} else {
		b.setQuery("") // perhaps left from the search box of a wide window
	}
	if f.sortBtn.Clicked(gtx) {
		u.sortMenu(b)
	}
	if f.fab.Clicked(gtx) {
		u.createMenu(b)
	}
	if f.termPill.Clicked(gtx) {
		s.showShell(b.Path)
	}

	// Between the app bar and the files; on its side a phone has no room to
	// keep it there, so it scrolls away with them.
	low := u.size.Y < gtx.Dp(480) && u.size.X > u.size.Y
	if f.sessBtn.Clicked(gtx) {
		u.sessionMenu(!low)
	}
	panes := func(gtx C) D {
		return th.Inset(0, 16, 8, 16).Layout(gtx, func(gtx C) D {
			sel := 0
			if b == u.local {
				sel = 1
			}
			return segmented(gtx, th, f.panes[:], []string{i18n.T("pane.server"), i18n.T("pane.local")}, sel)
		})
	}
	blocked := b == u.local && u.noStorage
	above := []layout.Widget{}
	if low && !blocked {
		above = append(above, panes)
	}

	return layout.Stack{}.Layout(gtx,
		layout.Stacked(func(gtx C) D {
			gtx.Constraints.Min = gtx.Constraints.Max
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				rigid(func(gtx C) D {
					if b.selecting() {
						return u.selectionBar(gtx, b)
					}
					return u.appBar(gtx, &f.bar, false, s.Host.Title(), s.Host.Label(),
						barAction{&f.searchBtn, icSearch}, barAction{&f.sortBtn, icSort}, barAction{&f.sessBtn, icMore})
				}),
				rigid(func(gtx C) D {
					if low {
						return D{}
					}
					return f.serverTabs(gtx, u)
				}),
				rigid(func(gtx C) D {
					if !f.searching || f.search == nil {
						return D{}
					}
					return th.Inset(0, 16, 8, 16).Layout(gtx, func(gtx C) D {
						f.search.Hint = i18n.T("files.search") // the language may have changed since
						return f.search.Layout(gtx, th)
					})
				}),
				rigid(func(gtx C) D {
					if low && !blocked {
						return D{}
					}
					return panes(gtx)
				}),
				flexed(1, func(gtx C) D {
					if blocked {
						return emptyStateBtn(gtx, th, icFolderOpen, i18n.T("storage.title"), i18n.T("storage.hint"), &f.allow, icKey, i18n.T("storage.allow"))
					}
					return u.browserList(gtx, b, above...)
				}),
				rigid(func(gtx C) D {
					if b.selecting() {
						return u.selectionActions(gtx, b, low)
					}
					if u.clip != nil && !blocked {
						return u.pasteBar(gtx, b)
					}
					if b == u.local {
						return D{}
					}
					return layout.Inset{Top: 6, Bottom: 10, Left: 16, Right: 16}.Layout(gtx, func(gtx C) D {
						return layout.Center.Layout(gtx, func(gtx C) D { return termPill(gtx, th, &f.termPill, b.Path, len(s.Terms)) })
					})
				}),
			)
		}),
		layout.Expanded(func(gtx C) D {
			if blocked || b.selecting() {
				return D{Size: gtx.Constraints.Min}
			}
			return th.Corner().Layout(gtx, func(gtx C) D {
				return layout.Inset{Bottom: 70, Left: 18, Right: 18}.Layout(gtx, func(gtx C) D { return fab(gtx, th, &f.fab, icAdd) })
			})
		}),
	)
}

// noServer is the page of files or terminals while s is nil or not connected.
func (u *UI) noServer(gtx C, s *Session, ic Icon, hint string, pick, retry, edit, check, closeBtn *widget.Clickable) D {
	th := u.th
	switch {
	case s == nil:
		return emptyState(gtx, th, ic, i18n.T("files.noconn"), hint, pick, i18n.T("files.connectto"))
	case s.noFiles && s.connected() && s.opening == 0:
		if s.noFilesTerm.Clicked(gtx) {
			s.showShell("")
		}
		open := &s.noFilesTerm
		if u.class == expanded && len(s.Terms) > 0 {
			open = nil // it is beside this
		}
		return emptyStateBtn(gtx, th, icFolderOpen, i18n.T("files.nosftp"), i18n.T("files.nosftp.hint"), open, icTerminal, i18n.T("hosts.terminal"))
	case s.State == sConnecting || s.State == sConnected:
		return layout.Center.Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				rigid(func(gtx C) D {
					gtx.Constraints.Max = image.Pt(gtx.Dp(44), gtx.Dp(44))
					l := material.Loader(th.Theme)
					l.Color = th.P.Primary
					return l.Layout(gtx)
				}),
				spacerH(14),
				rigid(func(gtx C) D {
					return th.Text(gtx, 16, i18n.F("conn.connectingto", s.Host.Title()), th.P.TextSec, false)
				}),
			)
		})
	default:
		msg := s.Err
		if msg == "" {
			msg = i18n.T("conn.disconnected")
		}
		// Again, why it fails, correct it, give up.
		more := []layout.Widget{func(gtx C) D { return button(gtx, th, check, btnOutline, icPing, i18n.T("ck.title")) }}
		if u.canEdit(s) {
			more = append(more, func(gtx C) D { return button(gtx, th, edit, btnOutline, icEdit, i18n.T("action.edit")) })
		}
		more = append(more, func(gtx C) D { return button(gtx, th, closeBtn, btnOutline, icClose, i18n.T("action.close")) })
		title := i18n.F("conn.failed.title", s.Host.Title())
		if s.retrying || s.waiting() {
			title, msg = terminalNote(s), ""
			if s.retrying {
				msg = s.Err // why the last try failed
			}
		}
		return emptyStateBtn(gtx, th, icError, title, msg, retry, icRefresh, i18n.T("action.retry"), more...)
	}
}

// --- list -------------------------------------------------------------------------

// browserList renders above, the ring card, breadcrumbs and rows in one scroll.
func (u *UI) browserList(gtx C, b *Browser, above ...layout.Widget) D {
	th := u.th
	b.followShell(gtx)
	header := above
	if b.sess != nil {
		header = append(header, func(gtx C) D {
			return th.Inset(4, 16, 12, 16).Layout(gtx, func(gtx C) D {
				// A phone on its side: leave room for the files.
				return u.statsCard(gtx, b.sess, false, u.size.Y < gtx.Dp(480) && u.size.X > u.size.Y)
			})
		})
	}
	header = append(header,
		func(gtx C) D {
			return th.Inset(0, 12, 6, 12).Layout(gtx, func(gtx C) D { return u.pathBar(gtx, b) })
		},
		func(gtx C) D { return divider(gtx, th) },
	)
	// The rows handle clicks while the list is drawn: keep to one length.
	view := b.view
	n := len(header) + max(1, len(view)) + 1
	b.headRows = len(header)
	// While selecting, the list is taller (the terminal button is hidden). Room
	// below the last file keeps the rows where the finger is.
	end, high := gtx.Dp(90), gtx.Constraints.Max.Y
	if !b.selecting() {
		b.listH = high
	} else if b.listH > 0 {
		end += max(0, high-b.listH)
	}
	return th.List(gtx, &b.list, n, func(gtx C, i int) D {
		if i < len(header) {
			return header[i](gtx)
		}
		i -= len(header)
		if i == max(1, len(view)) {
			return D{Size: image.Pt(gtx.Constraints.Min.X, end)}
		}
		if len(view) == 0 {
			return u.listStatus(gtx, b)
		}
		return u.fileRow(gtx, b, view[i])
	})
}

func (u *UI) listStatus(gtx C, b *Browser) D {
	th := u.th
	// In a short pane (the terminal docked below) stay inside it.
	gtx.Constraints.Min.Y = min(gtx.Dp(220), gtx.Constraints.Max.Y)
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	switch {
	case b.loading:
		return layout.Center.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Max = image.Pt(gtx.Dp(36), gtx.Dp(36))
			l := material.Loader(th.Theme)
			l.Color = th.P.Primary
			return l.Layout(gtx)
		})
	case b.err != "":
		if b.retryBtn.Clicked(gtx) {
			b.reload()
		}
		return emptyStateBtn(gtx, th, icError, i18n.T("files.loaderr"), b.err, &b.retryBtn, icRefresh, i18n.T("action.retry"))
	case b.query != "":
		return emptyState(gtx, th, icSearch, i18n.T("files.nomatch"), b.query, nil, "")
	default:
		hint := i18n.T("files.emptyhint")
		if b.sess == nil {
			hint = i18n.T("files.emptyhint.local")
		}
		return emptyState(gtx, th, icFolderOpen, i18n.T("files.empty"), hint, nil, "")
	}
}

// breadcrumbs renders / > var > www > site as chips.
func (u *UI) breadcrumbs(gtx C, b *Browser) D {
	th := u.th
	parts := splitPath(b.Path, b.fs.Remote())
	// The filesystem root, shown as such ("/" or "C:\\"): a house icon would suggest the
	// home folder.
	root := rootOf(b.Path, b.fs.Remote())
	rootName := root
	if h := b.phoneHome(); h != "" && (b.Path == h || strings.HasPrefix(b.Path, h+"/")) {
		root, rootName = h, i18n.T("storage.phone")
		parts = parts[len(splitPath(h, false)):]
	}
	if b.homeBtn.Clicked(gtx) {
		b.open(root)
	}
	for i := range parts {
		if b.crumbs.at(i).Clicked(gtx) {
			b.open(parts[i].path)
		}
	}
	n := len(parts) + 1
	// In a new folder or a resized window, reveal the deepest crumb.
	if w := gtx.Constraints.Max.X; b.crumbPath != b.Path || b.crumbW != w {
		b.crumbPath, b.crumbW = b.Path, w
		b.crumbList.Position = layout.Position{First: n - 1}
	}
	return th.HList(gtx, &b.crumbList, n, func(gtx C, i int) D {
		if i == 0 {
			return crumbChip(gtx, th, &b.homeBtn, nil, rootName, n == 1)
		}
		p := parts[i-1]
		return th.Row(gtx, layout.Middle,
			rigid(func(gtx C) D {
				return layout.Inset{Left: 2, Right: 2}.Layout(gtx, func(gtx C) D {
					return th.Mirror(gtx, func(gtx C) D { return drawIcon(gtx, icChevron, 18, th.P.TextMuted) })
				})
			}),
			rigid(func(gtx C) D { return crumbChip(gtx, th, b.crumbs.at(i-1), nil, p.name, i == n-1) }),
		)
	})
}

func crumbChip(gtx C, th *Theme, click *widget.Clickable, ic Icon, label string, current bool) D {
	bg, border, fg := th.P.SurfaceAlt, th.P.Border, th.P.TextSec
	if current {
		bg, fg = th.P.Surface, th.P.Text
	}
	return pressable(gtx, th, click, 10, func(gtx C) D {
		return box(gtx, 10, bg, border, func(gtx C) D {
			return layout.Inset{Top: 6, Bottom: 6, Left: 10, Right: 10}.Layout(gtx, func(gtx C) D {
				if ic != nil {
					return drawIcon(gtx, ic, 20, fg)
				}
				gtx.Locale = ltrLocale
				return th.Text(gtx, 15, label, fg, current)
			})
		})
	})
}

type crumb struct{ name, path string }

func splitPath(p string, remote bool) []crumb {
	var out []crumb
	if remote || !strings.Contains(p, `\`) {
		acc := ""
		for _, part := range strings.Split(p, "/") {
			if part == "" {
				continue
			}
			acc += "/" + part
			out = append(out, crumb{name: part, path: acc})
		}
		return out
	}
	// Windows: C:\Users\me
	acc := ""
	for i, part := range strings.Split(p, `\`) {
		if part == "" {
			continue
		}
		switch {
		case i == 0:
			acc = part + `\`
		case strings.HasSuffix(acc, `\`):
			acc += part
		default:
			acc += `\` + part
		}
		out = append(out, crumb{name: part, path: acc})
	}
	return out
}

// rootOf returns the filesystem root for the first chip.
func rootOf(p string, remote bool) string {
	if !remote && len(p) >= 2 && p[1] == ':' {
		return p[:2] + `\`
	}
	return "/"
}

// fileRow is the phone row: checkbox, icon, name/meta, download, menu.
func (u *UI) fileRow(gtx C, b *Browser, e sftpx.Entry) D {
	th := u.th
	r := b.row(e.Path)
	u.handleRow(gtx, b, e, r)
	sel := b.selected[e.Path]
	return contextArea(gtx, &r.ctx, func(gtx C) D {
		return clickUnder(gtx, &r.click, func(gtx C) D {
			pointer.CursorPointer.Add(gtx.Ops)
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			m := op.Record(gtx.Ops)
			dims := th.Inset(6, 6, 6, 8).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D { return checkbox(gtx, th, &r.check, sel) }),
					spacerW(6),
					rigid(func(gtx C) D { return entryIcon(gtx, th, e, 42) }),
					spacerW(12),
					flexed(1, func(gtx C) D {
						return th.Col(gtx,
							rigid(func(gtx C) D { return th.Name(gtx, 16, e.Name, th.P.Text, false) }),
							spacerH(2),
							rigid(func(gtx C) D {
								// Each part is its own label so the row puts them in reading
								// order (right to left in Arabic); one string with the LTR
								// permissions at its end let the bidi algorithm move the dots.
								part := func(txt string) layout.FlexChild {
									return rigid(func(gtx C) D { return th.Text(gtx, 13, txt, th.P.TextSec, false) })
								}
								return th.Row(gtx, layout.Middle,
									part(b.itemsLabel(e)),
									part(" • "),
									part(i18n.ShortDate(e.ModTime, u.now)),
									rigid(func(gtx C) D {
										if !b.hasModes() {
											return D{}
										}
										return th.Text(gtx, 13, " • ", th.P.TextSec, false)
									}),
									rigid(func(gtx C) D {
										if !b.hasModes() {
											return D{}
										}
										gtx.Locale = ltrLocale
										return th.Text(gtx, 13, permString(e.Mode, e.IsDir), th.P.TextSec, false)
									}),
								)
							}),
						)
					}),
					rigid(func(gtx C) D { return iconButtonSized(gtx, th, &r.more, icMore, 22, 36, th.P.TextSec) }),
				)
			})
			call := m.Stop()
			if sel {
				fill(gtx, image.Rectangle{Max: dims.Size}, th.P.Selection)
			} else {
				hoverOverlay(gtx, th, &r.click, dims.Size, 0)
			}
			b.drawEntry(gtx, e, call)
			// Separator.
			fill(gtx, image.Rect(gtx.Dp(64), dims.Size.Y-1, dims.Size.X, dims.Size.Y), th.P.Divider)
			return dims
		})
	})
}

// handleRow processes taps, long-press selection and row buttons.
func (u *UI) handleRow(gtx C, b *Browser, e sftpx.Entry, r *rowW) {
	// The selection bar and counts above the list were drawn before this row saw its click:
	// draw again when the selection changes.
	before := len(b.selected)
	defer func() {
		if len(b.selected) != before || b.takeFocus {
			gtx.Execute(op.InvalidateCmd{})
		}
	}()
	if r.check.Clicked(gtx) {
		b.toggle(e.Path)
		b.focusPane()
	}
	// With a mouse one click selects and two open, unless the user wants one.
	mouse := u.class == expanded && !u.mobile() && !u.data.Settings.OneClick
	if right := rightClicked(gtx, &r.ctx); right || r.more.Clicked(gtx) {
		if right && u.class == expanded && !b.selected[e.Path] {
			b.selectOnly(e.Path)
		}
		if b.selected[e.Path] && len(b.selected) > 1 {
			u.selectionMenu(b)
		} else {
			u.entryMenu(b, e)
		}
	}
	// Long press enters selection mode.
	if !mouse && r.click.Pressed() && !r.longPressed {
		if h := r.click.History(); len(h) > 0 {
			start := h[len(h)-1].Start
			if gtx.Now.Sub(start) >= 450*time.Millisecond {
				r.longPressed = true
				b.toggle(e.Path)
			} else {
				gtx.Execute(op.InvalidateCmd{At: start.Add(460 * time.Millisecond)})
			}
		}
	}
	for {
		c, ok := r.click.Update(gtx)
		if !ok {
			break
		}
		b.focusPane()
		if r.longPressed {
			r.longPressed = false
			continue
		}
		// The second click of a double-click on a folder falls on whatever the
		// folder shows in that place.
		if gtx.Now.Sub(b.enteredAt) < doubleClick {
			continue
		}
		double := u.class == expanded && gtx.Now.Sub(r.clickedAt) < doubleClick
		r.clickedAt = gtx.Now
		if mouse {
			switch {
			case c.Modifiers.Contain(key.ModShift):
				b.selectTo(e.Path)
			case c.Modifiers.Contain(key.ModShortcut):
				b.toggle(e.Path)
			case double && e.IsDir:
				b.enteredAt = gtx.Now
				b.open(e.Path)
			case double:
				r.clickedAt = time.Time{}
				u.openEntry(b, e)
			default:
				b.selectOnly(e.Path)
				gtx.Execute(op.InvalidateCmd{})
			}
			continue
		}
		switch {
		case double && !e.IsDir:
			b.toggle(e.Path) // undo what the first click did
			r.clickedAt = time.Time{}
			u.openEntry(b, e)
		case b.selecting():
			b.toggle(e.Path)
		case e.IsDir:
			b.enteredAt = gtx.Now
			b.open(e.Path)
		case u.class == expanded:
			b.toggle(e.Path)
		default:
			u.entryMenu(b, e)
		}
	}
}

// doubleClick is the longest time between the clicks of a double-click, the
// same as GTK's.
const doubleClick = 400 * time.Millisecond

func isEditable(e sftpx.Entry) bool {
	if e.IsDir || e.Broken || e.Size > 2<<20 {
		return false
	}
	switch e.Kind {
	case sftpx.KindImage, sftpx.KindVideo, sftpx.KindAudio, sftpx.KindArchive:
		return false
	}
	return true
}

// entryMenu is the per-file action sheet.
func (u *UI) entryMenu(b *Browser, e sftpx.Entry) {
	sub := b.itemsLabel(e)
	if b.hasModes() {
		sub += " • " + i18n.LTRMark + permString(e.Mode, e.IsDir) + i18n.LTRMark
	}
	m := &Menu{Title: e.Name, Subtitle: sub, Lead: kindIcon{u.th, e}}
	add := func(ic Icon, label string, danger bool, f func()) {
		m.Items = append(m.Items, MenuItem{Icon: ic, Label: label, Danger: danger, Action: f})
	}
	keys := func(k string) { m.Items[len(m.Items)-1].Keys = k }
	if e.IsDir {
		add(icFolderOpen, i18n.T("action.open"), false, func() { b.open(e.Path) })
		keys("Enter")
		if b.sess != nil {
			add(icTerminal, i18n.T("files.termhere"), false, func() { b.sess.openTerminal(e.Path, true) })
		}
	}
	edit := func() {
		if isEditable(e) {
			add(icEdit, i18n.T("files.edit"), false, func() { u.editorScr.open(u, b, e) })
		}
	}
	// What a double-click does comes first.
	switch text := isText(e); {
	case !u.canOpen(e):
		edit()
	case text:
		edit()
		add(icOpenNew, i18n.T("open.other"), false, func() { u.openExternal(b, e) })
	default:
		add(icOpenNew, i18n.T("open.default"), false, func() { u.openExternal(b, e) })
		edit()
	}
	if b.sess != nil {
		add(icDownload, i18n.T("action.download"), false, func() { b.download([]sftpx.Entry{e}) })
		if u.canCopyToLocal() {
			add(icDownload, i18n.F("files.tolocal", u.localDir()), false, func() { u.copyBetween(b, []sftpx.Entry{e}, u.local) })
		}
	} else if s := u.active; s != nil && s.Remote != nil {
		add(icUpload, i18n.F("files.uploadto", s.Host.Title()), false, func() { u.copyBetween(b, []sftpx.Entry{e}, s.Remote) })
	}
	add(icCopy, i18n.T("action.copy"), false, func() { b.toClip([]sftpx.Entry{e}, false) })
	keys(keyLabel("C"))
	add(icCut, i18n.T("action.cut"), false, func() { b.toClip([]sftpx.Entry{e}, true) })
	keys(keyLabel("X"))
	add(icRename, i18n.T("action.rename"), false, func() { u.renameDialog(b, e) })
	keys("F2")
	if b.hasModes() {
		add(icSecurity, i18n.T("files.permissions"), false, func() { u.chmodDialog(b, e) })
	}
	add(icLink, i18n.T("files.copypath"), false, func() { u.pendingCopy = e.Path })
	if e.IsDir && b.sess != nil {
		m.Items = append(m.Items, u.saveFolderItem(b, e.Path))
	}
	add(icInfo, i18n.T("files.props"), false, func() { u.showProperties(b, e) })
	if keys("Alt+Enter"); onMac {
		keys("⌘I")
	}
	add(icDelete, i18n.T("action.delete"), true, func() { u.confirmDelete(b, []sftpx.Entry{e}) })
	keys(delLabel)
	u.openModal(m)
}

// canCopyToLocal: on a phone, server files can go to the folder open in Local.
// (On a desktop, Download does that.)
func (u *UI) canCopyToLocal() bool {
	return u.mobile() && u.local != nil && u.local.Path != "" && !u.noStorage
}

// localDir names the folder open in Local.
func (u *UI) localDir() string {
	p, h := u.local.Path, u.local.phoneHome()
	if p == h {
		return i18n.T("storage.phone")
	}
	if h != "" {
		p = strings.TrimPrefix(p, h+"/")
	}
	return shortPath(p)
}

// hasModes: a phone's shared storage has no permissions to change.
func (b *Browser) hasModes() bool { return b.sess != nil || !b.u.mobile() }

type kindIcon struct {
	th *Theme
	e  sftpx.Entry
}

func (k kindIcon) Layout(gtx C, _ color.NRGBA) D { return entryIcon(gtx, k.th, k.e, 40) }

func (u *UI) confirmDelete(b *Browser, es []sftpx.Entry) {
	if len(es) == 0 {
		return
	}
	critical := b.sess != nil && u.critical(b.sess)
	if !u.data.Settings.ConfirmDelete && !critical {
		b.remove(es)
		return
	}
	msg := i18n.F("files.deletemsg1", es[0].Name)
	if len(es) > 1 {
		msg = i18n.Plural("files.deletemsg", len(es))
	}
	if critical {
		u.confirmTyped(i18n.T("files.deletetitle"), msg, i18n.T("action.delete"), b.sess.Host.Title(), func() { b.remove(es) })
		return
	}
	u.confirm(i18n.T("files.deletetitle"), msg, i18n.T("action.delete"), true, func() { b.remove(es) })
}

// createMenu is the "+" FAB sheet.
func (u *UI) createMenu(b *Browser) {
	m := &Menu{Title: i18n.T("files.create"), Items: []MenuItem{
		{Icon: icNewFolder, Label: i18n.T("files.newfolder"), Action: func() { u.newFolderDialog(b) }},
		{Icon: icNoteAdd, Label: i18n.T("files.newfile"), Action: func() { u.newFileDialog(b) }},
	}}
	if b.sess != nil {
		m.Items = append(m.Items, MenuItem{Icon: icAttach, Label: i18n.T("files.uploadpick"), Action: b.uploadPicked})
	}
	m.Items = append(m.Items, MenuItem{Icon: icRefresh, Label: i18n.T("action.refresh"), Action: b.reload})
	u.openModal(m)
}

func (u *UI) newFolderDialog(b *Browser) {
	u.prompt(i18n.T("files.newfolder"), i18n.T("files.name"), "", i18n.T("action.create"), true, b.mkdir)
}

func (u *UI) newFileDialog(b *Browser) {
	u.prompt(i18n.T("files.newfile"), i18n.T("files.name"), "", i18n.T("action.create"), true, b.newFile)
}

// folderMenu is the desktop menu for the open folder itself: a right click
// below its files, or the pane's last button.
func (u *UI) folderMenu(b *Browser) {
	m := &Menu{}
	add := func(ic Icon, label, keys string, f func()) {
		m.Items = append(m.Items, MenuItem{Icon: ic, Label: label, Keys: keys, Action: f})
	}
	if u.clip != nil {
		add(icPaste, i18n.T("term.paste"), keyLabel("V"), b.paste)
	}
	add(icNewFolder, i18n.T("files.newfolder"), keyLabel("Shift+N"), func() { u.newFolderDialog(b) })
	add(icNoteAdd, i18n.T("files.newfile"), "", func() { u.newFileDialog(b) })
	if b.sess != nil {
		add(icAttach, i18n.T("files.uploadpick"), "", b.uploadPicked)
	}
	add(icSelectAll, i18n.T("files.selectall"), keyLabel("A"), func() {
		if !b.allSelected() {
			b.selectAll()
		}
	})
	add(icSort, i18n.T("sort.title"), "", func() { u.sortMenu(b) })
	add(icRefresh, i18n.T("action.refresh"), "F5", b.reload)
	u.openModal(m)
}

// selectionClicks handles the buttons shown while files are selected; every
// layout has the same ones.
func (u *UI) selectionClicks(gtx C, b *Browser) {
	if b.closeSel.Clicked(gtx) {
		b.selected = map[string]bool{}
		if u.class == expanded {
			b.focusPane()
		}
	}
	if b.selAllBtn.Clicked(gtx) {
		b.selectAll()
		if u.class == expanded {
			b.focusPane()
		}
	}
	if b.dlBtn.Clicked(gtx) {
		u.fetchSelected(b)
	}
	if b.copyBtn.Clicked(gtx) {
		b.toClip(b.selection(), false)
	}
	if b.cutBtn.Clicked(gtx) {
		b.toClip(b.selection(), true)
	}
	if b.renBtn.Clicked(gtx) {
		if es := b.selection(); len(es) == 1 {
			u.renameDialog(b, es[0])
		}
	}
	if b.delBtn.Clicked(gtx) && b.selecting() {
		u.confirmDelete(b, b.selection())
	}
	if b.moreBtn.Clicked(gtx) {
		u.selectionMenu(b)
	}
}

// fetchSelected downloads what is selected, or uploads it from Local.
func (u *UI) fetchSelected(b *Browser) {
	if b.sess != nil {
		b.download(b.selection())
	} else if u.active != nil && u.active.Remote != nil {
		u.copyBetween(b, b.selection(), u.active.Remote)
	}
}

type selAction struct {
	click  *widget.Clickable
	icon   Icon
	label  string
	danger bool
}

// selActions is what can be done with the selected files of b.
func (b *Browser) selActions() []selAction {
	out := []selAction{{&b.dlBtn, icDownload, i18n.T("action.download"), false}}
	if b.sess == nil {
		out[0].icon, out[0].label = icUpload, i18n.T("action.upload")
	}
	if b.u.class != expanded { // a desktop has the keys and the menu
		out = append(out, selAction{&b.copyBtn, icCopy, i18n.T("action.copy"), false}, selAction{&b.cutBtn, icCut, i18n.T("action.cut"), false})
	}
	if len(b.selected) == 1 {
		out = append(out, selAction{&b.renBtn, icRename, i18n.T("action.rename"), false})
	}
	return append(out, selAction{&b.delBtn, icDelete, i18n.T("action.delete"), true})
}

// selectionBar replaces the app bar while items are selected. It has the same
// height, so the list stays where it is.
func (u *UI) selectionBar(gtx C, b *Browser) D {
	return selCountBar(gtx, u.th, &b.closeSel, &b.selAllBtn, &b.moreBtn, len(b.selected), b.allSelected())
}

func selCountBar(gtx C, th *Theme, closeSel, selAll, more *widget.Clickable, n int, allOn bool) D {
	fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, gtx.Dp(8+56+4)), mix(th.P.Bg, th.P.Primary, 0.06))
	return th.Inset(8, 6, 4, 6).Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.Y = gtx.Dp(56)
		all := th.P.Text
		if allOn {
			all = th.P.Primary
		}
		return th.Row(gtx, layout.Middle,
			rigid(func(gtx C) D { return iconButton(gtx, th, closeSel, icClose, th.P.Text) }),
			spacerW(6),
			flexed(1, func(gtx C) D {
				return Fill(gtx, func(gtx C) D {
					return th.Text(gtx, 19, i18n.F("files.selected", n), th.P.Text, true)
				})
			}),
			rigid(func(gtx C) D { return iconButton(gtx, th, selAll, icSelectAll, all) }),
			rigid(func(gtx C) D { return iconButton(gtx, th, more, icMore, th.P.Text) }),
		)
	})
}

// selectionActions is the bar at the bottom while files are selected, in the
// place of the tabs. low (a phone on its side) puts icon and label in a line.
func (u *UI) selectionActions(gtx C, b *Browser, low bool) D {
	return selActionRow(gtx, u.th, b.selActions(), low)
}

func selActionRow(gtx C, th *Theme, actions []selAction, low bool) D {
	h := gtx.Dp(68)
	if low {
		h = gtx.Dp(48)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		rigid(func(gtx C) D { return divider(gtx, th) }),
		rigid(func(gtx C) D {
			fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, h), th.P.Surface)
			var row []layout.FlexChild
			for _, a := range actions {
				c := th.P.Text
				if a.danger {
					c = th.P.Danger
				}
				icon := rigid(func(gtx C) D { return drawIcon(gtx, a.icon, 24, c) })
				label := rigid(func(gtx C) D { return th.Text(gtx, 13, a.label, c, false) })
				row = append(row, flexed(1, func(gtx C) D {
					return pressable(gtx, th, a.click, 12, func(gtx C) D {
						gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, h)
						return layout.Center.Layout(gtx, func(gtx C) D {
							if low {
								return th.Row(gtx, layout.Middle, icon, spacerW(8), label)
							}
							return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, icon, spacerH(4), label)
						})
					})
				}))
			}
			return th.Row(gtx, layout.Middle, row...)
		}),
	)
}

// phoneSelecting reports whether a phone or tablet page of files or servers
// shows a selection, with its own bar at the bottom.
func (u *UI) phoneSelecting() bool {
	if u.class != expanded && u.selectingHosts() {
		return true
	}
	return u.page == PageFiles && u.class != expanded && u.active != nil && u.active.Remote != nil && u.phonePane().selecting()
}

func (u *UI) selectionMenu(b *Browser) {
	sel := b.selection()
	m := &Menu{Title: i18n.F("files.selected", len(sel))}
	if u.class == expanded {
		for _, a := range b.selActions() {
			if a.click == &b.dlBtn {
				m.Items = append(m.Items, MenuItem{Icon: a.icon, Label: a.label, Action: func() { u.fetchSelected(b) }})
			}
		}
	}
	if b.sess != nil && u.canCopyToLocal() {
		m.Items = append(m.Items, MenuItem{Icon: icDownload, Label: i18n.F("files.tolocal", u.localDir()), Action: func() { u.copyBetween(b, sel, u.local) }})
	}
	if u.class == expanded { // the bar below has them elsewhere
		m.Items = append(m.Items,
			MenuItem{Icon: icCopy, Label: i18n.T("action.copy"), Keys: keyLabel("C"), Action: func() { b.toClip(sel, false) }},
			MenuItem{Icon: icCut, Label: i18n.T("action.cut"), Keys: keyLabel("X"), Action: func() { b.toClip(sel, true) }},
		)
	}
	if len(sel) == 1 {
		e := sel[0]
		if b.hasModes() {
			m.Items = append(m.Items, MenuItem{Icon: icSecurity, Label: i18n.T("files.permissions"), Action: func() { u.chmodDialog(b, e) }})
		}
	}
	m.Items = append(m.Items, MenuItem{Icon: icLink, Label: i18n.T("files.copypaths"), Action: func() {
		paths := make([]string, len(sel))
		for i, e := range sel {
			paths[i] = e.Path
		}
		u.pendingCopy = strings.Join(paths, "\n")
	}})
	if len(sel) == 1 {
		m.Items = append(m.Items, MenuItem{Icon: icInfo, Label: i18n.T("files.props"), Action: func() { u.showProperties(b, sel[0]) }})
	}
	if u.class == expanded {
		m.Items = append(m.Items, MenuItem{Icon: icDelete, Label: i18n.T("action.delete"), Keys: delLabel, Danger: true, Action: func() { u.confirmDelete(b, sel) }})
	}
	u.openModal(m)
}

// shortPath keeps the end of a long path, which says where it leads.
func shortPath(p string) string {
	// The marks keep it left to right inside an Arabic sentence.
	return i18n.LTRMark + shorten(p) + i18n.LTRMark
}

func shorten(p string) string {
	if utf8.RuneCountInString(p) <= 24 {
		return p
	}
	dir, name := path.Split(p)
	if short := "…/" + path.Join(path.Base(dir), name); utf8.RuneCountInString(short) <= 24 {
		return short
	}
	return "…/" + name
}

// termPill leads to the terminal: back to the open ones, or to a new one in path.
func termPill(gtx C, th *Theme, click *widget.Clickable, path string, open int) D {
	label := i18n.F("files.openterm", shortPath(path))
	switch {
	case open == 1:
		label = i18n.T("files.backterm")
	case open > 1:
		label = i18n.F("files.backterms", open)
	}
	bg := mix(th.P.Primary, rgb(0x0B2E2A), 0.55)
	if th.Dark {
		bg = mix(th.P.Primary, rgb(0x000000), 0.45)
	}
	return pressable(gtx, th, click, 22, func(gtx C) D {
		return box(gtx, 22, bg, color.NRGBA{}, func(gtx C) D {
			return layout.Inset{Top: 11, Bottom: 11, Left: 18, Right: 18}.Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D { return drawIcon(gtx, icTerminal, 20, rgb(0xFFFFFF)) }),
					spacerW(10),
					rigid(func(gtx C) D {
						gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(300))
						return th.Text(gtx, 15, label, rgb(0xFFFFFF), false)
					}),
				)
			})
		})
	})
}

// ringCard is the "server resource ring" from the mockups.
func (u *UI) ringCard(gtx C, s *Session, wide bool) D {
	th := u.th
	s.watchStats(gtx.Now)
	st := s.Stats
	frac := float32(st.DiskPercent() / 100)
	if !st.Valid || st.DiskTotal == 0 {
		frac = 0
	}
	pctLabel := "—"
	if st.DiskTotal > 0 {
		pctLabel = itoa(int(st.DiskPercent()+0.5)) + "%"
	}
	ringW := func(gtx C) D {
		size := unit.Dp(100)
		if wide {
			size = 82
		}
		from, to := th.P.RingA, th.P.RingB
		if c := diskColor(th, st.DiskPercent()); c == th.P.Danger {
			from, to = c, c
		}
		return ring(gtx, th, frac, size, size/10, from, to, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				rigid(func(gtx C) D {
					sz := unit.Sp(26)
					if wide {
						sz = 20
					}
					gtx.Locale = ltrLocale
					return th.Text(gtx, sz, pctLabel, th.P.Text, true)
				}),
				rigid(func(gtx C) D {
					if wide {
						return D{}
					}
					return th.Text(gtx, 12, i18n.T("ring.diskused"), th.P.TextSec, false)
				}),
			)
		})
	}
	lat := "—"
	if s.connected() {
		lat = i18n.F("conn.latency", ms(s.Conn.Latency()))
	}
	if !wide {
		return card(gtx, th, func(gtx C) D {
			return th.Inset(14, 8, 14, 16).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(ringW),
					spacerW(14),
					flexed(1, func(gtx C) D {
						if !st.Valid {
							return th.Wrap(gtx, 14, i18n.T("ring.loading"), th.P.TextSec)
						}
						ram := ramText(gtx, th, 14, st)
						// Uptime and latency get a line each: together they are too long for a phone.
						lines := append([]string{
							diskText(st),
							ram,
							i18n.F("ring.cpu", cpuText(st), st.Load1),
						}, strings.Split(i18n.F("ring.uptime", i18n.Duration(st.Uptime), lat), " • ")...)
						children := make([]layout.FlexChild, 0, len(lines)*2)
						for i, l := range lines {
							l := l
							if i > 0 {
								children = append(children, spacerH(4))
							}
							children = append(children, rigid(func(gtx C) D { return th.Text(gtx, 14, l, th.P.Text, false) }))
						}
						return th.Col(gtx, children...)
					}),
					rigid(func(gtx C) D { return drawIcon(gtx, icCollapse{}, 22, th.P.TextMuted) }),
				)
			})
		})
	}
	// Desktop: ring + labelled bars + system info in three columns.
	return card(gtx, th, func(gtx C) D {
		return th.Inset(14, 10, 14, 18).Layout(gtx, func(gtx C) D {
			return th.Row(gtx, layout.Middle,
				rigid(ringW),
				spacerW(14),
				rigid(func(gtx C) D {
					return th.Col(gtx,
						rigid(func(gtx C) D { return th.Text(gtx, 18, i18n.T("ring.storage"), th.P.Text, true) }),
						rigid(func(gtx C) D {
							return th.Text(gtx, 13, diskSize(st), th.P.TextSec, false)
						}),
					)
				}),
				spacerW(24),
				flexed(1, func(gtx C) D {
					return th.Col(gtx,
						rigid(func(gtx C) D {
							return th.Text(gtx, 13, ramText(gtx, th, 13, st), th.P.Text, false)
						}),
						spacerH(5),
						rigid(func(gtx C) D {
							gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(220))
							return progressBar(gtx, th, float32(st.MemPercent()/100), 7, th.P.Primary)
						}),
						spacerH(10),
						rigid(func(gtx C) D { return th.Text(gtx, 13, i18n.F("ring.cpu", cpuText(st), st.Load1), th.P.Text, false) }),
						spacerH(5),
						rigid(func(gtx C) D {
							gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(220))
							return progressBar(gtx, th, float32(max(0, st.CPUPercent)/100), 7, th.P.Primary)
						}),
					)
				}),
				spacerW(16),
				flexed(1, func(gtx C) D {
					bw := "—"
					if st.RxRate >= 0 {
						bw = "↓ " + i18n.Rate(st.RxRate) + "  ↑ " + i18n.Rate(st.TxRate)
					}
					return th.Col(gtx,
						rigid(func(gtx C) D {
							up := i18n.F("ring.uptime", i18n.Duration(st.Uptime), lat)
							if !th.Fits(gtx, 13, up) {
								up, _, _ = strings.Cut(up, " • ") // the status bar has the latency too
							}
							return th.Text(gtx, 13, up, th.P.Text, false)
						}),
						spacerH(6),
						rigid(func(gtx C) D { return th.Text(gtx, 13, i18n.F("ring.os", orDash(st.OS)), th.P.Text, false) }),
						spacerH(6),
						rigid(func(gtx C) D { return th.Text(gtx, 13, i18n.F("ring.bandwidth", bw), th.P.Text, false) }),
					)
				}),
				rigid(func(gtx C) D { return drawIcon(gtx, icCollapse{}, 22, th.P.TextMuted) }),
			)
		})
	})
}

// ramText is "used / total (percent)", without the percentage if that's too long.
func ramText(gtx C, th *Theme, size unit.Sp, st stats.Snapshot) string {
	ram := i18n.F("ring.ram", i18n.Size(int64(st.MemUsed)), i18n.Size(int64(st.MemTotal)), int(st.MemPercent()+0.5))
	if i := strings.LastIndex(ram, " ("); i > 0 && !th.Fits(gtx, size, ram) {
		ram = ram[:i]
	}
	return ram
}

// diskSize is "used / total", or a dash when the server didn't tell.
func diskSize(st stats.Snapshot) string {
	if st.DiskTotal == 0 {
		return "—"
	}
	return i18n.Size(int64(st.DiskUsed)) + " / " + i18n.Size(int64(st.DiskTotal))
}

func diskText(st stats.Snapshot) string { return i18n.F("ring.disk", diskSize(st)) }

func cpuText(st stats.Snapshot) string {
	if st.CPUPercent < 0 {
		return "—"
	}
	return itoa(int(st.CPUPercent+0.5)) + "%"
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
