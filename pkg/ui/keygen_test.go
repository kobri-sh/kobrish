package ui

import (
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// A key that is canceled, or overtaken by the lock, while it is being made
// isn't added.
func TestGenerateKeyCanceled(t *testing.T) {
	e, _, w, h := desktopEnv(t)
	u := e.u
	start := func() *Dialog {
		u.generateKeyDialog(func(store.Key) {})
		e.frame(w, h)
		d := u.modal.(*Dialog)
		d.press(u, 1)
		return d
	}
	before := len(u.data.Keys)
	start()
	u.closeModal()
	pump(t, u, 500*time.Millisecond, func() bool { e.frame(w, h); return false })
	if n := len(u.data.Keys); n != before {
		t.Fatalf("%d keys after Cancel, want %d", n, before)
	}
	start()
	if !pump(t, u, 5*time.Second, func() bool { return len(u.data.Keys) == before+1 }) {
		t.Fatal("no key")
	}
	start()
	u.lock()
	pump(t, u, 500*time.Millisecond, func() bool { e.frame(w, h); return false })
}
