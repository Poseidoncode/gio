// SPDX-License-Identifier: Unlicense OR MIT

//go:build linux && !android && !nox11 && !cgo

package app

// This file is the X11 window driver for programs built with
// CGO_ENABLED=0. It speaks the X11 protocol in Go through
// github.com/jezek/xgb instead of calling Xlib, and the EGL and OpenGL
// libraries are loaded at run time with purego. Input methods (IBus) and
// keyboard layouts come from the core X keymap, with up to two groups.
// Input methods are reached through IBus over D-Bus, as with cgo.

import (
	"encoding/binary"
	"errors"
	"image"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"golang.org/x/text/unicode/norm"

	"gioui.org/app/internal/fcitx"
	"gioui.org/app/internal/ibus"
	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/io/transfer"
	"gioui.org/op"
	"gioui.org/unit"
)

const (
	_NET_WM_STATE_REMOVE = 0
	_NET_WM_STATE_ADD    = 1
)

type x11Window struct {
	w      *callbacks
	conn   *xgb.Conn
	setup  *xproto.SetupInfo
	screen *xproto.ScreenInfo
	xw     xproto.Window
	closed bool

	atoms struct {
		utf8string, plaintext, targets, clipboard, primary, clipboardContent,
		evDelWindow, protocols, atom, gtkTextBufferContents, wmName, wmState,
		wmStateFullscreen, wmActiveWindow, wmStateMaximizedHorz,
		wmStateMaximizedVert, wmChangeState, incr xproto.Atom
	}
	metric unit.Metric

	// keymap holds the keysyms of each keycode, from the core protocol.
	keymap struct {
		// Modifier bits of Num Lock, of the third level (AltGr) and of
		// Mode_switch, from the modifier mapping.
		numLock, level3, modeSwitch uint16
		min                         xproto.Keycode
		perCode                     int
		syms                        []xproto.Keysym
	}
	mods uint16
	// dead is the combining mark of a pending dead key, or 0.
	dead        rune
	ibus        *ibus.IBus
	fcitx       *fcitx.Fcitx
	animating   bool
	pointerBtns pointer.Buttons
	clipboard   struct {
		content []byte
		// incoming collects a large paste that arrives in parts.
		incoming []byte
		reading  bool
		// outgoing holds large copies being sent in parts, by
		// requestor window and property.
		outgoing map[incrKey]*incrTransfer
	}
	cursor    pointer.Cursor
	cursors   map[pointer.Cursor]xproto.Cursor
	cursorFnt xproto.Font
	config    Config
	closing   *ClosingEvent
	delivered *ClosingEvent

	events      chan xgb.Event
	wakeups     chan struct{}
	notify      chan struct{}
	dispatchFns chan func()
	loop        loopGoroutine
}

var (
	newX11EGLContext    func(w *x11Window) (context, error)
	newX11VulkanContext func(w *x11Window) (context, error)
)

func init() {
	x11Driver = newX11Window
}

func (w *x11Window) NewContext() (context, error) {
	if f := newX11EGLContext; f != nil {
		return f(w)
	}
	return nil, errors.New("x11: no available GPU backends")
}

// display returns nil: EGL opens its own connection to the X server
// named by $DISPLAY, and draws into the window by its id.
func (w *x11Window) display() *struct{} { return nil }

func (w *x11Window) window() (uintptr, int, int) {
	return uintptr(w.xw), w.config.Size.X, w.config.Size.Y
}

func (w *x11Window) SetAnimating(anim bool) { w.animating = anim }

func (w *x11Window) ReadClipboard() {
	// Forget an earlier paste in parts that never completed.
	w.clipboard.reading = false
	w.clipboard.incoming = nil
	xproto.DeleteProperty(w.conn, w.xw, w.atoms.clipboardContent)
	xproto.ConvertSelection(w.conn, w.xw, w.atoms.clipboard, w.atoms.utf8string, w.atoms.clipboardContent, xproto.TimeCurrentTime)
}

func (w *x11Window) WriteClipboard(mime string, s []byte) {
	w.clipboard.content = s
	xproto.SetSelectionOwner(w.conn, w.xw, w.atoms.clipboard, xproto.TimeCurrentTime)
	xproto.SetSelectionOwner(w.conn, w.xw, w.atoms.primary, xproto.TimeCurrentTime)
}

