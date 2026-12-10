package jsre

import (
	"reflect"
	"strings"
	"testing"
)

func TestJavaScriptSyntax(t *testing.T) {
	nbsp := "a\u00a0\u3000b"
	if got := MustCompile(`\s+`, "g").ReplaceStr(nbsp, "_"); got != "a_b" {
		t.Errorf(`\s must cover the no-break and ideographic spaces: %q`, got)
	}
	if got := MustCompile(`[\s,]+`, "g").ReplaceStr("a \u00a0,b", "_"); got != "a_b" {
		t.Errorf(`\s inside a class: %q`, got)
	}
	if got := MustCompile(`\S+`, "g").FindAll("ab\u00a0cd"); len(got) != 2 {
		t.Errorf(`\S: %d matches`, len(got))
	}
	if MustCompile(`a.b`, "").Test("a\u2028b") || MustCompile(`a.b`, "").Test("a\rb") || !MustCompile(`a.b`, "").Test("a\u0085b") {
		t.Error(`"." must leave out \r, \u2028 and \u2029, and nothing else but \n`)
	}
	if !MustCompile(`^\u00e9$`, "").Test("é") {
		t.Error(`\uXXXX`)
	}
	if got := MustCompile(`<p>([\s\S]*?)<\/p>`, "g").Exec("<p>a\nb</p>").Str(1); got != "a\nb" {
		t.Errorf(`[\s\S]: %q`, got)
	}
	if !MustCompile(`^abc$`, "i").Test("ABC") || MustCompile(`^abc$`, "").Test("ABC") {
		t.Error("flag i")
	}
	if got := MustCompile(`b`, "").Replace("abab", func(*Match) string { return "-" }); got != "a-ab" {
		t.Errorf("without g only the first match is replaced: %q", got)
	}
}

func TestMatchIndexesAndGroups(t *testing.T) {
	m := MustCompile(`(é)(x)?b`, "").Exec("aaéb")
	if m == nil || m.Index() != 2 || m.Str(0) != "éb" || m.Str(1) != "é" || m.Has(2) || m.Str(2) != "" {
		t.Errorf("a group that did not take part is absent: %+v", m)
	}
	if got := MustCompile(`[,;]+`, "").Split("a,b;;c"); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Error(got)
	}
	// an invalid byte reads as the replacement character, as it always has
	if got := MustCompile(`.`, "g").ReplaceStr("a\xffb", "[$0]"); got != "[a][�][b]" {
		t.Errorf("%q", got)
	}
}

func TestLookaround(t *testing.T) {
	// a lookahead is not part of the match, and the next search starts where it began
	re := MustCompile(`\.(?=\S|$)`, "g")
	if got := re.ReplaceStr("a.b. c.d..", " "); got != "a b. c d  " {
		t.Errorf("%q", got)
	}
	if m := MustCompile(`[!?](?=[A-Z])`, "").Exec("Wow! Go!Title"); m == nil || m.Index() != 7 || m.Str(0) != "!" {
		t.Errorf("%+v", m)
	}
	// a lookbehind rejects a start, and the search goes on one character later
	re = MustCompile(`(?<!\d)(\d)\.(\d)(?=\D|$)`, "g")
	if got := re.ReplaceStr("12.3.4 5.1 5.12 7.1", "${1}_${2}"); got != "12.3_4 5_1 5.12 7_1" {
		t.Errorf("%q", got)
	}
	if got := MustCompile(`(?<=\p{L})-`, "g").ReplaceStr("-a-b-1-", "+"); got != "-a+b+1-" {
		t.Errorf("%q", got)
	}
	// each alternative can end with its own lookahead: the group that took part ends the match
	re = MustCompile(`a(?=b)|c(?=d)`, "g")
	if got := re.FindAll("abcd"); len(got) != 2 || got[0].Str(0) != "a" || got[1].Index() != 2 || got[1].Str(0) != "c" {
		t.Errorf("%+v", got)
	}
	// after an empty match the search goes on one whole character later
	if got := len(MustCompile(`(?=[^a])`, "g").FindAll("éa")); got != 1 {
		t.Errorf("%d matches", got)
	}
	for _, c := range [][2]string{{`a`, "m"}, {`a`, "s"}, {`(?!a)b`, ""}, {`[\S]`, ""}, {`a(?=b)c`, ""}, {`(?:a(?=b))b`, ""}, {`(a(?=b)|c)`, ""}, {`(?<n>a)`, ""}, {`(?<!a)\bb`, ""}, {`^a(?=b)`, "g"}} {
		if _, err := Compile(c[0], c[1]); err == nil {
			t.Errorf("/%s/%s compiled", c[0], c[1])
		}
	}
}

// A long value between its tags, and a long text with no match, are no trouble.
func TestLongTexts(t *testing.T) {
	re := MustCompile(`<p\s+id="([A-Za-z]+)"\s*>([\s\S]*?)<\/p>`, "g")
	ok := `<p id="file">` + strings.Repeat("x", 200000) + `</p>`
	if m := re.Exec(ok); m == nil || m.Str(1) != "file" || len(m.Str(2)) != 200000 {
		t.Error("a long value between its tags must match")
	}
	if re.Test(strings.Repeat(`<p id="a">`, 5000)) {
		t.Error("there is nothing to match")
	}
	if m := MustCompile(`(?:&#\d+;)+`, "").Exec(strings.Repeat("&#1;", 300000)); m == nil || len(m.Str(0)) != 1200000 {
		t.Error("a long run must match whole")
	}
}
