package jsre

import (
	"strings"
	"testing"
)

func TestNFD(t *testing.T) {
	cases := map[string]string{
		"Pokémon":  "Pokémon",
		"Amélie":   "Amélie",
		"ǖ":        "ǖ",
		"가":        "가",
		"각":        "각",
		"plain":    "plain",
		"ａｂ":       "ａｂ", // full-width letters have only compatibility decompositions: untouched by NFD
		"Nausicaä": "Nausicaä",
	}
	for in, want := range cases {
		if got := NFD(in); got != want {
			t.Errorf("NFD(%q) = %q, want %q", in, got, want)
		}
	}
	if StripAccents("Éternité") != "Eternite" {
		t.Error("StripAccents")
	}
}

func TestEngineBasics(t *testing.T) {
	re := MustCompile(`(?<=\p{L})-\s+(?=\p{Lu})`, "gu")
	if got := re.ReplaceStr("Title- Subtitle - x", "$&"); got != "Title- Subtitle - x" {
		t.Error(got)
	}
	if got := MustCompile(`(a+?)(b*)`, "").Exec("aaab"); got == nil || got.Str(1) != "a" {
		t.Errorf("lazy: %v", got)
	}
	if !MustCompile(`^(?:ab|a)(?!c)`, "i").Test("ABd") || MustCompile(`^ab(?!c)`, "").Test("abc") {
		t.Error("lookahead")
	}
	// features the package does not implement fail at compile time
	for _, c := range [][2]string{{`(a)\1`, ""}, {`(?<n>a)`, ""}, {`a`, "m"}, {`a`, "s"}, {`\p{Ll}`, "u"}, {`\u{61}`, "u"}, {`(?=a)*`, ""}} {
		if _, err := Compile(c[0], c[1]); err == nil {
			t.Errorf("/%s/%s compiled", c[0], c[1])
		}
	}
	// a pathological pattern gives up instead of hanging
	if MustCompile(`(a*)*b`, "").Test("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa") {
		t.Error("should not match")
	}
}

// TestNonCapturingGroupTakesNoNumber: "(?:...)" is not counted, so the first "(...)" after it is group 1.
func TestNonCapturingGroupTakesNoNumber(t *testing.T) {
	m := MustCompile(`(?:a)(b)`, "").Exec("ab")
	if m == nil || m.Str(0) != "ab" || m.Str(1) != "b" {
		t.Fatalf("got %+v", m)
	}
}

// A lazy "anything" that never finds its end is run again from every start: the square of the input. The search
// gives up (no match) instead of keeping a processor busy for minutes. The test lowers the limit, so that it need
// not spend the seconds the real one allows; no test of this package runs in parallel.
func TestHopelessLazyScanGivesUp(t *testing.T) {
	defer func(n int) { scanLimit = n }(scanLimit)
	scanLimit = 2_000_000
	re := MustCompile(`<p\s+id="([A-Za-z]+)"\s*>([\s\S]*?)<\/p>`, "g")
	// 5,000 starts, each running to the end of 50,000 characters: 125 million steps without the limit
	if m := re.Exec(strings.Repeat(`<p id="a">`, 5000)); m != nil {
		t.Fatal("there is nothing to match")
	}
	// a page that does have its ends still matches, however long its values are
	ok := `<p id="file">` + strings.Repeat("x", 200000) + `</p>`
	if m := re.Exec(ok); m == nil || m.Str(1) != "file" || len(m.Str(2)) != 200000 {
		t.Error("a long value between its tags must match")
	}
	// and a search that finds nothing on a long text costs one step per start, far below the limit
	if MustCompile(`zz+top`, "").Test(strings.Repeat("a", 1_000_000)) {
		t.Error("nothing to find")
	}
}

// A general repetition nests calls for every round. A run of hundreds of thousands gives up (no match) long before
// the stack could grow to the size that ends the program.
func TestEndlessRepetitionGivesUp(t *testing.T) {
	re := MustCompile(`(?:&#\d+;)+`, "")
	if m := re.Exec(strings.Repeat("&#1;", 300000)); m != nil {
		t.Error("a run beyond the depth limit reports no match")
	}
	if m := re.Exec(strings.Repeat("&#1;", 5000)); m == nil || len(m.Str(0)) != 20000 {
		t.Error("an ordinary run must match whole")
	}
}