func (w *x11Window) Configure(options []Option) {
	prev := w.config
	cnf := w.config
	cnf.apply(w.metric, options)
	cnf.Decorated = true
	if cnf.Decorated != prev.Decorated {
		w.config.Decorated = cnf.Decorated
	}
	switch cnf.Mode {
	case Fullscreen:
		switch prev.Mode {
		case Fullscreen:
		case Minimized:
			w.raise()
			fallthrough
		default:
			w.config.Mode = Fullscreen
			w.sendWMStateEvent(_NET_WM_STATE_ADD, w.atoms.wmStateFullscreen, 0)
		}
	case Minimized:
		switch prev.Mode {
		case Minimized, Fullscreen:
		default:
			w.config.Mode = Minimized
			// IconicState, as XIconifyWindow sends it.
			w.sendRootMessage(w.atoms.wmChangeState, 3, 0, 0, 0)
		}
	case Maximized:
		switch prev.Mode {
		case Fullscreen:
		case Minimized:
			w.raise()
			fallthrough
		default:
			w.config.Mode = Maximized
			w.sendWMStateEvent(_NET_WM_STATE_ADD, w.atoms.wmStateMaximizedHorz, w.atoms.wmStateMaximizedVert)
			w.setTitle(prev, cnf)
		}
	case Windowed:
		switch prev.Mode {
		case Fullscreen:
			w.config.Mode = Windowed
			// The window manager restores the size from before.
			w.sendWMStateEvent(_NET_WM_STATE_REMOVE, w.atoms.wmStateFullscreen, 0)
		case Minimized:
			w.config.Mode = Windowed
			w.raise()
		case Maximized:
			w.config.Mode = Windowed
			w.sendWMStateEvent(_NET_WM_STATE_REMOVE, w.atoms.wmStateMaximizedHorz, w.atoms.wmStateMaximizedVert)
		}
		w.setTitle(prev, cnf)
		if prev.Size != cnf.Size {
			w.config.Size = cnf.Size
			w.resize(cnf.Size)
		}
		if prev.MinSize != cnf.MinSize || prev.MaxSize != cnf.MaxSize {
			w.config.MinSize, w.config.MaxSize = cnf.MinSize, cnf.MaxSize
			w.setSizeHints(cnf.MinSize, cnf.MaxSize)
		}
	}
	w.ProcessEvent(ConfigEvent{Config: w.config})
}

func (w *x11Window) resize(sz image.Point) {
	xproto.ConfigureWindow(w.conn, w.xw, xproto.ConfigWindowWidth|xproto.ConfigWindowHeight,
		[]uint32{uint32(sz.X), uint32(sz.Y)})
}

// setSizeHints writes WM_NORMAL_HINTS, the XSizeHints structure.
func (w *x11Window) setSizeHints(min, max image.Point) {
	const pMinSize, pMaxSize = 1 << 4, 1 << 5
	var hints [18]uint32
	if min != (image.Point{}) {
		hints[0] |= pMinSize
		hints[5], hints[6] = uint32(min.X), uint32(min.Y)
	}
	if max != (image.Point{}) {
		hints[0] |= pMaxSize
		hints[7], hints[8] = uint32(max.X), uint32(max.Y)
	}
	buf := make([]byte, 4*len(hints))
	for i, v := range hints {
		binary.LittleEndian.PutUint32(buf[4*i:], v)
	}
	xproto.ChangeProperty(w.conn, xproto.PropModeReplace, w.xw, xproto.AtomWmNormalHints,
		xproto.AtomWmSizeHints, 32, uint32(len(hints)), buf)
}

func (w *x11Window) setTitle(prev, cnf Config) {
	if prev.Title == cnf.Title {
		return
	}
	t := []byte(cnf.Title)
	xproto.ChangeProperty(w.conn, xproto.PropModeReplace, w.xw, xproto.AtomWmName, xproto.AtomString, 8, uint32(len(t)), t)
	xproto.ChangeProperty(w.conn, xproto.PropModeReplace, w.xw, w.atoms.wmName, w.atoms.utf8string, 8, uint32(len(t)), t)
}

func (w *x11Window) Perform(acts system.Action) {
	walkActions(acts, func(a system.Action) {
		switch a {
		case system.ActionCenter:
			w.center()
		case system.ActionRaise:
			w.raise()
		}
	})
	if acts&system.ActionClose != 0 {
		w.close()
	}
}

func (w *x11Window) center() {
	sz := w.config.Size
	x := (int(w.screen.WidthInPixels) - sz.X) / 2
	y := (int(w.screen.HeightInPixels) - sz.Y) / 2
	xproto.ConfigureWindow(w.conn, w.xw,
		xproto.ConfigWindowX|xproto.ConfigWindowY|xproto.ConfigWindowWidth|xproto.ConfigWindowHeight,
		[]uint32{uint32(int32(x)), uint32(int32(y)), uint32(sz.X), uint32(sz.Y)})
}

