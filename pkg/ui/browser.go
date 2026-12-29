package ui

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"gioui.org/gesture"
	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

// Browser is the state of one file pane (remote over SFTP, or local).
type Browser struct {
	u    *UI
	fs   sftpx.FS
	sess *Session

	Path    string
	entries []sftpx.Entry
	listed  string // the folder entries are from
	view    []sftpx.Entry
	loading bool
	err     string
	gen     int

	sortBy   int
	desc     bool
	query    string
	selected map[string]bool
	cursor   string // the entry last selected; arrow keys go on from it
	anchor   string // where a selection with Shift begins
	// Folders to go back and forward to (filenav.go).
	back, fwd       []place
	restore         *layout.Position // scroll to it once the folder is listed
	backBtn, fwdBtn widget.Clickable
	typed           string // first letters of a name, typed to find it
	typedAt         time.Time
	menuBtn         widget.Clickable
	titleClick      gesture.Click
	blankLeft       bool
	blank           bool // tag for the space below the files
	// keys has the keyboard focus after a click in the pane (filekeys.go).
	keys, takeFocus bool
	minBtn, maxBtn  widget.Clickable // desktop pane (panes.go)
	strip           widget.Clickable
	used            bool // tag for presses anywhere in the pane
	children        map[string]childCount
	count           func() // starts the counting; set until a folder is drawn
	// counted caches folder item counts by the folder's mtime, which changes
	// whenever an entry is added or removed, so revisits and refreshes only
	// list folders that changed. UI goroutine only.
	counted map[string]childCount
	// live mirrors gen for the counting goroutine, which stops when the
	// user leaves the folder.
	live atomic.Int64

	refreshAt time.Time
	follow    shellFollow

	list      widget.List
	crumbList widget.List
	crumbPath string
	crumbW    int
	rows      map[string]*rowW
	crumbs    widgetClicks
	pathEd    pathEdit

	// The search in this folder on a desktop (filefind.go).
	finding, findFocus bool
	find               *Field
	findBtn, findX     widget.Clickable

	enteredAt time.Time // when a click opened this folder
	// selectNext is a file to select and show once the folder is listed.
	selectNext string
	// revealNext is a file just created or renamed, to bring into view.
	revealNext      string
	headRows        int // rows of the list before the first file (phones)
	listH           int // height of the list when nothing is selected (phones)
	homeBtn         widget.Clickable
	upBtn           widget.Clickable
	selAllBtn       widget.Clickable
	dlBtn           widget.Clickable // Download, or Upload for local files
	ulBtn           widget.Clickable
	copyBtn, cutBtn widget.Clickable
	renBtn          widget.Clickable
	delBtn          widget.Clickable
	moreBtn         widget.Clickable
	termBtn         widget.Clickable
	closeSel        widget.Clickable
	retryBtn        widget.Clickable
	sortClick       [4]widget.Clickable
}

type rowW struct {
	click, check, more widget.Clickable
	longPressed        bool
	clickedAt          time.Time
	ctx                bool // tag for right-click (secondary button) events
}

func newBrowser(u *UI, f sftpx.FS, s *Session) *Browser {
	b := &Browser{u: u, fs: f, sess: s, selected: map[string]bool{}, rows: map[string]*rowW{}, children: map[string]childCount{}}
	b.list.Axis = layout.Vertical
	return b
}

func (b *Browser) title() string {
	if b.sess != nil {
		return b.sess.Host.Title()
	}
	return i18n.T("local.title")
}

func (b *Browser) openHome() {
	if h := b.phoneHome(); h != "" {
		b.open(h)
		return
	}
	if h, err := b.fs.Home(); err == nil {
		b.open(h)
		return
	}
	b.open("/")
}

// phoneHome is Platform.LocalHome for the Local list, else "".
func (b *Browser) phoneHome() string {
	if b.sess != nil || b.u.plat.LocalHome == nil {
		return ""
	}
	return b.u.plat.LocalHome()
}

// open navigates to dir and loads it in the background.
func (b *Browser) open(dir string) {
	if dir != b.Path && b.Path != "" {
		b.back, b.fwd = pushPlace(b.back, b.here()), nil
	}
	b.goDir(dir)
}

func (b *Browser) goDir(dir string) {
	b.restore = nil
	b.selectNext, b.revealNext = "", ""
	b.pathEd.on = false
	if dir == "" {
		dir = "/"
	}
	if dir != b.Path {
		b.closeFind()
		b.selected = map[string]bool{}
		b.query = ""
		b.list.Position = layout.Position{}
	}
	b.Path = dir
	if b.sess != nil {
		b.sess.statsPath.Store(dir)
	}
	b.load()
}

