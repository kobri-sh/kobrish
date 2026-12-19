package ui

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strconv"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
	"github.com/kobri-sh/kobrish/pkg/term"
)

// The places in Settings.TermPalette.
const (
	palBg = iota
	palFg
	palCursor
	palSel
	palSelFg
	palANSI // 16 of them
	palLen  = palANSI + 16
)

// palKeys name the places, for i18n.T.
var palKeys = [palANSI]string{"termcol.bg", "termcol.fg", "termcol.cursor", "termcol.sel", "termcol.selfg"}

func palName(i int) string {
	if i < palANSI {
		return i18n.T(palKeys[i])
	}
	return i18n.T("termcol.ansi." + strconv.Itoa(i-palANSI))
}

func palSlot(c *term.Colors, i int) *color.NRGBA {
	switch i {
	case palBg:
		return &c.Bg
	case palFg:
		return &c.Fg
	case palCursor:
		return &c.Cursor
	case palSel:
		return &c.Selection
	case palSelFg:
		return &c.SelectionFg
	}
	return &c.ANSI[i-palANSI]
}

// termPalette is the default colours with those of p in their place.
func termPalette(p []string) term.Colors {
	c := defaultTermColors
	for i, h := range p {
		if i >= palLen {
			break
		}
		if v, ok := parseHex(h); ok {
			*palSlot(&c, i) = v
		}
	}
	return c
}

// termPalCache keeps the colours of the last palette, as every terminal asks
// for them in every frame.
type termPalCache struct {
	src []string
	c   term.Colors
	ok  bool
}

func (u *UI) termColors() term.Colors {
	if u.data == nil {
		return defaultTermColors
	}
	p := u.data.Settings.TermPalette
	if !u.termPal.ok || !slices.Equal(p, u.termPal.src) {
		u.termPal = termPalCache{src: slices.Clone(p), c: termPalette(p), ok: true}
	}
	return u.termPal.c
}

// setTermColor sets place i, leaving it empty when it is the default, and the
// whole palette nil when nothing differs.
func setTermColor(st *store.Settings, i int, c color.NRGBA) {
	p := slices.Clone(st.TermPalette)
	for len(p) < palLen {
		p = append(p, "")
	}
	p[i] = hexColor(c)
	if c == *palSlot(&defaultTermColors, i) {
		p[i] = ""
	}
	for len(p) > 0 && p[len(p)-1] == "" {
		p = p[:len(p)-1]
	}
	if len(p) == 0 {
		p = nil
	}
	st.TermPalette = p
}

// parseHex reads #RGB, #RRGGBB or #RRGGBBAA, with or without the #.
func parseHex(s string) (color.NRGBA, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 && len(s) != 8 {
		return color.NRGBA{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return color.NRGBA{}, false
	}
	if len(s) == 6 {
		v = v<<8 | 0xFF
	}
	return color.NRGBA{R: uint8(v >> 24), G: uint8(v >> 16), B: uint8(v >> 8), A: uint8(v)}, true
}

// hexColor writes #RRGGBB, with AA added when the colour isn't opaque.
func hexColor(c color.NRGBA) string {
	const digits = "0123456789ABCDEF"
	b := []byte{'#'}
	for _, x := range []uint8{c.R, c.G, c.B} {
		b = append(b, digits[x>>4], digits[x&15])
	}
	if c.A != 0xFF {
		b = append(b, digits[c.A>>4], digits[c.A&15])
	}
	return string(b)
}

// --- HSV -----------------------------------------------------------------------

// hsv is a colour as hue (0..360), saturation and value (0..1).
type hsv struct{ h, s, v float64 }

func toHSV(c color.NRGBA) hsv {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	mx, mn := max(r, g, b), min(r, g, b)
	d := mx - mn
	var h float64
	switch {
	case d == 0:
	case mx == r:
		h = 60 * math.Mod((g-b)/d, 6)
	case mx == g:
		h = 60 * ((b-r)/d + 2)
	default:
		h = 60 * ((r-g)/d + 4)
	}
	if h < 0 {
		h += 360
	}
	s := 0.0
	if mx > 0 {
		s = d / mx
	}
	return hsv{h, s, mx}
}

func (x hsv) rgb(a uint8) color.NRGBA {
	c := x.v * x.s
	hp := math.Mod(x.h, 360) / 60
	m := x.v - c
	y := c * (1 - math.Abs(math.Mod(hp, 2)-1))
	var r, g, b float64
	switch int(hp) {
	case 0:
		r, g, b = c, y, 0
	case 1:
		r, g, b = y, c, 0
	case 2:
		r, g, b = 0, c, y
	case 3:
		r, g, b = 0, y, c
	case 4:
		r, g, b = y, 0, c
	default:
		r, g, b = c, 0, y
	}
	to := func(f float64) uint8 { return uint8(math.Round((f + m) * 255)) }
	return color.NRGBA{R: to(r), G: to(g), B: to(b), A: a}
}

// --- the picker ------------------------------------------------------------------

// colorPicker is a saturation/value square over a hue strip. The images are
// drawn in sRGB here: Gio's gradients blend in linear light, which would not
// match the numbers.
type colorPicker struct {
	hsv      hsv
	alpha    uint8
	sq, hue  bool // pointer tags
	sqImg    paint.ImageOp
	sqHue    float64
	hueImg   paint.ImageOp
	hasHue   bool
	hasSqImg bool
}

func (p *colorPicker) set(c color.NRGBA) {
	x := toHSV(c)
	if x.s == 0 || x.v == 0 {
		x.h = p.hsv.h // grey has no hue: keep the strip where it was
	}
	p.hsv, p.alpha = x, c.A
}

func (p *colorPicker) color() color.NRGBA { return p.hsv.rgb(p.alpha) }

// drag follows the pointer in the area of tag, size big; f gets 0..1 x and y.
// It reports whether the colour changed.
func drag(gtx C, tag *bool, size image.Point, f func(x, y float64)) bool {
	changed := false
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press | pointer.Drag | pointer.Release})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok || e.Kind == pointer.Release {
			continue
		}
		if e.Kind == pointer.Press {
			gtx.Execute(pointer.GrabCmd{Tag: tag, ID: e.PointerID}) // not the dialog's scrolling
		}
		cl := func(v float32, n int) float64 { return math.Min(math.Max(float64(v)/float64(max(n, 1)), 0), 1) }
		f(cl(e.Position.X, size.X), cl(e.Position.Y, size.Y))
		changed = true
	}
	return changed
}

