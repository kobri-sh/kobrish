package ui

import (
	"image"
	"image/color"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/kobri-sh/kobrish/pkg/assets"
	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/term"
)

// Palette holds every color the UI uses. Light mirrors the soft, airy look of
// Mi File Manager: pale grey canvas, white rounded cards, a teal accent and
// pastel category tiles.
type Palette struct {
	Bg, Surface, SurfaceAlt, Card, Border, Divider color.NRGBA
	Text, TextSec, TextMuted                       color.NRGBA
	Primary, PrimaryHi, PrimarySoft, OnPrimary     color.NRGBA
	Selection, Scrim                               color.NRGBA
	// Hover and Press tint what is under the mouse. Gio blends in linear
	// light, where white over a dark color counts for much more.
	Hover, Press                               color.NRGBA
	Danger, DangerSoft, Warning, Success, Info color.NRGBA
	RingTrack, RingA, RingB                    color.NRGBA
	Folder                                     color.NRGBA

	// Quick tiles: background, border, disc.
	TileTerm, TileKeys, TileTunnel, TileXfer [3]color.NRGBA

	// Terminal chrome (header, tabs, key row) is always dark.
	TermChrome, TermChromeHi, TermChromeBorder, TermChromeText, TermChromeMuted color.NRGBA
}

func rgb(c uint32) color.NRGBA {
	return color.NRGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 0xff}
}

func argb(c uint32) color.NRGBA {
	return color.NRGBA{A: uint8(c >> 24), R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c)}
}

// defaultTermColors are gnome-terminal's, with the GNOME palette; the cursor
// and the selection swap text and background. Settings.TermPalette changes
// them colour by colour (termpalette.go).
var defaultTermColors = term.Colors{
	Bg: rgb(0x171421), Fg: rgb(0xD0CFCC), Cursor: rgb(0xD0CFCC), Selection: rgb(0xD0CFCC), SelectionFg: rgb(0x171421),
	ANSI: [16]color.NRGBA{
		rgb(0x171421), rgb(0xC01C28), rgb(0x26A269), rgb(0xA2734C),
		rgb(0x12488B), rgb(0xA347BA), rgb(0x2AA1B3), rgb(0xD0CFCC),
		rgb(0x5E5C64), rgb(0xF66151), rgb(0x33D17A), rgb(0xE9AD0C),
		rgb(0x2A7BDE), rgb(0xC061CB), rgb(0x33C7DE), rgb(0xFFFFFF),
	},
}

// LightPalette is the default theme.
var LightPalette = Palette{
	Bg: rgb(0xF4F6F7), Surface: rgb(0xFFFFFF), SurfaceAlt: rgb(0xEDF1F2), Card: rgb(0xFFFFFF),
	Border: rgb(0xE1E6E8), Divider: rgb(0xEBEFF0),
	Text: rgb(0x1B2225), TextSec: rgb(0x5E6A70), TextMuted: rgb(0x96A1A6),
	Primary: rgb(0x14998B), PrimaryHi: rgb(0x0F8579), PrimarySoft: rgb(0xDDF1EE), OnPrimary: rgb(0xFFFFFF),
	Selection: rgb(0xE3F3F0), Hover: argb(0x0A000000), Press: argb(0x181B2225), Scrim: argb(0x66000000),
	Danger: rgb(0xE5484D), DangerSoft: rgb(0xFDE8E8), Warning: rgb(0xF2A01E), Success: rgb(0x34A853), Info: rgb(0x3A8DD6),
	RingTrack: rgb(0xE3E8EA), RingA: rgb(0x14A08F), RingB: rgb(0x4285F4),
	Folder:     rgb(0xF7C548),
	TileTerm:   [3]color.NRGBA{rgb(0xE4F4F1), rgb(0xA6DCD3), rgb(0x2E9C8C)},
	TileKeys:   [3]color.NRGBA{rgb(0xFFF6DB), rgb(0xF3DC8E), rgb(0xF2B826)},
	TileTunnel: [3]color.NRGBA{rgb(0xE5F0FA), rgb(0xAACBEA), rgb(0x3A8DD6)},
	TileXfer:   [3]color.NRGBA{rgb(0xFFEDE6), rgb(0xF4BBA6), rgb(0xF2744A)},
	TermChrome: rgb(0x18232B), TermChromeHi: rgb(0x22313B), TermChromeBorder: rgb(0x2C3B46),
	TermChromeText: rgb(0xE3E9EE), TermChromeMuted: rgb(0x8796A2),
}

