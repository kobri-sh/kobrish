package ui

import (
	"slices"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/kobri-sh/kobrish/pkg/i18n"
)

// TestPhoneHome: like the desktop's, with "Add servers" above the list and the
// other pages in the menu only, in the order of the bar at the side.
func TestPhoneHome(t *testing.T) {
	e, _, _, _ := criticalEnv(t, true)
	u := e.u
	const w, h = 360, 780
	bought := false
	u.plat.ProState = func() ProState { return ProState{Bought: bought} }
	for _, bought = range []bool{false, true} { // "New category" is Pro, adding isn't
		found := false
		for y := float32(60); y < 260 && !found; y += 8 {
			u.navigateRoot(PageHome)
			e.frame(w, h)
			e.frame(w, h)
			p := f32.Pt(60, y)
			e.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, Position: p},
				pointer.Event{Kind: pointer.Release, Source: pointer.Touch, Position: p})
			e.frame(w, h)
			e.frame(w, h)
			found = u.page == PageHostEdit
		}
		if !found {
			t.Fatalf("no \"Add servers\" above the list, Pro %v", bought)
		}
	}
	u.navigateRoot(PageHome)
	u.drawerMenu()
	var menu, rail []string
	for _, it := range u.modal.(*Menu).Items {
		menu = append(menu, it.Label)
	}
	for _, k := range []string{"nav.keys", "nav.tunnels", "nav.gateways", "nav.transfers", "nav.commands", "action.lock"} {
		rail = append(rail, i18n.T(k))
	}
	if !slices.Equal(menu, rail) {
		t.Errorf("the menu has %v", menu)
	}
	u.closeModal()
}
