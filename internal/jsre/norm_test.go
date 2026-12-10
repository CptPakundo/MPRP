package jsre

import (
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
