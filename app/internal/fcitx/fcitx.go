// SPDX-License-Identifier: Unlicense OR MIT

//go:build linux && !android

// Package fcitx talks to the Fcitx 5 input method framework over D-Bus,
// the way the Fcitx 5 GTK and Qt modules do.
package fcitx

import (
	"image"
	"log"
	"os"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/godbus/dbus/v5"

	"gioui.org/internal/debug"
	"gioui.org/io/key"
)

// EventHandler receives text from the input method. It is called on the
// D-Bus goroutine and must not block.
type EventHandler interface {
	// Event replaces the text being composed with new. With preedit
	// false, new is committed.
	Event(new string, sel key.Range, visible, preedit bool)
	// ForwardKey delivers a key that the input method passes back to
	// the application.
	ForwardKey(sym, state uint32, release bool)
}

const (
	service      = "org.fcitx.Fcitx5"
	imPath       = "/org/freedesktop/portal/inputmethod"
	imIface      = "org.fcitx.Fcitx.InputMethod1"
	contextIface = "org.fcitx.Fcitx.InputContext1"

	// Capability flags, from fcitx-utils/capabilityflags.h.
	capPreedit          = 1 << 1
	capFormattedPreedit = 1 << 4
)

// Fcitx is a connection to Fcitx 5 with one input context.
type Fcitx struct {
	conn *dbus.Conn
	ic   dbus.BusObject
	h    EventHandler

	mu      sync.Mutex
	path    dbus.ObjectPath
	preedit bool
}

var logger = log.New(log.Writer(), "[ime] ", log.Default().Flags())

func logf(format string, args ...any) {
	if debug.Ime.Load() {
		logger.Printf(format, args...)
	}
}

// Wanted reports whether the environment asks for Fcitx.
func Wanted() bool {
	for _, v := range []string{os.Getenv("XMODIFIERS"), os.Getenv("GTK_IM_MODULE"), os.Getenv("QT_IM_MODULE")} {
		if strings.Contains(v, "fcitx") {
			return true
		}
	}
	return false
}

// Start connects to Fcitx 5 on the session bus. It returns nil if Fcitx
// is not running.
func Start(program string, h EventHandler) *Fcitx {
	f := &Fcitx{h: h}
	conn, err := dbus.ConnectSessionBus(dbus.WithSignalHandler((*signalHandler)(f)))
	if err != nil {
		logf("fcitx: session bus: %v", err)
		return nil
	}
	return f.start(conn, program)
}

// start creates the input context. It returns nil and closes the
// connection if that fails.
func (f *Fcitx) start(conn *dbus.Conn, program string) *Fcitx {
	f.conn = conn
	var path dbus.ObjectPath
	var uuid []byte
	err := conn.Object(service, imPath).Call(imIface+".CreateInputContext", 0,
		[]struct{ Key, Value string }{{"program", program}}).Store(&path, &uuid)
	if err != nil {
		logf("fcitx: CreateInputContext: %v", err)
		conn.Close()
		return nil
	}
	f.ic = conn.Object(service, path)
	f.mu.Lock()
	f.path = path
	f.mu.Unlock()
	if err := f.ic.Call(contextIface+".SetCapability", 0, uint64(capPreedit|capFormattedPreedit)).Err; err != nil {
		logf("fcitx: SetCapability: %v", err)
		conn.Close()
		return nil
	}
	if err := conn.AddMatchSignal(dbus.WithMatchObjectPath(path), dbus.WithMatchInterface(contextIface)); err != nil {
		logf("fcitx: AddMatchSignal: %v", err)
		conn.Close()
		return nil
	}
	return f
}

// signalHandler handles signals on the goroutine that reads the
// connection. The text that Fcitx commits while it processes a key has
// therefore been passed on when ProcessKey returns.
type signalHandler Fcitx

func (sh *signalHandler) DeliverSignal(iface, name string, s *dbus.Signal) {
	f := (*Fcitx)(sh)
	f.mu.Lock()
	path := f.path
	f.mu.Unlock()
	if path == "" || s.Path != path {
		return
	}
	switch s.Name {
	case contextIface + ".CommitString":
		if len(s.Body) < 1 {
			return
		}
		text, _ := s.Body[0].(string)
		f.mu.Lock()
		f.preedit = false
		f.mu.Unlock()
		f.h.Event(text, key.Range{Start: -1, End: -1}, true, false)
	case contextIface + ".UpdateFormattedPreedit":
		if len(s.Body) < 2 {
			return
		}
		var text strings.Builder
		if parts, ok := s.Body[0].([][]any); ok {
			for _, p := range parts {
				if len(p) > 0 {
					t, _ := p[0].(string)
					text.WriteString(t)
				}
			}
		}
		cursor, _ := s.Body[1].(int32)
		str := text.String()
		f.mu.Lock()
		was := f.preedit
		f.preedit = str != ""
		f.mu.Unlock()
		if str == "" && !was {
			return
		}
		sel := key.Range{Start: -1, End: -1}
		if c := int(cursor); c >= 0 && c <= len(str) {
			n := utf8.RuneCountInString(str[:c])
			sel = key.Range{Start: n, End: n}
		}
		f.h.Event(str, sel, str != "", true)
	case contextIface + ".ForwardKey":
		if len(s.Body) < 3 {
			return
		}
		sym, _ := s.Body[0].(uint32)
		state, _ := s.Body[1].(uint32)
		release, _ := s.Body[2].(bool)
		f.h.ForwardKey(sym, state, release)
	}
}

// ProcessKey sends a key to Fcitx and reports whether Fcitx handled it.
// keycode is the X keycode.
func (f *Fcitx) ProcessKey(sym, keycode, state uint32, release bool, time uint32) bool {
	if f == nil {
		return false
	}
	var handled bool
	if err := f.ic.Call(contextIface+".ProcessKeyEvent", 0, sym, keycode, state, release, time).Store(&handled); err != nil {
		logf("fcitx: ProcessKeyEvent: %v", err)
		return false
	}
	logf("fcitx: key sym=%#x code=%d state=%#x release=%v handled=%v", sym, keycode, state, release, handled)
	return handled
}

// SetCursorLocation tells Fcitx where the caret is, in root window
// coordinates, so it can place its candidate window.
func (f *Fcitx) SetCursorLocation(r image.Rectangle) {
	if f == nil {
		return
	}
	f.ic.Go(contextIface+".SetCursorRect", 0, nil, int32(r.Min.X), int32(r.Min.Y), int32(r.Dx()), int32(r.Dy()))
}

// Focused reports focus changes of the window.
func (f *Fcitx) Focused(focused bool) {
	if f == nil {
		return
	}
	m := ".FocusOut"
	if focused {
		m = ".FocusIn"
	}
	logf("fcitx: %s", m[1:])
	f.ic.Go(contextIface+m, 0, nil)
}

// Reset cancels the composition.
func (f *Fcitx) Reset() {
	if f == nil {
		return
	}
	f.mu.Lock()
	f.preedit = false
	f.mu.Unlock()
	f.ic.Go(contextIface+".Reset", 0, nil)
}

// Stop closes the connection.
func (f *Fcitx) Stop() {
	if f == nil {
		return
	}
	f.ic.Go(contextIface+".DestroyIC", 0, nil)
	f.conn.Close()
}