func (b *Browser) load() {
	b.gen++
	b.live.Store(int64(b.gen))
	gen, dir, f := b.gen, b.Path, b.fs
	b.loading, b.err = true, ""
	u := b.u
	go func() {
		es, err := sftpx.List(f, dir)
		u.post(func() {
			if gen != b.gen {
				return
			}
			b.loading = false
			if err != nil && b.sess.lost() && b.listed == dir {
				return // what was there stays in view; the reconnect lists it again
			}
			if err != nil {
				b.err = errText(err)
				b.entries, b.listed = nil, ""
			} else {
				b.entries, b.listed = es, dir
				b.children = map[string]childCount{}
				b.countChildren(gen, es)
			}
			b.applyView()
			if p := b.restore; p != nil {
				b.list.Position, b.restore = *p, nil
			}
			if f := b.selectNext; f != "" && err == nil {
				b.selectNext = ""
				for i, e := range b.view {
					if e.Path == f {
						b.selected = map[string]bool{f: true}
						b.cursor, b.anchor = f, f
						b.scrollTo(i)
					}
				}
			}
			if f := b.revealNext; f != "" && err == nil {
				b.revealNext = ""
				b.reveal(f)
			}
		})
	}()
}

type childCount struct {
	mod       time.Time
	n, hidden int
}

// countChildren fills "N items" for folders: from the cache when a folder's
// mtime is unchanged, otherwise by listing it in the background. That waits
// until a folder is drawn (itemsLabel): nobody sees those of the servers and
// panes that aren't on screen, and each is a question to the server.
func (b *Browser) countChildren(gen int, es []sftpx.Entry) {
	b.count = nil
	if b.counted == nil || len(b.counted) > 4096 {
		b.counted = map[string]childCount{}
	}
	type todo struct {
		path string
		mod  time.Time
	}
	var dirs []todo
	for _, e := range es {
		if !e.IsDir || len(dirs) >= 80 {
			continue
		}
		cacheable := !e.IsLink && !e.ModTime.IsZero()
		if c, ok := b.counted[e.Path]; ok && cacheable && c.mod.Equal(e.ModTime) {
			b.children[e.Path] = c
			continue
		}
		if !cacheable {
			delete(b.counted, e.Path)
			e.ModTime = time.Time{}
		}
		dirs = append(dirs, todo{e.Path, e.ModTime})
	}
	if len(dirs) == 0 {
		return
	}
	f, u := b.fs, b.u
	mode := ""
	if u.data != nil {
		mode = u.data.Settings.FolderCounts
	}
	if b.sess != nil && mode == "off" {
		return // cached counts above still show
	}
	count := func() {
		if b.sess != nil && mode == "wifi" && u.plat.Metered != nil && u.plat.Metered() {
			return
		}
		res := map[string]childCount{}
		for _, d := range dirs {
			if b.live.Load() != int64(gen) {
				return // the user moved on; don't keep the link busy
			}
			if n, hidden, err := sftpx.CountChildren(f, d.path); err == nil {
				res[d.path] = childCount{d.mod, n, hidden}
			}
		}
		u.post(func() {
			if b.counted == nil { // reload() dropped it meanwhile
				b.counted = map[string]childCount{}
			}
			for _, d := range dirs {
				if c, ok := res[d.path]; ok && !d.mod.IsZero() {
					b.counted[d.path] = c
				}
			}
			if gen == b.gen {
				for k, v := range res {
					b.children[k] = v
				}
			}
		})
	}
	b.count = func() { go count() }
}

func (b *Browser) reload() {
	b.counted = nil
	b.load()
}

// refreshSoon reloads after a short delay (coalescing bursts).
func (b *Browser) refreshSoon() {
	b.refreshAt = time.Now().Add(400 * time.Millisecond)
	time.AfterFunc(450*time.Millisecond, func() {
		b.u.post(func() {
			if !b.refreshAt.IsZero() && time.Now().After(b.refreshAt) {
				b.refreshAt = time.Time{}
				b.load()
			}
		})
	})
}

func (b *Browser) showHidden() bool { return b.u.data != nil && b.u.data.Settings.ShowHidden }

