package ui

import (
	"fmt"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"
)

// TestPickListScrolls: a finger moves the list of a picker as far as itself, not
// the dialog around it, and a tap still chooses.
func TestPickListScrolls(t *testing.T) {
	e, _, _, _ := criticalEnv(t, true)
	u := e.u
	var items []pickItem
	for i := range 40 {
		items = append(items, pickItem{fmt.Sprint(i), fmt.Sprintf("srv-%02d", i), "root@10.0.0.1"})
	}
	const w, h = 360, 780
	got := ""
	u.data.Settings.SwitchFolds = map[string]bool{pickServers.fold: false}
	u.pickOne(pickServers, icVia, "Choose the gateway", "The server that can reach the others", "", items, func(id string) { got = id })
	d := u.modal.(*Dialog)
	e.frame(w, h)
	e.frame(w, h)
	now := time.Duration(0)
	send := func(k pointer.Kind, y float32) {
		now += 16 * time.Millisecond
		e.router.Queue(pointer.Event{Kind: k, Source: pointer.Touch, Time: now, Position: f32.Pt(150, y)})
		e.frame(w, h)
	}
	send(pointer.Press, 560)
	for y := float32(560); y >= 360; y -= 10 {
		send(pointer.Move, y)
	}
	for range 10 { // rests, so that it doesn't fling
		send(pointer.Move, 360)
	}
	p := d.Rows.Position
	send(pointer.Release, 360)
	// The header above the list is 18 lower than a row.
	if at := p.First*68 - 18 + p.Offset; at < 170 || at > 220 {
		t.Errorf("moved by %d after 200", at)
	}
	if got != "" {
		t.Fatal("chosen while scrolling", got)
	}
	send(pointer.Press, 465)
	send(pointer.Release, 465)
	e.frame(w, h)
	if got == "" {
		t.Error("a tap doesn't choose")
	}

	// With the keyboard open the list gives way, not the buttons.
	u.pickOne(pickServers, icVia, "Choose the gateway", "The server that can reach the others", "", items, func(string) {})
	d = u.modal.(*Dialog)
	e.frame(w, 430)
	e.frame(w, 430)
	if n := d.Rows.Position.Count; n < 1 || n > 4 {
		t.Errorf("%d rows in a low window", n)
	}
}
