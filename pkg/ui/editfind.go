package ui

import (
	"image"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/kobri-sh/kobrish/pkg/i18n"
)

// editText is what is known of the text in the built-in editor. Files go up to
// 2 MB, so it is worked out again only when the text has changed.
type editText struct {
	ver   uint64
	have  bool
	s     string
	lines []int // where each line starts, in runes
}

// text is the editor's text.
func (es *editorScreen) text() string {
	t := &es.cur
	if v := es.ed.Version(); !t.have || v != t.ver {
		t.have, t.ver, t.s = true, v, es.ed.Text()
		t.lines = append(t.lines[:0], 0)
		n := 0
		for _, r := range t.s {
			if n++; r == '\n' {
				t.lines = append(t.lines, n)
			}
		}
		es.find.stale = true
	}
	return t.s
}

// editFind is the search in the editor.
type editFind struct {
	on, focus        bool
	field            *Field
	prev, next, stop widget.Clickable
	btn              widget.Clickable
	stale            bool
	q                string
	hits             []int // in runes
	at               int   // the hit selected last, -1 if none
	from             int   // where typing a word searches from
}

func (es *editorScreen) openFind() {
	f := &es.find
	if f.field == nil {
		f.field = newField("", true)
	}
	a, b := es.ed.Selection()
	f.from = min(a, b)
	if s := es.ed.SelectedText(); s != "" && len(s) <= 200 && !strings.Contains(s, "\n") {
		f.field.Editor.SetText(s)
	}
	f.field.Editor.SetCaret(f.field.Editor.Len(), 0)
	f.on, f.focus, f.stale, f.at = true, true, true, -1
	es.seek(0)
}

// closeFind closes the search and gives the keyboard back to the text.
func (es *editorScreen) closeFind() bool {
	if !es.find.on {
		return false
	}
	es.find.on, es.focus = false, true
	return true
}

// search finds the word again if it or the text has changed.
func (es *editorScreen) search() {
	f := &es.find
	text, q := es.text(), f.field.Editor.Text()
	if !f.stale && q == f.q {
		return
	}
	f.stale, f.q, f.hits, f.at = false, q, findAll(text, q), -1
}

// findAll is where q is in text, in runes. Upper and lower case are the same.
func findAll(text, q string) []int {
	if q == "" {
		return nil
	}
	lower := func(s string) string { return strings.Map(unicode.ToLower, s) } // rune for rune
	text, q = lower(text), lower(q)
	var hits []int
	runes := 0
	for {
		i := strings.Index(text, q)
		if i < 0 {
			return hits
		}
		runes += utf8.RuneCountInString(text[:i])
		hits = append(hits, runes)
		runes += utf8.RuneCountInString(q)
		text = text[i+len(q):]
	}
}

// seek selects the next (1) or previous (-1) hit, or the first one from where
// the search began (0). After the last comes the first.
func (es *editorScreen) seek(dir int) {
	f := &es.find
	es.search()
	n := len(f.hits)
	if n == 0 {
		return
	}
	a, b := es.ed.Selection()
	from := min(a, b)
	switch dir {
	case 0:
		from = f.from
	case 1:
		if a != b {
			from++
		}
	}
	i, _ := slices.BinarySearch(f.hits, from)
	if dir < 0 {
		i--
	}
	f.at = (i + n) % n
	es.ed.SetCaret(f.hits[f.at]+utf8.RuneCountInString(f.q), f.hits[f.at])
}

// findKeys handles the search's keys and buttons. Call it before drawing.
func (es *editorScreen) findKeys(gtx C) {
	f := &es.find
	if f.btn.Clicked(gtx) && !es.closeFind() {
		es.openFind()
	}
	for {
		ev, ok := gtx.Event(key.Filter{Name: "F", Required: key.ModShortcut}, key.Filter{Name: key.NameF3, Optional: key.ModShift})
		if !ok {
			break
		}
		e, ok := ev.(key.Event)
		switch {
		case !ok || e.State != key.Press:
		case e.Name == "F" || !f.on:
			es.openFind()
		case e.Modifiers.Contain(key.ModShift):
			es.seek(-1)
		default:
			es.seek(1)
		}
	}
	if !f.on {
		return
	}
	for { // the field itself only submits without Shift
		ev, ok := gtx.Event(key.Filter{Focus: &f.field.Editor, Name: key.NameReturn, Required: key.ModShift},
			key.Filter{Focus: &f.field.Editor, Name: key.NameEnter, Required: key.ModShift})
		if !ok {
			break
		}
		if isPress(ev) {
			es.seek(-1)
		}
	}
	for {
		ev, ok := f.field.Editor.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.SubmitEvent:
			es.seek(1)
		case widget.ChangeEvent:
			es.seek(0)
		}
	}
	if f.prev.Clicked(gtx) {
		es.seek(-1)
	}
	if f.next.Clicked(gtx) {
		es.seek(1)
	}
	if f.stop.Clicked(gtx) {
		es.closeFind()
	}
}

