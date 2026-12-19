package ui

import (
	"io"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
)

// TestFieldMenu: the right button and a resting finger open the menu of a
// text field, also inside a dialog, and its actions work on that field.
func TestFieldMenu(t *testing.T) {
	e, _, w, h := desktopEnv(t)
	u := e.u
	u.prompt("Title", "Label", "hello", "OK", true, func(string) {})
	frame := func() { e.frame(w, h) }
	frame()
	frame()
	f := u.modal.(*Dialog).Fields[0]
	at := f32.Pt(float32(w/2), float32(h/2)) // the only field, in the middle
	click := func(p f32.Point, b pointer.Buttons, src pointer.Source, hold time.Duration) {
		e.router.Queue(pointer.Event{Kind: pointer.Press, Source: src, Buttons: b, Position: p})
		frame()
		for end := time.Now().Add(hold); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			frame()
		}
		e.router.Queue(pointer.Event{Kind: pointer.Release, Source: src, Position: p})
		frame()
		frame()
	}
	choose := func(i int) {
		t.Helper()
		if u.over == nil {
			t.Fatal("no menu")
		}
		u.over.items[i].click.Click()
		frame()
		frame()
		frame()
	}

	click(at, pointer.ButtonSecondary, pointer.Mouse, 0)
	if u.over == nil {
		// Find the field: its place depends on the dialog's layout.
		for y := h / 4; y < h*3/4 && u.over == nil; y += 8 {
			at.Y = float32(y)
			click(at, pointer.ButtonSecondary, pointer.Mouse, 0)
		}
	}
	choose(4) // Select all
	if f.Editor.SelectedText() != "hello" {
		t.Fatalf("selected %q", f.Editor.SelectedText())
	}
	click(at, pointer.ButtonSecondary, pointer.Mouse, 0)
	if it := u.over.items[1]; it.Disabled {
		t.Error("Copy is off with a selection")
	}
	choose(0) // Cut
	if f.Editor.Text() != "" {
		t.Errorf("after Cut: %q", f.Editor.Text())
	}
	if _, c, ok := e.router.WriteClipboard(); !ok || string(c) != "hello" {
		t.Errorf("clipboard: %q %v", c, ok)
	}

	click(at, 0, pointer.Touch, 200*time.Millisecond)
	if u.over != nil {
		t.Error("a short touch opened the menu")
	}
	click(at, 0, pointer.Touch, 600*time.Millisecond)
	choose(2) // Paste
	if !e.router.ClipboardRequested() {
		t.Fatal("Paste doesn't ask for the clipboard")
	}
	e.router.Queue(transfer.DataEvent{Type: "application/text", Open: func() io.ReadCloser { return io.NopCloser(strings.NewReader("pasted")) }})
	frame()
	if f.Editor.Text() != "pasted" {
		t.Errorf("after Paste: %q", f.Editor.Text())
	}

	// A click elsewhere closes only the menu.
	click(at, pointer.ButtonSecondary, pointer.Mouse, 0)
	click(f32.Pt(3, 3), pointer.ButtonPrimary, pointer.Mouse, 0)
	if u.over != nil || u.modal == nil {
		t.Errorf("menu %v, dialog %v", u.over != nil, u.modal != nil)
	}
}

// TestFieldPadding: a tap anywhere in a field's box goes to its text, except
// on the eye button of a password. A corrected field loses its error.
func TestFieldPadding(t *testing.T) {
	e, _, w, h := desktopEnv(t)
	u := e.u
	a, pw := newField("A", true), newField("B", true)
	pw.Secret = true
	d := &Dialog{Title: "T", Fields: []*Field{a, pw}, Buttons: []DialogBtn{{Label: "OK"}}}
	u.openModal(d)
	e.frame(w, h)
	e.frame(w, h)
	focused := func(f *Field) bool { return e.router.Source().Focused(&f.Editor) }
	tap := func(p f32.Point) {
		for _, k := range []pointer.Kind{pointer.Press, pointer.Release} {
			e.router.Queue(pointer.Event{Kind: k, Source: pointer.Touch, Position: p})
			e.frame(w, h)
		}
		e.frame(w, h)
	}
	// The dialog is 420 wide and centered, its fields 22 from its edges.
	left, right := float32(w/2-210+22+4), float32(w/2+210-22-4)
	if !focused(a) {
		t.Fatal("first field isn't focused")
	}
	y := float32(0)
	for p := float32(h / 4); p < float32(h*3/4) && y == 0; p += 6 {
		if tap(f32.Pt(left, p)); focused(pw) {
			y = p
		}
	}
	if y == 0 {
		t.Fatal("the password's left padding doesn't focus it")
	}
	tap(f32.Pt(left, y-70))
	if !focused(a) {
		t.Fatal("the first field's padding doesn't focus it")
	}
	tap(f32.Pt(right-20, y+20))
	if focused(pw) {
		t.Error("the eye button moved the focus")
	}
	if !pw.visible {
		t.Error("the eye button didn't show the password")
	}

	if tap(f32.Pt(5, 5)); u.modal == nil {
		t.Error("a tap beside a form closed it")
	}

	a.Err = "bad"
	e.frame(w, h)
	e.frame(w, h)
	if a.Err == "" {
		t.Error("the error vanished by itself")
	}
	a.Editor.SetText("better")
	e.frame(w, h)
	if a.Err != "" {
		t.Error("the error stays after a correction")
	}
}
