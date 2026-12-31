package ui

import (
	"image"
	"image/color"
	"path/filepath"

	"gioui.org/io/event"
	"gioui.org/io/key"
)

type colorNRGBA = color.NRGBA

func imageRect(x0, y0, x1, y1 int) image.Rectangle { return image.Rect(x0, y0, x1, y1) }
func imagePt(x, y int) image.Point                 { return image.Pt(x, y) }

// keyFilterSave matches Ctrl+S / Cmd+S.
func keyFilterSave() event.Filter { return key.Filter{Name: "S", Required: key.ModShortcut} }

func isPress(ev event.Event) bool {
	e, ok := ev.(key.Event)
	return ok && e.State == key.Press
}

// Background is the window background color (painted behind system insets).
func (u *UI) Background() color.NRGBA { return u.th.P.Bg }

// SystemBars returns the colors at the top and bottom edges of the current
// screen, which a phone's status and navigation bars continue.
func (u *UI) SystemBars() (top, bottom color.NRGBA) {
	p := &u.th.P
	switch {
	case u.locked:
		return p.Bg, p.Bg
	case u.page == PageTerminal && u.termShown():
		if u.class != compact {
			return p.Bg, p.TermChrome
		}
		return p.TermChrome, p.TermChrome
	case u.class == compact && !u.fullScreen():
		return p.Bg, p.Surface
	}
	return p.Bg, p.Bg
}

// isAbsLocal reports an absolute path on this computer. A Windows path with
// a root but no drive ("\\temp") belongs to the current drive, and "C:" alone
// means the drive's root here.
func isAbsLocal(p string) bool {
	return filepath.IsAbs(p) || len(p) == 2 && p[1] == ':' && filepath.VolumeName(p) == p
}