// Layout draws the picker and reports whether the colour changed.
func (p *colorPicker) Layout(gtx C, th *Theme) (D, bool) {
	gtx.Locale = ltrLocale // a colour square isn't mirrored
	w := gtx.Constraints.Max.X
	sqSize := image.Pt(w, gtx.Dp(170))
	hueSize := image.Pt(w, gtx.Dp(26))
	gap := gtx.Dp(12)
	changed := drag(gtx, &p.sq, sqSize, func(x, y float64) { p.hsv.s, p.hsv.v = x, 1-y })
	changed = drag(gtx, &p.hue, hueSize, func(x, _ float64) { p.hsv.h = x * 359.9 }) || changed
	if changed && p.alpha == 0 {
		p.alpha = 0xFF // a transparent colour wouldn't show what was picked
	}

	if !p.hasSqImg || p.sqHue != p.hsv.h {
		const n = 64
		img := image.NewNRGBA(image.Rect(0, 0, n, n))
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				img.SetNRGBA(x, y, hsv{p.hsv.h, float64(x) / (n - 1), 1 - float64(y)/(n-1)}.rgb(0xFF))
			}
		}
		p.sqImg, p.sqHue, p.hasSqImg = paint.NewImageOp(img), p.hsv.h, true
		p.sqImg.Filter = paint.FilterLinear
	}
	if !p.hasHue {
		img := image.NewNRGBA(image.Rect(0, 0, 360, 1))
		for x := 0; x < 360; x++ {
			img.SetNRGBA(x, 0, hsv{float64(x), 1, 1}.rgb(0xFF))
		}
		p.hueImg, p.hasHue = paint.NewImageOp(img), true
		p.hueImg.Filter = paint.FilterLinear
	}
	drawImg := func(im paint.ImageOp, at image.Point, size image.Point, radius int, tag *bool) {
		defer op.Offset(at).Push(gtx.Ops).Pop()
		defer clip.UniformRRect(image.Rectangle{Max: size}, radius).Push(gtx.Ops).Pop()
		event.Op(gtx.Ops, tag)
		pointer.CursorCrosshair.Add(gtx.Ops)
		src := im.Size()
		sc := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(float32(size.X)/float32(src.X), float32(size.Y)/float32(src.Y)))).Push(gtx.Ops)
		im.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		sc.Pop()
	}
	ring := func(c image.Point) {
		r := gtx.Dp(8)
		box := image.Rectangle{Min: c.Sub(image.Pt(r, r)), Max: c.Add(image.Pt(r, r))}
		strokeRRect(gtx, box, r, float32(gtx.Dp(3)), color.NRGBA{A: 0x90})
		strokeRRect(gtx, box.Inset(gtx.Dp(1)), r, float32(gtx.Dp(2)), color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	}
	drawImg(p.sqImg, image.Point{}, sqSize, gtx.Dp(10), &p.sq)
	ring(image.Pt(int(p.hsv.s*float64(sqSize.X)), int((1-p.hsv.v)*float64(sqSize.Y))))
	hueAt := image.Pt(0, sqSize.Y+gap)
	drawImg(p.hueImg, hueAt, hueSize, hueSize.Y/2, &p.hue)
	ring(hueAt.Add(image.Pt(int(p.hsv.h/360*float64(hueSize.X)), hueSize.Y/2)))
	return D{Size: image.Pt(w, hueAt.Y+hueSize.Y+gap)}, changed
}

