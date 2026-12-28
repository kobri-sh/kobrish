package ui

import (
	"image"
	"image/color"
	"strings"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

// Heights (dp) of the desktop file page. Below roomyH, usually because the
// terminal is docked at the bottom, the stats card becomes one line, the
// transfer queue folds to one line and the panes lose a toolbar row, so the
// files keep the space. Below tinyH the stats line goes too.
const (
	roomyH   = 640
	cardH    = 480 // below it there is only room for the stats line
	tinyH    = 330
	minPaneH = 250 // what the panes keep when the queue is unfolded

	minPaneW    = 240 // what the terminal leaves each of two panes
	narrowPaneW = 440 // below this a pane's buttons don't fit beside its title
)

// layoutDualPane is the desktop SFTP page: remote and local panes,
// and the transfer queue.
func (u *UI) layoutDualPane(gtx C, f *filesScreen, s *Session) D {
	th := u.th
	// The height with the stats above, so that opening them moves no toolbar,
	// and not what the "connection lost" bar leaves of it: a drop must not move
	// the rows under the pointer.
	h := f.pageH + f.statsH
	tight := h < gtx.Dp(roomyH)
	gap := unit.Dp(12)
	if tight {
		gap = 8
	}
	u.paneButtons(gtx, s.Remote, u.local)
	if u.local != nil {
		u.paneButtons(gtx, u.local, s.Remote)
	}
	view := s.panes
	side := func(b, other *Browser) layout.FlexChild {
		if view.hides(b == u.local) {
			return rigid(func(gtx C) D { return u.paneStrip(gtx, b, other) })
		}
		return flexed(1, func(gtx C) D { return u.pane(gtx, b, tight) })
	}
	return th.Inset(f.topGap, 14, 14, 14).Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			flexed(1, func(gtx C) D {
				switch view {
				case maxRemote:
					return u.pane(gtx, s.Remote, tight)
				case maxLocal:
					return u.pane(gtx, u.local, tight)
				}
				both := func(gtx C) D {
					return th.Row(gtx, layout.Start, side(s.Remote, u.local), spacerW(12), side(u.local, s.Remote))
				}
				if view != bothPanes || u.local == nil {
					u.drag.stop()
					return both(gtx)
				}
				return u.dragPanes(gtx, s.Remote, u.local, both)
			}),
			rigid(func(gtx C) D {
				if len(u.queue.Jobs()) == 0 {
					return D{}
				}
				room := gtx.Constraints.Max.Y - gtx.Dp(minPaneH)
				return layout.Inset{Top: gap}.Layout(gtx, func(gtx C) D { return u.queuePanel(gtx, f, 5, tight, room) })
			}),
		)
	})
}

// diskColor turns red when the disk is nearly full.
func diskColor(th *Theme, pct float64) color.NRGBA {
	if pct >= 90 {
		return th.P.Danger
	}
	return th.P.Primary
}

// statsCard shows the server's disk, memory and CPU on one line; a click opens
// the large card and closes it. low: there is only room for the line.
func (u *UI) statsCard(gtx C, s *Session, wide, low bool) D {
	if low {
		return u.statsLine(gtx, s, false)
	}
	set, click := &u.data.Settings, &u.files.stats
	if click.Clicked(gtx) {
		set.StatsOpen = !set.StatsOpen
		u.save()
		gtx.Execute(op.InvalidateCmd{}) // the rest of this frame was laid out for the old height
	}
	return pressable(gtx, u.th, click, 16, func(gtx C) D {
		if set.StatsOpen {
			return u.ringCard(gtx, s, wide)
		}
		return u.statsLine(gtx, s, true)
	})
}

