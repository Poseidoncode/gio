// SPDX-License-Identifier: Unlicense OR MIT

//go:build linux && !android

package fcitx

import (
	"bufio"
	"encoding/binary"
	"net"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"

	"gioui.org/io/key"
)

// recorder records committed text. It has no lock, so that the race
// detector notices text that arrives after ProcessKey has returned.
type recorder struct {
	text string
}

func (r *recorder) Event(new string, sel key.Range, visible, preedit bool) {
	r.text += new
}

func (r *recorder) ForwardKey(sym, state uint32, release bool) {}

const testPath = dbus.ObjectPath("/ic")

// serveFcitx plays the bus and Fcitx on c. It commits "x" before it
// answers a key, and doesn't handle the key itself.
func serveFcitx(c net.Conn) {
	defer c.Close()
	in := bufio.NewReader(c)
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		reply := "REJECTED ANONYMOUS\r\n"
		if strings.HasPrefix(line, "BEGIN") {
			break
		} else if strings.HasPrefix(line, "AUTH ANONYMOUS") {
			reply = "OK 1234\r\n"
		}
		if _, err := c.Write([]byte(reply)); err != nil {
			return
		}
	}
	for {
		call, err := dbus.DecodeMessage(in)
		if err != nil {
			return
		}
		reply := &dbus.Message{
			Type:    dbus.TypeMethodReply,
			Headers: map[dbus.HeaderField]dbus.Variant{dbus.FieldReplySerial: dbus.MakeVariant(call.Serial())},
		}
		switch member, _ := call.Headers[dbus.FieldMember].Value().(string); member {
		case "CreateInputContext":
			reply.Body = []any{testPath, []byte{1}}
		case "ProcessKeyEvent":
			reply.Body = []any{false}
			commit := &dbus.Message{
				Type: dbus.TypeSignal,
				Headers: map[dbus.HeaderField]dbus.Variant{
					dbus.FieldPath:      dbus.MakeVariant(testPath),
					dbus.FieldInterface: dbus.MakeVariant(contextIface),
					dbus.FieldMember:    dbus.MakeVariant("CommitString"),
					dbus.FieldSignature: dbus.MakeVariant(dbus.SignatureOf("")),
				},
				Body: []any{"x"},
			}
			if err := commit.EncodeTo(c, binary.LittleEndian); err != nil {
				return
			}
		}
		if len(reply.Body) > 0 {
			reply.Headers[dbus.FieldSignature] = dbus.MakeVariant(dbus.SignatureOf(reply.Body...))
		}
		if err := reply.EncodeTo(c, binary.LittleEndian); err != nil {
			return
		}
	}
}

// TestCommitBeforeKey checks that the text Fcitx commits while it
// processes a key is delivered before ProcessKey returns, so that it can
// be inserted before the key's own text.
func TestCommitBeforeKey(t *testing.T) {
	client, server := net.Pipe()
	go serveFcitx(server)

	rec := new(recorder)
	f := &Fcitx{h: rec}
	conn, err := dbus.NewConn(client, dbus.WithSignalHandler((*signalHandler)(f)))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.Auth([]dbus.Auth{dbus.AuthAnonymous()}); err != nil {
		t.Fatal(err)
	}
	if f.start(conn, "test") == nil {
		t.Fatal("start failed")
	}
	want := ""
	for range 100 {
		if f.ProcessKey(',', 59, 0, false, 0) {
			t.Fatal("ProcessKey reported an unhandled key as handled")
		}
		want += "x"
		if rec.text != want {
			t.Fatalf("got %d commits when ProcessKey returned, want %d", len(rec.text), len(want))
		}
	}
}
