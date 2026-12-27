package ui

import (
	"strings"

	"gioui.org/layout"
)

// place is a folder that was visited, and where its list was scrolled to.
type place struct {
	dir string
	pos layout.Position
}

const maxPlaces = 64

func (b *Browser) here() place { return place{b.Path, b.list.Position} }

func pushPlace(to []place, p place) []place {
	if len(to) >= maxPlaces {
		to = append(to[:0], to[1:]...)
	}
	return append(to, p)
}

// goBack returns to the folder that was open before this one.
func (b *Browser) goBack() bool { return b.goHist(&b.back, &b.fwd) }

// goForward undoes goBack.
func (b *Browser) goForward() bool { return b.goHist(&b.fwd, &b.back) }

func (b *Browser) goHist(from, to *[]place) bool {
	n := len(*from)
	if n == 0 {
		return false
	}
	p := (*from)[n-1]
	*from = (*from)[:n-1]
	*to = pushPlace(*to, b.here())
	b.goDir(p.dir)
	b.restore = &p.pos
	return true
}

// up opens the folder above. On a desktop the one that was left is selected,
// so that Enter goes back into it.
func (b *Browser) up() {
	parent, left := b.fs.Dir(b.Path), b.Path
	if parent == b.Path {
		return
	}
	b.open(parent)
	if b.u.class == expanded {
		b.selectNext = left
	}
}

// keyLabel is a shortcut as the system writes it: Ctrl+C, or ⌘C on a Mac.
func keyLabel(k string) string {
	if onMac {
		return "⌘" + strings.ReplaceAll(k, "Shift+", "⇧")
	}
	return "Ctrl+" + k
}

var delLabel = map[bool]string{false: "Del", true: "⌘⌫"}[onMac]
