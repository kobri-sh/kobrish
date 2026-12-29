package ui

import (
	"context"
	"errors"
	"image"
	"io/fs"
	"path"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/sshx"
)

// fileClip is what was copied or cut in a file list. It is the app's own: the
// computer's clipboard knows nothing of files on a server.
type fileClip struct {
	from *Browser
	dir  string
	es   []sftpx.Entry
	cut  bool
	cuts map[string]bool // paths of what was cut, which is drawn faded
}

func (b *Browser) toClip(es []sftpx.Entry, cut bool) {
	if len(es) == 0 {
		return
	}
	c := &fileClip{from: b, dir: b.Path, es: append([]sftpx.Entry(nil), es...), cut: cut}
	if cut {
		c.cuts = make(map[string]bool, len(es))
		for _, e := range es {
			c.cuts[e.Path] = true
		}
	}
	b.u.clip = c
	if b.u.class != expanded {
		b.selected = map[string]bool{} // the bar with "Paste here" takes the place of the selection's
	} else {
		b.u.toastMsg(i18n.Plural("files.pasteready", len(es)))
	}
}

func (b *Browser) isCut(p string) bool {
	c := b.u.clip
	return c != nil && c.from == b && c.cuts[p]
}

// drawEntry draws a recorded row, faded when it was cut.
func (b *Browser) drawEntry(gtx C, e sftpx.Entry, call op.CallOp) {
	if b.isCut(e.Path) {
		defer paint.PushOpacity(gtx.Ops, 0.45).Pop()
	}
	call.Add(gtx.Ops)
}

// pasteItem is one thing to paste.
type pasteItem struct {
	e       sftpx.Entry
	have    fs.FileInfo // what has its name already
	to      string
	replace bool
	both    bool
	skip    bool
}

func (it *pasteItem) sameKind() bool { return it.have.IsDir() == it.e.IsDir }

// paste puts what was copied or cut into the open folder.
func (b *Browser) paste() {
	u, c := b.u, b.u.clip
	if c == nil {
		return
	}
	if b.Path == "" || b.sess != nil && !b.sess.connected() {
		return
	}
	// From one server to another is part of Pro on phones (decided 2026-12-29).
	// What was copied is kept, to paste it elsewhere or once Pro is there.
	if a := c.from.sess; a != nil && b.sess != nil && !u.proFeatures() && !sameServer(a.Host, b.sess.Host) {
		u.proFor(i18n.T("pro.whycopy"))
		return
	}
	if same := c.from.sess == b.sess; c.cut && !same && c.from.sess != nil && u.critical(c.from.sess) {
		name := c.from.sess.Host.Title()
		u.confirmTyped(i18n.T("paste.movetitle"), i18n.F("paste.movemsg", i18n.Plural("xfer.items", len(c.es)), name),
			i18n.T("paste.move"), name, func() { b.pasteFrom(c) })
		return
	}
	b.pasteFrom(c)
}

func (b *Browser) pasteFrom(c *fileClip) {
	u, f, dir := b.u, b.fs, b.Path
	same := c.from.sess == b.sess
	home := same && dir == c.dir // pasted where it came from
	if home && c.cut {
		u.clip = nil
		return
	}
	// It can be moved only once, and on a phone "Paste here" has done its work.
	once := c.cut || u.class != expanded
	if once {
		u.clip = nil
	}
	again := func() {
		if once && u.clip == nil {
			u.clip = c
		}
	}
	go func() {
		infos, err := f.ReadDir(dir)
		var items []*pasteItem
		if err == nil {
			there := make(map[string]fs.FileInfo, len(infos))
			for _, fi := range infos {
				there[fi.Name()] = fi
			}
			for _, e := range c.es {
				if err = sftpx.CheckName(f, e.Name); err != nil {
					break
				}
				if same && e.IsDir && !e.IsLink && sftpx.Inside(f, dir, e.Path) {
					if home {
						items = append(items, &pasteItem{e: e, both: true})
						continue
					}
					err = sftpx.ErrInside
					break
				}
				it := &pasteItem{e: e, have: there[e.Name], both: home}
				if it.have == nil && !f.Remote() { // "Notes" and "notes" are one name on some systems
					if fi, e := f.Lstat(f.Join(dir, e.Name)); e == nil {
						it.have = fi
					}
				}
				items = append(items, it)
			}
		}
		u.post(func() {
			if err != nil {
				u.toastErr(errText(err))
				again()
				return
			}
			u.askConflicts(b.hostName(), items, func() { b.pasteItems(c, dir, items) }, again)
		})
	}()
}

