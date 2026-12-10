package jsonx

import (
	"compress/gzip"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
)

func TestRoundTripAgainstNode(t *testing.T) {
	f, err := os.Open("testdata.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, _ := gzip.NewReader(f)
	var cases [][2]string
	if err := json.NewDecoder(z).Decode(&cases); err != nil {
		t.Fatal(err)
	}
	bad := 0
	for _, c := range cases {
		v, err := Parse(c[0])
		if err != nil {
			t.Fatalf("parse %s: %v", c[0], err)
		}
		if got := Stringify(v, 2); got != c[1] {
			bad++
			if bad < 5 {
				t.Errorf("stringify mismatch\n got  %q\n want %q", got, c[1])
			}
		}
		if got := Stringify(v, 0); got != c[0] {
			bad++
			if bad < 5 {
				t.Errorf("compact mismatch\n got  %q\n want %q", got, c[0])
			}
		}
	}
	t.Logf("%d cases, %d bad", len(cases), bad)
}

// Odd input: text in, the compact text it is written as ("" where Parse must refuse it).
func TestOddInput(t *testing.T) {
	deep := func(n int) string { return strings.Repeat("[", n) + strings.Repeat("]", n) }
	for in, want := range map[string]string{
		`{"a":1,"b":2,"a":3}`: `{"a":3,"b":2}`, // a repeated key: first position, last value
		"\"a\xffb\"":          "\"a�b\"",       // a broken byte
		`[-0, 1e21, 0.10]`:    `[0,1e+21,0.1]`,
		deep(200):             deep(200),
		deep(202):             "",
		`{"a":1} x`:           "",
		`[1,]`:                "",
		`[01]`:                "",
		`[1e999]`:             "",
		``:                    "",
	} {
		v, err := Parse(in)
		if got := Stringify(v, 0); (err != nil) != (want == "") || err == nil && got != want {
			t.Errorf("%.40q: got %.40q, error %v, want %.40q", in, got, err, want)
		}
	}
	twins := NewObj() // two broken keys that become the same text
	twins.Set("\xff", "x")
	twins.Set("\xfe", "y")
	twins.Set("z", "z")
	if got := Stringify(twins, 0); got != "{\"�\":\"x\",\"�\":\"y\",\"z\":\"z\"}" {
		t.Errorf("two broken keys are written as %s", got)
	}
	if got := Stringify([]any{math.NaN(), math.Inf(1), "\xff"}, 0); got != "[null,null,\"�\"]" {
		t.Errorf("not a number, infinity and a broken byte are written as %s", got)
	}
}

// A named string or bool type is written as the plain value it holds, not as null: a typed setting value (a stream
// mode, say) that reaches the writer in an object or a list must read back as the string it always was.
func TestNamedStringAndBoolTypesAreWrittenPlain(t *testing.T) {
	type mode string
	type flag bool
	o := NewObj()
	o.Set("mode", mode("auto"))
	o.Set("quoted", mode("a \"b\"\n"))
	o.Set("on", flag(true))
	o.Set("off", flag(false))
	o.Set("list", []any{mode("x"), flag(true), 3.5})
	o.Set("map", map[string]any{"k": mode("v")})
	o.Set("names", []string{"a<b", "c"})
	o.Set("never", func() {}) // what JSON cannot hold
	want := `{"mode":"auto","quoted":"a \"b\"\n","on":true,"off":false,"list":["x",true,3.5],"map":{"k":"v"},"names":["a<b","c"],"never":null}`
	if got := Stringify(o, 0); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got, want := Stringify(mode("auto"), 0), `"auto"`; got != want {
		t.Errorf("top level: got %s, want %s", got, want)
	}
	back, err := Parse(Stringify(o, 2))
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := back.(*Obj).M["mode"].(string); m != "auto" {
		t.Errorf("read back %v, want the string auto", back.(*Obj).M["mode"])
	}
}
