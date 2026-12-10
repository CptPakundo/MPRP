// Package jsonx reads and writes JSON the way JavaScript does, for the two things encoding/json cannot do: it keeps
// the order of an object's keys (config.json stays in the user's order), and it prints numbers in JavaScript's form.
// The standard library's encoding/json/jsontext does the parsing and quoting. For anything that needs neither, such as
// filling a Go struct, use encoding/json instead.
package jsonx

import (
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
)

// Obj is a JSON object that remembers its key order.
type Obj struct {
	Keys []string
	M    map[string]any
}

// NewObj returns an empty object.
func NewObj() *Obj { return &Obj{M: map[string]any{}} }

// Set assigns a key: an existing key keeps its position, a new one is appended.
func (o *Obj) Set(k string, v any) {
	if _, ok := o.M[k]; !ok {
		o.Keys = append(o.Keys, k)
	}
	o.M[k] = v
}

// Delete removes a key.
func (o *Obj) Delete(k string) {
	if _, ok := o.M[k]; !ok {
		return
	}
	delete(o.M, k)
	for i, x := range o.Keys {
		if x == k {
			o.Keys = append(o.Keys[:i], o.Keys[i+1:]...)
			break
		}
	}
}

// ErrSyntax is the one error Parse returns, whatever is wrong with the text.
var ErrSyntax = errors.New("Unexpected token in JSON")

// maxDepth is how deeply nested a value may be before the parser gives up.
const maxDepth = 200

// Parse decodes into nil, bool, float64, string, []any and *Obj. A repeated key keeps its first position and its last
// value, as in JavaScript.
func Parse(s string) (any, error) {
	d := jsontext.NewDecoder(strings.NewReader(s), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	v, err := read(d, 0)
	if err != nil {
		return nil, ErrSyntax
	}
	if _, err := d.ReadToken(); err != io.EOF { // something follows the value
		return nil, ErrSyntax
	}
	return v, nil
}

func read(d *jsontext.Decoder, depth int) (any, error) {
	if depth > maxDepth {
		return nil, ErrSyntax
	}
	t, err := d.ReadToken()
	if err != nil {
		return nil, err
	}
	switch t.Kind() {
	case jsontext.KindNull:
		return nil, nil
	case jsontext.KindTrue, jsontext.KindFalse:
		return t.Bool(), nil
	case jsontext.KindString:
		return t.String(), nil
	case jsontext.KindNumber:
		return strconv.ParseFloat(t.String(), 64) // a number too large for a float64 (1e999) is an error
	case jsontext.KindBeginArray:
		arr := []any{}
		for d.PeekKind() != jsontext.KindEndArray {
			v, err := read(d, depth+1)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		_, err := d.ReadToken() // the closing bracket
		return arr, err
	case jsontext.KindBeginObject:
		o := NewObj()
		for d.PeekKind() != jsontext.KindEndObject {
			t, err := d.ReadToken()
			if err != nil {
				return nil, err
			}
			key := t.String() // before the next read: a token is valid only until then
			v, err := read(d, depth+1)
			if err != nil {
				return nil, err
			}
			o.Set(key, v)
		}
		_, err := d.ReadToken() // the closing brace
		return o, err
	}
	return nil, ErrSyntax
}

// NumStr is how JavaScript prints a number (NaN and the infinities as bare words).
func NumStr(f float64) string {
	switch {
	case f == 0: // also -0
		return "0"
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	return string(jsontext.AppendFloat(nil, f, 64))
}

// Stringify writes what Parse returns, and simple Go values such as a named string type, as JSON; indent is the number
// of spaces per level, 0 for the compact form.
func Stringify(v any, indent int) string {
	var b strings.Builder
	opts := []jsontext.Options{jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)}
	if indent > 0 {
		opts = append(opts, jsontext.WithIndent(strings.Repeat(" ", indent)))
	}
	write(jsontext.NewEncoder(&b, opts...), v)
	return strings.TrimSuffix(b.String(), "\n") // the encoder ends a value with a line break
}

// write drops the encoder's errors: a strings.Builder never fails, and the two options above allow every key and text.
func write(e *jsontext.Encoder, v any) {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			e.WriteToken(jsontext.Null)
		} else {
			e.WriteValue(jsontext.Value(NumStr(x)))
		}
	case string:
		e.WriteToken(jsontext.String(x))
	case []any:
		e.WriteToken(jsontext.BeginArray)
		for _, item := range x {
			write(e, item)
		}
		e.WriteToken(jsontext.EndArray)
	case *Obj:
		e.WriteToken(jsontext.BeginObject)
		for _, k := range x.Keys {
			e.WriteToken(jsontext.String(k))
			write(e, x.M[k])
		}
		e.WriteToken(jsontext.EndObject)
	default: // nil, a bool, an int, a named string type, a list of strings
		text, err := json.Marshal(x)
		if err != nil {
			text = []byte("null")
		}
		e.WriteValue(text)
	}
}
