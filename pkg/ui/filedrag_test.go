package ui

import (
	"os"
	"path/filepath"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

// TestDragBetweenPanes copies by dragging, and only into the other pane.
func TestDragBetweenPanes(t *testing.T) {
	p := newPasteEnv(t)
	u, r := p.u, p.s.Remote
	dir := t.TempDir()
	u.local.open(dir)
	u.setPanes(bothPanes, r, u.local)
	u.shell.dockOpen = false
	u.data.Settings.StatsOpen = true // the files start lower, where the search below begins
	p.wait("folder", func() bool { return u.local.Path == dir && !u.local.loading })
	p.frames()

	// Where a file's row is: move down the left pane until one is under the pointer. No presses:
	// two on a folder would open it.
	mouse := func(k pointer.Kind, at f32.Point) {
		b := pointer.ButtonPrimary
		if k == pointer.Release {
			b = 0
		}
		p.router.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Position: at, Buttons: b})
		p.frames()
	}
	var from f32.Point
	var name string
	for y := float32(p.h) * 0.4; y < float32(p.h)*0.9 && name == ""; y += 12 {
		at := f32.Pt(float32(p.w)*0.2, y)
		mouse(pointer.Move, at)
		for _, e := range r.view {
			if w := r.rows[e.Path]; w != nil && w.click.Hovered() && !e.IsDir {
				name, from = e.Name, at
			}
		}
	}
	if name == "" {
		t.Fatal("no file row found")
	}
	mouse(pointer.Press, from)
	to := f32.Pt(float32(p.w)*0.7, from.Y)
	exists := func() bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }

	mouse(pointer.Move, from.Add(f32.Pt(40, 0)))
	if !u.drag.on || len(u.drag.es) != 1 || u.drag.es[0].Name != name {
		t.Fatalf("no drag: %+v", u.drag)
	}
	mouse(pointer.Release, from.Add(f32.Pt(40, 0)))
	if u.drag.on || len(u.queue.Jobs()) != 0 {
		t.Fatal("a drop in the same pane did something")
	}
	mouse(pointer.Press, from)
	mouse(pointer.Move, to)
	p.press(key.NameEscape, 0)
	mouse(pointer.Release, to)
	if len(u.queue.Jobs()) != 0 || exists() {
		t.Fatal("Esc doesn't cancel the drag")
	}
	mouse(pointer.Press, from)
	mouse(pointer.Move, to)
	if !u.drag.on {
		t.Fatal("no drag")
	}
	mouse(pointer.Release, to)
	p.wait("the copy", func() bool { return exists() })
	p.idle(u.local)
	if u.clip != nil {
		t.Error("the drag changed what was copied")
	}
	if out := os.Getenv("FEATURE_SHOTS"); out != "" {
		p.out = out
		mouse(pointer.Press, from)
		mouse(pointer.Move, to)
		p.shoot("drag", 1280, 820)
	}
}