// statsLine is the stats card on one line, with an arrow when it can be opened.
func (u *UI) statsLine(gtx C, s *Session, arrow bool) D {
	th := u.th
	s.watchStats(gtx.Now)
	st := s.Stats
	cpu := max(-1, st.CPUPercent)
	disk := -1.0
	if st.DiskTotal > 0 {
		disk = st.DiskPercent()
	}
	mem := st.MemPercent()
	if !st.Valid {
		disk, mem, cpu = -1, -1, -1
	}
	bar := func(gtx C, pct float64, height unit.Dp, c color.NRGBA) D {
		return progressBar(gtx, th, float32(max(0, pct)/100), height, c)
	}
	full := diskColor(th, disk)
	end := rigid(func(gtx C) D {
		if !arrow {
			return D{}
		}
		return drawIcon(gtx, icExpand, 22, th.P.TextMuted)
	})
	if gtx.Constraints.Max.X < gtx.Dp(560) {
		item := func(label string, pct float64, c color.NRGBA) layout.FlexChild {
			val := "—"
			if pct >= 0 {
				val = itoa(int(pct+0.5)) + "%"
			}
			return flexed(1, func(gtx C) D {
				return th.Inset(0, 14, 0, 0).Layout(gtx, func(gtx C) D {
					return th.Col(gtx,
						rigid(func(gtx C) D { return th.Text(gtx, 12, label+" "+val, th.P.Text, false) }),
						spacerH(5),
						rigid(func(gtx C) D { return bar(gtx, pct, 4, c) }),
					)
				})
			})
		}
		return card(gtx, th, func(gtx C) D {
			return th.Inset(9, 8, 10, 14).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					item(i18n.T("ring.short.disk"), disk, full), item(i18n.T("ring.short.ram"), mem, th.P.Primary), item(i18n.T("ring.short.cpu"), cpu, th.P.Primary), end)
			})
		})
	}
	barW, sep := unit.Dp(64), unit.Dp(26)
	if gtx.Constraints.Max.X < gtx.Dp(820) {
		barW, sep = 28, 14
	}
	item := func(label string, pct float64, c color.NRGBA) layout.FlexChild {
		return rigid(func(gtx C) D {
			return th.Inset(0, sep, 0, 0).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D { return th.Text(gtx, 12, label, th.P.Text, false) }),
					rigid(func(gtx C) D {
						if pct < 0 {
							return D{}
						}
						return th.Inset(0, 0, 0, 8).Layout(gtx, func(gtx C) D {
							gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(barW))
							return bar(gtx, pct, 5, c)
						})
					}),
				)
			})
		})
	}
	return card(gtx, th, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return th.Inset(7, 10, 7, 14).Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min.Y = gtx.Dp(22)
			return th.Row(gtx, layout.Middle,
				flexed(1, func(gtx C) D {
					return Fill(gtx, func(gtx C) D {
						if !st.Valid {
							return th.Text(gtx, 12, i18n.T("ring.loading"), th.P.TextSec, false)
						}
						return th.Row(gtx, layout.Middle,
							item(diskText(st), disk, full),
							item(i18n.F("ring.ram", i18n.Size(int64(st.MemUsed)), i18n.Size(int64(st.MemTotal)), int(mem+0.5)), mem, th.P.Primary),
							item(i18n.F("ring.cpu", cpuText(st), st.Load1), cpu, th.P.Primary),
						)
					})
				}), end)
		})
	})
}

// watchPane notes which of the two panes is in use: the one clicked last, or
// the one that got the keyboard. Ctrl+L and the search box work on it.
func (u *UI) watchPane(gtx C, b *Browser) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &b.used, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok { // the side buttons of a mouse
			if e.Buttons.Contain(pointer.ButtonQuaternary) {
				b.goBack()
			} else if e.Buttons.Contain(pointer.ButtonQuinary) {
				b.goForward()
			}
		}
		u.usePane(b)
		if !b.pathEd.on {
			b.focusPane() // from the other pane or the terminal
		}
	}
}

func (u *UI) usePane(b *Browser) {
	if u.active != nil {
		u.active.onLocal = b.sess == nil
	}
}

