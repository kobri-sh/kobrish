package window

import (
	"image"
	"testing"

	"gioui.org/app"
	"gioui.org/unit"

	"github.com/kobri-sh/kobrish/pkg/store"
)

func TestPlacement(t *testing.T) {
	dir := t.TempDir()
	m := unit.Metric{PxPerDp: 1.5, PxPerSp: 1.5}
	px := func(w, h int) image.Point { return image.Pt(w*3/2, h*3/2) }

	p := newPlacement(dir)
	if w, h := p.size(); w != usualW || h != usualH {
		t.Fatalf("first size %v×%v", w, h)
	}
	p.config(app.Windowed)
	p.frame(px(1000, 700), m)
	p.save()
	if q := store.LoadPrefs(dir); q.WinW != 0 {
		t.Error("written before there is a vault")
	}
	if _, err := store.Create(dir, "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	p.save()

	// Again: the same size. X11 tells the new size before the new mode.
	p = newPlacement(dir)
	if w, h := p.size(); w != 1000 || h != 700 {
		t.Fatalf("size %v×%v", w, h)
	}
	p.config(app.Windowed)
	if p.maximizeNow() {
		t.Error("maximized without having been")
	}
	p.frame(px(1000, 700), m)
	p.frame(px(1920, 1040), m)
	p.config(app.Maximized)
	p.save()

	p = newPlacement(dir)
	if w, h := p.size(); w != 1000 || h != 700 {
		t.Errorf("maximizing lost the size: %v×%v", w, h)
	}
	p.config(app.Windowed)
	if !p.maximizeNow() || p.maximizeNow() {
		t.Error("not maximized exactly once")
	}
	p.config(app.Maximized)
	p.frame(px(1920, 1040), m)
	p.frame(px(1100, 760), m) // back again, the size first
	p.config(app.Windowed)
	if p.now != image.Pt(1100, 760) {
		t.Errorf("unmaximized to %v", p.now)
	}
	p.frame(px(1200, 760), m)
	p.save()
	if q := store.LoadPrefs(dir); q.WinMax || q.WinW != 1200 || q.WinH != 760 {
		t.Errorf("saved %+v", q)
	}

	// The mode before the size, after a change of the size.
	p = newPlacement(dir)
	p.config(app.Windowed)
	p.frame(px(1200, 760), m)
	p.frame(px(900, 700), m)
	p.config(app.Maximized)
	p.frame(px(1920, 1040), m)
	p.save()
	if q := store.LoadPrefs(dir); !q.WinMax || q.WinW != 900 || q.WinH != 700 {
		t.Errorf("saved %+v", q)
	}

	for _, bad := range [][2]int{{10, 700}, {1000, 90000}, {-5, -5}} {
		q := store.LoadPrefs(dir)
		n := q
		n.WinW, n.WinH = bad[0], bad[1]
		store.SavePrefs(dir, q, n)
		if w, h := newPlacement(dir).size(); w != usualW || h != usualH {
			t.Errorf("%v gives %v×%v", bad, w, h)
		}
	}
}