// askConflicts asks what to do with each name that is taken, then calls done,
// or cancel if nothing is to be pasted after all.
func (u *UI) askConflicts(where string, items []*pasteItem, done, cancel func()) {
	open := func(it *pasteItem) bool { return it.have != nil && !it.both && !it.replace && !it.skip }
	var it *pasteItem
	left := 0
	for _, x := range items {
		if open(x) {
			if it == nil {
				it = x
			}
			left++
		}
	}
	if it == nil {
		done()
		return
	}
	th := u.th
	all := &widget.Bool{}
	choose := func(set func(*pasteItem)) func(*Dialog) bool {
		return func(*Dialog) bool {
			u.modal = nil
			set(it)
			if all.Value {
				for _, x := range items {
					if open(x) {
						set(x)
					}
				}
			}
			u.askConflicts(where, items, done, cancel)
			return true
		}
	}
	d := &Dialog{Title: i18n.F("paste.exists", it.e.Name), Icon: icWarning, NoEnter: true, NoDismiss: true, Wide: true, Stacked: true, OnDismiss: cancel,
		Buttons: []DialogBtn{
			{Label: i18n.T("action.cancel"), Kind: btnText, Action: func(*Dialog) bool { cancel(); return true }},
			{Label: i18n.T("paste.skip"), Kind: btnText, Action: choose(func(x *pasteItem) { x.skip = true })},
		}}
	msg := i18n.F("paste.where", where)
	switch {
	case !it.sameKind():
		msg += "\n" + i18n.T("paste.otherkind")
	case it.e.IsDir:
		msg += "\n" + i18n.T("paste.mergemsg")
	}
	d.Message = msg
	if it.sameKind() {
		label := i18n.T("paste.replace")
		if it.e.IsDir {
			label = i18n.T("paste.merge")
		}
		// For all: a file still never takes the place of a folder.
		d.Buttons = append(d.Buttons, DialogBtn{Label: label, Kind: btnDangerText, Action: choose(func(x *pasteItem) { x.replace = x.sameKind() })})
	}
	// The one that loses nothing stands out.
	d.Buttons = append(d.Buttons, DialogBtn{Label: i18n.T("paste.both"), Kind: btnFilled, Action: choose(func(x *pasteItem) { x.both = true })})
	line := func(label string, size int64, dir bool, mod time.Time) layout.FlexChild {
		return rigid(func(gtx C) D {
			what := i18n.Size(size)
			if dir {
				what = i18n.T("files.folder")
			}
			return th.Inset(3, 0, 3, 0).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					rigid(func(gtx C) D {
						gtx.Constraints.Min.X = gtx.Dp(90)
						return th.Text(gtx, 14, label, th.P.TextSec, false)
					}),
					flexed(1, func(gtx C) D {
						return Fill(gtx, func(gtx C) D {
							return th.Text(gtx, 14, i18n.Dots(what, i18n.ShortDate(mod, u.now)), th.P.Text, false)
						})
					}),
				)
			})
		})
	}
	d.Body = func(gtx C) D {
		return th.Col(gtx,
			line(i18n.T("paste.old"), it.have.Size(), it.have.IsDir(), it.have.ModTime()),
			line(i18n.T("paste.new"), it.e.Size, it.e.IsDir, it.e.ModTime),
			rigid(func(gtx C) D {
				if left < 2 {
					return D{}
				}
				return th.Inset(10, 0, 0, 0).Layout(gtx, func(gtx C) D { return checkLine(gtx, th, all, i18n.T("paste.all")) })
			}),
		)
	}
	u.openModal(d)
}

