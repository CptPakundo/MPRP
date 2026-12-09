package dbus

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Message is one D-Bus message. Body holds the values described by Signature: strings for s/o/g, the Go integer of
// the matching size, float64 for d, bool for b, []any for arrays and structs, map[string]any for dictionaries (keys
// written with fmt) and, when decoding, the value inside a variant. To encode a variant, pass a Variant; a byte array
// (ay) can also be encoded from a []byte (it is decoded as []any).
type Message struct {
	Type        byte
	Flags       byte
	Serial      uint32
	Path        string
	Interface   string
	Member      string
	ErrorName   string
	ReplySerial uint32
	Destination string
	Sender      string
	Signature   string
	Body        []any
}

// Variant is a value with its own signature (D-Bus type "v").
type Variant struct {
	Sig   string
	Value any
}

// maxMessage bounds what is read from the bus (the protocol allows 128 MiB; nothing we ask about comes close). The
// decoder makes a 16-byte value of every array byte, so a large message costs many times its size in memory.
const maxMessage = 4 << 20

// fixedHeaderLen is the fixed part of a message header (byte order, type, flags, version, body length, serial and the
// length of the header fields); the header fields follow it.
const fixedHeaderLen = 16

// The limits of what is accepted: how deep values nest, and the longest signature (its length is one byte).
const (
	maxDepth        = 64
	maxSignatureLen = 255
)

// header field codes
const (
	fieldPath        = 1
	fieldInterface   = 2
	fieldMember      = 3
	fieldErrorName   = 4
	fieldReplySerial = 5
	fieldDestination = 6
	fieldSender      = 7
	fieldSignature   = 8
)

// Marshal encodes the message (little-endian).
func (m *Message) Marshal() ([]byte, error) {
	var body encoder
	types, err := splitSig(m.Signature)
	if err != nil {
		return nil, err
	}
	if len(types) != len(m.Body) {
		return nil, fmt.Errorf("dbus: signature %q needs %d values, got %d", m.Signature, len(types), len(m.Body))
	}
	for i, t := range types {
		if err := body.value(t, m.Body[i]); err != nil {
			return nil, err
		}
	}
	var fields []any
	add := func(code byte, sig string, v any) { fields = append(fields, []any{code, Variant{sig, v}}) }
	if m.Path != "" {
		add(fieldPath, "o", m.Path)
	}
	if m.Interface != "" {
		add(fieldInterface, "s", m.Interface)
	}
	if m.Member != "" {
		add(fieldMember, "s", m.Member)
	}
	if m.ErrorName != "" {
		add(fieldErrorName, "s", m.ErrorName)
	}
	if m.ReplySerial != 0 {
		add(fieldReplySerial, "u", m.ReplySerial)
	}
	if m.Destination != "" {
		add(fieldDestination, "s", m.Destination)
	}
	if m.Sender != "" {
		add(fieldSender, "s", m.Sender)
	}
	if m.Signature != "" {
		add(fieldSignature, "g", m.Signature)
	}
	var h encoder
	h.b = append(h.b, 'l', m.Type, m.Flags, 1)
	h.u32(uint32(len(body.b)))
	h.u32(m.Serial)
	if err := h.value("a(yv)", fields); err != nil {
		return nil, err
	}
	h.align(8)
	return append(h.b, body.b...), nil
}

// ReadMessage reads one message.
func ReadMessage(r io.Reader) (*Message, error) {
	fixed := make([]byte, fixedHeaderLen)
	if _, err := io.ReadFull(r, fixed); err != nil {
		return nil, err
	}
	var order binary.ByteOrder
	switch fixed[0] {
	case 'l':
		order = binary.LittleEndian
	case 'B':
		order = binary.BigEndian
	default:
		return nil, errors.New("dbus: bad byte order")
	}
	bodyLen, fieldsLen := order.Uint32(fixed[4:]), order.Uint32(fixed[12:])
	pad := (8 - (fixedHeaderLen+fieldsLen)%8) % 8
	total := uint64(fixedHeaderLen) + uint64(fieldsLen) + uint64(pad) + uint64(bodyLen)
	if total > maxMessage {
		return nil, errors.New("dbus: message too large")
	}
	buf := make([]byte, total)
	copy(buf, fixed)
	if _, err := io.ReadFull(r, buf[fixedHeaderLen:]); err != nil {
		return nil, err
	}
	m := &Message{Type: fixed[1], Flags: fixed[2], Serial: order.Uint32(fixed[8:])}
	d := &decoder{b: buf[:fixedHeaderLen+fieldsLen], off: 12, order: order}
	fv, err := d.top("a(yv)")
	if err != nil {
		return nil, err
	}
	for _, f := range fv.([]any) {
		m.setHeaderField(f.([]any))
	}
	types, err := splitSig(m.Signature)
	if err != nil {
		return nil, err
	}
	// the body's alignment counts from its own start
	bd := &decoder{b: buf[fixedHeaderLen+fieldsLen+pad:], order: order}
	for _, t := range types {
		v, err := bd.top(t)
		if err != nil {
			return nil, err
		}
		m.Body = append(m.Body, v)
	}
	return m, nil
}

// setHeaderField stores one decoded header field, a struct of its code and its value, in the message; unknown codes
// are ignored.
func (m *Message) setHeaderField(s []any) {
	code, _ := s[0].(byte)
	str, _ := s[1].(string)
	switch code {
	case fieldPath:
		m.Path = str
	case fieldInterface:
		m.Interface = str
	case fieldMember:
		m.Member = str
	case fieldErrorName:
		m.ErrorName = str
	case fieldReplySerial:
		m.ReplySerial, _ = s[1].(uint32)
	case fieldDestination:
		m.Destination = str
	case fieldSender:
		m.Sender = str
	case fieldSignature:
		m.Signature = str
	}
}