// DarkPalette keeps the same hues on a deep slate background.
var DarkPalette = Palette{
	Bg: rgb(0x0F1416), Surface: rgb(0x172023), SurfaceAlt: rgb(0x1E282C), Card: rgb(0x182124),
	Border: rgb(0x29353A), Divider: rgb(0x223034),
	Text: rgb(0xE5EBED), TextSec: rgb(0x9DABB1), TextMuted: rgb(0x6C7B82),
	Primary: rgb(0x2DB8A6), PrimaryHi: rgb(0x46CDBB), PrimarySoft: rgb(0x173A36), OnPrimary: rgb(0x06201C),
	Selection: rgb(0x16332F), Hover: argb(0x03FFFFFF), Press: argb(0x08FFFFFF), Scrim: argb(0x99000000),
	Danger: rgb(0xF0686D), DangerSoft: rgb(0x3A1D20), Warning: rgb(0xF5B342), Success: rgb(0x4CC38A), Info: rgb(0x5FA8F2),
	RingTrack: rgb(0x2A363B), RingA: rgb(0x2DB8A6), RingB: rgb(0x5B9BF5),
	Folder:     rgb(0xE9B940),
	TileTerm:   [3]color.NRGBA{rgb(0x16302C), rgb(0x245048), rgb(0x2DB8A6)},
	TileKeys:   [3]color.NRGBA{rgb(0x33301C), rgb(0x5A4F25), rgb(0xE9B135)},
	TileTunnel: [3]color.NRGBA{rgb(0x182A3A), rgb(0x284A66), rgb(0x4C97DF)},
	TileXfer:   [3]color.NRGBA{rgb(0x3A2620), rgb(0x66402F), rgb(0xF2804F)},
	TermChrome: rgb(0x141D24), TermChromeHi: rgb(0x1F2C36), TermChromeBorder: rgb(0x2A3944),
	TermChromeText: rgb(0xE3E9EE), TermChromeMuted: rgb(0x8796A2),
}

// Theme bundles colors, fonts and direction.
type Theme struct {
	*material.Theme
	P    Palette
	Dark bool
	RTL  bool
	Face font.Typeface
	Mono font.Typeface
	// Touch is set on phones and tablets.
	Touch bool
	// NoBars hides the scroll bars (Prefs.HideBars).
	NoBars bool

	// editMenu opens the Cut/Copy/Paste menu of a text field (editmenu.go).
	editMenu func(ed *widget.Editor, masked bool)

	tip tipState // the icon button whose tooltip is due (widgets.go)
}

// NewTheme builds the theme with the embedded font collection.
func NewTheme(collection []font.FontFace) *Theme {
	mt := material.NewTheme()
	mt.Shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(collection))
	t := &Theme{Theme: mt, Mono: assets.Mono}
	t.Apply(false)
	return t
}

// Apply sets dark mode and reads direction from the active language.
func (t *Theme) Apply(dark bool) {
	t.Dark = dark
	t.RTL = i18n.RTL()
	if dark {
		t.P = DarkPalette
	} else {
		t.P = LightPalette
	}
	t.Face = assets.SansLatin
	if t.RTL {
		t.Face = assets.SansArabic
	}
	t.Theme.Face = t.Face
	t.Theme.Palette = material.Palette{Bg: t.P.Surface, Fg: t.P.Text, ContrastBg: t.P.Primary, ContrastFg: t.P.OnPrimary}
	t.Theme.TextSize = 14
	t.Theme.FingerSize = 44
}

// --- text -------------------------------------------------------------------

// Label returns a styled label in the UI face.
func (t *Theme) Label(size unit.Sp, txt string, c color.NRGBA, bold bool) material.LabelStyle {
	l := material.Label(t.Theme, size, txt)
	l.Color = c
	l.Font.Typeface = t.Face
	if bold {
		l.Font.Weight = font.Bold
	}
	l.MaxLines = 1
	l.Truncator = "…"
	return l
}

// Text lays out a single-line label.
// Min.Y is cleared so a label inside a tall Row stays vertically centered
// instead of filling the row and drawing at its top.
func (t *Theme) Text(gtx layout.Context, size unit.Sp, txt string, c color.NRGBA, bold bool) layout.Dimensions {
	gtx.Constraints.Min.Y = 0
	return t.Label(size, txt, c, bold).Layout(gtx)
}

// Fits reports whether txt fits on one line.
func (t *Theme) Fits(gtx layout.Context, size unit.Sp, txt string) bool {
	w := gtx.Constraints.Max.X
	gtx.Constraints = layout.Constraints{Max: image.Pt(1<<16, 1<<16)}
	m := op.Record(gtx.Ops)
	d := t.Text(gtx, size, txt, t.P.Text, false)
	m.Stop()
	return d.Size.X <= w
}