// pane is a desktop file table with its own toolbar. A narrow pane shows its buttons as icons in a row of
// their own, so the title and every button stay visible. tight puts the toolbar's buttons in the
// title row.
func (u *UI) pane(gtx C, b *Browser, tight bool) D {
	th := u.th
	if b == nil {
		return D{}
	}
	u.watchPane(gtx, b)
	u.fileKeys(gtx, b)
	u.findKeys(gtx, b)
	b.followShell(gtx)
	remote := b.sess != nil
	u.selectionClicks(gtx, b)
	if b.ulBtn.Clicked(gtx) && remote {
		if u.local != nil && len(u.local.selected) > 0 && !u.active.panes.hides(true) {
			u.copyBetween(u.local, u.local.selection(), b)
		} else {
			b.uploadPicked()
		}
	}
	if b.menuBtn.Clicked(gtx) || rightClicked(gtx, &b.blank) {
		u.folderMenu(b)
	}
	if b.backBtn.Clicked(gtx) {
		b.goBack()
		b.focusPane()
	}
	if b.fwdBtn.Clicked(gtx) {
		b.goForward()
		b.focusPane()
	}
	if b.upBtn.Clicked(gtx) {
		b.up()
		b.focusPane()
	}

	title, icon := paneTitle(b)
	maxIcon, maxTip := Icon(icFullscreen), i18n.T("tip.maximize")
	if u.active.panes.maximized() {
		maxIcon, maxTip = icFullscreenExit, i18n.T("tip.restore")
	}
	// The count and the actions of a selection are shown as on phones. With
	// the buttons as icons there is only the title's place for the count.
	selecting := b.selecting()
	count := i18n.F("files.selected", len(b.selected))
	iconBtn := func(show bool, c *widget.Clickable, ic Icon, col color.NRGBA, tip string) layout.FlexChild {
		return rigid(func(gtx C) D {
			if !show {
				return D{}
			}
			return tipButton(gtx, th, c, ic, 18, 34, col, tip)
		})
	}
	narrow := gtx.Constraints.Max.X < gtx.Dp(narrowPaneW)
	fileTools := []layout.FlexChild{iconBtn(remote, &b.ulBtn, icAttach, th.P.Primary, i18n.T("files.uploadpick"))}
	if selecting {
		fileTools = nil
		for _, a := range b.selActions() {
			c := th.P.Primary
			if a.danger {
				c = th.P.Danger
			}
			fileTools = append(fileTools, iconBtn(true, a.click, a.icon, c, a.label))
		}
	}
	can := func(places []place) color.NRGBA {
		if len(places) == 0 {
			return th.P.Border
		}
		return th.P.TextSec
	}
	listTools := []layout.FlexChild{
		iconBtn(true, &b.backBtn, rtlMirror{icBack}, can(b.back), i18n.T("tip.back")),
		iconBtn(true, &b.fwdBtn, rtlMirror{icForward}, can(b.fwd), i18n.T("tip.forward")),
		iconBtn(true, &b.upBtn, icUp, th.P.TextSec, i18n.T("tip.up")),
		iconBtn(true, &b.findBtn, icSearch, th.P.TextSec, i18n.T("files.search")),
		iconBtn(true, &b.menuBtn, icMore, th.P.TextSec, i18n.T("tip.more")),
	}
	top, bottom := unit.Dp(12), unit.Dp(4)
	if tight {
		top, bottom = 4, 0
	}
	border := th.P.Border
	if b == u.currentBrowser() {
		border = th.P.Primary
	}
	return box(gtx, 16, th.P.Card, border, func(gtx C) D {
		gtx.Constraints.Min = gtx.Constraints.Max
		defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
		event.Op(gtx.Ops, &b.used) // around the pane's buttons and rows, so it sees their presses too
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			// Title row.
			rigid(func(gtx C) D {
				return th.Inset(top, 10, bottom, 14).Layout(gtx, func(gtx C) D {
					lead := rigid(func(gtx C) D { return drawIcon(gtx, icon, 18, th.P.TextSec) })
					if selecting && (narrow || tight) {
						title = count
						lead = rigid(func(gtx C) D {
							return tipButton(gtx, th, &b.closeSel, icClose, 18, 18, th.P.TextSec, i18n.T("tip.clearsel"))
						})
					}
					row := []layout.FlexChild{
						lead,
						spacerW(8),
						flexed(1, func(gtx C) D {
							return titleArea(gtx, &b.titleClick, func(gtx C) D {
								return Fill(gtx, func(gtx C) D { return th.Text(gtx, 15, title, th.P.Text, true) })
							})
						}),
					}
					if tight && !narrow {
						row = append(row, fileTools...)
					}
					if !narrow {
						row = append(row, listTools...)
					}
					row = append(row,
						iconBtn(true, &b.minBtn, icMinimize, th.P.TextSec, i18n.T("tip.minimize")),
						iconBtn(true, &b.maxBtn, maxIcon, th.P.TextSec, maxTip),
					)
					return th.Row(gtx, layout.Middle, row...)
				})
			}),
			// Path.
			rigid(func(gtx C) D {
				return th.Inset(0, 10, 6, 10).Layout(gtx, func(gtx C) D {
					return th.Row(gtx, layout.Middle,
						rigid(func(gtx C) D { return th.Text(gtx, 13, i18n.T("pane.path"), th.P.TextSec, false) }),
						spacerW(6),
						flexed(1, func(gtx C) D { return u.pathBar(gtx, b) }),
					)
				})
			}),
			rigid(b.findBar),
			// Toolbar.
			rigid(func(gtx C) D {
				if narrow {
					gap := flexed(1, func(gtx C) D { return D{Size: image.Pt(gtx.Constraints.Min.X, 0)} })
					row := append(append(listTools, gap), fileTools...)
					return th.Inset(0, 8, 2, 8).Layout(gtx, func(gtx C) D { return th.Row(gtx, layout.Middle, row...) })
				}
				if tight { // the table header has its own "select all" box
					return D{}
				}
				return th.Inset(2, 12, 8, 12).Layout(gtx, func(gtx C) D {
					gtx.Constraints.Min.Y = gtx.Dp(32) // the same with and without a selection
					gap := flexed(1, func(gtx C) D { return D{Size: image.Pt(gtx.Constraints.Min.X, 0)} })
					if selecting {
						row := []layout.FlexChild{
							rigid(func(gtx C) D {
								return tipButton(gtx, th, &b.closeSel, icClose, 18, 32, th.P.TextSec, i18n.T("tip.clearsel"))
							}),
							spacerW(4),
							flexed(1, func(gtx C) D { return Fill(gtx, func(gtx C) D { return th.Text(gtx, 14, count, th.P.Text, true) }) }),
						}
						for _, a := range b.selActions() {
							c := th.P.Text
							if a.danger {
								c = th.P.Danger
							}
							row = append(row, spacerW(8), rigid(func(gtx C) D { return smallButton(gtx, th, a.click, a.icon, a.label, c) }))
						}
						return th.Row(gtx, layout.Middle, row...)
					}
					return th.Row(gtx, layout.Middle,
						rigid(func(gtx C) D {
							return smallButton(gtx, th, &b.selAllBtn, icSelectAll, i18n.T("files.selectall"), th.P.Text)
						}),
						gap,
						rigid(func(gtx C) D {
							if !remote { // what is selected here is uploaded
								return D{}
							}
							return smallButton(gtx, th, &b.ulBtn, icAttach, i18n.T("action.upload"), th.P.Text)
						}),
					)
				})
			}),
			rigid(func(gtx C) D { return divider(gtx, th) }),
			rigid(func(gtx C) D { return u.tableHeader(gtx, b) }),
			rigid(func(gtx C) D { return divider(gtx, th) }),
			flexed(1, func(gtx C) D {
				view := b.view
				if len(view) == 0 {
					return contextArea(gtx, &b.blank, func(gtx C) D {
						u.listStatus(gtx, b)
						return D{Size: gtx.Constraints.Max}
					})
				}
				b.list.Axis = layout.Vertical
				b.headRows = 0
				used := 0
				dims := th.List(gtx, &b.list, len(view), func(gtx C, i int) D {
					d := u.tableRow(gtx, b, view[i])
					used += d.Size.Y
					return d
				})
				if p := b.list.Position; p.First == 0 && p.Count == len(view) && used < gtx.Constraints.Max.Y {
					u.blankArea(gtx, b, image.Rect(0, used, gtx.Constraints.Max.X, gtx.Constraints.Max.Y))
				}
				return dims
			}),
		)
	})
}

