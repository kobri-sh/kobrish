package ui

import (
	"cmp"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/sshx"
)

// Uploading the same files to several servers. Each file is read once for every
// server, so what a phone's picker hands over once is copied to a private folder
// first; the copies go when the page is left.

type pickedFile struct {
	name string // on the servers
	path string // here
	size int64
}

const pickedPrefix = "send-"

// tidyPicked deletes the copies of a run that was ended by the system.
func tidyPicked(cacheDir string) {
	old, _ := filepath.Glob(filepath.Join(cacheDir, pickedPrefix+"*"))
	for _, d := range old {
		os.RemoveAll(d)
	}
}

func (g *severalGroup) clearPicked() {
	if g.picked != "" {
		os.RemoveAll(g.picked)
	}
	g.files, g.picked = nil, ""
}

func filesLabel(files []pickedFile) string {
	var size int64
	for _, f := range files {
		size += f.size
	}
	if len(files) == 1 {
		return i18n.Dots(i18n.Keep(files[0].name), i18n.Size(size))
	}
	return i18n.Dots(i18n.Plural("xfer.items", len(files)), i18n.Size(size))
}

func (g *severalGroup) pickFiles(u *UI) {
	if g.reading || u.plat.ChooseFiles == nil {
		return
	}
	g.pickGen++
	gen := g.pickGen
	cache := u.plat.CacheDir
	go func() {
		readers, err := u.plat.ChooseFiles()
		if err != nil || len(readers) == 0 {
			if err != nil && !isCancel(err) {
				u.post(func() { u.toastErr(errText(err)) })
			}
			return
		}
		u.post(func() { g.reading = g.pickGen == gen })
		files, dir, err := takePicked(readers, cache)
		u.post(func() {
			if g.pickGen != gen { // left meanwhile
				os.RemoveAll(dir)
				return
			}
			g.reading = false
			if err != nil {
				u.toastErr(errText(err))
				return
			}
			g.clearPicked()
			g.files, g.picked = files, dir
		})
	}()
}

// takePicked closes the readers. Files that can be opened again by their path
// stay where they are; the others are copied to the folder dir ("" for none).
func takePicked(readers []io.ReadCloser, cache string) (files []pickedFile, dir string, err error) {
	defer func() {
		for _, r := range readers {
			r.Close()
		}
		if err != nil && dir != "" {
			os.RemoveAll(dir)
			dir = ""
		}
	}()
	taken := map[string]bool{}
	for i, r := range readers {
		name, size := pickedInfo(r, i)
		base, ext := name, ""
		if k := strings.LastIndexByte(name, '.'); k > 0 {
			base, ext = name[:k], name[k:]
		}
		for n := 2; taken[strings.ToLower(name)]; n++ {
			name = base + " (" + itoa(n) + ")" + ext
		}
		taken[strings.ToLower(name)] = true
		f := pickedFile{name: name, size: size}
		if o, ok := r.(*os.File); ok && filepath.IsAbs(o.Name()) {
			if _, err := os.Stat(o.Name()); err == nil {
				f.path = o.Name()
				files = append(files, f)
				continue
			}
		}
		if dir == "" {
			if err = os.MkdirAll(cache, 0o700); err != nil {
				return nil, dir, err
			}
			if dir, err = os.MkdirTemp(cache, pickedPrefix); err != nil {
				return nil, dir, err
			}
		}
		f.path = filepath.Join(dir, itoa(i))
		// The folder is private. Servers get the file's mode from some systems.
		w, err := os.OpenFile(f.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return nil, dir, err
		}
		f.size, err = io.Copy(w, r)
		if err = cmp.Or(err, w.Close()); err != nil {
			return nil, dir, err
		}
		files = append(files, f)
	}
	return files, dir, nil
}

// takenPolicy is what happens to a file whose name a server has already.
type takenPolicy int

const (
	takenAsk takenPolicy = iota
	takenBoth
	takenReplace
	takenSkip
)

func (p takenPolicy) label() string {
	return [...]string{"many.taken.ask", "many.taken.both", "many.taken.replace", "many.taken.skip"}[p]
}

func (sc *severalScreen) takenMenu(u *UI) {
	m := &Menu{Title: i18n.T("many.taken")}
	for p := takenAsk; p <= takenSkip; p++ {
		m.Items = append(m.Items, MenuItem{Label: i18n.T(p.label()), Selected: sc.taken == p, Action: func() { sc.taken = p }})
	}
	u.openModal(m)
}

// takenAnswer is the answer for all servers, once there is one.
type takenAnswer struct {
	mu  sync.Mutex
	all bool
	p   takenPolicy
}

func (a *takenAnswer) get() (takenPolicy, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.p, a.all
}

