package ui

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

// openedFile is a server file open in another app: a private copy that is
// watched for changes, which are offered for upload.
type openedFile struct {
	hostID, host string
	entry        sftpx.Entry
	tmp          string
	stop         chan struct{}
	look         chan struct{} // phones: the app is back, look for changes now
	at           time.Time
	dlg          *Dialog // the question about its changes, while it is open
	due          bool    // changed, and not answered yet
	send         bool    // to be uploaded once its server is connected
}

func newOpened(hostID, host string, e sftpx.Entry, tmp string) *openedFile {
	return &openedFile{hostID: hostID, host: host, entry: e, tmp: tmp, at: time.Now(),
		stop: make(chan struct{}), look: make(chan struct{}, 1)}
}

// openCheck is how often the copies are looked at for changes.
const openCheck = time.Second

// openDir holds the copies of server files open in other apps. They are
// removed when the app closes (cmd/kobrish removes those left by a crash).
func (u *UI) openDir() string { return filepath.Join(u.plat.CacheDir, "open") }

// leaveOpened forgets the opened files; their copies stay.
func (u *UI) leaveOpened() {
	for _, o := range u.opened {
		close(o.stop)
	}
	u.opened = nil
}

// clearOpened forgets the opened files and deletes their copies.
func (u *UI) clearOpened() {
	u.leaveOpened()
	if u.plat.OpenFile != nil {
		os.RemoveAll(u.openDir())
	}
}

// runsCode reports files that the system would run rather than show. Opening
// one must be a deliberate choice, not a double click in a file list.
func runsCode(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	list := ".desktop .appimage .run .jar .exe .msi .com .bat .cmd .scr .lnk .command .app .pkg .dmg .workflow .terminal"
	if runtime.GOOS == "windows" {
		list += " .ps1 .vbs .vbe .js .jse .wsf .wsh .hta .cpl .reg .url .py .pyw .sh .msc .scf .inf"
	}
	for _, x := range strings.Fields(list) {
		if ext == x {
			return true
		}
	}
	return false
}

// installs reports Android's packages: opening one would install an app.
func installs(name string) bool {
	return slices.Contains([]string{".apk", ".apks", ".apkm", ".xapk"}, strings.ToLower(filepath.Ext(name)))
}

// canOpen reports whether e can be opened in the system's app for its type.
func (u *UI) canOpen(e sftpx.Entry) bool {
	if u.plat.OpenFile == nil || e.IsDir || e.Broken || runsCode(e.Name) || u.mobile() && installs(e.Name) {
		return false
	}
	// A program without an extension, on either side.
	return !(e.Exec && filepath.Ext(e.Name) == "" && !isEditable(e))
}

// quickText is the largest file that a double-click opens in the built-in
// editor, which lays out all of the text after every key. Large logs are better
// off in another app; the menu still offers the editor.
const quickText = 256 << 10

// isText reports a file that people read and change as text, going by its name.
// Pictures, office documents and unknown types belong to other apps.
func isText(e sftpx.Entry) bool {
	if !isEditable(e) || e.Size > quickText {
		return false
	}
	ext := strings.ToLower(filepath.Ext(e.Name))
	k, _ := sftpx.Classify(e.Name, 0, false) // by name alone: on some disks every file is executable
	switch k {
	case sftpx.KindScript, sftpx.KindCode, sftpx.KindConfig:
		return true
	case sftpx.KindLog:
		return !slices.Contains([]string{".gz", ".xz", ".bz2", ".zst"}, ext)
	case sftpx.KindSecret:
		return ext != ".p12"
	case sftpx.KindDoc:
		return slices.Contains([]string{"", ".md", ".txt", ".rst"}, ext)
	case sftpx.KindFile:
		return slices.Contains([]string{"", ".bak", ".old", ".orig", ".dist", ".sample", ".example", ".tmpl"}, ext)
	}
	return false
}