// layoutFind is the search bar above the text.
func (es *editorScreen) layoutFind(gtx C, th *Theme) D {
	f := &es.find
	es.search()
	if f.focus {
		f.focus = false
		gtx.Execute(key.FocusCmd{Tag: &f.field.Editor})
	}
	f.field.Hint, f.field.Err = i18n.T("edit.find"), ""
	count := ""
	switch n := len(f.hits); {
	case f.q == "":
	case n == 0:
		count, f.field.Err = i18n.T("edit.find.none"), " "
	case f.at < 0:
		count = strconv.Itoa(n)
	default:
		count = i18n.F("edit.find.of", f.at+1, n)
	}
	return th.Inset(6, 8, 6, 14).Layout(gtx, func(gtx C) D {
		return th.Row(gtx, layout.Middle,
			flexed(1, func(gtx C) D {
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(420))
				return f.field.boxPad(gtx, th, 8)
			}),
			rigid(func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Dp(64)
				return th.Inset(0, 4, 0, 10).Layout(gtx, func(gtx C) D { return th.Text(gtx, 13, count, th.P.TextSec, false) })
			}),
			rigid(func(gtx C) D {
				return tipButton(gtx, th, &f.prev, icCollapse{}, 20, 36, th.P.TextSec, i18n.T("tip.prev"))
			}),
			rigid(func(gtx C) D { return tipButton(gtx, th, &f.next, icExpand, 20, 36, th.P.TextSec, i18n.T("tip.next")) }),
			rigid(func(gtx C) D {
				return tipButton(gtx, th, &f.stop, icClose, 18, 36, th.P.TextSec, i18n.T("action.close"))
			}),
		)
	})
}

// layoutBar is the scroll bar, in the margin at the right of the text. It stays
// there in Arabic: files start at the left in every language.
func (es *editorScreen) layoutBar(gtx C, th *Theme) {
	off, view, full := es.ed.ScrollView()
	if th.NoBars || view <= 0 || full <= view {
		return
	}
	size := gtx.Constraints.Max
	from, to := float32(off)/float32(full), float32(off+view)/float32(full)
	if th.Touch {
		h := max(gtx.Dp(32), int((to-from)*float32(view)))
		y := int(float32(off) / float32(full-view) * float32(view-h))
		x, w := size.X+gtx.Dp(8), gtx.Dp(3)
		fillRRect(gtx, image.Rect(x, y, x+w, y+h), w/2, withAlpha(th.P.TextMuted, 0x90))
		return
	}
	bar := material.Scrollbar(th.Theme, &es.scroll)
	defer op.Offset(image.Pt(size.X+gtx.Dp(2), 0)).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(bar.Width()), size.Y))
	bar.Layout(gtx, layout.Vertical, from, to)
	if d := es.scroll.ScrollDistance(); d != 0 {
		es.ed.ScrollBy(int(math.Round(float64(d) * float64(full))))
		gtx.Execute(op.InvalidateCmd{})
	}
}

// layoutText is the text with the numbers of its lines at the left, which is
// where text files start in every language.
func (es *editorScreen) layoutText(gtx C, th *Theme) D {
	es.text()
	size := gtx.Constraints.Max
	number := func(n int) material.LabelStyle {
		l := material.Label(th.Theme, unit.Sp(12), strconv.Itoa(n))
		l.Font, l.Color, l.MaxLines = font.Font{Typeface: th.Mono}, th.P.TextMuted, 1
		return l
	}
	// As wide as the last number, and room for two digits in a short file.
	mgtx := gtx
	mgtx.Constraints.Min = image.Point{}
	m := op.Record(gtx.Ops)
	wide := number(max(10, len(es.cur.lines))).Layout(mgtx).Size.X
	m.Stop()
	gutter := wide + gtx.Dp(14)

	e := material.Editor(th.Theme, &es.ed, "")
	e.Font.Typeface = th.Mono
	e.TextSize = 14
	e.Color = th.P.Text
	e.SelectionColor = withAlpha(th.P.Primary, 0x50)
	es.ed.PaintSelectionWhenUnfocused = es.find.on
	at := op.Offset(image.Pt(gutter, 0)).Push(gtx.Ops)
	egtx := gtx
	egtx.Constraints = layout.Exact(image.Pt(max(0, size.X-gutter), size.Y))
	es.menu.Layout(egtx, th, &es.ed, false, e.Layout)
	at.Pop()
	es.layoutBar(gtx, th)

	defer clip.Rect{Max: image.Pt(gutter, size.Y)}.Push(gtx.Ops).Pop()
	caret, _ := es.ed.Selection()
	here, found := slices.BinarySearch(es.cur.lines, caret)
	if !found {
		here--
	}
	es.ed.VisibleRows(func(start, baseline int) {
		i, ok := slices.BinarySearch(es.cur.lines, start)
		if !ok {
			return // a long line goes on here
		}
		l := number(i + 1)
		if i == here {
			l.Color = th.P.Text
		}
		m := op.Record(gtx.Ops)
		d := l.Layout(mgtx)
		c := m.Stop()
		defer op.Offset(image.Pt(wide-d.Size.X, baseline-(d.Size.Y-d.Baseline))).Push(gtx.Ops).Pop()
		c.Add(gtx.Ops)
	})
	return D{Size: size}
}
