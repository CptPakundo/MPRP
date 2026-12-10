package dbus_test

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/CptPakundo/MPRP/internal/dbus"
)

func TestRoundTrip(t *testing.T) {
	meta := map[string]any{
		"xesam:title":   dbus.Variant{Sig: "s", Value: "Sample Movie (2020)"},
		"mpris:length":  dbus.Variant{Sig: "x", Value: int64(5400000000)},
		"xesam:artist":  dbus.Variant{Sig: "as", Value: []any{"Someone"}},
		"mpris:trackid": dbus.Variant{Sig: "o", Value: "/org/videolan/vlc/playlist/3"},
		"nested":        dbus.Variant{Sig: "a{sv}", Value: map[string]any{"n": dbus.Variant{Sig: "u", Value: uint32(7)}}},
	}
	m := &dbus.Message{Type: dbus.TypeMethodReturn, Serial: 9, ReplySerial: 4, Destination: ":1.5", Sender: ":1.2",
		Signature: "a{sv}ybdqnit(si)", Body: []any{meta, byte(3), true, 1.5, uint16(2), int16(-2), int32(-7), uint64(1 << 40), []any{"x", int32(1)}}}
	raw, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if raw[0] != 'l' {
		t.Fatalf("bad header %q", raw[:4])
	}
	got, err := dbus.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got.Serial != 9 || got.ReplySerial != 4 || got.Destination != ":1.5" || got.Sender != ":1.2" || got.Signature != m.Signature {
		t.Errorf("header: %+v", got)
	}
	wantMeta := map[string]any{
		"xesam:title": "Sample Movie (2020)", "mpris:length": int64(5400000000), "xesam:artist": []any{"Someone"},
		"mpris:trackid": "/org/videolan/vlc/playlist/3", "nested": map[string]any{"n": uint32(7)},
	}
	want := []any{wantMeta, byte(3), true, 1.5, uint16(2), int16(-2), int32(-7), uint64(1 << 40), []any{"x", int32(1)}}
	if !reflect.DeepEqual(got.Body, want) {
		t.Errorf("body:\n got %#v\nwant %#v", got.Body, want)
	}
}

func TestMalformedNeverPanics(t *testing.T) {
	m := &dbus.Message{Type: dbus.TypeMethodReturn, Serial: 1, ReplySerial: 1, Signature: "a{sv}as",
		Body: []any{map[string]any{"k": dbus.Variant{Sig: "s", Value: "v"}}, []any{"a", "b"}}}
	raw, _ := m.Marshal()
	for n := 0; n < len(raw); n++ {
		_, _ = dbus.ReadMessage(bytes.NewReader(raw[:n])) // must return an error, not panic
	}
	// lengths that point past the end
	for i := 16; i < len(raw); i++ {
		bad := append([]byte{}, raw...)
		bad[i] = 0xff
		_, _ = dbus.ReadMessage(bytes.NewReader(bad))
	}
}
