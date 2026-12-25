// SPDX-License-Identifier: Unlicense OR MIT

package input

import (
	"image"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/io/transfer"
	"gioui.org/op"
	"gioui.org/op/clip"
)

func addArea(ops *op.Ops, r image.Rectangle, tag event.Tag) {
	defer clip.Rect(r).Push(ops).Pop()
	event.Op(ops, tag)
}

// TestTouchPointersReleased checks that released touch pointers are not
// tracked forever on platforms that never reuse pointer IDs.
func TestTouchPointersReleased(t *testing.T) {
	tag := new(int)
	f := pointer.Filter{Target: tag, Kinds: pointer.Press | pointer.Release | pointer.Enter | pointer.Leave | pointer.Cancel}
	var r Router
	var ops op.Ops
	for i := range 20 {
		events(&r, -1, f)
		ops.Reset()
		addArea(&ops, image.Rect(0, 0, 100, 100), tag)
		r.Frame(&ops)
		r.Queue(
			pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: pointer.ID(i), Position: f32.Pt(50, 50)},
			pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: pointer.ID(i), Position: f32.Pt(50, 50)},
		)
	}
	if n := len(r.lastState().pointers); n != 0 {
		t.Errorf("%d pointers tracked after all were released, want 0", n)
	}
}

// TestPointerLeaveAfterIdleHandler checks that a handler that asks for no
// events while the pointer leaves its area gets its Leave once it asks.
func TestPointerLeaveAfterIdleHandler(t *testing.T) {
	tag := new(int)
	f := pointer.Filter{Target: tag, Kinds: pointer.Enter | pointer.Leave | pointer.Cancel}
	var r Router
	var ops op.Ops
	enters, leaves := 0, 0
	frame := func(ask bool) {
		if ask {
			for _, e := range events(&r, -1, f) {
				if e, ok := e.(pointer.Event); ok {
					switch e.Kind {
					case pointer.Enter:
						enters++
					case pointer.Leave:
						leaves++
					}
				}
			}
		}
		ops.Reset()
		addArea(&ops, image.Rect(0, 0, 100, 100), tag)
		r.Frame(&ops)
	}
	frame(true)
	r.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(50, 50)})
	frame(true)
	frame(true)
	if enters != 1 || leaves != 0 {
		t.Fatalf("got %d Enter and %d Leave events, want 1 and 0", enters, leaves)
	}
	frame(false)
	frame(false)
	r.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(500, 500)})
	frame(false)
	for range 4 {
		frame(true)
	}
	if enters != 1 || leaves != 1 {
		t.Errorf("got %d Enter and %d Leave events, want 1 of each", enters, leaves)
	}
}

// TestTransferSourceGone checks that a transfer whose source disappears is
// cancelled, whether or not a frame passes before the drop.
func TestTransferSourceGone(t *testing.T) {
	src, dst := new(int), new(int)
	source := []event.Filter{
		pointer.Filter{Target: src, Kinds: pointer.Press | pointer.Drag | pointer.Release},
		transfer.SourceFilter{Target: src, Type: "x"},
	}
	target := transfer.TargetFilter{Target: dst, Type: "x"}
	var r Router
	var ops op.Ops
	var got []event.Event
	frame := func(withSource bool) {
		if withSource {
			events(&r, -1, source...)
		}
		got = append(got, events(&r, -1, target)...)
		ops.Reset()
		if withSource {
			addArea(&ops, image.Rect(0, 0, 100, 100), src)
		}
		addArea(&ops, image.Rect(100, 0, 200, 100), dst)
		r.Frame(&ops)
	}
	frame(true)
	frame(true)
	r.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: f32.Pt(50, 50)},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(60, 50)},
	)
	frame(true)
	if r.lastState().pointers[0].dataSource == nil {
		t.Fatal("the transfer did not start")
	}
	frame(false)
	frame(false)
	r.Queue(
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(150, 50)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(150, 50)},
	)
	frame(false)
	frame(false)
	cancels := 0
	for _, e := range got {
		switch e.(type) {
		case transfer.CancelEvent:
			cancels++
		case transfer.DataEvent:
			t.Error("got data from a source that disappeared")
		}
	}
	if cancels != 1 {
		t.Errorf("target got %d CancelEvents, want 1: %v", cancels, got)
	}
}

// TestSemanticLabelWithoutGestures checks that a label is kept on an area
// whose handler asks for no gestures.
func TestSemanticLabelWithoutGestures(t *testing.T) {
	tag := new(int)
	f := pointer.Filter{Target: tag, Kinds: pointer.Enter | pointer.Leave}
	var r Router
	var ops op.Ops
	for range 3 {
		events(&r, -1, f)
		ops.Reset()
		st := clip.Rect(image.Rect(0, 0, 100, 100)).Push(&ops)
		semantic.LabelOp("hello").Add(&ops)
		event.Op(&ops, tag)
		st.Pop()
		r.Frame(&ops)
	}
	for _, n := range r.AppendSemantics(nil) {
		if n.Desc.Label == "hello" {
			return
		}
	}
	t.Error("the label is missing from the semantic tree")
}