// applyView filters and sorts entries for display.
func (b *Browser) applyView() {
	q := strings.ToLower(b.query)
	view := b.view[:0]
	for _, e := range b.entries {
		if e.Hidden() && !b.showHidden() {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(e.Name), q) {
			continue
		}
		view = append(view, e)
	}
	sftpx.SortEntries(view, b.sortBy, b.desc)
	b.view = view
	if len(b.selected) > 0 { // what isn't in sight isn't selected: Delete would surprise
		seen := make(map[string]bool, len(b.selected))
		for _, e := range view {
			if b.selected[e.Path] {
				seen[e.Path] = true
			}
		}
		b.selected = seen
	}
}

func (b *Browser) setQuery(q string) {
	if q != b.query {
		b.query = q
		b.applyView()
	}
}

func (b *Browser) row(path string) *rowW {
	r, ok := b.rows[path]
	if !ok {
		if len(b.rows) > 2000 {
			b.rows = map[string]*rowW{}
		}
		r = &rowW{}
		b.rows[path] = r
	}
	return r
}

func (b *Browser) selecting() bool { return len(b.selected) > 0 }

func (b *Browser) toggle(path string) {
	if b.selected[path] {
		delete(b.selected, path)
	} else {
		b.selected[path] = true
		b.cursor = path
	}
	b.anchor = path
}

// selectOnly selects path and nothing else.
func (b *Browser) selectOnly(path string) {
	b.selected = map[string]bool{path: true}
	b.cursor, b.anchor = path, path
}

// selectTo selects everything between the anchor and path.
func (b *Browser) selectTo(path string) {
	from, to := -1, -1
	for i, e := range b.view {
		if e.Path == b.anchor {
			from = i
		}
		if e.Path == path {
			to = i
		}
	}
	if from < 0 || to < 0 {
		b.selectOnly(path)
		return
	}
	b.selected = map[string]bool{}
	for i := min(from, to); i <= max(from, to); i++ {
		b.selected[b.view[i].Path] = true
	}
	b.cursor = path
}

func (b *Browser) allSelected() bool { return len(b.view) > 0 && len(b.selected) == len(b.view) }

func (b *Browser) selectAll() {
	if b.allSelected() {
		b.selected = map[string]bool{}
		return
	}
	for _, e := range b.view {
		b.selected[e.Path] = true
	}
}

func (b *Browser) selection() []sftpx.Entry {
	var out []sftpx.Entry
	for _, e := range b.view {
		if b.selected[e.Path] {
			out = append(out, e)
		}
	}
	return out
}

func (b *Browser) itemsLabel(e sftpx.Entry) string {
	if e.Broken {
		return i18n.T("files.broken")
	}
	if e.IsDir {
		if b.count != nil {
			b.count()
			b.count = nil
		}
		if c, ok := b.children[e.Path]; ok {
			n := c.n
			if !b.showHidden() {
				n -= c.hidden // as many as opening the folder shows
			}
			if n == 0 {
				return i18n.T("files.noitems")
			}
			return i18n.Plural("files.items", n)
		}
		return i18n.T("files.folder")
	}
	return i18n.Size(e.Size)
}

// --- operations ------------------------------------------------------------------

func (b *Browser) hostName() string {
	if b.sess != nil {
		return b.sess.Host.Title()
	}
	return i18n.T("local.title")
}