// checkLine is a check box with its label, both of which switch it.
func checkLine(gtx C, th *Theme, v *widget.Bool, label string) D {
	v.Update(gtx)
	return v.Layout(gtx, func(gtx C) D {
		return th.Row(gtx, layout.Middle,
			rigid(func(gtx C) D {
				gtx.Constraints.Min = image.Pt(gtx.Dp(22), gtx.Dp(22))
				if v.Value {
					return drawIcon(gtx, icCheckBox, 22, th.P.Primary)
				}
				return drawIcon(gtx, icCheckBoxOff, 22, th.P.TextSec)
			}),
			spacerW(10),
			flexed(1, func(gtx C) D { return th.Wrap(gtx, 14, label, th.P.Text) }),
		)
	})
}

// pasteItems queues the copies or moves that were agreed on.
func (b *Browser) pasteItems(c *fileClip, dir string, items []*pasteItem) {
	u, f := b.u, b.fs
	same := c.from.sess == b.sess
	go func() {
		// Free names are asked for here, off the UI goroutine.
		taken := map[string]bool{}
		var todo []*pasteItem
		for _, it := range items {
			if it.skip {
				continue
			}
			name := it.e.Name
			if it.both {
				name = sftpx.UniqueNameAmong(f, dir, name, taken)
			}
			it.to = f.Join(dir, name)
			todo = append(todo, it)
		}
		u.post(func() {
			if len(todo) > 0 {
				b.queuePaste(c, dir, todo, same)
			}
		})
	}()
}

func (b *Browser) queuePaste(c *fileClip, dir string, todo []*pasteItem, same bool) {
	u, src, dst := b.u, c.from.fs, b.fs
	ended := func() {
		u.post(func() {
			b.refreshIn(dir)
			if c.cut {
				c.from.refreshIn(c.dir)
			}
		})
	}
	transfer := func(it *pasteItem) *sftpx.Transfer {
		t := &sftpx.Transfer{Src: src, From: it.e.Path, Dst: dst, To: it.to, Replace: it.replace, Move: c.cut, Same: same}
		if same && b.sess != nil {
			t.Copy = b.sess.copyThere
		}
		return t
	}
	if same {
		// One job: these are mostly quick, and all of them ask the same disk.
		ts := make([]*sftpx.Transfer, len(todo))
		for i, it := range todo {
			ts[i] = transfer(it)
		}
		name := todo[0].e.Name
		if len(todo) > 1 {
			name = i18n.Plural("files.items", len(todo))
		}
		op := sftpx.OpCopy
		if c.cut {
			op = sftpx.OpMove
		}
		at := 0 // a retry goes on with the one that failed
		u.queue.AddOp(op, name, "", dir, false, func(ctx context.Context, j *sftpx.Job) error {
			defer ended()
			defer b.sess.busyCopy()()
			for ; at < len(ts); at++ {
				if err := ts[at].Run(ctx, j); err != nil {
					return err
				}
			}
			return nil
		})
		if len(todo) == 1 && b.Path == dir {
			b.revealNext = todo[0].to
		}
		return
	}
	upload := b.sess != nil
	op := sftpx.OpTransfer
	if c.cut {
		op = sftpx.OpMove
	}
	var ids []int
	for _, it := range todo {
		host, remote := b.hostName(), it.to
		if !upload {
			host, remote = c.from.hostName(), it.e.Path
		}
		t := transfer(it)
		ids = append(ids, u.queue.AddOp(op, it.e.Name, host, remote, upload, func(ctx context.Context, j *sftpx.Job) error {
			defer ended()
			defer b.sess.busyCopy()()
			defer c.from.sess.busyCopy()()
			return t.Run(ctx, j)
		}))
	}
	u.announce(upload, dir, ids)
}

// copyThere copies on the server itself.
func (s *Session) copyThere(ctx context.Context, from, to string) error {
	now := make(chan *sshx.Conn, 1) // the connection of this moment: it may be a retry after a drop
	s.u.post(func() { now <- s.Conn })
	var c *sshx.Conn
	select {
	case c = <-now:
	case <-ctx.Done():
		return ctx.Err()
	}
	if c == nil {
		return sftpx.ErrUnsupported
	}
	err := c.CopyPath(ctx, from, to)
	if errors.Is(err, sshx.ErrNoShell) {
		return sftpx.ErrUnsupported
	}
	return err
}