// blankArea is the space below the last file. A click there clears the
// selection, and a right click opens the folder's menu.
func (u *UI) blankArea(gtx C, b *Browser, r image.Rectangle) {
	defer clip.Rect(r).Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &b.blankLeft)
	event.Op(gtx.Ops, &b.blank)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &b.blankLeft, Kinds: pointer.Press})
		if !ok {
			return
		}
		if e, ok := ev.(pointer.Event); ok && e.Buttons.Contain(pointer.ButtonPrimary) && e.Modifiers == 0 && b.selecting() {
			b.selected = map[string]bool{}
		}
	}
}

func smallButton(gtx C, th *Theme, click *widget.Clickable, ic Icon, label string, fg color.NRGBA) D {
	bg, border := th.P.Surface, th.P.Border
	gtx.Constraints.Min.Y = 0
	return pressable(gtx, th, click, 8, func(gtx C) D {
		return box(gtx, 8, bg, border, func(gtx C) D {
			return th.Inset(6, 10, 6, 8).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D { return drawIcon(gtx, ic, 18, fg) }),
					spacerW(6),
					rigid(func(gtx C) D { return th.Text(gtx, 13, label, fg, false) }),
				)
			})
		})
	})
}

// column widths (fractions) for Name, Size, Type, Modified.
var colWeights = [4]float32{0.46, 0.16, 0.18, 0.20}