func (w *x11Window) raise() {
	w.sendRootMessage(w.atoms.wmActiveWindow, 0, 0, 0, 0)
	xproto.ConfigureWindow(w.conn, w.xw, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
	xproto.MapWindow(w.conn, w.xw)
}

// sendRootMessage sends a client message about the window to the root
// window, as window managers expect.
func (w *x11Window) sendRootMessage(typ xproto.Atom, d0, d1, d2, d3 uint32) {
	ev := xproto.ClientMessageEvent{
		Format: 32,
		Window: w.xw,
		Type:   typ,
		Data:   xproto.ClientMessageDataUnionData32New([]uint32{d0, d1, d2, d3, 0}),
	}
	xproto.SendEvent(w.conn, false, w.screen.Root,
		xproto.EventMaskSubstructureNotify|xproto.EventMaskSubstructureRedirect, string(ev.Bytes()))
}

// action is one of _NET_WM_STATE_REMOVE, _NET_WM_STATE_ADD.
func (w *x11Window) sendWMStateEvent(action uint32, atom1, atom2 xproto.Atom) {
	w.sendRootMessage(w.atoms.wmState, action, uint32(atom1), uint32(atom2), 1)
}

// glyphs of the X cursor font for the cursors Gio names.
var xCursorGlyph = map[string]uint16{
	"left_ptr": 68, "xterm": 152, "hand2": 60, "hand1": 58, "crosshair": 34,
	"fleur": 52, "sb_h_double_arrow": 108, "sb_v_double_arrow": 116,
	"watch": 150, "left_ptr_watch": 150, "top_left_corner": 134,
	"top_right_corner": 136, "bottom_left_corner": 12, "bottom_right_corner": 14,
	"left_side": 70, "right_side": 96, "top_side": 138, "bottom_side": 16,
	"crossed_circle": 0, "move": 52, "vertical-text": 152,
	"fd_double_arrow": 108, "bd_double_arrow": 108,
}

func (w *x11Window) SetCursor(cursor pointer.Cursor) {
	w.cursor = cursor
	c, ok := w.cursors[cursor]
	if !ok {
		c = w.makeCursor(cursor)
		w.cursors[cursor] = c
	}
	xproto.ChangeWindowAttributes(w.conn, w.xw, xproto.CwCursor, []uint32{uint32(c)})
}

func (w *x11Window) makeCursor(cursor pointer.Cursor) xproto.Cursor {
	id, err := xproto.NewCursorId(w.conn)
	if err != nil {
		return 0
	}
	if cursor == pointer.CursorNone {
		// An empty 1x1 pixmap hides the cursor.
		pix, err := xproto.NewPixmapId(w.conn)
		if err != nil {
			return 0
		}
		xproto.CreatePixmap(w.conn, 1, pix, xproto.Drawable(w.xw), 1, 1)
		xproto.CreateCursor(w.conn, id, pix, pix, 0, 0, 0, 0, 0, 0, 0, 0)
		xproto.FreePixmap(w.conn, pix)
		return id
	}
	glyph, ok := xCursorGlyph[xCursor[cursor]]
	if !ok {
		glyph = 68
	}
	if w.cursorFnt == 0 {
		f, err := xproto.NewFontId(w.conn)
		if err != nil {
			return 0
		}
		xproto.OpenFont(w.conn, f, uint16(len("cursor")), "cursor")
		w.cursorFnt = f
	}
	xproto.CreateGlyphCursor(w.conn, id, w.cursorFnt, w.cursorFnt, glyph, glyph+1,
		0, 0, 0, 0xffff, 0xffff, 0xffff)
	return id
}

func (w *x11Window) ShowTextInput(show bool)      {}
func (w *x11Window) SetInputHint(_ key.InputHint) {}
func (w *x11Window) EditorStateChanged(old, new editorState) {
	if shouldCancelComposition(old, new) {
		w.ibus.Reset()
		w.fcitx.Reset()
		w.w.SetComposingRegion(key.Range{Start: -1, End: -1})
	}
}

// close asks the event loop to process a close request.
func (w *x11Window) close() {
	ev := xproto.ClientMessageEvent{
		Format: 32,
		Window: w.xw,
		Type:   w.atoms.protocols,
		Data:   xproto.ClientMessageDataUnionData32New([]uint32{uint32(w.atoms.evDelWindow), 0, 0, 0, 0}),
	}
	xproto.SendEvent(w.conn, false, w.xw, xproto.EventMaskNoEvent, string(ev.Bytes()))
}

func (w *x11Window) ProcessEvent(e event.Event) { w.w.ProcessEvent(e) }

func (w *x11Window) shutdown(err error) {
	w.ProcessEvent(X11ViewEvent{})
	w.ProcessEvent(DestroyEvent{Err: err})
	w.destroy()
}

func (w *x11Window) Event() event.Event {
	w.loop.enter()
	for {
		if w.delivered != nil {
			e := w.delivered
			w.delivered = nil
			if !e.abort {
				w.shutdown(nil)
			}
		}
		evt, ok := w.w.nextEvent()
		if !ok {
			w.dispatch()
			continue
		}
		if e, ok := evt.(*ClosingEvent); ok && e == w.closing {
			w.delivered = w.closing
			w.closing = nil
		}
		return evt
	}
}

// Run runs f on the event loop's goroutine. Window.Option and
// Window.Perform may be called from any goroutine, but Xlib and the window
// state belong to the loop, which may be blocked waiting for events: a
// call from elsewhere is queued and the loop is woken to run it.
func (w *x11Window) Run(f func()) {
	if w.loop.onLoop() {
		f()
		return
	}
	w.dispatchFns <- f
	w.invalidate()
}

func (w *x11Window) Frame(frame *op.Ops) { w.w.ProcessFrame(frame, nil) }

func (w *x11Window) Invalidate() {
	select {
	case w.wakeups <- struct{}{}:
	default:
	}
	w.invalidate()
}

func (w *x11Window) invalidate() {
	select {
	case w.notify <- struct{}{}:
	default:
	}
}

func (w *x11Window) dispatch() {
	if w.closed {
		// Only Invalidate can wake us up.
		<-w.wakeups
		w.w.Invalidate()
		return
	}
	select {
	case <-w.wakeups:
		w.w.Invalidate()
	default:
	}
	w.runDispatchFns()
	syn := w.handlePending()
	if w.closed {
		return
	}
	anim := false
	if !syn {
		anim = w.animating
		if !anim {
			// Wait for an X event or a Gio notification.
			select {
			case ev, ok := <-w.events:
				if !ok {
					w.shutdown(errors.New("x11: connection to the X server closed"))
					return
				}
				syn = w.handleEvent(ev)
				syn = w.handlePending() || syn
				if w.closed {
					return
				}
			case <-w.notify:
			}
		}
	}
	// Clear notifications.
	select {
	case <-w.notify:
	default:
	}
	if (anim || syn) && w.config.Size.X != 0 && w.config.Size.Y != 0 {
		w.ProcessEvent(frameEvent{
			FrameEvent: FrameEvent{
				Now:    time.Now(),
				Size:   w.config.Size,
				Metric: w.metric,
			},
			Sync: syn,
		})
	}
}

func (w *x11Window) destroy() {
	if w.closed {
		return
	}
	w.closed = true
	w.ibus.Stop()
	w.fcitx.Stop()
	w.fcitx = nil
	xproto.DestroyWindow(w.conn, w.xw)
	w.conn.Close()
}

// handlePending handles the events already received, without waiting,
// and reports whether the window needs to be redrawn.
func (w *x11Window) handlePending() bool {
	redraw := false
	for {
		select {
		case ev, ok := <-w.events:
			if !ok {
				w.shutdown(errors.New("x11: connection to the X server closed"))
				return false
			}
			if w.handleEvent(ev) {
				redraw = true
			}
			if w.closed {
				return false
			}
		default:
			return redraw
		}
	}
}

// handleEvent reports whether the window needs to be redrawn.
func (w *x11Window) handleEvent(xev xgb.Event) bool {
	switch e := xev.(type) {
	case xproto.KeyPressEvent:
		w.key(e.Detail, e.State, key.Press, e.Time)
	case xproto.KeyReleaseEvent:
		w.key(e.Detail, e.State, key.Release, e.Time)
	case xproto.ButtonPressEvent:
		w.button(e.Detail, e.State, e.EventX, e.EventY, e.Time, true)
	case xproto.ButtonReleaseEvent:
		w.button(e.Detail, e.State, e.EventX, e.EventY, e.Time, false)
	case xproto.MotionNotifyEvent:
		w.mods = e.State
		w.ProcessEvent(pointer.Event{
			Kind:      pointer.Move,
			Source:    pointer.Mouse,
			Buttons:   w.pointerBtns,
			Position:  f32.Point{X: float32(e.EventX), Y: float32(e.EventY)},
			Time:      time.Duration(e.Time) * time.Millisecond,
			Modifiers: w.modifiers(),
		})
	case xproto.ExposeEvent:
		// Redraw only on the last expose event.
		return e.Count == 0
	case xproto.FocusInEvent:
		w.config.Focused = true
		w.ProcessEvent(ConfigEvent{Config: w.config})
		w.ibus.Focused(true)
		w.fcitx.Focused(true)
	case xproto.FocusOutEvent:
		w.config.Focused = false
		w.ProcessEvent(ConfigEvent{Config: w.config})
		w.ibus.Focused(false)
		w.fcitx.Focused(false)
	case xproto.ConfigureNotifyEvent:
		if sz := image.Pt(int(e.Width), int(e.Height)); sz != w.config.Size {
			w.config.Size = sz
			w.ProcessEvent(ConfigEvent{Config: w.config})
		}
	case xproto.MappingNotifyEvent:
		w.loadKeymap()
	case xproto.SelectionNotifyEvent:
		if e.Property != w.atoms.clipboardContent || e.Selection != w.atoms.clipboard {
			break
		}
		r, err := xproto.GetProperty(w.conn, false, w.xw, e.Property, xproto.GetPropertyTypeAny, 0, 1<<24).Reply()
		if err != nil {
			break
		}
		if r.Type == w.atoms.incr {
			// A large paste arrives in parts: each time the property is
			// deleted, the owner writes the next part, and an empty part
			// ends it.
			w.clipboard.reading = true
			w.clipboard.incoming = w.clipboard.incoming[:0]
			xproto.DeleteProperty(w.conn, w.xw, e.Property)
			break
		}
		if r.Format != 8 || r.Type != w.atoms.utf8string {
			break
		}
		w.deliverPaste(string(r.Value))
	case xproto.PropertyNotifyEvent:
		w.propertyChanged(e)
	case xproto.SelectionRequestEvent:
		w.selectionRequest(e)
	case xproto.ClientMessageEvent:
		if e.Format == 32 && xproto.Atom(e.Data.Data32[0]) == w.atoms.evDelWindow {
			if w.closing != nil {
				return true
			}
			c := &ClosingEvent{}
			w.closing = c
			w.ProcessEvent(c)
			return true
		}
	}
	return false
}

func (w *x11Window) selectionRequest(e xproto.SelectionRequestEvent) {
	if (e.Selection != w.atoms.clipboard && e.Selection != w.atoms.primary) || e.Property == xproto.AtomNone {
		return
	}
	notify := func(property xproto.Atom) {
		ev := xproto.SelectionNotifyEvent{
			Time:      e.Time,
			Requestor: e.Requestor,
			Selection: e.Selection,
			Target:    e.Target,
			Property:  property,
		}
		xproto.SendEvent(w.conn, false, e.Requestor, 0, string(ev.Bytes()))
	}
	switch e.Target {
	case w.atoms.targets:
		formats := []xproto.Atom{w.atoms.targets, w.atoms.utf8string, w.atoms.plaintext, w.atoms.gtkTextBufferContents}
		buf := make([]byte, 4*len(formats))
		for i, a := range formats {
			binary.LittleEndian.PutUint32(buf[4*i:], uint32(a))
		}
		xproto.ChangeProperty(w.conn, xproto.PropModeReplace, e.Requestor, e.Property, w.atoms.atom, 32, uint32(len(formats)), buf)
		notify(e.Property)
	case w.atoms.plaintext, w.atoms.utf8string, w.atoms.gtkTextBufferContents:
		c := w.clipboard.content
		if len(c) > incrChunk {
			// Too large for one request: send it in parts. The requestor
			// deletes the property after reading each part.
			k := incrKey{e.Requestor, e.Property}
			if w.clipboard.outgoing == nil {
				w.clipboard.outgoing = make(map[incrKey]*incrTransfer)
			}
			w.clipboard.outgoing[k] = &incrTransfer{data: c, target: e.Target}
			if e.Requestor != w.xw {
				// Our own window already reports property changes.
				xproto.ChangeWindowAttributes(w.conn, e.Requestor, xproto.CwEventMask, []uint32{xproto.EventMaskPropertyChange})
			}
			var size [4]byte
			binary.LittleEndian.PutUint32(size[:], uint32(len(c)))
			xproto.ChangeProperty(w.conn, xproto.PropModeReplace, e.Requestor, e.Property, w.atoms.incr, 32, 1, size[:])
			notify(e.Property)
			return
		}
		xproto.ChangeProperty(w.conn, xproto.PropModeReplace, e.Requestor, e.Property, e.Target, 8, uint32(len(c)), c)
		notify(e.Property)
	default:
		// Refuse the format, or the requestor waits for an answer.
		notify(xproto.AtomNone)
	}
}

// incrChunk is the size of each part of a large clipboard transfer. A
// request may be at most 256 KiB without the BIG-REQUESTS extension.
const incrChunk = 64 << 10

type incrKey struct {
	window   xproto.Window
	property xproto.Atom
}

type incrTransfer struct {
	data   []byte
	target xproto.Atom
}

func (w *x11Window) propertyChanged(e xproto.PropertyNotifyEvent) {
	switch {
	case e.Window == w.xw && e.Atom == w.atoms.clipboardContent && e.State == xproto.PropertyNewValue && w.clipboard.reading:
		r, err := xproto.GetProperty(w.conn, true, w.xw, e.Atom, xproto.GetPropertyTypeAny, 0, 1<<24).Reply()
		if err != nil {
			w.clipboard.reading = false
			return
		}
		if len(r.Value) == 0 {
			w.clipboard.reading = false
			str := string(w.clipboard.incoming)
			w.clipboard.incoming = nil
			w.deliverPaste(str)
			return
		}
		w.clipboard.incoming = append(w.clipboard.incoming, r.Value...)
	case e.State == xproto.PropertyDelete:
		k := incrKey{e.Window, e.Atom}
		t, ok := w.clipboard.outgoing[k]
		if !ok {
			return
		}
		n := min(len(t.data), incrChunk)
		xproto.ChangeProperty(w.conn, xproto.PropModeReplace, e.Window, e.Atom, t.target, 8, uint32(n), t.data[:n])
		t.data = t.data[n:]
		if n == 0 {
			// The empty part ends the transfer.
			delete(w.clipboard.outgoing, k)
			if e.Window != w.xw {
				xproto.ChangeWindowAttributes(w.conn, e.Window, xproto.CwEventMask, []uint32{0})
			}
		}
	}
}

func (w *x11Window) deliverPaste(str string) {
	w.ProcessEvent(transfer.DataEvent{
		Type: "application/text",
		Open: func() io.ReadCloser {
			return io.NopCloser(strings.NewReader(str))
		},
	})
}

func (w *x11Window) button(btn xproto.Button, state uint16, x, y int16, t xproto.Timestamp, press bool) {
	w.mods = state
	ev := pointer.Event{
		Kind:      pointer.Press,
		Source:    pointer.Mouse,
		Position:  f32.Point{X: float32(x), Y: float32(y)},
		Time:      time.Duration(t) * time.Millisecond,
		Modifiers: w.modifiers(),
	}
	if !press {
		ev.Kind = pointer.Release
	}
	var b pointer.Buttons
	const scrollScale = 10
	switch btn {
	case 1:
		b = pointer.ButtonPrimary
	case 2:
		b = pointer.ButtonTertiary
	case 3:
		b = pointer.ButtonSecondary
	case 4, 5, 6, 7:
		if !press {
			return
		}
		ev.Kind = pointer.Scroll
		d := float32(scrollScale)
		if btn == 4 || btn == 6 {
			d = -d
		}
		if btn >= 6 || ev.Modifiers == key.ModShift {
			ev.Scroll.X = d
		} else {
			ev.Scroll.Y = d
		}
	default:
		return
	}
	if ev.Kind != pointer.Scroll {
		if press {
			w.pointerBtns |= b
		} else {
			w.pointerBtns &^= b
		}
	}
	ev.Buttons = w.pointerBtns
	w.ProcessEvent(ev)
}

// Core protocol modifier masks.
const (
	xShiftMask   = 1 << 0
	xLockMask    = 1 << 1
	xControlMask = 1 << 2
	xMod1Mask    = 1 << 3 // Alt
	xMod2Mask    = 1 << 4 // Num Lock
	xMod4Mask    = 1 << 6 // Super
)

func (w *x11Window) modifiers() key.Modifiers { return coreModifiers(uint32(w.mods)) }

func (w *x11Window) loadKeymap() {
	min, max := w.setup.MinKeycode, w.setup.MaxKeycode
	r, err := xproto.GetKeyboardMapping(w.conn, min, byte(max-min+1)).Reply()
	if err != nil {
		return
	}
	w.keymap.min = min
	w.keymap.perCode = int(r.KeysymsPerKeycode)
	w.keymap.syms = r.Keysyms
	w.keymap.numLock, w.keymap.level3, w.keymap.modeSwitch = xMod2Mask, 0, 0
	m, err := xproto.GetModifierMapping(w.conn).Reply()
	if err != nil || m.KeycodesPerModifier == 0 {
		return
	}
	per := int(m.KeycodesPerModifier)
	for mod := 0; mod < 8 && (mod+1)*per <= len(m.Keycodes); mod++ {
		for _, code := range m.Keycodes[mod*per : (mod+1)*per] {
			if code == 0 {
				continue
			}
			i := (int(code) - int(min)) * w.keymap.perCode
			if i < 0 || i+w.keymap.perCode > len(w.keymap.syms) {
				continue
			}
			for _, sym := range w.keymap.syms[i : i+w.keymap.perCode] {
				switch sym {
				case 0xff7f: // Num_Lock
					w.keymap.numLock = 1 << mod
				case 0xfe03: // ISO_Level3_Shift
					w.keymap.level3 = 1 << mod
				case 0xff7e: // Mode_switch
					w.keymap.modeSwitch = 1 << mod
				}
			}
		}
	}
}

// keysym returns the keysym of a keycode under the modifier state, as the
// core protocol defines it: the second symbol with Shift, and upper case
// letters with Caps Lock.
func (w *x11Window) keysym(code xproto.Keycode, state uint16) uint32 {
	n := w.keymap.perCode
	i := (int(code) - int(w.keymap.min)) * n
	if n == 0 || i < 0 || i+n > len(w.keymap.syms) {
		return 0
	}
	syms := w.keymap.syms[i : i+n]
	// The core keymap lists the first group's two levels, the second
	// group's two levels, then the first group's third and fourth levels.
	// The second group, for layouts such as Cyrillic or Greek next to
	// Latin, is chosen by Mode_switch or by the group in bit 13 of the
	// state; AltGr selects the third level, as for @ and € on a German
	// keyboard.
	col := 0
	switch {
	case w.keymap.level3 != 0 && state&w.keymap.level3 != 0 && n >= 5 && syms[4] != 0:
		col = 4
	case ((state>>13)&3 > 0 || (w.keymap.modeSwitch != 0 && state&w.keymap.modeSwitch != 0)) && n >= 3 && syms[2] != 0:
		col = 2
	}
	if col > 0 {
		syms = syms[col:]
		if len(syms) > 2 {
			syms = syms[:2]
		}
		if len(syms) == 2 && syms[1] == 0 {
			syms = syms[:1]
		}
	}
	lower := uint32(syms[0])
	upper := lower
	if len(syms) > 1 && syms[1] != 0 {
		upper = uint32(syms[1])
	} else if r := keysymRune(lower); r != 0 && unicode.IsLower(r) {
		upper = uint32(unicode.ToUpper(r))
	}
	// Keypad keys follow Num Lock.
	if 0xff80 <= upper && upper <= 0xffbd {
		if state&w.keymap.numLock != 0 && state&xShiftMask == 0 {
			return upper
		}
		return lower
	}
	shift := state&xShiftMask != 0
	if state&xLockMask != 0 {
		if r := keysymRune(lower); r != 0 && unicode.IsLetter(r) {
			shift = !shift
		}
	}
	if shift {
		return upper
	}
	return lower
}

func (w *x11Window) key(code xproto.Keycode, state uint16, ks key.State, t xproto.Timestamp) {
	w.mods = state
	sym := w.keysym(code, state)
	handled := false
	if w.fcitx != nil {
		// Fcitx takes X keycodes, and wants releases too.
		handled = w.fcitx.ProcessKey(sym, uint32(code), uint32(state), ks == key.Release, uint32(t))
	} else if ks == key.Press {
		// IBus takes evdev keycodes, which are X keycodes minus 8.
		handled = w.ibus.ProcessKey(sym, uint32(code)-8, uint32(state))
	}
	// Text that the input method committed for this key comes before the
	// key itself.
	w.runDispatchFns()
	if handled {
		if ks == key.Press {
			w.updateIMECursor()
		}
		return
	}
	w.keySym(sym, state, ks)
}

// keySym delivers a key that no input method took.
func (w *x11Window) keySym(sym uint32, state uint16, ks key.State) {
	w.mods = state
	if name, ok := keysymName(sym); ok {
		e := key.Event{Name: name, Modifiers: w.modifiers(), State: ks}
		if sym == 0xfe20 { // ISO_Left_Tab
			e.Modifiers |= key.ModShift
		}
		w.ProcessEvent(e)
	}
	if ks != key.Press || w.modifiers()&(key.ModCtrl|key.ModAlt|key.ModSuper) != 0 {
		return
	}
	if mark, ok := deadKeys[sym]; ok {
		if w.dead == mark {
			// Pressing a dead key twice types its accent.
			w.dead = 0
			w.insert(spacingAccent(mark))
		} else {
			w.dead = mark
		}
		return
	}
	r := keysymRune(sym)
	if r == 0 || !unicode.IsPrint(r) {
		return
	}
	if mark := w.dead; mark != 0 {
		w.dead = 0
		if r == ' ' {
			w.insert(spacingAccent(mark))
			return
		}
		if c := norm.NFC.String(string([]rune{r, mark})); utf8.RuneCountInString(c) == 1 {
			w.w.EditorInsert(c)
			return
		}
		w.insert(spacingAccent(mark))
	}
	w.insert(r)
}

func (w *x11Window) insert(r rune) {
	var buf [utf8.UTFMax]byte
	n := utf8.EncodeRune(buf[:], r)
	w.w.EditorInsert(string(buf[:n]))
}

// updateIMECursor tells the input method where the caret is, in root
// window coordinates, so it can place its candidate window.
func (w *x11Window) updateIMECursor() {
	sel := w.w.EditorState().Selection
	top := sel.Transform.Transform(sel.Caret.Pos.Add(f32.Pt(0, -sel.Caret.Ascent)))
	bottom := sel.Transform.Transform(sel.Caret.Pos.Add(f32.Pt(0, sel.Caret.Descent)))
	pos := image.Rectangle{
		Min: image.Pt(int(top.X+.5), int(top.Y+.5)),
		Max: image.Pt(int(bottom.X+.5), int(bottom.Y+.5)),
	}
	if pos.Max.Y <= pos.Min.Y {
		pos.Max.Y = pos.Min.Y + 1
	}
	if pos.Max.X <= pos.Min.X {
		pos.Max.X = pos.Min.X + 1
	}
	if r, err := xproto.TranslateCoordinates(w.conn, w.xw, w.screen.Root, 0, 0).Reply(); err == nil {
		pos = pos.Add(image.Pt(int(r.DstX), int(r.DstY)))
	}
	w.ibus.SetCursorLocation(pos)
	w.fcitx.SetCursorLocation(pos)
}

// runDispatchFns runs the functions queued by Run and by input methods.
func (w *x11Window) runDispatchFns() {
	for {
		select {
		case fn := <-w.dispatchFns:
			fn()
		default:
			return
		}
	}
}

type ibusEventHandler x11Window

// ForwardKey delivers a key that the input method passed back.
func (h *ibusEventHandler) ForwardKey(sym, state uint32, release bool) {
	w := (*x11Window)(h)
	ks := key.Press
	if release {
		ks = key.Release
	}
	select {
	case w.dispatchFns <- func() { w.keySym(sym, uint16(state), ks) }:
		w.invalidate()
	default:
	}
}

// Event receives text from the input method. It runs on the D-Bus
// goroutine, so it hands the work to the window's event loop; blocking
// here would deadlock the next key press.
func (h *ibusEventHandler) Event(new string, sel key.Range, visible, preedit bool) {
	w := (*x11Window)(h)
	handle := func() {
		state := w.w.EditorState()
		rng := imeRange(state)
		if rng.Start != rng.End || new != "" {
			w.w.EditorReplace(rng, new)
		}
		end := rng.Start + utf8.RuneCountInString(new)
		if preedit && visible {
			rng.End = end
			w.w.SetComposingRegion(rng)
			if sel.Start < 0 || sel.End < 0 {
				w.w.SetEditorSelection(key.Range{Start: rng.End, End: rng.End})
			} else {
				w.w.SetEditorSelection(key.Range{Start: rng.Start + sel.Start, End: rng.Start + sel.End})
			}
		} else {
			w.w.SetComposingRegion(key.Range{Start: -1, End: -1})
			w.w.SetEditorSelection(key.Range{Start: end, End: end})
		}
	}
	select {
	case w.dispatchFns <- handle:
		w.invalidate()
	default:
	}
}

func (w *x11Window) atom(name string) xproto.Atom {
	r, err := xproto.InternAtom(w.conn, false, uint16(len(name)), name).Reply()
	if err != nil {
		return xproto.AtomNone
	}
	return r.Atom
}

var x11EGLPlatform sync.Once

func newX11Window(gioWin *callbacks, options []Option) error {
	conn, err := xgb.NewConn()
	if err != nil {
		return errors.New("x11: cannot connect to the X server")
	}
	// EGL draws into the window through its own connection; make it pick
	// the X11 platform even in a Wayland session that sets $DISPLAY.
	x11EGLPlatform.Do(func() {
		if os.Getenv("EGL_PLATFORM") == "" {
			os.Setenv("EGL_PLATFORM", "x11")
		}
	})
	setup := xproto.Setup(conn)
	screen := setup.DefaultScreen(conn)

	w := &x11Window{
		w: gioWin, conn: conn, setup: setup, screen: screen,
		events:      make(chan xgb.Event, 256),
		wakeups:     make(chan struct{}, 1),
		notify:      make(chan struct{}, 1),
		dispatchFns: make(chan func(), 20),
		cursors:     make(map[pointer.Cursor]xproto.Cursor),
	}
	ppsp := w.detectUIScale()
	w.metric = unit.Metric{PxPerDp: ppsp, PxPerSp: ppsp}
	var cnf Config
	cnf.apply(w.metric, options)
	w.config = Config{Size: cnf.Size}

	xw, err := xproto.NewWindowId(conn)
	if err != nil {
		conn.Close()
		return err
	}
	w.xw = xw
	mask := uint32(xproto.EventMaskExposure | xproto.EventMaskFocusChange |
		xproto.EventMaskKeyPress | xproto.EventMaskKeyRelease |
		xproto.EventMaskButtonPress | xproto.EventMaskButtonRelease |
		xproto.EventMaskPointerMotion | xproto.EventMaskStructureNotify |
		xproto.EventMaskPropertyChange)
	if err := xproto.CreateWindowChecked(conn, xproto.WindowClassCopyFromParent, xw, screen.Root,
		0, 0, uint16(cnf.Size.X), uint16(cnf.Size.Y), 0, xproto.WindowClassInputOutput, screen.RootVisual,
		xproto.CwBackPixmap|xproto.CwOverrideRedirect|xproto.CwEventMask,
		[]uint32{xproto.BackPixmapNone, 0, mask}).Check(); err != nil {
		conn.Close()
		return err
	}
	w.w.SetDriver(w)
	w.loadKeymap()

	a := &w.atoms
	a.utf8string = w.atom("UTF8_STRING")
	a.plaintext = w.atom("text/plain;charset=utf-8")
	a.gtkTextBufferContents = w.atom("GTK_TEXT_BUFFER_CONTENTS")
	a.evDelWindow = w.atom("WM_DELETE_WINDOW")
	a.protocols = w.atom("WM_PROTOCOLS")
	a.clipboard = w.atom("CLIPBOARD")
	a.primary = w.atom("PRIMARY")
	a.clipboardContent = w.atom("CLIPBOARD_CONTENT")
	a.atom = w.atom("ATOM")
	a.targets = w.atom("TARGETS")
	a.wmName = w.atom("_NET_WM_NAME")
	a.wmState = w.atom("_NET_WM_STATE")
	a.wmStateFullscreen = w.atom("_NET_WM_STATE_FULLSCREEN")
	a.wmActiveWindow = w.atom("_NET_ACTIVE_WINDOW")
	a.wmStateMaximizedHorz = w.atom("_NET_WM_STATE_MAXIMIZED_HORZ")
	a.wmStateMaximizedVert = w.atom("_NET_WM_STATE_MAXIMIZED_VERT")
	a.wmChangeState = w.atom("WM_CHANGE_STATE")
	a.incr = w.atom("INCR")

	// WM_HINTS with the input hint, so window managers give the window
	// keyboard focus.
	hints := make([]byte, 9*4)
	binary.LittleEndian.PutUint32(hints[0:], 1) // InputHint
	binary.LittleEndian.PutUint32(hints[4:], 1) // input = True
	xproto.ChangeProperty(conn, xproto.PropModeReplace, xw, xproto.AtomWmHints, xproto.AtomWmHints, 32, 9, hints)
	class := []byte(ID + "\x00" + ID + "\x00")
	xproto.ChangeProperty(conn, xproto.PropModeReplace, xw, xproto.AtomWmClass, xproto.AtomString, 8, uint32(len(class)), class)
	prot := make([]byte, 4)
	binary.LittleEndian.PutUint32(prot, uint32(a.evDelWindow))
	xproto.ChangeProperty(conn, xproto.PropModeReplace, xw, a.protocols, xproto.AtomAtom, 32, 1, prot)

	go func() {
		for {
			ev, err := conn.WaitForEvent()
			if ev == nil && err == nil {
				close(w.events)
				return
			}
			if ev != nil {
				w.events <- ev
				w.invalidate()
			}
		}
	}()

	switch {
	case fcitx.Wanted():
		w.fcitx = fcitx.Start(ID, (*ibusEventHandler)(w))
	case strings.Contains(os.Getenv("XMODIFIERS"), "@im=ibus"):
		w.ibus, _ = ibus.Start(os.Getenv("DISPLAY"), (*ibusEventHandler)(w))
	}

	xproto.MapWindow(conn, xw)
	w.Configure(options)
	w.ProcessEvent(X11ViewEvent{Window: uintptr(xw)})
	return nil
}

// detectUIScale reads Xft.dpi from the RESOURCE_MANAGER property of the
// root window, where desktops store it, or returns 1.
func (w *x11Window) detectUIScale() float32 {
	const defaultDesktopDPI = 96
	r, err := xproto.GetProperty(w.conn, false, w.screen.Root, xproto.AtomResourceManager,
		xproto.AtomString, 0, 1<<16).Reply()
	if err != nil {
		return 1
	}
	for _, line := range strings.Split(string(r.Value), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(k) != "Xft.dpi" {
			continue
		}
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 32); err == nil {
			return float32(f) / defaultDesktopDPI
		}
	}
	return 1
}

var _ = unsafe.Pointer(nil)
