package term

import (
	"reflect"
	"sync"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
)

// cvt keeps a full-size second ("alternate") screen for every terminal, used
// only by full-screen programs (vim, htop, less). Most terminals never show
// one, so it is kept at 1×1 and grown when a program switches to it (the
// AltScreen callback), then dropped again when the program exits. That
// saves about half of a terminal's screen memory.
//
// cvt doesn't export the screens or its lock, so this reaches them by name,
// like shrinkParser. If a cvt update renames them, altScreens reports
// ok=false, the terminal keeps cvt's default, and TestAltScreenLazy fails.

type altScreens struct {
	main, alt *cvt.Screen
	altBuf    reflect.Value // alt's buf field
	mu        *sync.RWMutex // SafeEmulator's lock
}

func findAltScreens(se *cvt.SafeEmulator) (altScreens, bool) {
	var a altScreens
	mu := reflect.ValueOf(se).Elem().FieldByName("mu")
	scrs := reflect.ValueOf(se.Emulator).Elem().FieldByName("scrs")
	if !mu.IsValid() || mu.Type() != reflect.TypeFor[sync.RWMutex]() ||
		!scrs.IsValid() || scrs.Kind() != reflect.Array || scrs.Len() != 2 ||
		scrs.Type().Elem() != reflect.TypeFor[cvt.Screen]() {
		return a, false
	}
	a.mu = (*sync.RWMutex)(mu.Addr().UnsafePointer())
	a.main = (*cvt.Screen)(scrs.Index(0).Addr().UnsafePointer())
	a.alt = (*cvt.Screen)(scrs.Index(1).Addr().UnsafePointer())
	a.altBuf = reflect.NewAt(reflect.TypeFor[cvt.Screen](), scrs.Index(1).Addr().UnsafePointer()).Elem().FieldByName("buf")
	if !a.altBuf.IsValid() || a.altBuf.Type() != reflect.TypeFor[*uv.RenderBuffer]() {
		return a, false
	}
	a.altBuf = reflect.NewAt(a.altBuf.Type(), a.altBuf.Addr().UnsafePointer()).Elem() // settable
	return a, true
}

// drop replaces the alternate screen with a fresh 1×1 one. Resizing down
// would keep the old cells allocated. Call with the emulator locked (or
// from one of its callbacks).
func (a altScreens) drop() {
	a.altBuf.Set(reflect.ValueOf(uv.NewRenderBuffer(1, 1)))
	a.alt.Resize(1, 1)
}

// grow sizes the alternate screen like the main one.
func (a altScreens) grow() {
	a.alt.Resize(a.main.Width(), a.main.Height())
}
