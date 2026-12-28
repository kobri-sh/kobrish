package ui

import (
	"errors"
	"image"
	"image/color"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"rsc.io/qr"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// The sync code as a QR code: shown beside the typed one, and read by phones
// with the camera inside the app (Platform.ScanQR). It must not go through
// another app, which would then have the key.

// ScanText is what the camera page says.
type ScanText struct{ Hint, Cancel string }

// How reading a QR code ends without one.
var (
	ErrScanCanceled = errors.New("canceled")
	ErrScanDenied   = errors.New("the camera is not allowed")
)

// qrImage is a QR code ready to be drawn.
type qrImage struct {
	img  paint.ImageOp
	size int // modules on a side, without the margin
}

const qrMargin = 4 // modules, of the standard

// newQR makes the QR code of text; nil if it is too long.
func newQR(text string) *qrImage {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil
	}
	n := c.Size + 2*qrMargin
	m := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			v := color.RGBA{255, 255, 255, 255}
			if c.Black(x-qrMargin, y-qrMargin) {
				v = color.RGBA{0, 0, 0, 255}
			}
			m.SetRGBA(x, y, v)
		}
	}
	q := &qrImage{img: paint.NewImageOp(m), size: n}
	q.img.Filter = paint.FilterNearest
	return q
}

// Layout draws it centred, up to size, black on white in both themes: many
// cameras don't read the other way round.
func (q *qrImage) Layout(gtx C, size unit.Dp) D {
	w := gtx.Constraints.Max.X
	px := max(1, min(gtx.Dp(size), w)/q.size) // whole pixels, for sharp edges
	side := px * q.size
	at := image.Pt((w-side)/2, 0)
	defer op.Offset(at).Push(gtx.Ops).Pop()
	defer clip.UniformRRect(image.Rectangle{Max: image.Pt(side, side)}, gtx.Dp(6)).Push(gtx.Ops).Pop()
	defer op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(float32(px), float32(px)))).Push(gtx.Ops).Pop()
	q.img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	return D{Size: image.Pt(w, side)}
}

// isSyncCode reports whether text is a whole sync code: other QR codes the
// camera sees are passed over.
func isSyncCode(text string) bool {
	_, err := store.ParseSyncCode(text)
	return err == nil
}

// scanButton fills f with the sync code the camera reads.
func (u *UI) scanButton(f *Field) layout.Widget {
	click, busy := new(widget.Clickable), false
	return func(gtx C) D {
		if click.Clicked(gtx) && !busy {
			busy = true
			u.plat.ScanQR(ScanText{Hint: i18n.T("sync.scan.hint"), Cancel: i18n.T("action.cancel")}, isSyncCode, func(text string, err error) {
				u.post(func() {
					busy = false
					switch {
					case err == nil:
						f.Editor.SetText(text)
						f.Err = ""
					case errors.Is(err, ErrScanDenied):
						u.toastErr(i18n.T("sync.scan.denied"))
					case !errors.Is(err, ErrScanCanceled):
						u.toastErr(i18n.T("sync.scan.failed"))
					}
				})
			})
		}
		return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return button(gtx, u.th, click, btnTonal, icQR{}, i18n.T("sync.scan"))
		})
	}
}

// icQR is the corner marks of a QR code.
type icQR struct{}

func (icQR) Layout(gtx C, c color.NRGBA) D {
	sz := gtx.Constraints.Min.X
	if sz == 0 {
		sz = gtx.Dp(24)
	}
	u := float32(sz) / 24
	r := func(x0, y0, x1, y1 float32) {
		fill(gtx, image.Rect(int(x0*u+.5), int(y0*u+.5), int(x1*u+.5), int(y1*u+.5)), c)
	}
	for _, p := range []f32.Point{{X: 3, Y: 3}, {X: 13, Y: 3}, {X: 3, Y: 13}} {
		r(p.X, p.Y, p.X+8, p.Y+2)
		r(p.X, p.Y+6, p.X+8, p.Y+8)
		r(p.X, p.Y, p.X+2, p.Y+8)
		r(p.X+6, p.Y, p.X+8, p.Y+8)
		r(p.X+3, p.Y+3, p.X+5, p.Y+5)
	}
	r(13, 13, 16, 16)
	r(18, 13, 21, 16)
	r(15, 16, 18, 19)
	r(13, 19, 16, 21)
	r(18, 18, 21, 21)
	return D{Size: image.Pt(sz, sz)}
}
