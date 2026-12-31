package ui

import (
	"slices"
	"testing"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// menuOrder is the order of every menu of a server or of what belongs to one:
// open and use it, change it, its place, select, and last what ends it.
var menuOrder = []string{
	"cat.connectall", "ping.all", "hosts.browse", "hosts.terminal", "term.newtab", "sw.reconnect", "svc.title", "ping.title",
	"action.edit", "action.rename", "via.menu", "cat.move", "gw.swap", "hosts.duplicate", "exp.menu",
	"hosts.favorite", "hosts.unfavorite", "sw.pin", "sw.unpin", "gw.first", "cat.up", "cat.down",
	"hosts.select", "cat.select",
	"hosts.disconnect", "cat.disconnectall", "gw.remove", "action.delete",
}

var menuEnds = []string{"hosts.disconnect", "cat.disconnectall", "gw.remove", "action.delete"}

func menuKey(label string) string {
	for _, k := range menuOrder {
		for n := range 9 {
			if label == i18n.T(k) || label == i18n.F(k, n) {
				return k
			}
		}
	}
	return ""
}

// TestMenusOneOrder: the same things are in the same order in all menus, on
// phones and computers, and what ends something is red everywhere.
func TestMenusOneOrder(t *testing.T) {
	for _, mobile := range []bool{false, true} {
		e, _, s, _ := criticalEnv(t, mobile)
		u := e.u
		second := store.Host{ID: "other", Name: "other", Addr: "192.0.2.8", Port: 22, User: "a"}
		u.data.PutHost(second)
		u.data.PutHost(store.Host{ID: "third", Name: "third", Addr: "192.0.2.9", Port: 22, User: "a"})
		host, _ := u.data.Host(s.Host.ID)
		groups, _ := u.home.groups(u)
		menus := map[string]func(){
			"server":  func() { u.hostMenu(host) },
			"other":   func() { u.hostMenu(second) },
			"tab":     func() { u.serverMenu(s) },
			"general": func() { u.categoryMenu(store.Category{}, groups) },
			"chosen":  func() { u.chosenMenu([]store.Host{host, second}) },
			"gateway": func() {
				u.gateMenu(store.Network{ID: "n", Name: "Office", Gates: []string{host.ID, second.ID}}, 1)
			},
		}
		for name, open := range menus {
			u.modal = nil
			open()
			m, ok := u.modal.(*Menu)
			if !ok {
				t.Fatalf("mobile %v: no menu for %s", mobile, name)
			}
			last := -1
			for _, it := range m.Items {
				k := menuKey(it.Label)
				if k == "" {
					t.Errorf("mobile %v, %s: %q has no place in menuOrder", mobile, name, it.Label)
					continue
				}
				at := slices.Index(menuOrder, k)
				if at < last {
					t.Errorf("mobile %v, %s: %q comes after %q", mobile, name, it.Label, i18n.T(menuOrder[last]))
				}
				last = at
				if end := slices.Contains(menuEnds, k); end != it.Danger {
					t.Errorf("mobile %v, %s: %q red: %v", mobile, name, it.Label, it.Danger)
				}
			}
		}
		u.modal = nil
	}
}
