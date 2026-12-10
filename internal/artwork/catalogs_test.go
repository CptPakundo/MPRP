package artwork

import (
	"testing"

	"github.com/CptPakundo/MPRP/internal/core"
)

// The catalog table and core.Sources describe the same catalogs: the same ids in the same order, and each catalog's
// match name is its source's Name.
func TestCatalogsMatchSources(t *testing.T) {
	if len(catalogs) != len(core.Sources) {
		t.Fatalf("%d catalogs, %d sources", len(catalogs), len(core.Sources))
	}
	for i, c := range catalogs {
		s := core.Sources[i]
		if c.ID != s.ID || c.Label != s.Name {
			t.Errorf("catalog %d is %s (%s), source %d is %s (%s)", i, c.ID, c.Label, i, s.ID, s.Name)
		}
		if catalogOf(s.ID) != c {
			t.Errorf("catalogOf(%q) is not the table's entry", s.ID)
		}
	}
}
