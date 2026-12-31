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

			// Enter saves, and it leaves once that is done.
			e, frame = openEditor(t)
			u = e.u
			es := &u.editorScr
			c.leave(e)
			frame()
			e.router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
			frame()
			if !pump(t, u, 5*time.Second, func() bool { frame(); return u.page == c.to && u.modal == nil }) {
				t.Fatalf("after saving: page %v, modal %T", u.page, u.modal)
			}
			if b, err := os.ReadFile(es.e.Path); string(b) != "changed" {
				t.Fatalf("saved %q, %v", b, err)
			}

			// Changed by someone else: No stays, and a later save doesn't leave.
			e, frame = openEditor(t)
			u = e.u
			es = &u.editorScr
			os.WriteFile(es.e.Path, []byte("theirs"), 0o644)
			c.leave(e)
			frame()
			u.modal.(*Dialog).press(u, 2)
			if !pump(t, u, 5*time.Second, func() bool { frame(); return u.modal != nil }) {
				t.Fatal("replaced without asking")
			}
			u.modal.(*Dialog).press(u, 0)
			es.saveThen(u, nil)
			if !pump(t, u, 5*time.Second, func() bool { frame(); return u.modal != nil }) {
				t.Fatal("replaced without asking")
			}
			u.modal.(*Dialog).press(u, 1)
			if !pump(t, u, 5*time.Second, func() bool { frame(); return !es.dirty() }) || u.page != PageEditor {
				t.Fatalf("page %v", u.page)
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
	u.hostEdit.name.Editor.SetText("other")
	u.hostEdit.addr.Editor.SetText("")
	u.goBack()
	u.modal.(*Dialog).press(u, 2) // not filled in: it stays
	if u.page != PageHostEdit || u.modal != nil || u.hostEdit.addr.Err == "" {
		t.Fatalf("a form without an address: page %v, modal %T", u.page, u.modal)
	}
	u.hostEdit.addr.Editor.SetText(host.Addr)
	u.goBack()
	u.modal.(*Dialog).press(u, 2)
	if now, _ := u.data.Host("h1"); u.page != PageHome || u.modal != nil || now.Name != "other" {
		t.Fatalf("after saving: page %v, modal %T, name %q", u.page, u.modal, now.Name)
	}
	host, _ = u.data.Host("h1")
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

// TestTypingBehindQuestion: what is typed while a question is open goes
// nowhere, and the text or the terminal has the keyboard again after it.
func TestTypingBehindQuestion(t *testing.T) {
	e, frame := openEditor(t)
	u := e.u
	es := &u.editorScr
	e.router.Source().Execute(key.FocusCmd{Tag: &es.ed})
	frame()
	typeIt := func(s string) {
		e.router.Queue(key.EditEvent{Range: key.Range{}, Text: s})
		frame()
	}
	typeIt("a")
	if es.ed.Text() != "achanged" {
		t.Fatalf("before: %q", es.ed.Text())
	}
	u.goBack()
	frame()
	typeIt("b")
	u.modal.(*Dialog).press(u, 0)
	frame()
	frame()
	if es.ed.Text() != "achanged" {
		t.Fatalf("typed behind the question: %q", es.ed.Text())
	}
	typeIt("c")
	if es.ed.Text() != "cachanged" {
		t.Fatalf("after: %q", es.ed.Text())
	}
	u.goBack()
	u.modal.(*Dialog).press(u, 1)
	frame()

	u.active.showShell("")
	if !pump(t, u, 5*time.Second, func() bool { frame(); term := u.frontTerm(); return term != nil && term.Focused() }) {
		t.Fatal("the terminal has no keyboard")
	}
	u.confirm("t", "m", "ok", false, func() {})
	frame()
	frame()
	if u.frontTerm().Focused() {
		t.Fatal("the terminal takes what is typed behind a question")
	}
	u.modal.(*Dialog).press(u, 0)
	frame()
	frame()
	if !u.frontTerm().Focused() {
		t.Fatal("the terminal didn't get the keyboard back")
	}
}

// TestShowShellWhileOpening: asked for while the first shell still opens, the
// terminal has the keyboard once it is there.
func TestShowShellWhileOpening(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	s.startShell("", "", nil)
	s.showShell("")
	if !s.showNext || len(s.Terms) != 0 {
		t.Fatal("already there")
	}
	if !settled(e, w, h, 5*time.Second, func() bool { term := e.u.frontTerm(); return term != nil && term.Focused() }) {
		t.Fatal("the terminal has no keyboard")
	}
	if len(s.Terms) != 1 {
		t.Errorf("%d terminals", len(s.Terms))
	}
}
