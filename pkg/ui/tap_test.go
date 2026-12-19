package ui

import (
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// TestNestedButtonDoesNotClickCard taps the ⋮ button on a home host card:
// it must open the menu without also triggering the card (which connects).
func TestNestedButtonDoesNotClickCard(t *testing.T) {
	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 2)
	u := e.u
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	W, H := 800, 1720 // 400x860 dp phone
	e.settle(W, H, 200*time.Millisecond, nil)
	tap := func(x, y float32) {
		pt := f32.Pt(x, y)
		e.router.Queue(
			pointer.Event{Kind: pointer.Press, Source: pointer.Touch, Position: pt, Buttons: pointer.ButtonPrimary},
			pointer.Event{Kind: pointer.Release, Source: pointer.Touch, Position: pt},
		)
		e.frame(W, H)
		e.frame(W, H)
	}
	tap(696, 820) // ⋮ of the first host card
	if _, ok := u.modal.(*Menu); !ok {
		t.Fatalf("menu not opened (modal=%T)", u.modal)
	}
	if len(u.sessions) != 0 || u.page != PageHome {
		t.Fatalf("card was clicked too: sessions=%d page=%v", len(u.sessions), u.page)
	}
	u.modal = nil
	e.frame(W, H)
	tap(400, 800) // card body still connects
	if len(u.sessions) != 1 || u.page != PageFiles {
		t.Fatalf("card body tap: sessions=%d page=%v", len(u.sessions), u.page)
	}
	u.Shutdown()
}