// refreshIn lists dir again if it is the open folder.
func (b *Browser) refreshIn(dir string) {
	if b.sess != nil && b.sess.Remote != b {
		return // disconnected meanwhile
	}
	if b.Path == dir || b.fs.Remote() && path.Clean(b.Path) == path.Clean(dir) {
		b.refreshSoon()
	}
}

// pasteBar offers to paste, at the bottom of a phone's file list.
func (u *UI) pasteBar(gtx C, b *Browser) D {
	th := u.th
	if u.pasteNo.Clicked(gtx) {
		u.clip = nil
		return D{}
	}
	if u.pasteOK.Clicked(gtx) {
		b.paste()
	}
	if u.clip == nil {
		return D{}
	}
	n := len(u.clip.es)
	return th.Inset(6, 12, 10, 12).Layout(gtx, func(gtx C) D {
		return card(gtx, th, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return th.Inset(6, 8, 6, 14).Layout(gtx, func(gtx C) D {
				return th.Row(gtx, layout.Middle,
					flexed(1, func(gtx C) D { return th.Wrap(gtx, 14, i18n.Plural("files.pasteready", n), th.P.Text) }),
					rigid(func(gtx C) D { return button(gtx, th, &u.pasteNo, btnText, nil, i18n.T("action.cancel")) }),
					rigid(func(gtx C) D { return button(gtx, th, &u.pasteOK, btnFilled, icPaste, i18n.T("files.pastehere")) }),
				)
			})
		})
	})
}

// showProperties tells what is known about a file or folder. A folder is
// counted while the dialog is open.
func (u *UI) showProperties(b *Browser, e sftpx.Entry) {
	th := u.th
	ctx, stop := context.WithCancel(context.Background())
	size, contents := i18n.Size(e.Size), ""
	if e.IsDir {
		size = i18n.T("props.counting")
		show := func(p sftpx.Properties, end string) {
			u.post(func() {
				size = i18n.Size(p.Size) + end
				contents = i18n.Plural("files.items", p.Files+p.Folders) + end
			})
		}
		go func() {
			p, err := sftpx.Measure(ctx, b.fs, e.Path, func(p sftpx.Properties) { show(p, "…") })
			if err == nil {
				show(p, "")
			} else if ctx.Err() == nil {
				u.post(func() { size, contents = errText(err), "" })
			}
		}()
	}
	target := ""
	if e.IsLink {
		if l, ok := b.fs.(interface{ ReadLink(string) (string, error) }); ok {
			go func() {
				if t, err := l.ReadLink(e.Path); err == nil {
					u.post(func() { target = t })
				}
			}()
		}
	}
	d := &Dialog{Title: e.Name, Wide: true, OnDismiss: stop, Buttons: []DialogBtn{
		{Label: i18n.T("action.close"), Kind: btnFilled, Action: func(*Dialog) bool { stop(); return true }},
	}}
	d.Body = func(gtx C) D {
		var rows []layout.FlexChild
		add := func(label, value string) {
			if value == "" {
				return
			}
			rows = append(rows, rigid(func(gtx C) D {
				return th.Inset(5, 0, 5, 0).Layout(gtx, func(gtx C) D {
					return th.Row(gtx, layout.Start,
						rigid(func(gtx C) D {
							gtx.Constraints.Min.X = gtx.Dp(110)
							return th.Text(gtx, 14, label, th.P.TextSec, false)
						}),
						flexed(1, func(gtx C) D { return Fill(gtx, func(gtx C) D { return th.Wrap(gtx, 14, value, th.P.Text) }) }),
					)
				})
			}))
		}
		add(i18n.T("col.type"), typeLabel(e))
		add(i18n.T("col.size"), size)
		add(i18n.T("props.contents"), contents)
		add(i18n.T("props.folder"), i18n.Keep(b.fs.Dir(e.Path)))
		add(i18n.T("props.target"), i18n.Keep(target))
		if !e.ModTime.IsZero() {
			add(i18n.T("col.modified"), i18n.Keep(e.ModTime.Local().Format("2006-01-02 15:04:05")))
		}
		if b.hasModes() {
			add(i18n.T("files.permissions"), i18n.Keep(permString(e.Mode, e.IsDir)))
		}
		return th.Col(gtx, rows...)
	}
	u.openModal(d)
}
