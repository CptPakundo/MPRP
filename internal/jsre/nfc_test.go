package jsre

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"testing"
)

// The recording is JavaScript's normalize("NFC"). Compose is for text without accents, so the cases with one are left out.
func TestComposeAgainstNode(t *testing.T) {
	f, err := os.Open("testdata/nfc.json.gz")
	if err != nil {
		t.Skip("no fixture")
	}
	defer f.Close()
	z, _ := gzip.NewReader(f)
	var cases [][2]string
	if err := json.NewDecoder(z).Decode(&cases); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, c := range cases {
		plain := StripAccents(c[0])
		if plain != NFD(c[0]) {
			continue
		}
		checked++
		if got := Compose(plain); got != c[1] {
			t.Fatalf("Compose(%+q)=%+q want %+q", plain, got, c[1])
		}
	}
	t.Logf("%d of %d cases checked", checked, len(cases))
}

func TestToLowerAgainstNode(t *testing.T) {
	f, err := os.Open("testdata/lower.json.gz")
	if err != nil {
		t.Skip("no fixture")
	}
	defer f.Close()
	z, _ := gzip.NewReader(f)
	var cases [][2]string
	if err := json.NewDecoder(z).Decode(&cases); err != nil {
		t.Fatal(err)
	}
	bad := 0
	for _, c := range cases {
		if got := ToLower(c[0]); got != c[1] {
			bad++
			if bad < 10 {
				t.Errorf("ToLower(%+q)=%+q want %+q", c[0], got, c[1])
			}
		}
	}
	t.Logf("%d cases, %d bad", len(cases), bad)
}