// openEntry opens a file: text in the built-in editor, the rest in the system's
// app for its type. Without one (phones, programs) it's the editor if the file
// can be text at all, or the file's menu.
func (u *UI) openEntry(b *Browser, e sftpx.Entry) {
	switch {
	case e.Broken:
		u.toastErr(i18n.F("files.brokenopen", e.Name))
	case isText(e):
		u.editorScr.open(u, b, e)
		u.editorScr.guessed = true
	case u.canOpen(e):
		u.openExternal(b, e)
	case isEditable(e):
		u.editorScr.open(u, b, e)
	default:
		u.entryMenu(b, e)
	}
}

// ErrNoApp is Platform.OpenFile's answer when no app opens the file.
var ErrNoApp = errors.New("no app opens this file")

// askSize is from where on a phone asks before it downloads a file to open it.
const askSize = 20 << 20

func (u *UI) openExternal(b *Browser, e sftpx.Entry) { u.openFrom(b, e, false) }

func (u *UI) openFrom(b *Browser, e sftpx.Entry, sure bool) {
	show := func(p string) {
		go func() { // it waits a moment to see whether an app takes the file
			err := u.plat.OpenFile(p)
			if err == nil {
				return
			}
			u.post(func() {
				if errors.Is(err, ErrNoApp) && u.mobile() && isEditable(e) && isText(sftpx.Entry{Name: e.Name, Kind: e.Kind}) && b.sess == u.active && u.page == PageFiles && u.modal == nil {
					u.editorScr.open(u, b, e) // few phones have an app for text
					return
				}
				u.toastErr(i18n.F("open.failed", e.Name, errText(err)))
			})
		}()
	}
	if b.sess == nil {
		show(e.Path)
		return
	}
	if u.mobile() && e.Size > askSize && !sure {
		u.confirm(i18n.F("open.big", e.Name), i18n.F("open.big.msg", i18n.Size(e.Size)), i18n.T("action.open"), false, func() { u.openFrom(b, e, true) })
		return
	}
	u.dropOpened()
	if err := os.MkdirAll(u.openDir(), 0o700); err != nil {
		u.toastErr(errText(err))
		return
	}
	dir, err := os.MkdirTemp(u.openDir(), "")
	if err != nil {
		u.toastErr(errText(err))
		return
	}
	src := b.fs
	o := newOpened(b.sess.Host.ID, b.hostName(), e, filepath.Join(dir, safeName(e.Name)))
	u.toastMsg(i18n.F("open.opening", e.Name))
	u.queue.Add(e.Name, o.host, e.Path, false, func(ctx context.Context, j *sftpx.Job) error {
		fi, err := src.Stat(e.Path)
		if err != nil {
			return err
		}
		o.entry.Size, o.entry.ModTime, o.entry.Mode = fi.Size(), fi.ModTime(), fi.Mode()
		j.AddTotal(fi.Size())
		if err := sftpx.CopyFile(ctx, j, src, e.Path, sftpx.Local{}, o.tmp); err != nil {
			return err
		}
		os.Chmod(o.tmp, 0o600)
		was, err := os.Stat(o.tmp)
		if err != nil {
			return err
		}
		u.post(func() {
			u.opened = append(u.opened, o)
			u.noteOpened(o, was)
			show(o.tmp)
			go u.watchOpened(o, was)
		})
		return nil
	})
}

// safeName keeps a server's file name valid on Windows.
func safeName(n string) string {
	if runtime.GOOS != "windows" {
		return n
	}
	n = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, n)
	return strings.TrimRight(n, " .")
}

