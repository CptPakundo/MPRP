package store

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/jsonx"
)

// fieldKinds are the kinds a Field can be; ui.js draws each.
var fieldKinds = []string{"bool", "int", "text", "secret", "choice", "map", "sources", "lines", "fixes", "textlines", "heading"}

// Every field is of a known kind and every kind is used; a heading has no key; every other field is a setting whose
// value, as the window shows it on a new install and sends it back (through JSON), passes Clean (no field falls through to "bad field").
func TestEveryFieldKindIsKnown(t *testing.T) {
	known := map[string]bool{}
	for _, k := range fieldKinds {
		known[k] = true
	}
	used := map[string]bool{}
	values := openStore(t, t.TempDir()).Values()
	for _, f := range AllFields() {
		used[f.Type] = true
		switch {
		case !known[f.Type]:
			t.Errorf("%q (%s): unknown kind %q", f.Key, f.Label, f.Type)
		case f.Type == "heading":
			if f.Key != "" {
				t.Errorf("heading %q has the key %q", f.Label, f.Key)
			}
		default:
			v, ok := values[f.Key]
			if !ok {
				t.Errorf("%q: no value in Values", f.Key)
				continue
			}
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			sent, err := jsonx.Parse(string(b))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Clean(f, sent); err != nil {
				t.Errorf("%q (%s): Clean(%s) = %v", f.Key, f.Type, b, err)
			}
		}
	}
	for _, k := range fieldKinds {
		if !used[k] {
			t.Errorf("no field is of the kind %q", k)
		}
	}
	// what an unknown kind gets
	var ve *ValidationError
	if _, err := Clean(Field{Key: "sample", Type: "sample"}, true); !errors.As(err, &ve) || ve.Msg != "bad field" {
		t.Errorf("an unknown kind: %v", err)
	}
}

// Every number field has both bounds, and its default is inside them. The bounds and defaults of today's number
// fields as they are (a new one needs only the bounds and a default inside them).
func TestIntFieldsHaveBounds(t *testing.T) {
	want := map[string][3]int{ // min, max, default
		"port":              {1, 65535, 13579},
		"vlcPort":           {1, 65535, 8080},
		"pauseClearMinutes": {0, 1440, 30},
		"pollInterval":      {1000, 60000, 5000},
	}
	cfg := core.DefaultConfig()
	defaults := core.ConfigAsMap(&cfg)
	seen := map[string]bool{}
	for _, f := range AllFields() {
		if f.Type != "int" {
			continue
		}
		seen[f.Key] = true
		if f.Min == nil || f.Max == nil {
			t.Errorf("%q: min %v, max %v", f.Key, f.Min, f.Max)
			continue
		}
		d, ok := defaults[f.Key].(float64) // through JSON
		if !ok || d != float64(int(d)) {
			t.Errorf("%q: default %#v", f.Key, defaults[f.Key])
			continue
		}
		got := [3]int{*f.Min, *f.Max, int(d)}
		if got[0] > got[2] || got[2] > got[1] {
			t.Errorf("%q: default %d outside %d..%d", f.Key, got[2], got[0], got[1])
		}
		if w, ok := want[f.Key]; ok && got != w {
			t.Errorf("%q: min, max, default %v; want %v", f.Key, got, w)
		}
	}
	for k := range want {
		if !seen[k] {
			t.Errorf("%q is not a number field", k)
		}
	}
}

// Every choice field's default is one of its options (per system, where a setting has a field for each).
func TestChoiceDefaultsAreOptions(t *testing.T) {
	cfg := core.DefaultConfig()
	defaults := core.ConfigAsMap(&cfg)
	n := 0
	for _, f := range AllFields() {
		if f.Type != "choice" {
			continue
		}
		n++
		d, _ := defaults[f.Key].(string)
		found := false
		for _, o := range f.Options {
			found = found || o[0] == d
		}
		if !found {
			t.Errorf("%q %v: the default %q is not an option", f.Key, f.OS, d)
		}
		if v, err := Clean(f, d); v != d || err != nil {
			t.Errorf("%q: Clean(%q) = %v, %v", f.Key, d, v, err)
		}
	}
	if n == 0 {
		t.Error("no choice field")
	}
}
