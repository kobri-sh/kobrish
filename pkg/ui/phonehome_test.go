package ui

import (
	"slices"
	"testing"

	"github.com/kobri-sh/kobrish/pkg/i18n"
)

// TestPhoneHome: what the bar at the side has on a computer is in the menu, in the
// same order, "Add Servers" too, and that is free.
func TestPhoneHome(t *testing.T) {
	e, _, _, _ := criticalEnv(t, true)
	u := e.u
	u.plat.ProState = func() ProState { return ProState{} }
	u.navigateRoot(PageHome)
	u.drawerMenu()
	var menu, rail []string
	for _, it := range u.modal.(*Menu).Items {
		menu = append(menu, it.Label)
	}
	for _, k := range []string{"nav.keys", "nav.tunnels", "nav.gateways", "nav.transfers", "nav.commands", "nav.addhost", "action.lock"} {
		rail = append(rail, i18n.T(k))
	}
	if !slices.Equal(menu, rail) {
		t.Errorf("the menu has %v", menu)
	}
	menuItem(t, u, icAdd)
	e.frame(360, 780)
	if u.page != PageHostEdit {
		t.Error("the page doesn't open")
	}
}
