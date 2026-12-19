// SPDX-License-Identifier: Unlicense OR MIT

package input

import (
	"testing"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/op"
)

// Typed text that is still waiting for a frame must not make Tab look taken.
func TestWantsKey(t *testing.T) {
	var ops op.Ops
	var r Router
	tag := new(int)
	frame := func(f ...key.Filter) {
		r.Event(key.FocusFilter{Target: tag})
		for _, f := range f {
			r.Event(f)
		}
		ops.Reset()
		event.Op(&ops, tag)
		r.Frame(&ops)
	}
	frame()
	r.Source().Execute(key.FocusCmd{Tag: tag})
	frame()
	tab := key.Event{Name: key.NameTab, State: key.Press}
	r.Queue(key.EditEvent{Text: "a"})
	if _, pending := r.WakeupTime(); !pending {
		t.Fatal("no pending event")
	}
	if r.WantsKey(tab) {
		t.Error("pending text counts as a Tab handler")
	}
	frame(key.Filter{Focus: tag, Name: key.NameTab})
	if !r.WantsKey(tab) {
		t.Error("Tab filter not seen")
	}
}

// Keys typed within one frame go to the right field around a focus move,
// also when handling the first key defers the rest to the next frame.
func TestMoveFocusBetweenKeys(t *testing.T) {
	var ops op.Ops
	var r Router
	a, b := new(int), new(int)
	got := map[event.Tag]string{}
	frame := func() {
		for _, tag := range []event.Tag{a, b} {
			for {
				e, ok := r.Event(key.FocusFilter{Target: tag})
				if !ok {
					break
				}
				if e, ok := e.(key.EditEvent); ok {
					got[tag] += e.Text
					// An editor reports its caret after each edit.
					r.Source().Execute(key.SelectionCmd{Tag: tag})
				}
			}
		}
		ops.Reset()
		event.Op(&ops, a)
		event.Op(&ops, b)
		r.Frame(&ops)
	}
	frame()
	r.Source().Execute(key.FocusCmd{Tag: a})
	frame()
	r.Queue(key.EditEvent{Text: "1"}, key.EditEvent{Text: "2"})
	r.MoveFocus(key.FocusForward)
	r.Queue(key.EditEvent{Text: "3"}, key.EditEvent{Text: "4"})
	for i := 0; i < 10; i++ {
		frame()
	}
	if got[a] != "12" || got[b] != "34" {
		t.Errorf("first field got %q, second %q; want 12 and 34", got[a], got[b])
	}
}
