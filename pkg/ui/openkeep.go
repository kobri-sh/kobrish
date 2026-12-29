package ui

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

// Android ends apps in the background without a word, also while the user
// changes a server's file in another app. A note beside each copy says where it
// belongs, so that the next start can still offer to upload it. Copies that
// didn't change are deleted at the start.

// openNote is the note, "<folder of the copy>.json".
type openNote struct {
	Host     string      `json:"host"` // ID
	Path     string      `json:"path"`
	Size     int64       `json:"size"` // of the server's file
	Time     time.Time   `json:"time"`
	Mode     fs.FileMode `json:"mode"`
	CopySize int64       `json:"copy_size"` // of the copy when it was last dealt with
	CopyTime time.Time   `json:"copy_time"`
}

// noteOpened notes that the copy, as it is or as fi says, needs no question.
func (u *UI) noteOpened(o *openedFile, fi fs.FileInfo) {
	if !u.mobile() {
		return
	}
	if fi == nil {
		var err error
		if fi, err = os.Stat(o.tmp); err != nil {
			return
		}
	}
	b, err := json.Marshal(openNote{o.hostID, o.entry.Path, o.entry.Size, o.entry.ModTime, o.entry.Mode, fi.Size(), fi.ModTime()})
	if err == nil {
		os.WriteFile(filepath.Dir(o.tmp)+".json", b, 0o600)
	}
}

// changedCopy reads a copy's note; ok says that the copy changed since.
func changedCopy(dir string) (n openNote, tmp string, ok bool) {
	b, err := os.ReadFile(dir + ".json")
	if err != nil || json.Unmarshal(b, &n) != nil {
		return n, "", false
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 1 {
		return n, "", false
	}
	tmp = filepath.Join(dir, files[0].Name())
	fi, err := os.Stat(tmp)
	return n, tmp, err == nil && (fi.Size() != n.CopySize || !fi.ModTime().Equal(n.CopyTime))
}

func removeCopy(dir string) {
	os.RemoveAll(dir)
	os.Remove(dir + ".json")
}

// tidyCopies deletes the copies of the last run that didn't change. It returns
// the folders of the others.
func (u *UI) tidyCopies() (changed []string) {
	list, _ := os.ReadDir(u.openDir())
	for _, d := range list {
		dir := filepath.Join(u.openDir(), strings.TrimSuffix(d.Name(), ".json"))
		if _, _, ok := changedCopy(dir); !ok {
			removeCopy(dir)
		} else if d.IsDir() {
			changed = append(changed, dir)
		}
	}
	return changed
}

// adoptOpened asks about the copies that changed after the app was ended.
func (u *UI) adoptOpened() {
	for _, o := range u.opened { // asked before the app was locked
		if o.due {
			u.askUpload(o)
		}
	}
	if u.adopted || !u.mobile() || u.plat.OpenFile == nil {
		return
	}
	u.adopted = true
	for _, dir := range u.tidyCopies() {
		n, tmp, _ := changedCopy(dir)
		h, ok := u.data.Host(n.Host)
		if !ok {
			removeCopy(dir)
			continue
		}
		was, err := os.Stat(tmp)
		if err != nil {
			continue
		}
		e := sftpx.Entry{Name: filepath.Base(tmp), Path: n.Path, Size: n.Size, ModTime: n.Time, Mode: n.Mode}
		o := newOpened(h.ID, h.Title(), e, tmp)
		u.opened = append(u.opened, o)
		go u.watchOpened(o, was)
		u.askUpload(o)
	}
}

// dropOpened deletes copies that were opened a while ago and didn't change, so
// that they don't fill the phone.
func (u *UI) dropOpened() {
	if !u.mobile() {
		return
	}
	u.opened = slices.DeleteFunc(u.opened, func(o *openedFile) bool {
		dir := filepath.Dir(o.tmp)
		if o.due || o.send || time.Since(o.at) < time.Hour {
			return false
		}
		if _, _, ok := changedCopy(dir); ok {
			return false
		}
		close(o.stop)
		removeCopy(dir)
		return true
	})
}
