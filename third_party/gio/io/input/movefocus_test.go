// SPDX-License-Identifier: Unlicense OR MIT

package input

import (
	"testing"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/op"
)

// A Tab that waits for a frame may be repeated after what had the focus is gone,
// or has moved, or before the new focus was drawn once.
func TestMoveFocusAfterChange(t *testing.T) {
	var ops op.Ops
	var r Router
	frame := func(tags ...event.Tag) {
		for _, tag := range tags {
			for {
				e, ok := r.Event(key.FocusFilter{Target: tag})
				if !ok {
					break
				}
				if _, ok := e.(key.EditEvent); ok {
					r.Source().Execute(key.SelectionCmd{Tag: tag}) // defers the rest
				}
			}
		}
		ops.Reset()
		for _, tag := range tags {
			event.Op(&ops, tag)
		}
		r.Frame(&ops)
	}
	all := []event.Tag{new(int), new(int), new(int), new(int)}
	last := all[3]
	start := func() {
		r = Router{}
		frame(all...)
		r.Source().Execute(key.FocusCmd{Tag: last})
		frame(all...)
		frame(all...)
		if !r.Source().Focused(last) {
			t.Fatal("no focus")
		}
	}

	t.Run("new focus not drawn yet", func(t *testing.T) {
		start()
		r.MoveFocus(key.FocusForward)
		r.Source().Execute(key.FocusCmd{Tag: new(int)})
		frame(all...)
	})
	for _, dir := range []key.FocusDirection{key.FocusForward, key.FocusBackward, key.FocusLeft, key.FocusRight, key.FocusUp, key.FocusDown} {
		t.Run("focus moved up the list", func(t *testing.T) {
			start()
			r.Queue(key.EditEvent{Text: "1"})
			r.MoveFocus(dir)
			r.Event(key.FocusFilter{Target: last})
			r.Source().Execute(key.SelectionCmd{Tag: last})
			frame(all[2], last)
			frame(all[2], last)
		})
		t.Run("focus gone", func(t *testing.T) {
			start()
			r.Queue(key.EditEvent{Text: "1"})
			r.MoveFocus(dir)
			r.Event(key.FocusFilter{Target: last})
			r.Source().Execute(key.SelectionCmd{Tag: last})
			for range 3 { // a handler is dropped when it wasn't asked for twice
				frame(all[0])
			}
		})
	}
}
