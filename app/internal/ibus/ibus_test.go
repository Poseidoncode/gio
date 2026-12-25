// SPDX-License-Identifier: Unlicense OR MIT

//go:build !js && !windows

package ibus

import (
	"bufio"
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"
	"github.com/godbus/dbus/v5"
)

type recorder struct{ ch chan string }

func (r *recorder) Event(new string, sel key.Range, visible, preedit bool) { r.ch <- new }

// serve plays IBus: every key is handled and commits "x" before the reply.
func serve(c net.Conn) {
	defer c.Close()
	in := bufio.NewReader(c)
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimLeft(line, "\x00")
		reply := "REJECTED EXTERNAL\r\n"
		if strings.HasPrefix(line, "BEGIN") {
			break
		} else if strings.HasPrefix(line, "AUTH EXTERNAL") {
			reply = "OK 1234\r\n"
		} else if strings.HasPrefix(line, "NEGOTIATE") {
			reply = "ERROR\r\n"
		}
		c.Write([]byte(reply))
	}
	for {
		call, err := dbus.DecodeMessage(in)
		if err != nil {
			return
		}
		reply := &dbus.Message{Type: dbus.TypeMethodReply, Headers: map[dbus.HeaderField]dbus.Variant{dbus.FieldReplySerial: dbus.MakeVariant(call.Serial())}}
		member, _ := call.Headers[dbus.FieldMember].Value().(string)
		switch member {
		case "Hello":
			reply.Body = []any{":1.1"}
		case "CreateInputContext":
			reply.Body = []any{"/org/freedesktop/IBus/InputContext_1"}
		case "ProcessKeyEvent":
			reply.Body = []any{true}
			txt := struct {
				Name string
				Att  map[string]dbus.Variant
				Text string
				V    dbus.Variant
			}{"IBusText", map[string]dbus.Variant{}, "x", dbus.MakeVariant("")}
			sig := &dbus.Message{Type: dbus.TypeSignal, Headers: map[dbus.HeaderField]dbus.Variant{
				dbus.FieldPath:      dbus.MakeVariant(dbus.ObjectPath("/org/freedesktop/IBus/InputContext_1")),
				dbus.FieldInterface: dbus.MakeVariant(inputContextIface),
				dbus.FieldMember:    dbus.MakeVariant("CommitText"),
			}, Body: []any{dbus.MakeVariant(txt)}}
			sig.Headers[dbus.FieldSignature] = dbus.MakeVariant(dbus.SignatureOf(sig.Body...))
			sig.EncodeTo(c, binary.LittleEndian)
		}
		if len(reply.Body) > 0 {
			reply.Headers[dbus.FieldSignature] = dbus.MakeVariant(dbus.SignatureOf(reply.Body...))
		}
		reply.EncodeTo(c, binary.LittleEndian)
	}
}

// TestCommitBeforeReply checks that text sent before the reply to the key is
// delivered, also for the first key after a reset.
func TestCommitBeforeReply(t *testing.T) {
	// t.TempDir may be too long for a socket.
	dir, err := os.MkdirTemp("", "ibus")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Skip(err)
	}
	defer l.Close()
	go func() {
		if c, err := l.Accept(); err == nil {
			serve(c)
		}
	}()
	r := &recorder{ch: make(chan string, 10)}
	ib, err := startWithAddr("unix:path="+sock, r)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		if i == 3 {
			ib.Reset()
		}
		ib.ProcessKey('a', 30, 0)
		select {
		case s := <-r.ch:
			if s != "x" {
				t.Errorf("key %d: got text %q, expected %q", i, s, "x")
			}
		case <-time.After(5 * time.Second):
			t.Errorf("key %d: text was lost", i)
		}
	}
}