// narrowColWeights is used in panes too narrow for four columns (beside a docked terminal): Type is
// left out, since the file icon already shows it, and Size and Modified get room to be read.
var narrowColWeights = [4]float32{0.46, 0.26, 0, 0.28}

// cell is one table cell: it fills its column and keeps a gap before the next one, so a long
// value is cut short instead of touching its neighbour.
func cell(gtx C, th *Theme, w layout.Widget) D {
	return Fill(gtx, func(gtx C) D { return th.Inset(0, 8, 0, 0).Layout(gtx, w) })
}

func tableCols(gtx C) [4]float32 {
	if gtx.Constraints.Max.X < gtx.Dp(560) {
		return narrowColWeights
	}
	return colWeights
}

// sortCols are what the columns of the table sort by.
var sortCols = [4]int{sftpx.SortName, sftpx.SortSize, sftpx.SortType, sftpx.SortDate}

// sortArrow points up while a list goes from the smallest to the largest.
func sortArrow(desc bool) Icon {
	if desc {
		return icExpand
	}
	return icCollapse{}
}

func (u *UI) tableHeader(gtx C, b *Browser) D {
	th := u.th
	labels := []string{i18n.T("col.name"), i18n.T("col.size"), i18n.T("col.type"), i18n.T("col.modified")}
	for i := range labels {
		if b.sortClick[i].Clicked(gtx) {
			by := sortCols[i]
			if b.sortBy == by {
				b.desc = !b.desc
			} else {
				b.sortBy, b.desc = by, false
			}
			b.applyView()
		}
	}
	// As wide as the rows, which leave room for the scroll bar.
	end := 12 + unit.Dp(float32(th.scrollBarW(gtx))/gtx.Metric.PxPerDp)
	return th.Inset(4, end, 4, 6).Layout(gtx, func(gtx C) D {
		w := tableCols(gtx)
		cols := []layout.FlexChild{rigid(func(gtx C) D { return checkbox(gtx, th, &b.selAllBtn, b.allSelected()) })}
		for i, l := range labels {
			i, l := i, l
			if w[i] == 0 {
				continue
			}
			cols = append(cols, flexed(w[i], func(gtx C) D {
				return b.sortClick[i].Layout(gtx, func(gtx C) D {
					pointer.CursorPointer.Add(gtx.Ops)
					return cell(gtx, th, func(gtx C) D {
						if b.sortBy != sortCols[i] {
							return th.Text(gtx, 13, l, th.P.TextSec, false)
						}
						return th.Row(gtx, layout.Middle,
							rigid(func(gtx C) D {
								gtx.Constraints.Max.X = max(0, gtx.Constraints.Max.X-gtx.Dp(16))
								return th.Text(gtx, 13, l, th.P.Text, false)
							}),
							rigid(func(gtx C) D { return drawIcon(gtx, sortArrow(b.desc), 16, th.P.TextSec) }),
						)
					})
				})
			}))
		}
		return th.Row(gtx, layout.Middle, cols...)
	})
}