// Name lays out a file or host name on one line. A name without Arabic letters is shaped left to
// right even in the Arabic UI, so it reads in its own order and is cut at its end ("long-na…"),
// while it still sits at the start (right) edge of its space there.
func (t *Theme) Name(gtx layout.Context, size unit.Sp, txt string, c color.NRGBA, bold bool) layout.Dimensions {
	if !t.RTL || hasArabic(txt) {
		return t.Text(gtx, size, txt, c, bold)
	}
	gtx.Constraints.Min.Y = 0
	gtx.Locale = ltrLocale
	l := t.Label(size, txt, c, bold)
	l.Alignment = text.End
	return l.Layout(gtx)
}

// Wrap lays out a multi-line label.
func (t *Theme) Wrap(gtx layout.Context, size unit.Sp, txt string, c color.NRGBA) layout.Dimensions {
	l := t.Label(size, txt, c, false)
	l.MaxLines = 0
	l.Truncator = ""
	gtx.Constraints.Min.Y = 0
	return l.Layout(gtx)
}

// Fill makes the next widget span the available width (so Start alignment
// honors RTL inside it).
func Fill(gtx layout.Context, w layout.Widget) layout.Dimensions {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return w(gtx)
}

// --- direction-aware layout ---------------------------------------------------

// Row lays children out horizontally in reading order: reversed for RTL.
func (t *Theme) Row(gtx layout.Context, align layout.Alignment, children ...layout.FlexChild) layout.Dimensions {
	return t.RowSpacing(gtx, align, layout.SpaceEnd, children...)
}

// RowSpacing is Row with explicit spacing.
func (t *Theme) RowSpacing(gtx layout.Context, align layout.Alignment, sp layout.Spacing, children ...layout.FlexChild) layout.Dimensions {
	if t.RTL {
		for i, j := 0, len(children)-1; i < j; i, j = i+1, j-1 {
			children[i], children[j] = children[j], children[i]
		}
		switch sp {
		case layout.SpaceEnd:
			sp = layout.SpaceStart
		case layout.SpaceStart:
			sp = layout.SpaceEnd
		}
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: align, Spacing: sp}.Layout(gtx, children...)
}

// fields lays inputs out side by side from the reading start edge, as wide as weights say.
// Unlike in a Row, Tab goes through them in reading order in Arabic too: focus follows the
// order of drawing, which a reversed Row turns around.
func (t *Theme) fields(gtx layout.Context, weights []float32, fields ...*Field) layout.Dimensions {
	gap := gtx.Dp(10)
	room := gtx.Constraints.Max.X - gap*(len(fields)-1)
	var sum float32
	for _, w := range weights {
		sum += w
	}
	size := image.Pt(gtx.Constraints.Max.X, 0)
	x := 0
	for i, f := range fields {
		gtx := gtx
		w := int(float32(room) * weights[i] / sum)
		if i == len(fields)-1 {
			w = size.X - x
		}
		gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y)}
		at := x
		if t.RTL {
			at = size.X - x - w
		}
		o := op.Offset(image.Pt(at, 0)).Push(gtx.Ops)
		size.Y = max(size.Y, f.Layout(gtx, t).Size.Y)
		o.Pop()
		x += w + gap
	}
	return layout.Dimensions{Size: size}
}

// Col lays children out vertically, aligned to the reading start edge.
func (t *Theme) Col(gtx layout.Context, children ...layout.FlexChild) layout.Dimensions {
	a := layout.Start
	if t.RTL {
		a = layout.End
	}
	return layout.Flex{Axis: layout.Vertical, Alignment: a}.Layout(gtx, children...)
}

// Start/End return the compass direction of the reading start/end edge.
func (t *Theme) Start() layout.Direction {
	if t.RTL {
		return layout.E
	}
	return layout.W
}

func (t *Theme) End() layout.Direction {
	if t.RTL {
		return layout.W
	}
	return layout.E
}

// Corner returns the bottom-end corner (for FABs).
func (t *Theme) Corner() layout.Direction {
	if t.RTL {
		return layout.SW
	}
	return layout.SE
}

// TopEnd returns the top-end corner.
func (t *Theme) TopEnd() layout.Direction {
	if t.RTL {
		return layout.NW
	}
	return layout.NE
}

// Inset builds an inset from logical start/end edges.
func (t *Theme) Inset(top, end, bottom, start unit.Dp) layout.Inset {
	if t.RTL {
		start, end = end, start
	}
	return layout.Inset{Top: top, Right: end, Bottom: bottom, Left: start}
}

