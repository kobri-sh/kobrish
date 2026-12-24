package ui

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"gioui.org/io/key"

	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

// openEditor opens a server file in the built-in editor and changes it.
func openEditor(t *testing.T) (*shotEnv, func()) {
	t.Helper()
	e, s, w, h := desktopEnv(t)
	u := e.u
	var file sftpx.Entry
	for _, x := range s.Remote.view {
		if !x.IsDir && x.Size < 1000 {
			file = x
		}
	}
	u.editorScr.open(u, s.Remote, file)
	if !pump(t, u, 5*time.Second, func() bool { return !u.editorScr.loading }) {
		t.Fatal("file not loaded")
	}
	u.editorScr.ed.SetText("changed")
	if !u.editorScr.dirty() {
		t.Fatal("not dirty")
	}
	frame := func() { e.frame(w, h); e.frame(w, h) }
	frame()
	return e, frame
}

// TestUnsavedEditorAsks: every way out of the editor asks before dropping
// unsaved text, and "discard" then leaves.
func TestUnsavedEditorAsks(t *testing.T) {
	for name, c := range map[string]struct {
		leave func(*shotEnv)
		to    Page
	}{
		"escape":   {func(e *shotEnv) { e.router.Queue(key.Event{Name: key.NameEscape, State: key.Press}) }, PageFiles},
		"side bar": {func(e *shotEnv) { e.u.navigateRoot(PageSettings) }, PageSettings},
		"new host": {func(e *shotEnv) { e.u.startNewHost() }, PageHostEdit},
	} {
		t.Run(name, func(t *testing.T) {
			e, frame := openEditor(t)
			u := e.u
			c.leave(e)
			frame()
			d, ok := u.modal.(*Dialog)
			if !ok || u.page != PageEditor {
				t.Fatalf("left without asking: page %v, modal %T", u.page, u.modal)
			}
			d.press(u, 0) // Cancel
			if u.page != PageEditor || !u.editorScr.dirty() {
				t.Fatal("Cancel lost the text")
			}
			c.leave(e)
			frame()
			u.modal.(*Dialog).press(u, 1)
			if u.page != c.to || u.modal != nil {
				t.Fatalf("after discarding: page %v, modal %T", u.page, u.modal)
			}
		})
	}
}

// TestUnsavedServerAsks: the same goes for the server form, but not once it is
// saved or when nothing was changed.
func TestUnsavedServerAsks(t *testing.T) {
	e, _, w, h := desktopEnv(t)
	u := e.u
	frame := func() { e.frame(w, h); e.frame(w, h) }
	u.navigateRoot(PageHome)
	host, _ := u.data.Host("h1")
	u.editHost(host)
	frame()
	if u.goBack(); u.page != PageHome || u.modal != nil {
		t.Fatalf("nothing changed: page %v, modal %T", u.page, u.modal)
	}
	u.editHost(host)
	u.hostEdit.name.Editor.SetText("other")
	frame()
	u.goBack()
	d, ok := u.modal.(*Dialog)
	if !ok || u.page != PageHostEdit {
		t.Fatalf("left without asking: page %v, modal %T", u.page, u.modal)
	}
	d.press(u, 0)
	if u.page != PageHostEdit || u.hostEdit.name.Text() != "other" {
		t.Fatal("Cancel lost the text")
	}
	u.goBack()
	u.modal.(*Dialog).press(u, 1)
	if now, _ := u.data.Host("h1"); u.page != PageHome || u.modal != nil || now.Name != host.Name {
		t.Fatalf("after discarding: page %v, modal %T, name %q", u.page, u.modal, now.Name)
	}
	u.editHost(host)
	u.hostEdit.critical.Value = true
	frame()
	u.hostEdit.save.Click()
	frame()
	if now, _ := u.data.Host("h1"); u.page != PageHome || u.modal != nil || !now.Critical {
		t.Fatalf("after saving: page %v, modal %T", u.page, u.modal)
	}
}

// TestDeleteHostLeavesItsForm: the form of a deleted server closes.
func TestDeleteHostLeavesItsForm(t *testing.T) {
	e, _, w, h := desktopEnv(t)
	u := e.u
	u.navigateRoot(PageHome)
	host, _ := u.data.Host("h1")
	u.editHost(host)
	e.frame(w, h)
	u.hostEdit.del.Click()
	e.frame(w, h)
	u.modal.(*Dialog).press(u, 1)
	if _, ok := u.data.Host("h1"); ok || u.page != PageHome {
		t.Fatalf("deleted %v, page %v", !ok, u.page)
	}
}

// TestTopSearch: the search box finds servers from the home page and others,
// files on the file pages, and is empty again on the next page.
func TestTopSearch(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u := e.u
	frame := func() { e.frame(w, h); e.frame(w, h) }
	typeIn := func(text string) {
		frame()
		e.router.Source().Execute(key.FocusCmd{Tag: &u.shell.search.Editor})
		frame()
		e.router.Queue(key.EditEvent{Text: text})
		frame()
	}
	all := len(s.Remote.view)
	typeIn("zzz")
	if len(s.Remote.view) != 0 {
		t.Errorf("%d files match zzz", len(s.Remote.view))
	}
	u.navigateRoot(PageSettings)
	frame()
	if u.shell.search.Text() != "" || len(s.Remote.view) != all {
		t.Error("the search goes on after leaving the page")
	}
	host, _ := u.data.Host("h1")
	typeIn(host.Title())
	if u.page != PageHome || u.home.tab != 1 {
		t.Fatalf("no server search: page %v tab %d", u.page, u.home.tab)
	}
	if got := u.home.servers(u); len(got) == 0 || len(got) == len(u.data.Hosts) || got[0].ID != "h1" {
		t.Errorf("servers found: %d of %d", len(got), len(u.data.Hosts))
	}
	e.router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	frame()
	if u.shell.search.Text() != "" || u.page != PageHome {
		t.Error("Esc doesn't clear the search")
	}
}

// TestPickerCancelIsNoError: both file pickers report a cancelled choice
// with an error that the app takes for what it is.
func TestPickerCancelIsNoError(t *testing.T) {
	for _, dir := range []string{"../../internal/explorer", "../../../kobrish-mobile/internal/explorer"} {
		b, err := os.ReadFile(filepath.Join(dir, "explorer.go"))
		if err != nil {
			t.Logf("skipped: %v", err) // the mobile repository may not be there
			continue
		}
		m := regexp.MustCompile(`ErrUserDecline\s*=\s*errors\.New\("(.*)"\)`).FindSubmatch(b)
		if m == nil || !isCancel(errors.New(string(m[1]))) {
			t.Errorf("%s: cancelling shows an error: %s", dir, m)
		}
	}
}
