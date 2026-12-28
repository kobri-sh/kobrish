// SPDX-License-Identifier: Unlicense OR MIT

//go:build ((linux && !android) || freebsd || openbsd) && !nox11

package app

// kobrish: windows without the system's title bar on X11. The app draws its own;
// its ActionMove area moves the window, a double click there maximizes it, and
// the edges resize it.

/*
#include <X11/Xlib.h>
#include <X11/Xatom.h>
*/
import "C"

import (
	"image"
	"time"
	"unsafe"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
)

// Directions of _NET_WM_MOVERESIZE. The edges have the same numbers.
const (
	noEdge   = -1
	moveOnly = 8
)

// edgeCursors are the cursors of the edges, in the order of _NET_WM_MOVERESIZE.
var edgeCursors = [...]pointer.Cursor{
	pointer.CursorNorthWestResize, pointer.CursorNorthResize, pointer.CursorNorthEastResize,
	pointer.CursorEastResize, pointer.CursorSouthEastResize, pointer.CursorSouthResize,
	pointer.CursorSouthWestResize, pointer.CursorWestResize,
}

// setDecorated asks the window manager for its title bar, or not to draw one.
func (w *x11Window) setDecorated(on bool) {
	// flags (2: decorations is set), functions, decorations, input mode, status
	hints := [5]C.long{2, 0, 0, 0, 0}
	if on {
		hints[2] = 1
	}
	C.XChangeProperty(w.x, w.xw, w.atoms.motifHints, w.atoms.motifHints, 32, C.PropModeReplace,
		(*C.uchar)(unsafe.Pointer(&hints)), C.int(len(hints)))
}

// edgeAt is the edge of an undecorated window at p.
func (w *x11Window) edgeAt(p image.Point) int {
	if w.config.Decorated || w.config.Mode != Windowed {
		return noEdge
	}
	return edgeAt(p, w.config.Size, w.metric.Dp(edgeWidth), w.metric.Dp(edgeCorner))
}

// titleButton handles presses on the edges and the title bar; it reports whether
// the event is used up.
func (w *x11Window) titleButton(e *C.XButtonEvent) bool {
	if e.button != C.Button1 {
		return false
	}
	if e._type == C.ButtonRelease {
		held := w.title.held
		w.title.held = false
		return held
	}
	w.title.held = false // the release went to the window manager
	if w.config.Decorated || w.pointerBtns != 0 {
		return false
	}
	at := image.Pt(int(e.x), int(e.y))
	if edge := w.edgeAt(at); edge != noEdge {
		w.moveResize(edge, e.x_root, e.y_root, e.time)
		return true
	}
	if act, ok := w.w.ActionAt(f32.Pt(float32(e.x), float32(e.y))); !ok || act != system.ActionMove {
		w.title.last = 0
		return false
	}
	if w.title.press(at, time.Duration(e.time)*time.Millisecond, w.metric.Dp(4)) {
		w.toggleMaximized()
	}
	return true
}

// titleMotion starts to move the window and shows the cursors of the edges.
func (w *x11Window) titleMotion(e *C.XMotionEvent) bool {
	at := image.Pt(int(e.x), int(e.y))
	if w.title.held {
		if e.state&C.Button1Mask == 0 {
			w.title.held = false
		} else if w.title.dragged(at, w.metric.Dp(4)) {
			w.title.held = false
			w.moveResize(moveOnly, e.x_root, e.y_root, e.time)
		}
		return true
	}
	if w.pointerBtns != 0 {
		return false // the app is dragging something
	}
	if edge := w.edgeAt(at); edge != w.title.edge {
		w.title.edge = edge
		if edge != noEdge {
			w.defineCursor(edgeCursors[edge])
		} else {
			w.SetCursor(w.cursor)
		}
	}
	return false
}

// moveResize hands the pointer to the window manager, which moves or resizes
// the window until the button is released.
func (w *x11Window) moveResize(direction int, x, y C.int, t C.Time) {
	C.XUngrabPointer(w.x, t)
	var xev C.XEvent
	ev := (*C.XClientMessageEvent)(unsafe.Pointer(&xev))
	*ev = C.XClientMessageEvent{
		_type:        C.ClientMessage,
		display:      w.x,
		window:       w.xw,
		message_type: w.atoms.moveResize,
		format:       32,
	}
	data := (*[5]C.long)(unsafe.Pointer(&ev.data))
	*data = [5]C.long{C.long(x), C.long(y), C.long(direction), C.Button1, 1}
	C.XSendEvent(w.x, C.XDefaultRootWindow(w.x), C.False,
		C.SubstructureNotifyMask|C.SubstructureRedirectMask, &xev)
	C.XFlush(w.x)
}

func (w *x11Window) toggleMaximized() {
	if w.config.Mode == Maximized {
		w.Configure([]Option{Windowed.Option()})
	} else {
		w.Configure([]Option{Maximized.Option()})
	}
}
