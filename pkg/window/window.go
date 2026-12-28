// Package window runs the app's user interface in a Gio window. The desktop
// app and the mobile apps (repository kobrish-mobile) share it; each brings
// its own Platform.
package window

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	"gioui.org/app"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/kobri-sh/kobrish/pkg/assets"
	"github.com/kobri-sh/kobrish/pkg/ui"
)

// DataDir is the folder holding vault.bin and prefs.json. It must never
// change: users keep their data across updates.
func DataDir() string {
	base, err := app.DataDir()
	if err != nil || base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "kobrish")
}

// Run shows the app in w until the window closes. Every window event goes
// to listen first, for the file pickers. DataDir and Invalidate are filled in
// when plat leaves them out.
func Run(w *app.Window, plat ui.Platform, listen func(event.Event)) error {
	collection, err := assets.Collection()
	if err != nil {
		return err
	}
	if plat.DataDir == "" {
		plat.DataDir = DataDir()
	}
	if plat.Invalidate == nil {
		plat.Invalidate = w.Invalidate
	}
	if err := os.MkdirAll(plat.DataDir, 0o700); err != nil {
		return err
	}
	u := ui.New(plat, collection)
	var place *placement
	if !plat.Mobile {
		place = newPlacement(plat.DataDir)
		w.Option(app.Size(place.size()))
	}

	ownTitle := false // the system draws the title bar
	titled := func() {
		if own := u.OwnTitle(); own != ownTitle && !plat.Mobile {
			ownTitle = own
			w.Option(app.Decorated(!own))
		}
	}
	titled()

	mem := newReleaser(idleRelease, debug.FreeOSMemory)
	defer mem.stop()

	var ops op.Ops
	var size image.Point
	var barTop, barBottom color.NRGBA // what the phone's system bars show
	for {
		e := w.Event()
		listen(e)
		switch e := e.(type) {
		case app.DestroyEvent:
			u.Shutdown()
			if place != nil {
				place.save()
			}
			return e.Err
		case app.ConfigEvent:
			// Focus, or on Android a system setting. Not while resizing.
			if e.Config.Size == size {
				u.CheckSystem()
			}
			size = e.Config.Size
			if place != nil {
				place.config(e.Config.Mode)
				u.SetWindow(!e.Config.Decorated && e.Config.Mode != app.Fullscreen, e.Config.Mode == app.Maximized)
			}
		case app.ViewEvent:
			barTop, barBottom = color.NRGBA{}, color.NRGBA{} // a new Android view has the default bars
		case app.FrameEvent:
			// NewContext already shrinks the constraints to the safe area
			// (system bars and the soft keyboard) and offsets the origin to
			// it, so the UI must not apply e.Insets again. Paint the
			// background across the whole window first, bars included.
			if place != nil {
				place.frame(e.Size, e.Metric)
			}
			gtx := app.NewContext(&ops, e)
			origin := image.Pt(gtx.Dp(e.Insets.Left), gtx.Dp(e.Insets.Top))
			paint.FillShape(gtx.Ops, u.Background(), clip.Rect(image.Rectangle{Max: e.Size}.Sub(origin)).Op())
			if plat.Mobile {
				// Newer Androids ignore the bar colors and show what is behind.
				top, bottom := u.SystemBars()
				h := gtx.Dp(e.Insets.Bottom)
				paint.FillShape(gtx.Ops, top, clip.Rect(image.Rect(0, 0, e.Size.X, origin.Y).Sub(origin)).Op())
				paint.FillShape(gtx.Ops, bottom, clip.Rect(image.Rect(0, e.Size.Y-h, e.Size.X, e.Size.Y).Sub(origin)).Op())
			}
			u.Layout(gtx)
			// Any key press counts as activity for auto-lock.
			for {
				if _, ok := gtx.Event(key.Filter{Optional: key.ModShift}); !ok {
					break
				}
				u.Activity()
			}
			e.Frame(gtx.Ops)
			if place != nil && place.maximizeNow() {
				w.Option(app.Maximized.Option())
			}
			titled() // the setting was changed
			if a := u.WindowAction(); a != 0 {
				w.Perform(a)
			}
			mem.frame(time.Now())
			if plat.Mobile {
				if top, bottom := u.SystemBars(); top != barTop || bottom != barBottom {
					barTop, barBottom = top, bottom
					w.Option(app.StatusColor(top), app.NavigationColor(bottom))
				}
			}
		}
	}
}
