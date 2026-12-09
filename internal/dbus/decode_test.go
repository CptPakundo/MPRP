package dbus

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"testing"
	"time"
)

// A header that declares a body over the cap is refused from the header alone: the reader holds no body, so an
// attempt to read one would fail with a different error.
func TestOversizedMessageRefusedUnread(t *testing.T) {
	hdr := make([]byte, 16)
	hdr[0], hdr[1], hdr[3] = 'l', 2, 1
	binary.LittleEndian.PutUint32(hdr[4:], maxMessage+1) // body length
	_, err := ReadMessage(bytes.NewReader(hdr))
	if err == nil || err.Error() != "dbus: message too large" {
		t.Fatalf("got %v, want the size refusal", err)
	}
}

// An array of dictionary entries with no members ("a{}") takes no bytes per entry, so a message that claims some
// could keep the decoder busy for ever: it must give up instead, like the plain array branch does.
func TestEmptyDictEntryEndsEarly(t *testing.T) {
	d := &decoder{b: []byte{8, 0, 0, 0, 0, 0, 0, 0, 1, 2, 3, 4, 5, 6, 7, 8}, order: binary.LittleEndian}
	done := make(chan error, 1)
	go func() { _, err := d.value("a{}"); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a dictionary entry of no size should be an error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the decoder loops on a dictionary entry of no size")
	}
}

// Every header field a message names comes back in its own field.
func TestHeaderFieldsRoundTrip(t *testing.T) {
	m := &Message{Type: TypeError, Serial: 3, Path: "/sample/path", Interface: "sample.Iface", Member: "SampleMember",
		ErrorName: "sample.Error.Name", ReplySerial: 8, Destination: "sample.dest", Sender: "sample.sender",
		Signature: "s", Body: []any{"text"}}
	raw, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, m) {
		t.Errorf("got %+v\nwant %+v", got, m)
	}
}

// A struct with more values than members is refused, like one with fewer.
func TestMarshalRefusesLongStruct(t *testing.T) {
	m := &Message{Signature: "(s)", Body: []any{[]any{"one", "two"}}}
	if _, err := m.Marshal(); err == nil {
		t.Fatal("a struct with too many values should be refused")
	}
}

// An element that runs past the end its array declared is an error, for a list and for a dictionary.
func TestArrayElementPastEnd(t *testing.T) {
	list := []byte{6, 0, 0, 0, 1, 2, 3, 4, 5, 6, 7, 8}                                      // "au": 6 bytes, elements of 4
	dict := []byte{12, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 2, 0, 0, 0, 3, 0, 0, 0, 4, 0, 0, 0} // "a{uu}": 12 bytes, entries of 8
	for sig, b := range map[string][]byte{"au": list, "a{uu}": dict} {
		d := &decoder{b: b, order: binary.LittleEndian}
		if _, err := d.value(sig); err == nil {
			t.Errorf("%s: an element past the array's end should be an error", sig)
		}
	}
}

// A variant's signature is one complete type: two types make it an error.
func TestVariantWithTwoTypes(t *testing.T) {
	d := &decoder{b: []byte{2, 's', 's', 0, 0, 0, 0, 0, 0, 0, 0, 0}, order: binary.LittleEndian}
	if _, err := d.value("v"); err == nil {
		t.Fatal("a variant signature of two types should be an error")
	}
}
