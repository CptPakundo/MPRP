package dbus

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
)

// encoder writes values little-endian, aligned as the protocol needs.
type encoder struct{ b []byte }

func (e *encoder) align(n int) {
	for len(e.b)%n != 0 {
		e.b = append(e.b, 0)
	}
}

func (e *encoder) u32(v uint32) {
	e.align(4)
	e.b = binary.LittleEndian.AppendUint32(e.b, v)
}

func (e *encoder) u64(v uint64) {
	e.align(8)
	e.b = binary.LittleEndian.AppendUint64(e.b, v)
}

func (e *encoder) str(s string) {
	e.u32(uint32(len(s)))
	e.b = append(append(e.b, s...), 0)
}

func wrongType(t string, v any) error { return fmt.Errorf("dbus: cannot encode %T as %q", v, t) }

func (e *encoder) value(t string, v any) error {
	switch t[0] {
	case 'y':
		x, ok := v.(byte)
		if !ok {
			return wrongType(t, v)
		}
		e.b = append(e.b, x)
	case 'b':
		x, ok := v.(bool)
		if !ok {
			return wrongType(t, v)
		}
		n := uint32(0)
		if x {
			n = 1
		}
		e.u32(n)
	case 'n', 'q':
		var n uint16
		switch x := v.(type) {
		case int16:
			n = uint16(x)
		case uint16:
			n = x
		default:
			return wrongType(t, v)
		}
		e.align(2)
		e.b = binary.LittleEndian.AppendUint16(e.b, n)
	case 'i', 'u', 'h':
		switch x := v.(type) {
		case int32:
			e.u32(uint32(x))
		case uint32:
			e.u32(x)
		default:
			return wrongType(t, v)
		}
	case 'x', 't':
		switch x := v.(type) {
		case int64:
			e.u64(uint64(x))
		case uint64:
			e.u64(x)
		default:
			return wrongType(t, v)
		}
	case 'd':
		x, ok := v.(float64)
		if !ok {
			return wrongType(t, v)
		}
		e.u64(math.Float64bits(x))
	case 's', 'o':
		x, ok := v.(string)
		if !ok {
			return wrongType(t, v)
		}
		e.str(x)
	case 'g':
		x, ok := v.(string)
		if !ok || len(x) > maxSignatureLen {
			return wrongType(t, v)
		}
		e.b = append(append(append(e.b, byte(len(x))), x...), 0)
	case 'v':
		return e.variant(t, v)
	case '(':
		return e.structure(t, v)
	case 'a':
		return e.array(t, v)
	default:
		return fmt.Errorf("dbus: cannot encode type %q", t)
	}
	return nil
}

// variant writes a Variant: its signature, then its value.
func (e *encoder) variant(t string, v any) error {
	x, ok := v.(Variant)
	if !ok {
		return wrongType(t, v)
	}
	if err := e.value("g", x.Sig); err != nil {
		return err
	}
	return e.value(x.Sig, x.Value)
}

// structure writes a struct type t from a []any with one value per member.
func (e *encoder) structure(t string, v any) error {
	x, ok := v.([]any)
	members, err := inner(t)
	if err != nil {
		return err
	}
	if !ok || len(x) != len(members) {
		return wrongType(t, v)
	}
	e.align(8)
	for i, m := range members {
		if err := e.value(m, x[i]); err != nil {
			return err
		}
	}
	return nil
}

// array writes an array type t: its byte length, then the elements as a dictionary, a byte slice or a list.
func (e *encoder) array(t string, v any) error {
	elem := t[1:]
	e.u32(0) // the length, filled in below
	at := len(e.b) - 4
	e.align(alignment(elem[0]))
	start := len(e.b)
	var err error
	if elem[0] == '{' {
		err = e.dict(t, elem, v)
	} else if x, ok := v.([]byte); ok {
		err = e.bytes(t, x, elem, v)
	} else {
		err = e.list(t, elem, v)
	}
	if err != nil {
		return err
	}
	binary.LittleEndian.PutUint32(e.b[at:], uint32(len(e.b)-start))
	return nil
}

// dict writes the entries of a map[string]any as dictionary entries of type elem, by sorted key.
func (e *encoder) dict(t, elem string, v any) error {
	kv, err := inner(elem)
	if err != nil || len(kv) != 2 {
		return errors.New("dbus: bad dictionary type")
	}
	m, ok := v.(map[string]any)
	if !ok {
		return wrongType(t, v)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		e.align(8)
		if err := e.value(kv[0], k); err != nil {
			return err
		}
		if err := e.value(kv[1], m[k]); err != nil {
			return err
		}
	}
	return nil
}

// bytes writes a []byte as an array of bytes ("ay") in one piece.
func (e *encoder) bytes(t string, x []byte, elem string, v any) error {
	if elem != "y" {
		return wrongType(t, v)
	}
	e.b = append(e.b, x...)
	return nil
}

// list writes a []any or a []string, element by element.
func (e *encoder) list(t, elem string, v any) error {
	var items []any
	switch x := v.(type) {
	case []any:
		items = x
	case []string:
		for _, s := range x {
			items = append(items, s)
		}
	default:
		return wrongType(t, v)
	}
	for _, it := range items {
		if err := e.value(elem, it); err != nil {
			return err
		}
	}
	return nil
}
