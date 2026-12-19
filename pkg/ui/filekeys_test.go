package ui

import (
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

// TestFileKeys: the usual keys work on the file pane in use, from the start
// and after a click.
func TestFileKeys(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u, b := e.u, s.Remote
	frame := func() { e.frame(w, h); e.frame(w, h) }
	press := func(n key.Name, m key.Modifiers) {
		t.Helper()
		e.router.Queue(key.Event{Name: n, Modifiers: m, State: key.Press})
		e.router.Queue(key.Event{Name: n, Modifiers: m, State: key.Release})
		frame()
	}
	only := func(i int) {
		t.Helper()
		if len(b.selected) != 1 || !b.selected[b.view[i].Path] {
			t.Fatalf("selected %v, want only %s", b.selected, b.view[i].Name)
		}
	}
	dir0 := b.Path
	frame()
	press(key.NameDownArrow, 0)
	if !b.selecting() {
		t.Fatal("the files don't have the keyboard when a server opens")
	}
	b.selected, b.cursor = map[string]bool{}, ""
	file := -1
	for i, en := range b.view {
		if !en.IsDir {
			file = i
			break
		}
	}
	// Click with the mouse: the key handler must not cover the rows.
	for y := float32(350); y < 780 && !b.selected[b.view[file].Path]; y += 10 {
		b.selected = map[string]bool{}
		b.enteredAt, b.row(b.view[file].Path).clickedAt = time.Time{}, time.Time{}
		for _, k := range []pointer.Kind{pointer.Press, pointer.Release} {
			btn := pointer.ButtonPrimary
			if k == pointer.Release {
				btn = 0
			}
			e.router.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: btn, Position: f32.Pt(215, y)})
			frame()
		}
		if b.Path != dir0 {
			b.open(dir0)
			pump(t, u, 3*time.Second, func() bool { return !b.loading })
		}
	}
	only(file)
	press(key.NameUpArrow, 0)
	only(file - 1)
	press(key.NameDownArrow, 0)
	only(file)
	press(key.NameEnd, 0)
	only(len(b.view) - 1)
	press("A", key.ModShortcut)
	press("A", key.ModShortcut)
	if !b.allSelected() {
		t.Error("Ctrl+A twice doesn't keep all selected")
	}
	press(key.NameEscape, 0)
	if b.selecting() || u.page != PageFiles {
		t.Error("Esc should only clear the selection")
	}
	press(key.NameEscape, 0)
	if u.page != PageFiles {
		t.Error("Esc without a selection leaves the files")
	}

	press(key.NameHome, 0)
	only(0)
	press(key.NameF2, 0)
	d, ok := u.modal.(*Dialog)
	if !ok || d.Fields[0].Text() != b.view[0].Name {
		t.Fatal("F2 doesn't rename")
	}
	// Cancel with Esc, as a user would: the pane gets the keyboard back.
	press(key.NameEscape, 0)
	if u.modal != nil {
		t.Fatal("Esc doesn't close the rename dialog")
	}
	frame()
	frame()
	press(key.NameDeleteForward, 0)
	if _, ok := u.modal.(*Dialog); !ok {
		t.Fatal("Delete doesn't ask")
	}
	u.closeModal()
	frame()
	dir := b.Path
	press(key.NameReturn, 0)
	if !pump(t, u, 3*time.Second, func() bool { return b.Path != dir && !b.loading }) {
		t.Fatal("Enter doesn't open the folder")
	}
	press(key.NameDeleteBackward, 0)
	if b.Path != dir {
		t.Errorf("Backspace went to %s", b.Path)
	}
}

// TestNewFileShown: a file just made or renamed is selected and scrolled to.
func TestNewFileShown(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u, b := e.u, s.Remote
	for i := range 60 {
		f, err := b.fs.OpenWrite(b.fs.Join(b.Path, "m"+itoa(i)+".txt"), false)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	b.load()
	pump(t, u, 3*time.Second, func() bool { return !b.loading })
	e.frame(w, h)
	check := func(name string) {
		t.Helper()
		p := b.fs.Join(b.Path, name)
		if !pump(t, u, 3*time.Second, func() bool { return b.selected[p] }) {
			t.Fatalf("%s isn't selected", name)
		}
		e.frame(w, h)
		for i, en := range b.view {
			if pos := b.list.Position; en.Path == p && (i < pos.First || i >= pos.First+pos.Count) {
				t.Errorf("%s is out of sight: row %d, shown %d to %d", name, i, pos.First, pos.First+pos.Count)
			}
		}
	}
	b.newFile("zz.txt")
	check("zz.txt")
	b.rename(b.view[len(b.view)-1], "aa.txt")
	check("aa.txt")
	b.mkdir("zfolder")
	check("zfolder")
}
