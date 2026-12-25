// SPDX-License-Identifier: Unlicense OR MIT

//go:build linux && !android && !nox11

package app

import (
	"runtime"
	"sync/atomic"
)

// loopGoroutine remembers which goroutine runs a window's event loop, so
// that driver calls from other goroutines can be handed to it. The X11
// event loop runs on the goroutine that calls Window.Event, and Xlib and
// the window state are not safe to touch from any other.
type loopGoroutine struct {
	id atomic.Int64
}

// enter records the calling goroutine as the event loop's. The program may
// move the loop to another goroutine between events, so it is called for
// every event.
func (l *loopGoroutine) enter() {
	l.id.Store(goroutineID())
}

// onLoop reports whether the caller is the event loop's goroutine, or the
// loop has not started yet.
func (l *loopGoroutine) onLoop() bool {
	id := l.id.Load()
	return id == 0 || id == goroutineID()
}

// goroutineID returns the id of the calling goroutine, read from the first
// line of its stack trace ("goroutine 18 [running]:").
func goroutineID() int64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	var id int64
	for _, c := range buf[len("goroutine "):n] {
		if c < '0' || c > '9' {
			break
		}
		id = id*10 + int64(c-'0')
	}
	return id
}