// download fetches entries from this (remote) browser.
func (b *Browser) download(es []sftpx.Entry) {
	u := b.u
	if len(es) == 0 || b.sess == nil {
		return
	}
	src := b.fs
	host := b.hostName()
	if !u.mobile() {
		for _, e := range es {
			if err := sftpx.CheckName(sftpx.Local{}, e.Name); err != nil {
				u.toastErr(errText(err))
				return
			}
		}
		u.askDownloadDir(es, func(dir string) {
			go func() { // a slow disk mustn't stop the window
				err := os.MkdirAll(dir, 0o755)
				taken := map[string]bool{}
				names := make([]string, len(es))
				for i, e := range es {
					names[i] = sftpx.UniqueNameAmong(sftpx.Local{}, dir, e.Name, taken)
				}
				u.post(func() {
					if err != nil {
						u.toastErr(errText(err))
						return
					}
					ids := make([]int, len(es))
					for i, e := range es {
						dst := filepath.Join(dir, names[i])
						ids[i] = u.queue.Add(e.Name, host, e.Path, false, func(ctx context.Context, j *sftpx.Job) error {
							return sftpx.CopyTree(ctx, j, src, e.Path, sftpx.Local{}, dst)
						})
					}
					u.announce(false, dir, ids)
					b.selected = map[string]bool{}
				})
			}()
		})
		return
	}
	// Mobile: system "save as" for one file, otherwise a zip.
	if u.plat.CreateFile == nil {
		u.toastErr(i18n.T("err.nosave"))
		return
	}
	single := len(es) == 1 && !es[0].IsDir
	name := es[0].Name
	if !single {
		name = es[0].Name + ".zip"
		if len(es) > 1 {
			name = filepath.Base(b.Path) + ".zip"
			if name == "/.zip" || name == "..zip" {
				name = "files.zip"
			}
		}
	}
	b.selected = map[string]bool{}
	go func() {
		w, err := u.plat.CreateFile(name)
		if err != nil {
			if !isCancel(err) {
				u.post(func() { u.toastErr(errText(err)) })
			}
			return
		}
		u.post(func() {
			if single {
				e := es[0]
				u.track(false, "", u.queue.Add(e.Name, host, e.Path, false, func(ctx context.Context, j *sftpx.Job) error {
					return sftpx.CopyToWriter(ctx, j, src, e.Path, w)
				}))
				return
			}
			paths := make([]string, len(es))
			for i, e := range es {
				paths[i] = e.Path
			}
			u.track(false, "", u.queue.Add(name, host, b.Path, false, func(ctx context.Context, j *sftpx.Job) error {
				return sftpx.ZipTo(ctx, j, src, paths, w)
			}))
		})
	}()
}

// uploadPicked asks the system picker for files and uploads them here.
func (b *Browser) uploadPicked() {
	u := b.u
	if u.plat.ChooseFiles == nil {
		u.toastErr(i18n.T("err.nopicker"))
		return
	}
	dst, dir, host := b.fs, b.Path, b.hostName()
	go func() {
		files, err := u.plat.ChooseFiles()
		if err != nil || len(files) == 0 {
			if err != nil && !isCancel(err) {
				u.post(func() { u.toastErr(errText(err)) })
			}
			return
		}
		// Name the uploads here, off the UI goroutine: each check is a
		// round trip to the server. taken keeps two picked files with the
		// same name (common with phone pickers) from sharing a target.
		type up struct {
			f      io.ReadCloser
			name   string
			size   int64
			target string
		}
		taken := map[string]bool{}
		ups := make([]up, len(files))
		for i, f := range files {
			name, size := pickedInfo(f, i)
			name = sftpx.UniqueNameAmong(dst, dir, name, taken)
			ups[i] = up{f, name, size, dst.Join(dir, name)}
		}
		u.post(func() {
			ids := make([]int, len(ups))
			for i, p := range ups {
				ids[i] = u.queue.Add(p.name, host, p.target, true, func(ctx context.Context, j *sftpx.Job) error {
					return sftpx.CopyFromReader(ctx, j, p.f, p.size, dst, p.target)
				})
			}
			u.announce(true, dir, ids)
		})
	}()
}

func isCancel(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "cancel") || strings.Contains(s, "decline")
}

func pickedInfo(r io.ReadCloser, i int) (string, int64) {
	name := ""
	var size int64 = -1
	if n, ok := r.(interface{ Name() string }); ok {
		name = filepath.Base(n.Name())
	}
	if s, ok := r.(interface{ Size() int64 }); ok {
		size = s.Size()
	} else if st, ok := r.(interface{ Stat() (fs.FileInfo, error) }); ok {
		if fi, err := st.Stat(); err == nil {
			size = fi.Size()
		}
	}
	if name == "" || name == "." || name == "/" {
		name = "upload-" + itoa(i+1)
	}
	return name, size
}

// copyBetween transfers entries from b into dst's current folder.
func (u *UI) copyBetween(src *Browser, es []sftpx.Entry, dst *Browser) {
	if dst == nil || len(es) == 0 {
		return
	}
	upload := src.sess == nil
	host := src.hostName()
	if upload {
		host = dst.hostName()
	}
	// Finding a free name is a round trip to the server for each file, so it
	// is done off the UI goroutine.
	sfs, dfs, dir := src.fs, dst.fs, dst.Path
	src.selected = map[string]bool{}
	go func() {
		targets := make([]string, len(es))
		for i, e := range es {
			if err := sftpx.CheckName(dfs, e.Name); err != nil {
				u.post(func() { u.toastErr(errText(err)) })
				return
			}
			targets[i] = dfs.Join(dir, sftpx.UniqueName(dfs, dir, e.Name))
		}
		u.post(func() {
			ids := make([]int, len(es))
			for i, e := range es {
				remote := e.Path
				if upload {
					remote = targets[i]
				}
				ids[i] = u.queue.Add(e.Name, host, remote, upload, func(ctx context.Context, j *sftpx.Job) error {
					return sftpx.CopyTree(ctx, j, sfs, e.Path, dfs, targets[i])
				})
			}
			u.announce(upload, dir, ids)
		})
	}()
}