func (u *UI) tableRow(gtx C, b *Browser, e sftpx.Entry) D {
	th := u.th
	r := b.row(e.Path)
	u.handleRow(gtx, b, e, r)
	sel := b.selected[e.Path]
	return contextArea(gtx, &r.ctx, func(gtx C) D {
		return clickUnder(gtx, &r.click, func(gtx C) D {
			pointer.CursorPointer.Add(gtx.Ops)
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			m := op.Record(gtx.Ops)
			dims := th.Inset(0, 12, 0, 6).Layout(gtx, func(gtx C) D {
				size := i18n.Size(e.Size)
				if e.IsDir {
					size = b.itemsLabel(e)
				}
				w := tableCols(gtx)
				typeCol := flexed(w[2], func(gtx C) D {
					return cell(gtx, th, func(gtx C) D { return th.Text(gtx, 13, typeLabel(e), th.P.TextSec, false) })
				})
				if e.Broken && w[2] > 0 {
					size = "" // the type says it
				}
				if w[2] == 0 {
					typeCol = rigid(func(gtx C) D { return D{} })
				}
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D { return checkbox(gtx, th, &r.check, sel) }),
					flexed(w[0], func(gtx C) D {
						return th.Row(gtx, layout.Middle,
							rigid(func(gtx C) D { return entryIcon(gtx, th, e, 26) }),
							spacerW(8),
							flexed(1, func(gtx C) D {
								return cell(gtx, th, func(gtx C) D { return th.Name(gtx, 14, e.Name, th.P.Text, false) })
							}),
						)
					}),
					flexed(w[1], func(gtx C) D {
						return cell(gtx, th, func(gtx C) D { return th.Text(gtx, 13, size, th.P.TextSec, false) })
					}),
					typeCol,
					flexed(w[3], func(gtx C) D {
						return Fill(gtx, func(gtx C) D { return th.Text(gtx, 13, i18n.ShortDate(e.ModTime, u.now), th.P.TextSec, false) })
					}),
				)
			})
			call := m.Stop()
			if sel {
				fill(gtx, image.Rectangle{Max: dims.Size}, th.P.Selection)
			} else {
				hoverOverlay(gtx, th, &r.click, dims.Size, 0)
			}
			b.drawEntry(gtx, e, call)
			fill(gtx, image.Rect(0, dims.Size.Y-1, dims.Size.X, dims.Size.Y), th.P.Divider)
			return dims
		})
	})
}

// finishedFor is how long the transfer strip stays after the last one succeeded.
const finishedFor = 8 * time.Second

