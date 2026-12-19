package term

import (
	"strings"
	"testing"
	"time"
)

// The alternate screen stays 1×1 until a full-screen program switches to
// it, follows resizes while in use, and is dropped again on exit.
func TestAltScreenLazy(t *testing.T) {
	tm, out, _ := setup(t)
	if tm.alts == nil {
		t.Fatal("cvt's screens or lock were not found; update findAltScreens")
	}
	size := func() (w, h int, alt bool, text string) {
		tm.alts.mu.RLock()
		defer tm.alts.mu.RUnlock()
		return tm.alts.alt.Width(), tm.alts.alt.Height(), tm.emu.Emulator.IsAltScreen(), tm.emu.Emulator.String()
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if ok() {
				return
			}
		}
		w, h, alt, text := size()
		t.Fatalf("%s: alt %dx%d in use=%v, screen %q", what, w, h, alt, text)
	}
	if w, h, _, _ := size(); w != 1 || h != 1 {
		t.Fatalf("alt screen %dx%d before use, want 1x1", w, h)
	}
	tm.resizeEmu(100, 30)
	if w, h, _, _ := size(); w != 1 || h != 1 {
		t.Fatalf("alt screen %dx%d after a resize, want 1x1", w, h)
	}

	out.Write([]byte("main text\r\n"))
	out.Write([]byte("\x1b[?1049hfull screen app"))
	waitFor("enter", func() bool {
		w, h, alt, text := size()
		return alt && w == 100 && h == 30 && strings.Contains(text, "full screen app")
	})
	tm.resizeEmu(90, 25)
	if w, h, _, _ := size(); w != 90 || h != 25 {
		t.Fatalf("alt screen %dx%d after resize in use, want 90x25", w, h)
	}

	out.Write([]byte("\x1b[?1049l"))
	waitFor("exit", func() bool {
		w, h, alt, text := size()
		return !alt && w == 1 && h == 1 && strings.Contains(text, "main text")
	})
	// And again: a second program gets a clean, full-size screen.
	out.Write([]byte("\x1b[?1049hagain"))
	waitFor("re-enter", func() bool {
		w, h, alt, text := size()
		return alt && w == 90 && h == 25 && strings.Contains(text, "again") && !strings.Contains(text, "full screen app")
	})
}