func (u *UI) downloadDir() string {
	if u.data != nil && u.data.Settings.DownloadDir != "" {
		return u.data.Settings.DownloadDir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(u.plat.DataDir, "Downloads")
	}
	return filepath.Join(home, "Downloads", "KobriSH")
}

// takenError is the name that stands in the way of a new or renamed file.
type takenError string

func (t takenError) Error() string { return string(t) + " exists" }

// runOp performs a file-system operation in the background, then reloads.
func (b *Browser) runOp(desc string, op func() error) {
	u := b.u
	go func() {
		err := op()
		u.post(func() {
			if taken := takenError(""); errors.As(err, &taken) {
				u.toastErr(i18n.F("err.taken", string(taken)))
			} else if err != nil {
				u.toastErr(i18n.F("err.op", desc, errText(err)))
			}
			b.load()
		})
	}()
}

// scrollTo puts a file near the top of the list.
func (b *Browser) scrollTo(i int) {
	b.list.Position = layout.Position{First: max(0, i+b.headRows-2), BeforeEnd: true}
}

// show has the next listing bring path into view, unless err says that the
// file isn't there.
func (b *Browser) show(path string, err error) error {
	if err == nil {
		b.u.post(func() { b.revealNext = path })
	}
	return err
}

// reveal scrolls to a file in the list if it is out of sight, and selects it
// on the desktop (on phones that would switch to the selection bars).
func (b *Browser) reveal(path string) {
	for i, e := range b.view {
		if e.Path != path {
			continue
		}
		if p, row := b.list.Position, i+b.headRows; row <= p.First || row >= p.First+p.Count-1 {
			b.scrollTo(i)
		}
		if b.u.class == expanded {
			b.selected = map[string]bool{path: true}
			b.cursor = path
		}
	}
}

func (b *Browser) mkdir(name string) {
	if !sftpx.ValidName(name) {
		b.u.toastErr(i18n.T("err.badname"))
		return
	}
	p := b.fs.Join(b.Path, name)
	b.runOp(name, func() error {
		if sftpx.Exists(b.fs, p) { // the server only says "failure"
			return takenError(name)
		}
		return b.show(p, b.fs.Mkdir(p))
	})
}

func (b *Browser) newFile(name string) {
	if !sftpx.ValidName(name) {
		b.u.toastErr(i18n.T("err.badname"))
		return
	}
	p := b.fs.Join(b.Path, name)
	b.runOp(name, func() error {
		if sftpx.Exists(b.fs, p) {
			return takenError(name)
		}
		f, err := b.fs.OpenWrite(p, false)
		if err != nil {
			return err
		}
		return b.show(p, f.Close())
	})
}

func (b *Browser) rename(e sftpx.Entry, name string) {
	if !sftpx.ValidName(name) {
		b.u.toastErr(i18n.T("err.badname"))
		return
	}
	to := b.fs.Join(b.fs.Dir(e.Path), name)
	if to == e.Path {
		return
	}
	b.runOp(e.Name, func() error {
		// Renaming onto a file would replace it without a word.
		if sftpx.Exists(b.fs, to) && !sftpx.SameLocal(b.fs, e.Path, to) {
			return takenError(name)
		}
		return b.show(to, b.fs.Rename(e.Path, to))
	})
}

func (b *Browser) remove(es []sftpx.Entry) {
	b.selected = map[string]bool{}
	f := b.fs
	b.runOp(i18n.T("action.delete"), func() error {
		for _, e := range es {
			if err := sftpx.RemoveAll(f, e.Path); err != nil {
				return err
			}
		}
		b.u.post(func() { b.u.toastMsg(i18n.Plural("files.deleted", len(es))) })
		return nil
	})
}

func (b *Browser) chmod(e sftpx.Entry, mode fs.FileMode) {
	b.runOp(e.Name, func() error { return b.fs.Chmod(e.Path, mode) })
}
