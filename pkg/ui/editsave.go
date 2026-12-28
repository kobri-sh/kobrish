package ui

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"path"
	"strconv"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sshx"
)

// Saving in the built-in editor. A file that isn't as it was opened, since
// somebody else saved it meanwhile, is only replaced after asking (over), and
// one that belongs to root can be saved through sudo.

// saveThen saves, and runs then once the text is there. Whoever is asked something on the way
// and says no stays in the editor.
func (es *editorScreen) saveThen(u *UI, then func()) {
	es.then = then
	if !es.saving {
		es.save(u, false)
	}
}

func (es *editorScreen) save(u *UI, over bool) {
	es.saving = true
	text, orig := es.ed.Text(), es.orig
	f, p, gen := es.b.fs, es.e.Path, es.gen
	go func() {
		changed := false
		if !over {
			if r, err := f.Open(p); err == nil { // else it is gone, or the write below says why
				now, err := io.ReadAll(io.LimitReader(r, 2<<20+1))
				r.Close()
				changed = err == nil && string(now) != orig
			}
		}
		var err error
		if !changed {
			var w io.WriteCloser
			if w, err = f.OpenWrite(p, false); err == nil {
				_, err = io.WriteString(w, text)
				if cerr := w.Close(); err == nil {
					err = cerr
				}
			}
		}
		u.post(func() {
			if gen != es.gen {
				return
			}
			es.saving = false
			s := es.b.sess
			switch {
			case changed:
				es.askOver(u, func() { es.save(u, true) })
			case errors.Is(err, fs.ErrPermission) && s != nil && s.Host.User != "root":
				u.confirm(i18n.T("edit.root"), i18n.F("edit.root.msg", es.e.Name), i18n.T("edit.root.ok"), false, func() { es.saveRoot(u, over) })
			case err != nil:
				u.toastErr(i18n.F("err.op", es.e.Name, errText(err)))
			default:
				es.saved(u, text, i18n.F("edit.saved", es.e.Name))
			}
		})
	}()
}

func (es *editorScreen) saved(u *UI, text, msg string) {
	es.orig = text
	u.toastMsg(msg)
	es.b.refreshSoon()
	then := es.then
	if es.then = nil; then != nil && u.page == PageEditor && u.modal == nil && !u.locked {
		then() // asks again if more was typed meanwhile
	}
}

// askOver asks before a newer text on the server is replaced.
func (es *editorScreen) askOver(u *UI, save func()) {
	u.confirm(i18n.T("edit.changed"), i18n.F("edit.changed.msg", es.e.Name), i18n.T("edit.changed.ok"), true, save)
	u.modal.(*Dialog).NoEnter = true
}

// saveRoot saves with sudo (sshx.SaveScript).
func (es *editorScreen) saveRoot(u *UI, over bool) {
	es.saving = true
	text, gen := es.ed.Text(), es.gen
	sum := ""
	if !over {
		h := sha256.Sum256([]byte(es.orig))
		sum = hex.EncodeToString(h[:])
	}
	args := []string{es.e.Path, sum, strconv.Itoa(len(text)), time.Now().Format("20060102-150405")}
	u.runRoot(es.b.sess, i18n.F("edit.root.title", es.e.Name), sshx.SaveScript, args, []byte(text), func(out []byte, err error) {
		if gen != es.gen {
			return
		}
		es.saving = false
		var re *sshx.RootError
		if errors.As(err, &re) && re.Started {
			switch re.Status {
			case sshx.SaveChanged:
				es.askOver(u, func() { es.saveRoot(u, true) })
				return
			case sshx.SaveGone:
				err = fs.ErrNotExist
			case sshx.SaveSudoers:
				u.info(i18n.T("edit.sudoers"), i18n.Keep(re.Msg))
				return
			}
		}
		if err != nil {
			if msg := rootErrText(err); msg != "" {
				u.info(i18n.F("edit.notsaved", es.e.Name), msg)
			}
			return
		}
		es.saved(u, text, i18n.F("edit.saved.copy", es.e.Name, i18n.Keep(path.Base(trimSpace(string(out))))))
	})
}
