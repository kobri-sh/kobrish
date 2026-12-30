package ui

import (
	"image"
	"image/color"

	"gioui.org/f32"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// Icon is anything that draws itself at gtx.Constraints.Min size.
type Icon interface {
	Layout(gtx layout.Context, c color.NRGBA) layout.Dimensions
}

func mustIcon(data []byte) *widget.Icon {
	ic, err := widget.NewIcon(data)
	if err != nil {
		panic(err)
	}
	return ic
}

// Material Design icons (Apache 2.0).
var (
	icMenu           = mustIcon(icons.NavigationMenu)
	icSearch         = mustIcon(icons.ActionSearch)
	icSettings       = mustIcon(icons.ActionSettings)
	icKey            = mustIcon(icons.CommunicationVPNKey)
	icVia            = mustIcon(icons.HardwareDeviceHub)
	icSwap           = mustIcon(icons.ActionSwapHoriz)
	icStar           = mustIcon(icons.ToggleStar)
	icStarBorder     = mustIcon(icons.ToggleStarBorder)
	icBookmarkBorder = mustIcon(icons.ActionBookmarkBorder)
	icBookmark       = mustIcon(icons.ActionBookmark)
	icFolder         = mustIcon(icons.FileFolder)
	icFolderOpen     = mustIcon(icons.FileFolderOpen)
	icDownload       = mustIcon(icons.FileFileDownload)
	icUpload         = mustIcon(icons.FileFileUpload)
	icAttach         = mustIcon(icons.EditorAttachFile)
	icDelete         = mustIcon(icons.ActionDelete)
	icMore           = mustIcon(icons.NavigationMoreVert)
	icAdd            = mustIcon(icons.ContentAdd)
	icClose          = mustIcon(icons.NavigationClose)
	icHome           = mustIcon(icons.ActionHome)
	icChevron        = mustIcon(icons.NavigationChevronRight)
	icDoc            = mustIcon(icons.ActionDescription)
	icCode           = mustIcon(icons.ActionCode)
	icImage          = mustIcon(icons.ImagePhoto)
	icMovie          = mustIcon(icons.AVMovie)
	icMusic          = mustIcon(icons.AVLibraryMusic)
	icArchive        = mustIcon(icons.ContentArchive)
	icLock           = mustIcon(icons.ActionLock)
	icEye            = mustIcon(icons.ActionVisibility)
	icEyeOff         = mustIcon(icons.ActionVisibilityOff)
	icCheckBox       = mustIcon(icons.ToggleCheckBox)
	icSelectAll      = mustIcon(icons.ContentSelectAll)
	icHistory        = mustIcon(icons.ActionHistory)
	icServer         = mustIcon(icons.ActionDNS)
	icCopy           = mustIcon(icons.ContentContentCopy)
	icPaste          = mustIcon(icons.ContentContentPaste)
	icCut            = mustIcon(icons.ContentContentCut)
	icForward        = mustIcon(icons.NavigationArrowForward)
	icCheckBoxOff    = mustIcon(icons.ToggleCheckBoxOutlineBlank)
	icInfo           = mustIcon(icons.ActionInfo)
	icError          = mustIcon(icons.AlertError)
	icWarning        = mustIcon(icons.AlertWarning)
	icLanguage       = mustIcon(icons.ActionLanguage)
	icDarkMode       = mustIcon(icons.ImageBrightness4)
	icRefresh        = mustIcon(icons.NavigationRefresh)
	icLink           = mustIcon(icons.ContentLink)
	icShortcut       = mustIcon(icons.CommunicationCallMade)
	icBack           = mustIcon(icons.NavigationArrowBack)
	icUp             = mustIcon(icons.NavigationArrowUpward)
	icDown           = mustIcon(icons.NavigationArrowDownward)
	icLabel          = mustIcon(icons.ActionLabel)
	icKeyboard       = mustIcon(icons.HardwareKeyboard)
	icKbHide         = mustIcon(icons.HardwareKeyboardHide)
	icEdit           = mustIcon(icons.EditorModeEdit)
	icRename         = mustIcon(icons.EditorTextFields)
	icNewFolder      = mustIcon(icons.FileCreateNewFolder)
	icCheck          = mustIcon(icons.NavigationCheck)
	icPower          = mustIcon(icons.ActionPowerSettingsNew)
	icLarger         = mustIcon(icons.ActionZoomIn)
	icSmaller        = mustIcon(icons.ActionZoomOut)
	icStorage        = mustIcon(icons.DeviceStorage)
	icSort           = rtlMirror{mustIcon(icons.ContentSort)}
	icMinimize       = mustIcon(icons.ContentRemove)
	icFullscreen     = mustIcon(icons.NavigationFullscreen)
	icFullscreenExit = mustIcon(icons.NavigationFullscreenExit)
	icCheckCirc      = mustIcon(icons.ActionCheckCircle)
	icComputer       = mustIcon(icons.HardwareComputer)
	icFingerpr       = mustIcon(icons.ActionFingerprint)
	icCloud          = mustIcon(icons.FileCloud)
	icOpenNew        = mustIcon(icons.ActionOpenInNew)
	icPin            = mustIcon(icons.MapsPlace)
	icExpand         = mustIcon(icons.NavigationExpandMore)
	icFoldAll        = mustIcon(icons.NavigationUnfoldLess)
	icUnfoldAll      = mustIcon(icons.NavigationUnfoldMore)
	icFilter         = mustIcon(icons.ContentFilterList)
	icSecurity       = mustIcon(icons.HardwareSecurity)
	icExit           = mustIcon(icons.ActionExitToApp)
	icDashboard      = mustIcon(icons.ActionDashboard)
	icViewList       = mustIcon(icons.ActionViewList)
	icBolt           = mustIcon(icons.ImageFlashOn)
	icSave           = mustIcon(icons.ContentSave)
	icNoteAdd        = mustIcon(icons.ActionNoteAdd)
	icPause          = mustIcon(icons.AVPause)
)

// rtlMirror flips an icon whose shape has a reading direction (the sort
// icon's lines line up on the start edge) when the page is right-to-left.
type rtlMirror struct{ Icon }

func (m rtlMirror) Layout(gtx layout.Context, c color.NRGBA) layout.Dimensions {
	if gtx.Locale.Direction.Progression() != system.TowardOrigin {
		return m.Icon.Layout(gtx, c)
	}
	rec := op.Record(gtx.Ops)
	dims := m.Icon.Layout(gtx, c)
	call := rec.Stop()
	defer op.Affine(f32.AffineId().Scale(f32.Pt(float32(dims.Size.X)/2, 0), f32.Pt(-1, 1))).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	return dims
}

// dotIcon is a filled dot, marking the chosen option in a menu.
type dotIcon struct{}

func (dotIcon) Layout(gtx layout.Context, c color.NRGBA) layout.Dimensions {
	sz := gtx.Constraints.Min.X
	if sz == 0 {
		sz = gtx.Dp(24)
	}
	d := sz * 2 / 5
	o := (sz - d) / 2
	fillRRect(gtx, image.Rect(o, o, o+d, o+d), d/2, c)
	return layout.Dimensions{Size: image.Pt(sz, sz)}
}

// dockIcon is a window outline with a filled panel at the bottom or at the
// side (the end edge: right, or left in RTL).
type dockIcon struct{ bottom, rtl bool }

func (di dockIcon) Layout(gtx layout.Context, c color.NRGBA) layout.Dimensions {
	sz := gtx.Constraints.Min.X
	if sz == 0 {
		sz = gtx.Dp(24)
	}
	s := float32(sz)
	w := s * 0.085
	r := image.Rect(int(s*0.12), int(s*0.17), int(s*0.88), int(s*0.83))
	strokeRRect(gtx, r, int(s*0.08), w, c)
	p := r
	switch {
	case di.bottom:
		p.Min.Y = r.Min.Y + r.Dy()*58/100
	case di.rtl:
		p.Max.X = r.Min.X + r.Dx()*40/100
	default:
		p.Min.X = r.Min.X + r.Dx()*60/100
	}
	fill(gtx, p, c)
	return layout.Dimensions{Size: image.Pt(sz, sz)}
}

// termIcon draws ">_" inside a rounded square (not in the 2014 icon set).
type termIcon struct{ boxed bool }

func (ti termIcon) Layout(gtx layout.Context, c color.NRGBA) layout.Dimensions {
	sz := gtx.Constraints.Min.X
	if sz == 0 {
		sz = gtx.Dp(24)
	}
	s := float32(sz)
	w := s * 0.085
	if ti.boxed {
		r := image.Rect(int(s*0.1), int(s*0.17), int(s*0.9), int(s*0.83))
		strokeRRect(gtx, r, int(s*0.12), w, c)
	}
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(f32.Pt(s*0.27, s*0.36))
	p.LineTo(f32.Pt(s*0.42, s*0.5))
	p.LineTo(f32.Pt(s*0.27, s*0.64))
	paint.FillShape(gtx.Ops, c, clip.Stroke{Path: p.End(), Width: w * 1.1}.Op())
	fill(gtx, image.Rect(int(s*0.48), int(s*0.62), int(s*0.73), int(s*0.62+w*1.1)), c)
	return layout.Dimensions{Size: image.Pt(sz, sz)}
}

var (
	icTerminal    Icon = termIcon{boxed: true}
	icTerminalRaw Icon = termIcon{}
)

// drawIcon lays out ic at size dp in color c.
func drawIcon(gtx layout.Context, ic Icon, size unit.Dp, c color.NRGBA) layout.Dimensions {
	s := gtx.Dp(size)
	gtx.Constraints = layout.Exact(image.Pt(s, s))
	return ic.Layout(gtx, c)
}
