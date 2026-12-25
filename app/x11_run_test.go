// SPDX-License-Identifier: Unlicense OR MIT

//go:build linux && !android && !nox11

package app

import "testing"

// TestLoopGoroutineMoves checks that the event loop is recognized after
// the program moves it to another goroutine.
func TestLoopGoroutineMoves(t *testing.T) {
	var l loopGoroutine
	if !l.onLoop() {
		t.Error("onLoop is false before the loop started")
	}
	l.enter()
	if !l.onLoop() {
		t.Error("onLoop is false on the loop's goroutine")
	}
	moved := make(chan bool)
	go func() {
		l.enter()
		moved <- l.onLoop()
	}()
	if !<-moved {
		t.Error("onLoop is false on the goroutine the loop moved to")
	}
	if l.onLoop() {
		t.Error("onLoop is true on the goroutine the loop left")
	}
}
