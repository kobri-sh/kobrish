package ui

import (
	"testing"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// TestSavedFolders: the bookmark beside the path saves the open folder, goes
// to a saved one and takes it out again, one that is gone from the server too.
func TestSavedFolders(t *testing.T) {
	p := newPasteEnv(t)
	u, b := p.u, p.s.Remote
	menu := func() *Menu {
		t.Helper()
		u.modal = nil
		b.pathEd.saved.Click()
		p.frames()
		m, ok := u.modal.(*Menu)
		if !ok || m.Title != i18n.T("fold.title") {
			t.Fatalf("no menu: %#v", u.modal)
		}
		u.modal = nil
		return m
	}
	home := b.Path
	u.data.Bookmarks = nil
	u.data.ToggleBookmark("another", "/srv", "srv")
	m := menu()
	if len(m.Items) != 1 {
		t.Fatalf("%d items: folders of another server", len(m.Items))
	}
	m.Items[0].Action()
	if !u.data.IsBookmarked(p.s.Host.ID, home) {
		t.Fatal("not saved")
	}
	const gone = "/no/such/folder"
	u.data.ToggleBookmark(p.s.Host.ID, gone, "folder")
	if m = menu(); len(m.Items) != 3 || !m.Items[0].Selected || m.Items[2].Label != i18n.T("fold.remove") {
		t.Fatalf("%+v", m.Items)
	}
	m.Items[1].Action()
	p.frames()
	if b.Path != gone {
		t.Fatalf("at %q", b.Path)
	}
	if m = menu(); m.Items[2].Label != i18n.T("fold.remove") {
		t.Fatalf("%+v", m.Items)
	}
	m.Items[2].Action()
	m = menu()
	if len(m.Items) != 2 {
		t.Fatalf("%+v", m.Items)
	}
	m.Items[0].Action()
	p.frames()
	if b.Path != home {
		t.Fatalf("at %q", b.Path)
	}
}

// TestSavedFoldersPro: on phones they need Pro, the trial of sync doesn't
// count, and what was saved before is kept but not shown.
func TestSavedFoldersPro(t *testing.T) {
	p := newPasteEnv(t)
	u, b := p.u, p.s.Remote
	st := ProState{TrialDays: 30}
	u.plat.ProState = func() ProState { return st }
	u.data.Bookmarks = nil
	u.data.ToggleBookmark(p.s.Host.ID, b.Path, "x")
	offered := func() bool {
		m, ok := u.modal.(*Menu)
		u.modal = nil
		return ok && m.Title == i18n.T("pro.title")
	}
	u.savedFolders(b)
	if !offered() {
		t.Error("the menu is free")
	}
	it := u.saveFolderItem(b, b.Path)
	if it.Action(); !offered() || it.Label != i18n.T("fold.save") || len(u.data.Bookmarks) != 1 {
		t.Error("saving is free, or what was saved is lost")
	}
	u.data.Settings.SwitchFolds = map[string]bool{store.FoldFolders: false}
	u.openSwitcher(swAll)
	sw := p.switcher()
	u.modal = nil
	places := func() (n int) {
		for _, r := range sw.savedRows(u) {
			if r.item() && r.sec == secPlaces {
				n++
			}
		}
		return n
	}
	if places() != 0 {
		t.Error("found by the search")
	}
	st.Bought = true
	if places() != 1 {
		t.Error("not found with Pro")
	}
	if u.savedFolders(b); offered() {
		t.Error("offered to one who has it")
	}
}
