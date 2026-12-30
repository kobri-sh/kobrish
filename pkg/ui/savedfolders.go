package ui

import (
	"image"
	"math"
	"path"
	"slices"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// Saved folders (store.Bookmark) are a server's folders one click away: the
// bookmark beside the path lists them and saves the open one. On phones they
// are part of Pro; without it those that sync brought are kept, not shown.

// folderSaved reports whether dir is among the saved folders of b's server.
func (u *UI) folderSaved(b *Browser, dir string) bool {
	return u.proFeatures() && u.data.IsBookmarked(b.sess.Host.ID, dir)
}

// savedFolders opens the menu of b's server, or offers Pro.
func (u *UI) savedFolders(b *Browser) {
	if !u.proFeatures() {
		u.proMenu()
		return
	}
	id := b.sess.Host.ID
	folders := u.data.Folders(id)
	open := func(dir string) {
		b.open(dir)
		b.sess.termTo(dir)
	}
	if len(folders) > fewPicks {
		var all []pickItem
		save := u.saveFolderItem(b, b.Path)
		if b.Path != "" {
			all = append(all, pickItem{newItem, save.Label, i18n.Keep(b.Path)})
		}
		cur := ""
		for _, f := range folders {
			all = append(all, pickItem{f.ID, path.Base(f.Path), f.Path})
			if f.Path == b.Path {
				cur = f.ID
			}
		}
		u.pickOne(pickFolders, icFolder, i18n.T("fold.title"), i18n.Keep(b.sess.Host.Title()), cur, all, func(id string) {
			if id == newItem {
				save.Action()
				return
			}
			for _, f := range folders {
				if f.ID == id {
					open(f.Path)
				}
			}
		})
		return
	}
	m := &Menu{Title: i18n.T("fold.title"), Subtitle: i18n.Keep(b.sess.Host.Title())}
	for _, f := range folders {
		m.Items = append(m.Items, MenuItem{Icon: icFolder, Label: i18n.Keep(pathEnd(f.Path)), Selected: f.Path == b.Path,
			Action: func() { open(f.Path) }})
	}
	if b.Path != "" {
		m.Items = append(m.Items, u.saveFolderItem(b, b.Path))
	}
	u.openModal(m)
}

// pathEnd is what of a long path fits in a menu: its end tells folders apart.
func pathEnd(p string) string {
	if r := []rune(p); len(r) > 34 {
		return "…" + string(r[len(r)-33:])
	}
	return p
}

// saveFolderItem saves dir, or takes it out again.
func (u *UI) saveFolderItem(b *Browser, dir string) MenuItem {
	it := MenuItem{Icon: icBookmarkBorder, Label: i18n.T("fold.save")}
	if u.folderSaved(b, dir) {
		it.Icon, it.Label = icBookmark, i18n.T("fold.remove")
	}
	it.Action = func() {
		if !u.proFeatures() {
			u.proMenu()
			return
		}
		name := path.Base(dir)
		if u.data.ToggleBookmark(b.sess.Host.ID, dir, name) {
			u.toastMsg(i18n.F("fold.added", i18n.Keep(name)))
		}
		u.save()
	}
	return it
}

// --- on the home page ---------------------------------------------------------

// Under a server's card: a button with their number shows them. In a narrow
// window it is a line of its own below the card's.

type folderRowW struct {
	click, del widget.Clickable // del is the menu on touch screens
	ctx        bool             // for right-clicks
	held       bool             // pressed long enough for the menu; its release is no click
}

func (r *hostRowW) folder(id string) *folderRowW {
	if r.folders == nil {
		r.folders = map[string]*folderRowW{}
	}
	f := r.folders[id]
	if f == nil {
		f = &folderRowW{}
		r.folders[id] = f
	}
	return f
}

// homeFolders are the saved folders the home page shows for a server.
func (u *UI) homeFolders(host string) []store.Bookmark {
	if !u.proFeatures() {
		return nil
	}
	return u.data.Folders(host)
}

// folderDrag is moving a saved folder to another place with the mouse, like a
// tab (tabdrag.go): it follows the pointer and the others make room.
type folderDrag struct {
	tag        int // around the rows
	id         pointer.ID
	down       bool
	start, pos float32
	moving     string // the bookmark
	at         float32
	dropped    bool
}

func (d *folderDrag) events(gtx C, u *UI) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &d.tag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Press: // a finger scrolls the page
			*d = folderDrag{id: e.PointerID, start: e.Position.Y, pos: e.Position.Y,
				down: e.Source == pointer.Mouse && e.Buttons == pointer.ButtonPrimary && e.Modifiers == 0}
		case pointer.Drag:
			d.pos = e.Position.Y
		case pointer.Release:
			d.pos, d.dropped = e.Position.Y, d.down
		case pointer.Cancel:
			*d = folderDrag{}
		}
	}
	if u.modal != nil || u.over != nil {
		*d = folderDrag{}
	}
}