// colorDialog asks for a colour: the picker, a hex field, and the colour
// before and after. Default puts back def.
func (u *UI) colorDialog(title string, cur, def color.NRGBA, onPick func(color.NRGBA)) {
	p := &colorPicker{}
	p.set(cur)
	f := newField(i18n.T("termcol.hex"), true)
	f.LTR, f.Mono = true, true
	f.Editor.MaxLen = 9
	f.Editor.SetText(hexColor(cur))
	shown := f.Text() // what the field says, to see the user's own typing
	show := func() {
		shown = hexColor(p.color())
		f.Editor.SetText(shown)
		f.Err = ""
	}
	// On a phone the picker is dragged: don't bring up the keyboard for the
	// hex field until it's tapped.
	d := &Dialog{Title: title, Fields: []*Field{f}, focused: u.th.Touch}
	d.Body = func(gtx C) D {
		th := u.th
		if t := f.Text(); t != shown {
			shown = t
			if c, ok := parseHex(t); ok {
				p.set(c)
				f.Err = ""
			}
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			rigid(func(gtx C) D {
				dims, changed := p.Layout(gtx, th)
				if changed {
					show()
				}
				return dims
			}),
			rigid(func(gtx C) D { return colorBeforeAfter(gtx, th, cur, p.color()) }),
		)
	}
	d.Buttons = []DialogBtn{
		{Label: i18n.T("termcol.default"), Kind: btnText, Action: func(*Dialog) bool {
			p.set(def)
			show()
			return false
		}},
		{Label: i18n.T("action.cancel"), Kind: btnText},
		{Label: i18n.T("action.done"), Kind: btnFilled, Action: func(*Dialog) bool {
			c, ok := parseHex(f.Text())
			if !ok {
				f.Err = i18n.T("termcol.badhex")
				return false
			}
			onPick(c)
			return true
		}},
	}
	u.openModal(d)
}

// colorBeforeAfter shows the old colour beside the new one.
func colorBeforeAfter(gtx C, th *Theme, before, after color.NRGBA) D {
	h := gtx.Dp(34)
	w := gtx.Constraints.Max.X
	r := gtx.Dp(8)
	half := w / 2
	checker(gtx, image.Rect(0, 0, w, h))
	fillRRect(gtx, image.Rect(0, 0, w, h), r, before)
	{
		defer clip.Rect{Min: image.Pt(half, 0), Max: image.Pt(w, h)}.Push(gtx.Ops).Pop()
		fillRRect(gtx, image.Rect(0, 0, w, h), r, after)
	}
	strokeRRect(gtx, image.Rect(0, 0, w, h), r, float32(gtx.Dp(1)), th.P.Border)
	return D{Size: image.Pt(w, h+gtx.Dp(14))}
}

// checker draws a light chequer under r, so a see-through colour shows as one.
func checker(gtx C, r image.Rectangle) {
	defer clip.UniformRRect(r, gtx.Dp(8)).Push(gtx.Ops).Pop()
	paint.FillShape(gtx.Ops, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}, clip.Rect(r).Op())
	s := gtx.Dp(6)
	for y := r.Min.Y; y < r.Max.Y; y += s {
		for x := r.Min.X + ((y-r.Min.Y)/s%2)*s; x < r.Max.X; x += 2 * s {
			paint.FillShape(gtx.Ops, color.NRGBA{R: 0xCC, G: 0xCC, B: 0xCC, A: 0xFF}, clip.Rect(image.Rect(x, y, min(x+s, r.Max.X), min(y+s, r.Max.Y))).Op())
		}
	}
}

// swatch is a colour sample of size, with a border so dark and light ones show
// on any background.
func swatch(gtx C, th *Theme, c color.NRGBA, size unit.Dp) D {
	s := gtx.Dp(size)
	r := image.Rect(0, 0, s, s)
	if c.A != 0xFF {
		checker(gtx, r)
	}
	fillRRect(gtx, r, gtx.Dp(8), c)
	strokeRRect(gtx, r, gtx.Dp(8), float32(gtx.Dp(1)), th.P.Border)
	return D{Size: r.Max}
}