// Mirror draws w flipped horizontally when RTL (for directional icons).
func (t *Theme) Mirror(gtx layout.Context, w layout.Widget) layout.Dimensions {
	if !t.RTL {
		return w(gtx)
	}
	m := op.Record(gtx.Ops)
	dims := w(gtx)
	call := m.Stop()
	defer op.Affine(f32.AffineId().Scale(f32.Pt(float32(dims.Size.X)/2, 0), f32.Pt(-1, 1))).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	return dims
}

// List lays out a vertical list with its scroll bar at the end edge (the left
// one in RTL). On phones and tablets that is a thin mark over the margin: a bar
// with a place of its own would push the page off centre, and a finger is too
// wide for it.
func (t *Theme) List(gtx layout.Context, l *widget.List, n int, el layout.ListElement) layout.Dimensions {
	l.Axis = layout.Vertical
	if t.NoBars {
		return l.List.Layout(gtx, n, el)
	}
	bar := t.scrollBarW(gtx)
	if !t.RTL && !t.Touch {
		return material.List(t.Theme, l).Layout(gtx, n, el)
	}
	lgtx, x := gtx, 0
	if !t.Touch { // what material.List does, with the bar on the left
		lgtx.Constraints.Max.X = max(0, gtx.Constraints.Max.X-bar)
		lgtx.Constraints.Min.X = min(gtx.Constraints.Min.X, lgtx.Constraints.Max.X)
		x = bar
	}
	off := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
	d := l.List.Layout(lgtx, n, el)
	off.Pop()
	d.Size.X += x
	p, h := l.Position, d.Size.Y
	if n == 0 || h == 0 || p.Length <= h+gtx.Dp(1) {
		return d
	}
	total := float32(p.Length)
	at := min(max((float32(p.First)*total/float32(n)+float32(p.Offset))/(total-float32(h)), 0), 1)
	if !p.BeforeEnd {
		at = 1
	}
	if t.Touch {
		size := max(float32(h)*float32(h)/total, float32(gtx.Dp(32)))
		y := int(at * (float32(h) - size))
		w, gap := gtx.Dp(3), gtx.Dp(2)
		x := gtx.Constraints.Max.X - w - gap
		if t.RTL {
			x = gap
		}
		fillRRect(gtx, image.Rect(x, y, x+w, y+int(size)), w/2, withAlpha(t.P.TextMuted, 0x90))
		return d
	}
	size := float32(h) / total
	start := at * (1 - size)
	gtx.Constraints = layout.Exact(image.Pt(bar, h))
	material.Scrollbar(t.Theme, &l.Scrollbar).Layout(gtx, layout.Vertical, start, start+size)
	if delta := l.ScrollDistance(); delta != 0 {
		l.ScrollBy(delta * float32(n))
	}
	return d
}

// scrollBarW is the width (px) List keeps free for its bar.
func (t *Theme) scrollBarW(gtx layout.Context) int {
	if t.Touch || t.NoBars {
		return 0
	}
	return gtx.Dp(material.Scrollbar(t.Theme, nil).Width())
}

// HList lays out a horizontal list that starts at the reading edge. In RTL
// the whole list is mirrored and each item is mirrored back, so scrolling and
// hit-testing keep working.
func (t *Theme) HList(gtx layout.Context, l *widget.List, n int, el layout.ListElement) layout.Dimensions {
	l.Axis = layout.Horizontal
	if !t.RTL {
		return l.Layout(gtx, n, el)
	}
	w := gtx.Constraints.Max.X
	m := op.Record(gtx.Ops)
	dims := l.Layout(gtx, n, func(gtx layout.Context, i int) layout.Dimensions {
		return t.Mirror(gtx, func(gtx layout.Context) layout.Dimensions {
			return el(gtx, i)
		})
	})
	call := m.Stop()
	defer op.Affine(f32.AffineId().Scale(f32.Pt(float32(w)/2, 0), f32.Pt(-1, 1))).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	dims.Size.X = w
	return dims
}

// --- small helpers -----------------------------------------------------------

func withAlpha(c color.NRGBA, a uint8) color.NRGBA { c.A = a; return c }

func mix(a, b color.NRGBA, t float32) color.NRGBA {
	l := func(x, y uint8) uint8 { return uint8(float32(x)*(1-t) + float32(y)*t) }
	return color.NRGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), l(a.A, b.A)}
}

func pt(x, y int) image.Point { return image.Point{X: x, Y: y} }