// askTaken asks what to do with files that host has already.
func (u *UI) askTaken(ctx context.Context, all *takenAnswer, host string, names []string) (takenPolicy, error) {
	reply := make(chan takenPolicy, 1)
	u.post(func() {
		u.askConn(ctx, func() {
			if p, ok := all.get(); ok { // answered while this one waited
				reply <- p
				u.nextAsk()
				return
			}
			answered := false
			var d *Dialog
			answer := func(p takenPolicy) {
				if answered {
					return
				}
				answered = true
				if d.Checked.Value {
					all.mu.Lock()
					all.all, all.p = true, p
					all.mu.Unlock()
				}
				reply <- p
				u.post(u.nextAsk)
			}
			choose := func(p takenPolicy) func(*Dialog) bool { return func(*Dialog) bool { answer(p); return true } }
			shown := names
			if len(names) > 6 {
				shown = append(append([]string{}, names[:5]...), i18n.F("hosts.andmore", len(names)-5))
			}
			lines := make([]string, len(shown))
			for i, n := range shown {
				lines[i] = "• " + i18n.Keep(n)
			}
			d = &Dialog{Title: i18n.F("many.ask.title", host), Message: strings.Join(lines, "\n"), Icon: icWarning, NoEnter: true, NoDismiss: true, Wide: true, Stacked: true,
				Check: i18n.T("many.ask.all"), OnDismiss: func() { answer(takenSkip) },
				Buttons: []DialogBtn{
					{Label: i18n.T("paste.skip"), Kind: btnText, Action: choose(takenSkip)},
					{Label: i18n.T("paste.replace"), Kind: btnDangerText, Action: choose(takenReplace)},
					{Label: i18n.T("paste.both"), Kind: btnFilled, Action: choose(takenBoth)},
				}}
			d.Checked.Value = true
			u.keyAsk = d
			u.openModal(d)
		})
	})
	select {
	case p := <-reply:
		return p, nil
	case <-ctx.Done():
		return takenSkip, ctx.Err()
	}
}

// plainErr is a reason in the user's language already.
type plainErr string

func (e plainErr) Error() string { return string(e) }

func severalErr(err error) string {
	if p := plainErr(""); errors.As(err, &p) {
		return string(p)
	}
	return friendlyErr(err)
}

// remoteDir is the folder a user typed, on the server.
func remoteDir(dst sftpx.FS, typed string) (string, error) {
	home := func() (string, error) { return dst.Home() }
	switch {
	case typed == "" || typed == "~":
		return home()
	case strings.HasPrefix(typed, "/"):
		return typed, nil
	}
	h, err := home()
	return dst.Join(h, strings.TrimPrefix(typed, "~/")), err
}

// sendWork uploads files to the folder dir of a server. The folder must be there:
// a typing error shouldn't make new ones on all of them. all has the answer about
// names that are taken, once it was given for every server.
func (u *UI) sendWork(files []pickedFile, typed string, policy takenPolicy, all *takenAnswer) func(context.Context, *fleetRow, *sshx.Conn) (fleetResult, error) {
	return func(ctx context.Context, r *fleetRow, conn *sshx.Conn) (res fleetResult, err error) {
		cl, err := conn.SFTP()
		if err != nil {
			return res, err
		}
		dst := sftpx.NewRemote(cl)
		dir, err := remoteDir(dst, typed)
		if err != nil {
			return res, err
		}
		if fi, err := dst.Stat(dir); errors.Is(err, fs.ErrNotExist) {
			return res, plainErr(i18n.F("many.nodir", i18n.Keep(dir)))
		} else if err != nil {
			return res, err
		} else if !fi.IsDir() {
			return res, plainErr(i18n.F("many.notdir", i18n.Keep(dir)))
		}
		if r.sent == nil {
			r.sent = map[string]bool{}
		}
		var had []string
		there := map[string]bool{}
		for _, f := range files {
			if err := ctx.Err(); err != nil {
				return res, err
			}
			if r.sent[f.name] { // before this was tried again
				res.files++
				continue
			}
			if err := sftpx.CheckName(dst, f.name); err != nil {
				return res, err
			}
			if sftpx.Exists(dst, dst.Join(dir, f.name)) {
				there[f.name] = true
				had = append(had, f.name)
			}
		}
		policy := policy
		if len(had) > 0 && policy == takenAsk {
			if policy, err = u.askTaken(ctx, all, r.host.Title(), had); err != nil {
				return res, err
			}
		}
		job := &sftpx.Job{}
		r.mu.Lock()
		r.job, r.dir = job, dir
		r.mu.Unlock()
		// The total is known from the start, or the bar would jump back at each file.
		var todo []pickedFile
		for _, f := range files {
			switch {
			case r.sent[f.name]:
			case there[f.name] && policy == takenSkip:
				res.skip++
			default:
				todo = append(todo, f)
				job.AddTotal(max(0, f.size))
			}
		}
		names := map[string]bool{}
		for _, f := range todo {
			names[f.name] = true
		}
		for _, f := range todo {
			name := f.name
			if there[name] && policy == takenBoth {
				name = sftpx.UniqueNameAmong(dst, dir, name, names)
			}
			job.AddTotal(-max(0, f.size)) // Run adds it
			t := &sftpx.Transfer{Src: sftpx.Local{}, From: f.path, Dst: dst, To: dst.Join(dir, name), Replace: true}
			if err := t.Run(ctx, job); err != nil {
				return res, err
			}
			r.sent[f.name] = true
			res.files++
		}
		return res, nil
	}
}
