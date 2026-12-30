package ui

import (
	"testing"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// TestSwitcherFoldsKept: the categories in the search start folded, and stay as
// the user leaves them the next time it is opened. Enter alone opens nothing.
func TestSwitcherFoldsKept(t *testing.T) {
	p := newPasteEnv(t)
	u := p.u
	c := u.data.AddCategory("Clients")
	h, _ := u.data.Host(p.s.Host.ID)
	h.Category = c.ID
	u.data.PutHost(h)
	u.data.PutHost(store.Host{ID: "x", Name: "another", Addr: "192.0.2.9", Port: 22, User: "a"})
	shown := func() bool {
		var n [4]int
		for _, r := range u.modal.(*switcher).build(u, nil, &n) {
			if r.s == p.s {
				return true
			}
		}
		return false
	}
	u.openSwitcher(swAll)
	p.frames()
	if shown() {
		t.Fatal("not folded at first")
	}
	p.press(key.NameReturn, 0)
	if u.modal == nil || len(u.sessions) != 1 {
		t.Fatal("Enter opened a server that nobody chose")
	}
	u.modal.(*switcher).folds[c.ID].Click()
	p.frames()
	if !shown() {
		t.Fatal("the click doesn't unfold it")
	}
	u.modal = nil
	p.frames()
	u.openSwitcher(swAll)
	p.frames()
	if !shown() {
		t.Error("folded again")
	}
	u.modal = nil
	if shared := u.data.Shared(); shared.Settings.SwitchFolds != nil {
		t.Error("the folds of this device are synced")
	}
}

// TestResultsStayFolded: results start folded, and unfolded once the user
// showed all of them, until all are hidden again.
func TestResultsStayFolded(t *testing.T) {
	p := newPasteEnv(t)
	u := p.u
	sc := &severalScreen{run: &fleet{rows: []*fleetRow{{state: fleetDone}, {state: fleetDone}}}}
	open := func() bool { r := &fleetRow{state: fleetDone}; return sc.rowOpen(r) }
	if open() || *u.resultsOpen(false) || !sc.rowOpen(&fleetRow{state: fleetFailed}) {
		t.Fatal("done ones start folded, failed ones open")
	}
	for _, want := range []bool{true, false} {
		sc.foldAll.Click()
		sc.foldClicks(layout.Context{Ops: new(op.Ops), Source: p.router.Source()}, u)
		if *u.resultsOpen(false) != want || *u.resultsOpen(true) || open() != want {
			t.Errorf("shown: %v, kept: %v, want %v", open(), *u.resultsOpen(false), want)
		}
	}
}

func TestNameOrder(t *testing.T) {
	order := []string{"10.0.0.2", "198.51.5.19", "198.51.5.122", "198.51.50.1", "db", "Web-2", "web-10", "web-10a"}
	for i := range order {
		for j := range order {
			if got := nameCmp(order[i], order[j]); (got < 0) != (i < j) || (got == 0) != (i == j) {
				t.Errorf("%q and %q: %d", order[i], order[j], got)
			}
		}
	}
}