func sameFile(a, b fs.FileInfo) bool {
	return a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// watchOpened waits for the copy to change and settle, then asks to upload it.
// A phone shows one app at a time: it looks only when the user is back
// (lookOpened), and costs nothing meanwhile.
func (u *UI) watchOpened(o *openedFile, was fs.FileInfo) {
	t := time.NewTicker(openCheck)
	defer t.Stop()
	last, quiet := was, false
	for {
		if quiet {
			t.Stop()
			select {
			case <-o.stop:
				return
			case <-o.look:
			}
			t.Reset(openCheck)
		} else {
			select {
			case <-o.stop:
				return
			case <-t.C:
			}
		}
		fi, err := os.Stat(o.tmp)
		if err != nil {
			quiet = u.mobile()
			continue // being replaced by the editor
		}
		settled := sameFile(fi, last)
		if settled && !sameFile(fi, was) {
			was = fi
			u.post(func() { u.askUpload(o) })
		}
		quiet = settled && u.mobile()
		last = fi
	}
}

// lookOpened is called when the app is in front again, or no longer is.
func (u *UI) lookOpened() {
	for _, o := range u.opened {
		select {
		case o.look <- struct{}{}:
		default:
		}
	}
}

// askUpload offers to save a changed copy back to its server.
func (u *UI) askUpload(o *openedFile) {
	if o.dlg != nil && u.modal == Modal(o.dlg) {
		return // the open question covers this change too
	}
	o.due = true
	if u.locked && u.mobile() {
		return // unlocked asks
	}
	if u.modal != nil || u.locked {
		time.AfterFunc(openCheck, func() {
			select {
			case <-o.stop:
			default:
				u.post(func() { u.askUpload(o) })
			}
		})
		return
	}
	answered := func() { o.dlg, o.due = nil, false }
	o.dlg = &Dialog{
		Title: i18n.T("open.changed"), Message: i18n.F("open.changed.msg", o.entry.Name, o.host),
		Icon: icUpload, IconColor: u.th.P.Primary,
		OnDismiss: func() { answered(); u.noteOpened(o, nil) },
		Buttons: []DialogBtn{
			{Label: i18n.T("open.notnow"), Kind: btnText, Action: func(*Dialog) bool { answered(); u.noteOpened(o, nil); return true }},
			{Label: i18n.T("action.upload"), Kind: btnFilled, Action: func(*Dialog) bool {
				answered()
				u.uploadOpened(o, false)
				return true
			}},
		},
	}
	u.openModal(o.dlg)
}

// sendOpened uploads what waited for its server, once that is connected.
func (u *UI) sendOpened(hostID string) {
	for _, o := range u.opened {
		if o.send && o.hostID == hostID {
			u.uploadOpened(o, false)
		}
	}
}

// uploadOpened replaces the server's file with the changed copy. Unless
// force is set it first checks that nobody changed the file meanwhile.
func (u *UI) uploadOpened(o *openedFile, force bool) {
	var dst sftpx.FS
	for _, s := range u.sessions {
		if s.Host.ID == o.hostID && s.connected() && s.Remote != nil {
			dst = s.Remote.fs
		}
	}
	if o.send = dst == nil; o.send {
		u.toastErr(i18n.F("open.offline", o.host)) // sendOpened goes on
		return
	}
	e := o.entry
	send := func() {
		u.queue.Add(e.Name, o.host, e.Path, true, func(ctx context.Context, j *sftpx.Job) error {
			fi, err := os.Stat(o.tmp)
			if err != nil {
				return err
			}
			j.AddTotal(fi.Size())
			if err := sftpx.CopyFile(ctx, j, sftpx.Local{}, o.tmp, dst, e.Path); err != nil {
				return err
			}
			dst.Chmod(e.Path, e.Mode.Perm()) // CopyFile gave it the private copy's mode
			if now, err := dst.Stat(e.Path); err == nil {
				u.post(func() {
					o.entry.Size, o.entry.ModTime = now.Size(), now.ModTime()
					u.noteOpened(o, fi)
				})
			}
			return nil
		})
	}
	if force {
		send()
		return
	}
	go func() {
		now, err := dst.Stat(e.Path)
		u.post(func() {
			if err == nil && (now.Size() != e.Size || !now.ModTime().Equal(e.ModTime)) {
				u.confirm(i18n.T("open.conflict"), i18n.F("open.conflict.msg", e.Name, o.host), i18n.T("open.replace"), true, func() {
					u.uploadOpened(o, true)
				})
				return
			}
			send()
		})
	}()
}
