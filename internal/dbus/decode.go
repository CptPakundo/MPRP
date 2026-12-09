package dbus

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// decoder reads values in the byte order of the message it was made for.
type decoder struct {
	b     []byte
	off   int
	order binary.ByteOrder
	depth int
}

var errShort = errors.New("dbus: message ends early")

// top decodes one value, turning a malformed message into an error rather than a panic.
func (d *decoder) top(t string) (v any, err error) {
	defer func() {
		if r := recover(); r != nil {
			v, err = nil, fmt.Errorf("dbus: malformed message (%v)", r)
		}
	}()
	return d.value(t)
}

func (d *decoder) align(n int) error {
	for d.off%n != 0 {
		d.off++
	}
	if d.off > len(d.b) {
		return errShort
	}
	return nil
}

func (d *decoder) take(n int) ([]byte, error) {
	if n < 0 || d.off+n > len(d.b) {
		return nil, errShort
	}
	s := d.b[d.off : d.off+n]
	d.off += n
	return s, nil
}

func (d *decoder) u32() (uint32, error) {
	if err := d.align(4); err != nil {
		return 0, err
	}
	s, err := d.take(4)
	if err != nil {
		return 0, err
	}
	return d.order.Uint32(s), nil
}

func (d *decoder) str(lenBytes int) (string, error) {
	var n int
	if lenBytes == 1 {
		s, err := d.take(1)
		if err != nil {
			return "", err
		}
		n = int(s[0])
	} else {
		u, err := d.u32()
		if err != nil {
			return "", err
		}
		n = int(u)
	}
	s, err := d.take(n + 1) // the text and its NUL
	if err != nil {
		return "", err
	}
	return string(s[:n]), nil
}

func (d *decoder) value(t string) (any, error) {
	d.depth++
	defer func() { d.depth-- }()
	if d.depth > maxDepth {
		return nil, errors.New("dbus: nested too deeply")
	}
	if err := d.align(alignment(t[0])); err != nil {
		return nil, err
	}
	switch t[0] {
	case 'y':
		s, err := d.take(1)
		if err != nil {
			return nil, err
		}
		return s[0], nil
	case 'b':
		u, err := d.u32()
		return u != 0, err
	case 'n', 'q':
		s, err := d.take(2)
		if err != nil {
			return nil, err
		}
		if t[0] == 'n' {
			return int16(d.order.Uint16(s)), nil
		}
		return d.order.Uint16(s), nil
	case 'i':
		u, err := d.u32()
		return int32(u), err
	case 'u', 'h':
		return d.u32()
	case 'x', 't', 'd':
		return d.eightBytes(t)
	case 's', 'o':
		return d.str(4)
	case 'g':
		return d.str(1)
	case 'v':
		return d.variant()
	case '(', '{':
		return d.structure(t)
	case 'a':
		return d.array(t)
	}
	return nil, fmt.Errorf("dbus: cannot decode type %q", t)
}

// eightBytes reads an int64 (x), uint64 (t) or float64 (d).
func (d *decoder) eightBytes(t string) (any, error) {
	s, err := d.take(8)
	if err != nil {
		return nil, err
	}
	u := d.order.Uint64(s)
	switch t[0] {
	case 'x':
		return int64(u), nil
	case 't':
		return u, nil
	}
	return math.Float64frombits(u), nil
}

// variant reads a signature, then the one value of that type.
func (d *decoder) variant() (any, error) {
	sig, err := d.str(1)
	if err != nil {
		return nil, err
	}
	vt, rest, err := nextType(sig)
	if err != nil || rest != "" {
		return nil, errors.New("dbus: bad variant signature")
	}
	return d.value(vt)
}

// structure reads the members of a struct or dictionary entry type t, as a []any.
func (d *decoder) structure(t string) (any, error) {
	members, err := inner(t)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(members))
	for _, m := range members {
		v, err := d.value(m)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// array reads an array type t: a map[string]any for dictionary entries, a []any otherwise.
func (d *decoder) array(t string) (any, error) {
	n, err := d.u32()
	if err != nil {
		return nil, err
	}
	elem := t[1:]
	if err := d.align(alignment(elem[0])); err != nil {
		return nil, err
	}
	end := d.off + int(n)
	if int(n) < 0 || end > len(d.b) {
		return nil, errShort
	}
	if elem[0] == '{' {
		return d.dict(elem, end)
	}
	return d.list(elem, end)
}

// dict reads dictionary entries of type elem up to offset end.
func (d *decoder) dict(elem string, end int) (any, error) {
	m := map[string]any{}
	for d.off < end {
		at := d.off
		kv, err := d.value(elem)
		if err != nil {
			return nil, err
		}
		if d.off == at {
			return nil, errShort // an entry of no size (a broken message) would loop for ever
		}
		pair := kv.([]any)
		if len(pair) == 2 {
			m[fmt.Sprint(pair[0])] = pair[1]
		}
	}
	if d.off != end {
		return nil, errShort // the last element ran past the array
	}
	return m, nil
}

// list reads elements of type elem up to offset end.
func (d *decoder) list(elem string, end int) (any, error) {
	out := []any{}
	for d.off < end {
		at := d.off
		v, err := d.value(elem)
		if err != nil {
			return nil, err
		}
		if d.off == at {
			return nil, errShort // an element of no size (a broken message) would loop for ever
		}
		out = append(out, v)
	}
	if d.off != end {
		return nil, errShort
	}
	return out, nil
}