// place moves the dragged folder in folders, whose rows are h high, and returns
// its index and where it is drawn; -1 without one.
func (d *folderDrag) place(gtx C, u *UI, folders []store.Bookmark, h int) (at, y int) {
	return placeRow(gtx, d, folders, func(b store.Bookmark) string { return b.ID }, h, func(id string, to int) {
		u.data.MoveBookmark(id, to)
		u.save()
	})
}

// placeRow is place for the rows of any list; move is called with a dropped one's new place.
func placeRow[T any](gtx C, d *folderDrag, folders []T, id func(T) string, h int, move func(id string, to int)) (at, y int) {
	if m := d.pos - d.start; d.down && d.moving == "" && max(m, -m) >= float32(gtx.Dp(6)) {
		if i := int(d.start) / h; i >= 0 && i < len(folders) {
			d.moving, d.at = id(folders[i]), d.start-float32(i*h)
			gtx.Execute(pointer.GrabCmd{Tag: &d.tag, ID: d.id}) // no click
		}
	}
	from := slices.IndexFunc(folders, func(x T) bool { return id(x) == d.moving })
	if from < 0 {
		if d.dropped {
			*d = folderDrag{}
		}
		return -1, 0
	}
	y = min(max(int(d.pos-d.at), 0), (len(folders)-1)*h)
	at = (y + h/2) / h
	moved := d.moving
	shift(folders, from, at)
	if d.dropped {
		*d = folderDrag{}
		if from != at {
			move(moved, at)
		}
		gtx.Execute(op.InvalidateCmd{})
		return -1, 0
	}
	return at, y
}

// folderRowClicks handles the button and the folders of a server's card. It
// reports a right-click on a folder, which is none on the server.
func (u *UI) folderRowClicks(gtx C, r *hostRowW, host store.Host, folders []store.Bookmark) (right bool) {
	if r.fold.Clicked(gtx) {
		u.data.OpenFolders(host.ID, !u.data.FoldersOpen(host.ID))
		u.save()
		gtx.Execute(op.InvalidateCmd{})
	}
	selecting := u.selectingHosts()
	for i, b := range folders {
		f := r.folder(b.ID)
		if f.click.Clicked(gtx) && !selecting && !f.held {
			u.browse(host, b.Path)
		}
		if !f.click.Pressed() {
			f.held = false
		}
		remove := func() { // from the list; the folder on the server stays
			if u.data.IsBookmarked(b.HostID, b.Path) {
				u.data.ToggleBookmark(b.HostID, b.Path, b.Name)
				u.save()
			}
		}
		menu := func() {
			m := &Menu{Title: i18n.Keep(pathEnd(b.Path)), Subtitle: i18n.Keep(host.Title())}
			m.Items = append(m.Items, MenuItem{Icon: icFolderOpen, Label: i18n.T("action.open"), Action: func() { u.browse(host, b.Path) }})
			if u.mobile() { // a finger that drags scrolls the page
				move := func(to int) func() { return func() { u.data.MoveBookmark(b.ID, to); u.save() } }
				if i > 0 {
					m.Items = append(m.Items, MenuItem{Icon: icUp, Label: i18n.T("cat.up"), Action: move(i - 1)})
				}
				if i < len(folders)-1 {
					m.Items = append(m.Items, MenuItem{Icon: icDown, Label: i18n.T("cat.down"), Action: move(i + 1)})
				}
			}
			m.Items = append(m.Items, MenuItem{Icon: icClose, Label: i18n.T("fold.remove"), Danger: true, Action: remove})
			u.openModal(m)
		}
		if f.del.Clicked(gtx) && !selecting {
			if u.mobile() {
				menu()
			} else {
				remove()
				gtx.Execute(op.InvalidateCmd{})
			}
		}
		if rightClicked(gtx, &f.ctx) && !selecting {
			right = true
			menu()
		}
		if u.mobile() && !selecting && !f.held && f.click.Pressed() {
			if h := f.click.History(); len(h) > 0 {
				if wait := longPress - gtx.Now.Sub(h[len(h)-1].Start); wait > 0 {
					gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(wait)})
				} else {
					f.held = true
					menu()
				}
			}
		}
	}
	return right
}

