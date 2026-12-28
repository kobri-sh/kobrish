package ui

import (
	"path"

	"github.com/kobri-sh/kobrish/pkg/i18n"
)

// Saved folders (store.Bookmark) are a server's folders one click away: the
// bookmark beside the path lists them and saves the open one. On phones they
// are part of Pro; without it those that sync brought are kept, not shown.

// folderSaved reports whether dir is among the saved folders of b's server.
func (u *UI) folderSaved(b *Browser, dir string) bool {
	return u.proFeatures() && u.data.IsBookmarked(b.sess.Host.ID, dir)
}

// savedFolders opens the menu of b's server, or offers Pro.
func (u *UI) savedFolders(b *Browser) {
	if !u.proFeatures() {
		u.proMenu()
		return
	}
	id := b.sess.Host.ID
	m := &Menu{Title: i18n.T("fold.title"), Subtitle: i18n.Keep(b.sess.Host.Title())}
	for _, f := range u.data.Bookmarks {
		if f.HostID == id {
			m.Items = append(m.Items, MenuItem{Icon: icFolder, Label: i18n.Keep(pathEnd(f.Path)), Selected: f.Path == b.Path,
				Action: func() { b.open(f.Path) }})
		}
	}
	if b.Path != "" {
		m.Items = append(m.Items, u.saveFolderItem(b, b.Path))
	}
	u.openModal(m)
}

// pathEnd is what of a long path fits in a menu: its end tells folders apart.
func pathEnd(p string) string {
	if r := []rune(p); len(r) > 34 {
		return "…" + string(r[len(r)-33:])
	}
	return p
}

// saveFolderItem saves dir, or takes it out again.
func (u *UI) saveFolderItem(b *Browser, dir string) MenuItem {
	it := MenuItem{Icon: icBookmarkBorder, Label: i18n.T("fold.save")}
	if u.folderSaved(b, dir) {
		it.Icon, it.Label = icBookmark, i18n.T("fold.remove")
	}
	it.Action = func() {
		if !u.proFeatures() {
			u.proMenu()
			return
		}
		name := path.Base(dir)
		if u.data.ToggleBookmark(b.sess.Host.ID, dir, name) {
			u.toastMsg(i18n.F("fold.added", i18n.Keep(name)))
		}
		u.save()
	}
	return it
}
