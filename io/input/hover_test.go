// SPDX-License-Identifier: Unlicense OR MIT

package input

import (
	"image"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/op"
	"gioui.org/op/clip"
)

// TestPointerEnterAfterIdleHandler checks that a handler whose area the
// pointer enters while it asks for no events, as when its area is
// replayed from a cached macro, gets its Enter once it asks.
func TestPointerEnterAfterIdleHandler(t *testing.T) {
	tag := new(int)
	f := pointer.Filter{Target: tag, Kinds: pointer.Enter | pointer.Leave | pointer.Cancel}
	var r Router
	var ops op.Ops
	area := func() {
		ops.Reset()
		defer clip.Rect(image.Rect(0, 0, 100, 100)).Push(&ops).Pop()
		event.Op(&ops, tag)
	}
	// The pointer enters the area while nothing asks for its events.
	area()
	r.Frame(&ops)
	r.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(50, 50)})
	area()
	r.Frame(&ops)

	// Now the widget asks, and keeps asking.
	var got []event.Event
	for i := 0; i < 3; i++ {
		got = append(got, events(&r, -1, f)...)
		area()
		r.Frame(&ops)
	}
	got = append(got, events(&r, -1, f)...)
	enters := 0
	for _, e := range got {
		if e, ok := e.(pointer.Event); ok && e.Kind == pointer.Enter {
			enters++
		}
	}
	if enters != 1 {
		t.Errorf("got %d Enter events, want 1: %v", enters, got)
	}

	// Leaving still works.
	r.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(150, 150)})
	leaves := 0
	for _, e := range events(&r, -1, f) {
		if e, ok := e.(pointer.Event); ok && e.Kind == pointer.Leave {
			leaves++
		}
	}
	if leaves != 1 {
		t.Errorf("got %d Leave events after leaving, want 1", leaves)
	}
}
