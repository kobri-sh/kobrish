package ui

import (
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// together chooses how many servers work at the same time.
func together(sc *severalScreen, u *UI, n string) {
	u.setConcurrent(sc.send, true)
	sc.number.Editor.SetText(n)
}

type homeEnv struct {
	*shotEnv
	cats []string
}

// showAll unfolds every category on all pages.
func showAll(u *UI) {
	ids := []string{""}
	for _, c := range u.data.Categories {
		ids = append(ids, c.ID)
	}
	u.data.Fold(false, ids...)
	st := &u.data.Settings
	for _, f := range []*map[string]bool{&st.UploadFolds, &st.CommandFolds, &st.GatewayFolds} {
		*f = u.data.FoldIn(*f, false, ids...)
	}
}

// homeDragEnv has General with g1 g2, A with a1 a2 a3 and B, C with one each.
func homeDragEnv(t *testing.T) homeEnv {
	s, _, _, _ := criticalEnv(t, false)
	e := homeEnv{shotEnv: s}
	u := e.u
	u.data.Hosts = nil
	for _, n := range []string{"A", "B", "C"} {
		e.cats = append(e.cats, u.data.AddCategory(n).ID)
	}
	for _, n := range []string{"g1", "g2", "a1", "a2", "a3", "b1", "c1"} {
		h := store.Host{ID: n, Name: n, Addr: "192.0.2.1", User: "x", Port: 22}
		if i := strings.IndexByte("abc", n[0]); i >= 0 {
			h.Category = e.cats[i]
		}
		u.data.PutHost(h)
	}
	u.data.Fold(false, append(e.cats, "")...)
	u.navigateRoot(PageHome)
	e.frame(1280, 800)
	e.frame(1280, 800)
	return e
}

func (e homeEnv) order() string {
	groups, _ := e.u.home.groups(e.u)
	var out []string
	for _, g := range groups {
		s := g.Name + ":"
		for _, h := range g.hosts {
			s += h.Name
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func (e homeEnv) send(k pointer.Kind, y float32) {
	ev := pointer.Event{Kind: k, Source: pointer.Mouse, Position: f32.Pt(500, y)}
	if k != pointer.Release {
		ev.Buttons = pointer.ButtonPrimary
	}
	e.router.Queue(ev)
	e.frame(1280, 800)
}

// row is where a category (by ID) or server is in the window; bar is the list's own place.
func (e homeEnv) row(t *testing.T, id string) (mid float32) {
	t.Helper()
	d := &e.u.home.drag
	for _, r := range d.keys {
		if s, ok := d.tops[d.first+r.at]; ok && (r.cat == id || r.host == id) {
			return e.listTop(t) + float32(s.top+s.h/2)
		}
	}
	t.Fatalf("%s isn't there", id)
	return 0
}

func (e homeEnv) listTop(t *testing.T) float32 {
	e.send(pointer.Press, 700)
	y := e.u.home.drag.start
	e.router.Queue(pointer.Event{Kind: pointer.Cancel})
	e.frame(1280, 800)
	return 700 - y
}

func (e homeEnv) drag(from, to float32) {
	e.send(pointer.Press, from)
	for i := float32(1); i <= 6; i++ {
		e.send(pointer.Move, from+(to-from)*i/6)
	}
	e.frame(1280, 800)
	e.frame(1280, 800)
	e.send(pointer.Release, to)
	e.frame(1280, 800)
	e.frame(1280, 800)
}

// TestHomeDrag: categories and servers are put in order with the mouse.
func TestHomeDrag(t *testing.T) {
	e := homeDragEnv(t)
	u := e.u
	check := func(what, want string) {
		t.Helper()
		if got := e.order(); got != want || u.page != PageHome || len(u.sessions) != 1 || u.home.drag.moving != (dragKey{}) {
			t.Fatalf("%s: %s, want %s, page %v", what, got, want, u.page)
		}
	}
	check("at first", ":g1g2 A:a1a2a3 B:b1 C:c1")
	drag := func(from, to string, by float32) { e.drag(e.row(t, from), e.row(t, to)+by) }

	// Servers, within their category only.
	drag("a1", "a3", 20)
	check("a server down", ":g1g2 A:a2a3a1 B:b1 C:c1")
	drag("a1", "g1", 0)
	check("a server up and beyond", ":g1g2 A:a1a2a3 B:b1 C:c1")
	drag("g2", "g1", -5)
	check("in General", ":g2g1 A:a1a2a3 B:b1 C:c1")
	drag("a2", "a1", -20)
	check("another", ":g2g1 A:a2a1a3 B:b1 C:c1")

	// Pinned ones stay above the others; a new one comes last.
	u.setFavorite("a3", true)
	e.frame(1280, 800)
	check("pinned", ":g2g1 A:a3a2a1 B:b1 C:c1")
	drag("a1", "a3", -30)
	check("not above a pinned one", ":g2g1 A:a3a1a2 B:b1 C:c1")
	u.data.PutHost(store.Host{ID: "a0", Name: "a0", Addr: "192.0.2.1", User: "x", Port: 22, Category: e.cats[0]})
	check("a new one", ":g2g1 A:a3a1a2a0 B:b1 C:c1")
	u.setCategory("a1", e.cats[1])
	e.frame(1280, 800)
	check("moved to a category", ":g2g1 A:a3a2a0 B:a1b1 C:c1")

	// Categories, whose servers are out of the way meanwhile.
	from := e.row(t, e.cats[0])
	e.send(pointer.Press, from)
	e.send(pointer.Move, from+10)
	e.frame(1280, 800)
	e.frame(1280, 800)
	if !u.folded(e.cats[1]) || u.data.Folded(e.cats[1]) || len(u.home.drag.keys) != 3 {
		t.Fatalf("while dragging: %d rows", len(u.home.drag.keys))
	}
	e.send(pointer.Move, 790)
	for range 3 {
		e.frame(1280, 800)
	}
	e.send(pointer.Release, 790)
	e.frame(1280, 800)
	check("a category to the end", ":g2g1 B:a1b1 C:c1 A:a3a2a0")
	if u.folded(e.cats[1]) {
		t.Fatal("still folded")
	}
	e.drag(e.row(t, e.cats[2]), 60)
	check("a category to the top, below General", ":g2g1 C:c1 B:a1b1 A:a3a2a0")

	// No drag: a click folds, and it stays so.
	y := e.row(t, e.cats[2])
	e.drag(y, y+3)
	if !u.data.Folded(e.cats[2]) {
		t.Fatal("a click does nothing")
	}
	y = e.row(t, e.cats[2])
	e.drag(y, y+60)
	check("a folded one down", ":g2g1 B:a1b1 C:c1 A:a3a2a0")
	if !u.data.Folded(e.cats[2]) || u.data.Folded(e.cats[1]) {
		t.Fatal("dragging changed what is folded")
	}

	// Saved with everything else.
	d := *u.data
	if h, _ := d.Host("a2"); h.Order == 0 {
		t.Fatal("no place kept")
	}
}

// TestPickerFolds: what is folded on Upload or Commands stays so, each for itself.
func TestPickerFolds(t *testing.T) {
	e := homeDragEnv(t)
	u, sc := e.u, &e.u.runScr
	open := func(p *hostPicker) (n int) {
		for _, g := range p.groups {
			if !p.folded(u, g.ID) {
				n++
			}
		}
		return
	}
	u.navigateRoot(PageRunMany)
	e.frame(1280, 800)
	if open(sc.pick) != 0 || sc.pick.groups[0].ID != "" {
		t.Fatal("not folded at first")
	}
	sc.pick.foldAll.Click()
	e.frame(1280, 800)
	sc.pick.fold(u, true, e.cats[1])
	sc.pick.cats[""].fold.Click()
	e.frame(1280, 800)
	u.navigateRoot(PageHome)
	e.frame(1280, 800)
	u.navigateRoot(PageRunMany)
	e.frame(1280, 800)
	if open(sc.pick) != 2 || !sc.pick.folded(u, "") || !sc.pick.folded(u, e.cats[1]) || u.folded(e.cats[1]) {
		t.Fatal("forgotten, or folded at home too")
	}
	// Still so with many servers.
	for i := range 20 {
		u.data.PutHost(store.Host{Name: "n" + itoa(i), Addr: "192.0.2.9", User: "x", Port: 22})
	}
	sc.pick.fold(u, false, e.cats[1])
	e.frame(1280, 800)
	if open(sc.pick) != 3 {
		t.Fatal(open(sc.pick))
	}
	sc.pick.sel["a1"], sc.pick.dirty = true, true
	sc.pick.foldAll.Click()
	e.frame(1280, 800)
	if open(sc.pick) != 0 {
		t.Fatal("hide all")
	}
	sc.pick.foldAll.Click()
	e.frame(1280, 800)
	if open(sc.pick) != 4 || len(sc.pick.picked) != 1 {
		t.Fatal("show all")
	}
	if u.data.Settings.UploadFolds != nil {
		t.Fatal("uploads follow")
	}
}
