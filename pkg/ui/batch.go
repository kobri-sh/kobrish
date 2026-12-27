package ui

import (
	"slices"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

// batch is what was sent off together: one message says that it started and
// one that all of it is there.
type batch struct {
	ids    []int
	upload bool
	dir    string // "" where the system's picker chose the place
	done   map[int]bool
}

// announce says that the queued jobs ids have started, and later that they are done.
func (u *UI) announce(upload bool, dir string, ids []int) {
	if len(ids) == 0 {
		return
	}
	n := i18n.Plural("xfer.items", len(ids))
	if upload {
		u.toastMsg(i18n.F("xfer.queued.up", n))
	} else {
		u.toastMsg(i18n.F("xfer.queued.down", n, i18n.Keep(dir)))
	}
	u.track(upload, dir, ids...)
}

// track has the end of the jobs ids announced, without a message now.
func (u *UI) track(upload bool, dir string, ids ...int) {
	u.batches = append(u.batches, &batch{ids: ids, upload: upload, dir: dir, done: map[int]bool{}})
}

// batchDone notes a job that succeeded, and says so when it was the last of its batch.
func (u *UI) batchDone(id int) {
	i := slices.IndexFunc(u.batches, func(b *batch) bool { return slices.Contains(b.ids, id) })
	if i < 0 {
		return
	}
	b := u.batches[i]
	b.done[id] = true
	for _, j := range u.queue.Jobs() {
		if !slices.Contains(b.ids, j.ID) {
			continue
		}
		switch j.State {
		case sftpx.Done: // its own call may still be on the way
			b.done[j.ID] = true
		case sftpx.Canceled:
		default: // one that failed may be tried again; its own message said so
			return
		}
	}
	u.batches = slices.Delete(u.batches, i, i+1)
	if u.locked {
		return
	}
	n := i18n.Plural("xfer.items", len(b.done))
	switch {
	case b.upload:
		u.toastMsg(i18n.F("xfer.done.up", n))
	case b.dir == "":
		u.toastMsg(i18n.F("xfer.done.phone", n))
	default:
		u.toastMsg(i18n.F("xfer.done.down", n, i18n.Keep(b.dir)))
	}
}
