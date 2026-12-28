package ui

import (
	"image"
	"image/color"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

// kindStyle returns the document color and inner glyph for a file kind,
// following the colorful file-type icons of the mockups.
func kindStyle(th *Theme, k sftpx.Kind) (color.NRGBA, Icon) {
	switch k {
	case sftpx.KindScript:
		return rgb(0x43A35A), icTerminalRaw
	case sftpx.KindCode:
		return rgb(0x26A69A), icCode
	case sftpx.KindConfig:
		return rgb(0x4A86E8), icSettings
	case sftpx.KindSecret:
		return rgb(0x3D7BE0), icKey
	case sftpx.KindLog:
		return rgb(0x78909C), icViewList
	case sftpx.KindImage:
		return rgb(0xAB47BC), icImage
	case sftpx.KindVideo:
		return rgb(0xEF5350), icMovie
	case sftpx.KindAudio:
		return rgb(0xEC407A), icMusic
	case sftpx.KindArchive:
		return rgb(0xF29D38), icArchive
	case sftpx.KindDoc:
		return rgb(0x607D8B), icDoc
	case sftpx.KindLink:
		return rgb(0x7E8B93), icLink
	}
	return rgb(0x8E9AA3), icDoc
}

// fileIcon draws a folder or a colored document with a folded corner.
// entryIcon is fileIcon with a mark on links.
func entryIcon(gtx C, th *Theme, e sftpx.Entry, size unit.Dp) D {
	if !e.IsLink {
		return fileIcon(gtx, th, e.Kind, size)
	}
	if e.Broken {
		o := paint.PushOpacity(gtx.Ops, 0.4)
		fileIcon(gtx, th, e.Kind, size)
		o.Pop()
	} else {
		fileIcon(gtx, th, e.Kind, size)
	}
	s := gtx.Dp(size)
	d := max(s*46/100, gtx.Dp(13))
	at := image.Pt(0, s-d)
	if th.RTL {
		at.X = s - d
	}
	r := image.Rectangle{Min: at, Max: at.Add(image.Pt(d, d))}
	fillRRect(gtx, r, d/2, th.P.Border)
	fillRRect(gtx, r.Inset(max(1, gtx.Dp(1))), d/2, th.P.Surface)
	pad := d / 6
	var ic Icon = icShortcut
	c := th.P.Text
	if e.Broken {
		ic, c, pad = icError, th.P.Danger, 0
	}
	igtx := gtx
	igtx.Constraints = layout.Exact(image.Pt(d-2*pad, d-2*pad))
	off := opOffset(igtx, at.Add(image.Pt(pad, pad)))
	if e.Broken {
		ic.Layout(igtx, c)
	} else {
		th.Mirror(igtx, func(gtx C) D { return ic.Layout(gtx, c) })
	}
	off.Pop()
	return D{Size: image.Pt(s, s)}
}

func fileIcon(gtx C, th *Theme, k sftpx.Kind, size unit.Dp) D {
	s := gtx.Dp(size)
	if k == sftpx.KindFolder {
		gtx.Constraints = layout.Exact(image.Pt(s, s))
		return layout.Center.Layout(gtx, func(gtx C) D { return drawFolder(gtx, th, s) })
	}
	col, glyph := kindStyle(th, k)
	w := float32(s) * 0.74
	h := float32(s) * 0.92
	x0 := (float32(s) - w) / 2
	y0 := (float32(s) - h) / 2
	fold := w * 0.32
	r := w * 0.12
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(f32.Pt(x0+r, y0))
	p.LineTo(f32.Pt(x0+w-fold, y0))
	p.LineTo(f32.Pt(x0+w, y0+fold))
	p.LineTo(f32.Pt(x0+w, y0+h-r))
	p.QuadTo(f32.Pt(x0+w, y0+h), f32.Pt(x0+w-r, y0+h))
	p.LineTo(f32.Pt(x0+r, y0+h))
	p.QuadTo(f32.Pt(x0, y0+h), f32.Pt(x0, y0+h-r))
	p.LineTo(f32.Pt(x0, y0+r))
	p.QuadTo(f32.Pt(x0, y0), f32.Pt(x0+r, y0))
	p.Close()
	paint.FillShape(gtx.Ops, col, clip.Outline{Path: p.End()}.Op())
	// Folded corner, slightly lighter.
	var c clip.Path
	c.Begin(gtx.Ops)
	c.MoveTo(f32.Pt(x0+w-fold, y0))
	c.LineTo(f32.Pt(x0+w-fold, y0+fold-r*0.4))
	c.QuadTo(f32.Pt(x0+w-fold, y0+fold), f32.Pt(x0+w-fold+r*0.4, y0+fold))
	c.LineTo(f32.Pt(x0+w, y0+fold))
	c.Close()
	paint.FillShape(gtx.Ops, mix(col, rgb(0xFFFFFF), 0.45), clip.Outline{Path: c.End()}.Op())
	// Glyph.
	gs := int(w * 0.62)
	gx := int(x0 + (w-float32(gs))/2)
	gy := int(y0 + h*0.56 - float32(gs)/2)
	gtx2 := gtx
	gtx2.Constraints = layout.Exact(image.Pt(gs, gs))
	tr := opOffset(gtx2, image.Pt(gx, gy))
	glyph.Layout(gtx2, rgb(0xFFFFFF))
	tr.Pop()
	return D{Size: image.Pt(s, s)}
}

func drawFolder(gtx C, th *Theme, s int) D {
	fs := float32(s)
	w, h := fs*0.92, fs*0.72
	x0, y0 := (fs-w)/2, (fs-h)/2+fs*0.02
	r := fs * 0.08
	tabW, tabH := w*0.42, h*0.16
	back := mix(th.P.Folder, rgb(0x000000), 0.12)
	// Back with tab.
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(f32.Pt(x0+r, y0))
	p.LineTo(f32.Pt(x0+tabW, y0))
	p.LineTo(f32.Pt(x0+tabW+tabH, y0+tabH))
	p.LineTo(f32.Pt(x0+w-r, y0+tabH))
	p.QuadTo(f32.Pt(x0+w, y0+tabH), f32.Pt(x0+w, y0+tabH+r))
	p.LineTo(f32.Pt(x0+w, y0+h-r))
	p.LineTo(f32.Pt(x0, y0+h-r))
	p.LineTo(f32.Pt(x0, y0+r))
	p.QuadTo(f32.Pt(x0, y0), f32.Pt(x0+r, y0))
	p.Close()
	paint.FillShape(gtx.Ops, back, clip.Outline{Path: p.End()}.Op())
	// Front panel.
	front := image.Rect(int(x0), int(y0+tabH*1.9), int(x0+w), int(y0+h))
	fillRRect(gtx, front, int(r), th.P.Folder)
	return D{Size: image.Pt(s, s)}
}
