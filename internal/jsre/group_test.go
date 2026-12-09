package jsre

import "testing"

// TestNonCapturingGroupTakesNoNumber: "(?:...)" is not counted, so the first "(...)" after it is group 1.
func TestNonCapturingGroupTakesNoNumber(t *testing.T) {
	m := MustCompile(`(?:a)(b)`, "").Exec("ab")
	if m == nil || m.Str(0) != "ab" || m.Str(1) != "b" {
		t.Fatalf("got %+v", m)
	}
}