func (u *UI) foldersButton(gtx C, r *hostRowW, host string, n int) D {
	if n == 0 || u.class == compact {
		return D{}
	}
	th := u.th
	return th.Inset(0, 8, 0, 8).Layout(gtx, func(gtx C) D {
		d := pressable(gtx, th, &r.fold, 8, func(gtx C) D {
			return box(gtx, 8, th.P.SurfaceAlt, th.P.SurfaceAlt, func(gtx C) D {
				return th.Inset(6, 6, 6, 10).Layout(gtx, func(gtx C) D {
					return th.Row(gtx, layout.Middle,
						rigid(func(gtx C) D { return fileIcon(gtx, th, sftpx.KindFolder, 20) }),
						spacerW(6),
						rigid(func(gtx C) D { return th.Text(gtx, 13, itoa(n), th.P.TextSec, true) }),
						rigid(func(gtx C) D { return u.foldArrow(gtx, host) }),
					)
				})
			})
		})
		tooltip(gtx, th, &r.fold, d.Size, i18n.T("fold.title"), false)
		return d
	})
}

// foldersLine is foldersButton as a line below a narrow card.
func (u *UI) foldersLine(gtx C, r *hostRowW, host string, n int, clicks bool) D {
	th := u.th
	return th.Inset(0, 4, 4, 4).Layout(gtx, func(gtx C) D {
		line := func(gtx C) D {
			return th.Inset(0, 16, 0, 19).Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.Y = gtx.Dp(40)
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D { return fileIcon(gtx, th, sftpx.KindFolder, 22) }),
					spacerW(21),
					flexed(1, func(gtx C) D {
						return Fill(gtx, func(gtx C) D { return th.Text(gtx, 14, i18n.Plural("fold.count", n), th.P.TextSec, false) })
					}),
					rigid(func(gtx C) D { return u.foldArrow(gtx, host) }),
				)
			})
		}
		if !clicks {
			return line(gtx)
		}
		return pressable(gtx, th, &r.fold, 10, line)
	})
}

func (u *UI) foldArrow(gtx C, host string) D {
	if s := gtx.Dp(20); u.data.FoldersOpen(host) {
		mid := f32.Pt(float32(s)/2, float32(s)/2)
		defer op.Affine(f32.AffineId().Rotate(mid, math.Pi)).Push(gtx.Ops).Pop()
	}
	return drawIcon(gtx, icExpand, 20, u.th.P.TextSec)
}