// queuePanel lists active and recent transfers ("Transfer Queue"). Its title
// line folds and unfolds the list; folded (the default when tight) it shows
// the overall progress. room is the height (px) it may take.
func (u *UI) queuePanel(gtx C, f *filesScreen, maxRows int, tight bool, room int) D {
	th := u.th
	jobs := u.queue.Jobs()
	if f.clearQueue.Clicked(gtx) {
		u.queue.ClearFinished()
		gtx.Execute(op.InvalidateCmd{})
	}
	if f.queueFold.Clicked(gtx) {
		f.queueOpen[tight] = !f.queueIsOpen(tight)
		gtx.Execute(op.InvalidateCmd{})
	}
	open := f.queueIsOpen(tight)
	n, rate := u.queue.Active()
	finished, failed := 0, 0
	var done, total int64
	var last time.Time
	for _, j := range jobs {
		if j.Finished.After(last) {
			last = j.Finished
		}
		switch j.State {
		case sftpx.Done:
			finished++
		case sftpx.Failed:
			failed++
		case sftpx.Queued, sftpx.Running:
			done, total = done+j.Done, total+j.Total
		}
	}
	if n == 0 && failed == 0 {
		// All went well: the strip has said so, and gives its place back.
		if left := finishedFor - gtx.Now.Sub(last); left <= 0 {
			u.queue.ClearFinished()
			gtx.Execute(op.InvalidateCmd{})
		} else {
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(left)})
		}
	}
	title, col, ic := i18n.F("queue.title", n, i18n.Rate(rate)), th.P.Text, Icon(icSwap)
	icCol := th.P.TextSec
	switch {
	case n > 0:
	case failed > 0:
		title, ic, icCol = i18n.F("queue.somefailed", failed), icError, th.P.Danger
	default:
		title, ic, icCol = i18n.F("queue.finished", finished), icCheckCirc, th.P.Success
	}
	const rowH, headH = 38, 48 // dp, for how many rows fit
	fit := (room - gtx.Dp(headH)) / gtx.Dp(rowH)
	jobs = jobs[:min(len(jobs), maxRows, max(1, fit))]
	vpad := unit.Dp(10)
	if !open {
		vpad = 3
	}
	return card(gtx, th, func(gtx C) D {
		return th.Inset(vpad, 14, vpad, 14).Layout(gtx, func(gtx C) D {
			children := []layout.FlexChild{
				rigid(func(gtx C) D {
					return th.Row(gtx, layout.Middle,
						flexed(1, func(gtx C) D {
							return pressable(gtx, th, &f.queueFold, 8, func(gtx C) D {
								pointer.CursorPointer.Add(gtx.Ops)
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
								return th.Row(gtx, layout.Middle,
									rigid(func(gtx C) D { return drawIcon(gtx, ic, 18, icCol) }),
									spacerW(8),
									rigid(func(gtx C) D { return th.Text(gtx, 14, title, col, true) }),
									spacerW(12),
									flexed(1, func(gtx C) D {
										if open || n == 0 || total == 0 {
											return D{Size: image.Pt(gtx.Constraints.Max.X, 0)}
										}
										return progressBar(gtx, th, float32(done)/float32(total), 5, th.P.Primary)
									}),
									spacerW(8),
									rigid(func(gtx C) D {
										if open {
											return drawIcon(gtx, icExpand, 20, th.P.TextSec)
										}
										return drawIcon(gtx, icCollapse{}, 20, th.P.TextSec)
									}),
								)
							})
						}),
						rigid(func(gtx C) D { return button(gtx, th, &f.clearQueue, btnText, nil, i18n.T("queue.clear")) }),
					)
				}),
			}
			if open {
				for _, j := range jobs {
					children = append(children, rigid(func(gtx C) D {
						return layout.Inset{Top: 6}.Layout(gtx, func(gtx C) D { return u.jobRow(gtx, f, j, true) })
					}))
				}
			}
			return th.Col(gtx, children...)
		})
	})
}

// queueIsOpen reports whether the queue is unfolded: the user's choice, kept
// separately for the roomy and the tight layout.
func (f *filesScreen) queueIsOpen(tight bool) bool {
	if v, ok := f.queueOpen[tight]; ok {
		return v
	}
	if f.queueOpen == nil {
		f.queueOpen = map[bool]bool{}
	}
	return !tight
}

func (f *filesScreen) qrow(id int) *queueRowW {
	if f.queueBtns == nil {
		f.queueBtns = map[int]*queueRowW{}
	}
	r, ok := f.queueBtns[id]
	if !ok {
		r = &queueRowW{}
		f.queueBtns[id] = r
	}
	return r
}

