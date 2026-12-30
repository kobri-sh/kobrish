package ui

import (
	"fmt"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"

	"github.com/kobri-sh/kobrish/pkg/store"
)

func manyEnv(t *testing.T) (*pasteEnv, string) {
	p := newPasteEnv(t)
	u, id := p.u, p.s.Host.ID
	for i := range 1000 {
		h := fmt.Sprint("h", i)
		u.data.PutHost(store.Host{ID: h, Name: fmt.Sprint("server-", i), Addr: fmt.Sprintf("10.0.%d.%d", i/250, i%250), Port: 22, User: "a"})
		u.data.Bookmarks = append(u.data.Bookmarks, store.Bookmark{ID: fmt.Sprint("b", i), HostID: id, Path: fmt.Sprint("/srv/app/dir-", i)})
	}
	return p, id
}

// TestManyFolders: of a card with 1000 folders only those near the page are
// drawn, and all that are on it, wherever it is scrolled to.
func TestManyFolders(t *testing.T) {
	p, id := manyEnv(t)
	u := p.u
	u.data.Settings.OpenFolders = []string{id}
	u.data.Categories = nil
	u.navigateRoot(PageHome)
	p.frames()
	h := &u.home
	r := h.hosts[id]
	card := -1
	check := func(what string) {
		t.Helper()
		for i, s := range h.drag.tops {
			if s.h < 1000*r.rowH {
				continue
			}
			card = i
			y := s.top + r.headH
			first, last := max(0, -y/r.rowH), min(1000, (h.drag.h-y)/r.rowH)
			if last > first && (r.from > first || r.to < last) {
				t.Errorf("%s: drew %d to %d, on the page are %d to %d", what, r.from, r.to, first, last)
			}
		}
		if n := r.to - r.from; n > 3*h.drag.h/r.rowH {
			t.Errorf("%s: drew %d folders", what, n)
		}
	}
	for i := range 1001 { // where the card is
		if card >= 0 {
			break
		}
		h.list.Position = layout.Position{BeforeEnd: true, First: i}
		p.frames()
		check("search")
	}
	if card < 0 {
		t.Fatal("no card")
	}
	for off := 0; off < 1000*r.rowH; off += 3777 {
		h.list.Position = layout.Position{BeforeEnd: true, First: card, Offset: off}
		p.frames()
		check(fmt.Sprint("at ", off))
	}
	h.list.Position = layout.Position{BeforeEnd: true, First: card + 1} // back up into it
	p.frames()
	for range 5 {
		h.list.Position.Offset -= 200
		p.frames()
		check("from below")
	}
	t0 := time.Now()
	for range 10 {
		p.frame(p.w, p.h)
	}
	t.Log("a frame:", time.Since(t0)/10)
}

// TestSearchManySaved: the sections of saved servers and folders start folded,
// unfold with their arrow and scroll, and typing finds what is folded.
func TestSearchManySaved(t *testing.T) {
	p, _ := manyEnv(t)
	u := p.u
	u.openSwitcher(swAll)
	p.frames()
	sw := p.switcher()
	rows := func() int { return len(sw.build(u, nil, new([4]int))) }
	if n := rows(); n != 3 { // open, saved, folders
		t.Fatalf("%d rows", n)
	}
	sw.folds[store.FoldSaved].Click()
	p.frames()
	if n := rows(); n < 1000 {
		t.Fatalf("%d rows unfolded", n)
	}
	sw.list.Position = layout.Position{BeforeEnd: true, First: 500}
	p.frames()
	if sw.list.Position.First != 500 {
		t.Fatal("the list jumps back while it is scrolled")
	}
	sw.field.Editor.SetText("dir-999")
	p.frames()
	if sw.cur.id != "b999" {
		t.Fatalf("marked %+v", sw.cur)
	}
	u.modal = nil
	u.openSwitcher(swAll)
	p.frames()
	if n := len(p.switcher().build(u, nil, new([4]int))); n < 1000 {
		t.Error("folded again")
	}
	p.press(key.NameReturn, 0)
	if len(u.sessions) != 1 {
		t.Error("Enter connected to a server that nobody chose")
	}
}