func (u *UI) folderRows(gtx C, r *hostRowW, folders []store.Bookmark, clicks bool) D {
	th := u.th
	end, start, low := unit.Dp(14), unit.Dp(58), unit.Dp(30)
	if u.class == compact {
		end, start = 4, 13
	}
	if u.mobile() {
		end, low = 4, 44
	}
	row := func(b store.Bookmark) layout.Widget {
		f := r.folder(b.ID)
		return func(gtx C) D {
			return th.Inset(0, end, 0, start).Layout(gtx, func(gtx C) D {
				fill(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, max(1, gtx.Dp(1))), th.P.Border)
				line := func(gtx C) D {
					last := func(gtx C) D {
						switch {
						case !clicks:
							return D{Size: image.Pt(gtx.Dp(low), gtx.Dp(low))}
						case u.mobile():
							return tipButton(gtx, th, &f.del, icMore, 22, low, th.P.TextSec, i18n.T("tip.more"))
						}
						return tipButton(gtx, th, &f.del, icClose, 16, low, th.P.TextMuted, i18n.T("fold.remove"))
					}
					if u.class == compact { // the path below, where there is no room beside the name
						return th.Inset(4, 0, 4, 8).Layout(gtx, func(gtx C) D {
							gtx.Constraints.Min.Y = gtx.Dp(low)
							return th.Row(gtx, layout.Middle,
								rigid(func(gtx C) D { return fileIcon(gtx, th, sftpx.KindFolder, 26) }),
								spacerW(19),
								flexed(1, func(gtx C) D {
									return th.Col(gtx,
										rigid(func(gtx C) D { return th.Name(gtx, 15, path.Base(b.Path), th.P.Text, false) }),
										rigid(func(gtx C) D { return th.Name(gtx, 12, b.Path, th.P.TextSec, false) }),
									)
								}),
								rigid(last),
							)
						})
					}
					return th.Inset(4, 8, 4, 8).Layout(gtx, func(gtx C) D {
						gtx.Constraints.Min.Y = gtx.Dp(low)
						return th.Row(gtx, layout.Middle,
							rigid(func(gtx C) D { return fileIcon(gtx, th, sftpx.KindFolder, 22) }),
							spacerW(10),
							rigid(func(gtx C) D {
								gtx.Constraints.Max.X = gtx.Constraints.Max.X / 2
								return th.Name(gtx, 14, path.Base(b.Path), th.P.Text, false)
							}),
							spacerW(12),
							flexed(1, func(gtx C) D {
								return Fill(gtx, func(gtx C) D { return th.Name(gtx, 12, b.Path, th.P.TextMuted, false) })
							}),
							rigid(last),
						)
					})
				}
				if !clicks { // choosing servers: the click is the card's
					return line(gtx)
				}
				return contextArea(gtx, &f.ctx, func(gtx C) D { return pressable(gtx, th, &f.click, 8, line) })
			})
		}
	}
	gtx.Constraints.Min.Y = 0
	h := 1 // of all rows
	drawn := map[string]op.CallOp{}
	from, to := 0, len(folders)
	many := len(folders) > manyFolders
	if m := (rowMetric{gtx.Metric, u.class}); m != r.rowFor || !many {
		r.rowFor, r.rowH = m, 0
	}
	if many && r.rowH > 0 {
		h = r.rowH
		from, to = u.home.view.rows(r.headH, h, len(folders))
	} else {
		n := len(folders)
		if many {
			n = 1
		}
		for _, b := range folders[:n] {
			m := op.Record(gtx.Ops)
			h = max(h, row(b)(gtx).Size.Y)
			drawn[b.ID] = m.Stop()
		}
		if many {
			r.rowH = h
			from, to = u.home.view.rows(r.headH, h, len(folders))
		}
	}
	r.from, r.to = from, to
	size := image.Pt(gtx.Constraints.Max.X, h*len(folders))
	at, y := -1, 0
	if clicks {
		r.drag.events(gtx, u)
		folders = slices.Clone(folders)
		at, y = r.drag.place(gtx, u, folders, h)
	} else {
		r.drag = folderDrag{}
	}
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &r.drag.tag)
	draw := func(i, y int) {
		defer op.Offset(image.Pt(0, y)).Push(gtx.Ops).Pop()
		if i == at {
			fillRRect(gtx, image.Rect(gtx.Dp(8), 0, size.X-gtx.Dp(8), h), gtx.Dp(8), th.P.SurfaceAlt)
		}
		if c, ok := drawn[folders[i].ID]; ok {
			c.Add(gtx.Ops)
			return
		}
		if n := row(folders[i])(gtx).Size.Y; n > r.rowH { // a taller font: right in the next frame
			r.rowH = n
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	for i := from; i < to; i++ {
		if i != at {
			draw(i, i*h)
		}
	}
	if at >= 0 {
		draw(at, y)
	}
	return D{Size: size.Add(image.Pt(0, gtx.Dp(6)))}
}

// manyFolders is the number of a server's folders from which only those near
// the visible part of the page are drawn.
const manyFolders = 40

// rowMetric is what the height of a folder's row depends on.
type rowMetric struct {
	m unit.Metric
	c sizeClass
}

// rows are the ones of n, each h high below a card's head, to draw: those on
// the page and half a page above and below it.
func (v *homeView) rows(head, h, n int) (from, to int) {
	if v.h == 0 {
		return 0, n
	}
	y := v.y + head
	if v.up {
		y = v.y - n*h
		v.assumed[v.i] = y - head
	} else {
		v.assumed[v.i] = v.y
	}
	from = min(max((-v.h/2-y)/h, 0), n)
	to = min(max((v.h+v.h/2-y)/h+1, from), n)
	return from, to
}
