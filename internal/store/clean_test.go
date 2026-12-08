package store

import (
	"testing"

	"github.com/CptPakundo/MPRP/internal/jsonx"
)

// sent is a value as the window sends it: JSON, read the way Update reads it.
func sent(t *testing.T, js string) any {
	t.Helper()
	v, err := jsonx.Parse(js)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// A switch is on for true, the text "true" and the number 1 only.
func TestCleanBool(t *testing.T) {
	f := Field{Key: "sample", Type: KindBool, Label: "Sample"}
	for js, want := range map[string]bool{`true`: true, `"true"`: true, `1`: true, `false`: false, `"1"`: false, `0`: false, `2`: false, `null`: false, `[]`: false} {
		if got, err := Clean(f, sent(t, js)); got != want || err != nil {
			t.Errorf("Clean(%s) = %v, %v; want %v", js, got, err, want)
		}
	}
}

// A number is rounded as Math.round does before its bounds are checked.
func TestCleanIntRounds(t *testing.T) {
	f := Field{Key: "sample", Type: KindInt, Label: "Sample", Min: ip(0), Max: ip(10)}
	for js, want := range map[string]int{`2.5`: 3, `2.4`: 2, `"2.5"`: 3, `-0.4`: 0, `10.4`: 10, `"0x5"`: 5} {
		if got, err := Clean(f, sent(t, js)); got != want || err != nil {
			t.Errorf("Clean(%s) = %v, %v; want %d", js, got, err, want)
		}
	}
	for _, js := range []string{`10.5`, `-0.6`, `" "`, `"ten"`} {
		if got, err := Clean(f, sent(t, js)); err == nil || err.Error() != "Sample: enter a number from 0 to 10" {
			t.Errorf("Clean(%s) = %v, %v", js, got, err)
		}
	}
}

// A map line with an empty side is left out; names are lower-cased.
func TestCleanMapLeavesOutEmptySides(t *testing.T) {
	f := Field{Key: "sample", Type: KindMap, Label: "Sample"}
	got, err := Clean(f, "Sample Name = Other Name\nempty value = \n = empty name\n\n")
	if err != nil {
		t.Fatal(err)
	}
	if s := jsonx.Stringify(got, 0); s != `{"sample name":"Other Name"}` {
		t.Errorf("got %s", s)
	}
}

// An offset may be -500 to 500; a pinned entry drops the other name to search, after that name was checked.
func TestCleanFixOffsetsAndEntry(t *testing.T) {
	f, _ := ByKey("matchFixes")
	got, err := Clean(f, sent(t, `[{"match":"Sample Show","entry":"https://www.imdb.com/title/tt0000001/","search":"Sample Series","seasonOffset":-500,"episodeOffset":500}]`))
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"match":"Sample Show","entry":"https://www.imdb.com/title/tt0000001/","seasonOffset":-500,"episodeOffset":500}]`
	if s := jsonx.Stringify(got, 0); s != want {
		t.Errorf("got  %s\nwant %s", s, want)
	}
	const offsetError = "Fix a match: an offset must be a whole number from -500 to 500"
	for _, c := range [][2]string{ // what the window sends, the error it gets
		{`[{"match":"Sample Show","seasonOffset":501}]`, offsetError},
		{`[{"match":"Sample Show","episodeOffset":-501}]`, offsetError},
		{`[{"match":"Sample Show","entry":"https://www.imdb.com/title/tt0000001/","search":5}]`, "Fix a match: search must be text"},
	} {
		if _, err := Clean(f, sent(t, c[0])); err == nil || err.Error() != c[1] {
			t.Errorf("Clean(%s) = %v; want %q", c[0], err, c[1])
		}
	}
}
