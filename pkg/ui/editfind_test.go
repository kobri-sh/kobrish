package ui

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

func TestFindAll(t *testing.T) {
	for _, c := range []struct {
		text, q string
		want    []int
	}{
		{"Server server\nSERVER", "server", []int{0, 7, 14}},
		{"aaaa", "aa", []int{0, 2}},
		{"مرحبا server مرحبا", "مرحبا", []int{0, 13}},
		{"İx İX", "x", []int{1, 4}}, // İ is longer in lower case, in bytes
		{"abc", "z", nil},
		{"abc", "", nil},
	} {
		if got := findAll(c.text, c.q); !slices.Equal(got, c.want) {
			t.Errorf("%q in %q: %v, want %v", c.q, c.text, got, c.want)
		}
	}
}

// TestEditorFind searches as a person would, with the keyboard only.
func TestEditorFind(t *testing.T) {
	e, frame := openEditor(t)
	es := &e.u.editorScr
	press := func(n key.Name, m key.Modifiers) {
		e.router.Queue(key.Event{Name: n, Modifiers: m, State: key.Press}, key.Event{Name: n, Modifiers: m, State: key.Release})
		frame()
	}
	es.ed.SetText("listen 80;\nserver {\n  # Listen here\n}\nlisten 443;\n")
	es.ed.SetCaret(12, 12)
	frame()
	press("F", key.ModShortcut)
	if !es.find.on || !e.router.Source().Focused(&es.find.field.Editor) {
		t.Fatal("Ctrl+F doesn't open the search")
	}
	e.router.Queue(key.EditEvent{Text: "listen"})
	frame()
	sel := func() int { a, b := es.ed.Selection(); return min(a, b) }
	check := func(what string, at, caret int) {
		t.Helper()
		if es.find.at != at || sel() != caret || !strings.EqualFold(es.ed.SelectedText(), "listen") {
			t.Errorf("%s: hit %d at %d, %q", what, es.find.at, sel(), es.ed.SelectedText())
		}
	}
	check("typed", 1, 24)
	press(key.NameReturn, 0)
	check("Enter", 2, 38)
	press(key.NameReturn, 0)
	check("Enter after the last", 0, 0)
	press(key.NameReturn, key.ModShift)
	check("Shift+Enter", 2, 38)
	press(key.NameF3, 0)
	check("F3", 0, 0)
	press(key.NameEscape, 0)
	if es.find.on || e.u.page != PageEditor || e.u.modal != nil || !e.router.Source().Focused(&es.ed) {
		t.Error("Esc doesn't just close the search")
	}
	if es.ed.SelectedText() != "listen" {
		t.Error("the word found isn't selected any more")
	}
	// A selected word is searched for, and changes are seen.
	es.ed.SetCaret(20, 12)
	es.ed.Insert("server x")
	es.ed.SetCaret(17, 11)
	press("F", key.ModShortcut)
	if es.find.field.Editor.Text() != es.ed.SelectedText() || len(es.find.hits) != 1 {
		t.Errorf("search for %q: %v", es.find.field.Editor.Text(), es.find.hits)
	}
}

// TestLineNumbers: each line has its number once, also a wrapped one.
func TestLineNumbers(t *testing.T) {
	e, frame := openEditor(t)
	es := &e.u.editorScr
	numbers := func() (out []int) {
		frame()
		last := -1 << 30
		es.ed.VisibleRows(func(start, y int) {
			if y <= last {
				t.Errorf("row at %d after %d", y, last)
			}
			last = y
			if i, ok := slices.BinarySearch(es.cur.lines, start); ok {
				out = append(out, i+1)
			}
		})
		return out
	}
	es.ed.SetText("one\n\n" + strings.Repeat("a long line ", 60) + "\nعربي\nlast\n")
	if got := numbers(); !slices.Equal(got, []int{1, 2, 3, 4, 5, 6}) {
		t.Errorf("numbers %v", got)
	}
	rows := 0
	es.ed.VisibleRows(func(int, int) { rows++ })
	if rows < 8 {
		t.Errorf("%d rows: nothing was wrapped", rows)
	}
	es.ed.SetText("")
	if got := numbers(); !slices.Equal(got, []int{1}) {
		t.Errorf("empty file: %v", got)
	}
	// Scrolled: only what is on screen, and ending with the last line.
	es.ed.SetText(strings.Repeat("x\n", 5000))
	es.ed.SetCaret(10000, 10000)
	got := numbers()
	if len(got) == 0 || len(got) > 80 || got[len(got)-1] != 5001 {
		t.Errorf("%d numbers, at the end: %v", len(got), got)
	}
}

// TestLargeFileFrames: a frame of the editor costs next to nothing with a file
// as large as it takes, as long as the text stays the same.
func TestLargeFileFrames(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	e, frame := openEditor(t)
	es := &e.u.editorScr
	text := strings.Repeat("127.0.0.1 - - GET /index.html 200\n", 1<<20/34)
	es.ed.SetText(text)
	start := time.Now()
	frame()
	first := time.Since(start)
	es.openFind()
	es.find.field.Editor.SetText("index")
	frame()
	start = time.Now()
	n := testing.AllocsPerRun(20, frame)
	each := time.Since(start) / 42
	t.Logf("first frame %v, then %v and %.0f allocations; %d hits", first, each, n, len(es.find.hits))
	if limit := 60 * time.Millisecond; each > limit && os.Getenv("CI") == "" {
		t.Errorf("a frame takes %v", each)
	}
}

// TestEditorScrollBar drags the bar to the last line, and Ctrl+End goes there.
func TestEditorScrollBar(t *testing.T) {
	e, frame := openEditor(t)
	es := &e.u.editorScr
	frame()
	if off, view, full := es.ed.ScrollView(); off != 0 || full > view {
		t.Fatalf("short file: %d %d %d", off, view, full)
	}
	es.ed.SetText(strings.Repeat("x\n", 5000))
	es.ed.SetCaret(0, 0)
	frame()
	frame()
	atEnd := func() bool { off, view, full := es.ed.ScrollView(); return off >= full-view-1 }
	if atEnd() {
		t.Fatal("starts at the end")
	}
	w, h := int(1280*e.scale), int(820*e.scale)
	x := float32(w - 7)
	top := float32(h) / 3
	at := func(y float32) f32.Point { return f32.Pt(x, y) }
	e.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: at(top)})
	frame()
	e.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at(top)})
	frame()
	for y := top; y < float32(h); y += 20 {
		e.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at(y)})
		frame()
	}
	e.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at(float32(h) - 1)})
	frame()
	if !atEnd() {
		t.Error("dragged down, but not at the end")
	}
	if c, _ := es.ed.Selection(); c != 0 {
		t.Errorf("the bar moved the caret to %d", c)
	}
	es.ed.SetCaret(0, 0)
	frame()
	frame()
	e.router.Queue(key.Event{Name: key.NameEnd, Modifiers: key.ModShortcut, State: key.Press})
	frame()
	frame()
	if !atEnd() {
		t.Error("Ctrl+End doesn't go to the end")
	}
}