// jobRow renders one transfer with progress and cancel/retry.
func (u *UI) jobRow(gtx C, f *filesScreen, j sftpx.JobView, compactRow bool) D {
	th := u.th
	r := f.qrow(j.ID)
	if r.cancel.Clicked(gtx) {
		u.queue.Cancel(j.ID)
	}
	if r.retry.Clicked(gtx) {
		u.queue.Retry(j.ID)
	}
	verb := i18n.T("queue.downloading")
	ic := Icon(icDownload)
	if j.Upload {
		verb, ic = i18n.T("queue.uploading"), icUpload
	}
	switch j.Op {
	case sftpx.OpCopy:
		verb, ic = i18n.T("queue.copying"), icCopy
	case sftpx.OpMove:
		verb, ic = i18n.T("queue.moving"), icCut
	}
	col := th.P.Primary
	status := ""
	switch j.State {
	case sftpx.Queued:
		verb = i18n.T("queue.queued")
		status = i18n.T("queue.waiting")
	case sftpx.Running:
		if j.Total == 0 { // a folder copied by the server itself: it doesn't say how far it is
			break
		}
		status = i18n.Dots(itoa(int(j.Fraction()*100))+"%", i18n.Size(j.Done)+" / "+i18n.Size(j.Total), i18n.Rate(j.Rate))
	case sftpx.Done:
		verb, col = i18n.T("queue.done"), th.P.Success
		if j.Total > 0 {
			status = i18n.Size(j.Total)
		}
	case sftpx.Failed:
		verb, col = i18n.T("queue.failed"), th.P.Danger
		status = errText(j.Err)
	case sftpx.Canceled:
		verb, col = i18n.T("queue.canceled"), th.P.TextMuted
	}
	return th.Row(gtx, layout.Middle,
		rigid(func(gtx C) D { return drawIcon(gtx, ic, 18, col) }),
		spacerW(10),
		flexed(1, func(gtx C) D {
			return th.Col(gtx,
				rigid(func(gtx C) D {
					return Fill(gtx, func(gtx C) D {
						line := verb + ": " + j.Name
						if status != "" {
							line = i18n.Dots(line, status)
						}
						return th.Text(gtx, 13, line, th.P.Text, false)
					})
				}),
				spacerH(4),
				rigid(func(gtx C) D {
					if j.State == sftpx.Done || j.State == sftpx.Canceled {
						return D{}
					}
					return progressBar(gtx, th, j.Fraction(), 5, col)
				}),
			)
		}),
		spacerW(6),
		rigid(func(gtx C) D {
			switch j.State {
			case sftpx.Queued, sftpx.Running:
				return tipButton(gtx, th, &r.cancel, icClose, 18, 32, th.P.TextSec, i18n.T("action.cancel"))
			case sftpx.Failed, sftpx.Canceled:
				return tipButton(gtx, th, &r.retry, icRefresh, 18, 32, th.P.TextSec, i18n.T("action.retry"))
			}
			return drawIcon(gtx, icCheckCirc, 18, th.P.Success)
		}),
	)
}

var (
	_ = color.NRGBA{}
	_ = unit.Dp(0)
)

// typeLabel is the Type column text: "Folder" or the file extension.
func typeLabel(e sftpx.Entry) string {
	if e.Broken {
		return i18n.T("files.broken")
	}
	if e.IsLink {
		return i18n.T("files.link")
	}
	if e.IsDir {
		return i18n.T("files.folder")
	}
	name := strings.ToLower(e.Name)
	for _, ext := range []string{".tar.gz", ".tar.xz", ".tar.bz2"} {
		if strings.HasSuffix(name, ext) {
			return strings.ToUpper(ext[1:])
		}
	}
	if i := strings.LastIndexByte(name, '.'); i > 0 && i < len(name)-1 {
		return strings.ToUpper(name[i+1:])
	}
	return i18n.T("files.file")
}
