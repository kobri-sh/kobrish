package ui

import (
	"io/fs"
	"slices"
	"time"

	"gioui.org/op"

	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

// followEvery is the shortest time between two looks at the folder.
const followEvery = time.Second

// followSmall is the largest folder that is listed again after every command.
// Of a larger one only the time of its last change is asked for, which doesn't
// tell of files that grew.
const followSmall = 400

type shellFollow struct {
	at   time.Time // the last look began
	busy bool
	dir  string    // the large folder last looked at,
	mod  time.Time // and when it had changed
}

// followShell lists the open folder again when a command in one of the server's
// terminals has ended, since it may have made or removed files. It is called
// while the list is drawn: nothing is asked for a list nobody sees, and nothing
// at all while no command ends.
func (b *Browser) followShell(gtx C) {
	s := b.sess
	if s == nil || !s.connected() || b.loading || b.follow.busy || b.listed == "" || b.listed != b.Path {
		return
	}
	ended := false
	for _, tab := range s.Terms {
		n := tab.t.Prompts()
		if n > max(tab.prompts, 1) { // the first prompt follows no command
			ended = true
		}
	}
	if !ended {
		for _, tab := range s.Terms {
			tab.prompts = tab.t.Prompts()
		}
		return
	}
	if next := b.follow.at.Add(followEvery); gtx.Now.Before(next) {
		gtx.Execute(op.InvalidateCmd{At: next})
		return
	}
	for _, tab := range s.Terms {
		tab.prompts = tab.t.Prompts()
	}
	b.follow.at, b.follow.busy = gtx.Now, true
	u, f, dir, gen, big, known := b.u, b.fs, b.Path, b.gen, len(b.entries) > followSmall, b.follow
	go func() {
		var mod time.Time
		var es []sftpx.Entry
		var err error
		if big {
			var fi fs.FileInfo
			if fi, err = f.Stat(dir); err == nil {
				mod = fi.ModTime()
			}
		}
		same := big && err == nil && known.dir == dir && known.mod.Equal(mod)
		if err == nil && !same {
			es, err = sftpx.List(f, dir)
		}
		u.post(func() {
			b.follow.busy = false
			if err != nil || same || gen != b.gen {
				return // an error shows when the user does something here
			}
			b.follow.dir, b.follow.mod = dir, mod
			if sameEntries(es, b.entries) {
				return
			}
			b.entries, b.children = es, map[string]childCount{}
			b.countChildren(gen, es)
			b.applyView()
		})
	}()
}

func sameEntries(a, b []sftpx.Entry) bool {
	return slices.EqualFunc(a, b, func(x, y sftpx.Entry) bool {
		return x.Name == y.Name && x.Size == y.Size && x.Mode == y.Mode && x.ModTime.Equal(y.ModTime) && x.IsDir == y.IsDir && x.IsLink == y.IsLink && x.Broken == y.Broken
	})
}
