package core

import (
	"encoding/json"
	"maps"
	"testing"
)

// The window gets each service's id, label, use and host, nothing more: the match name, the address and the key rule
// stay in the program. Every service has a match name and an address (the host filter and Run a check read it).
func TestSourcesSendTheWindowOnlyWhatItShows(t *testing.T) {
	b, err := json.Marshal(Sources)
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]string
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(Sources) {
		t.Fatalf("the window gets %d services, want %d", len(got), len(Sources))
	}
	for i, s := range Sources {
		want := map[string]string{"id": s.ID, "label": s.Label, "used": s.Used, "host": s.Host}
		if !maps.Equal(got[i], want) {
			t.Errorf("%s: the window gets %v, want %v", s.ID, got[i], want)
		}
		if s.Name == "" || s.Base == nil {
			t.Errorf("%s has no match name or no address", s.ID)
		}
		if o, ok := SourceOf(s.ID); !ok || o.Name != s.Name {
			t.Errorf("SourceOf(%q) = %q, %v", s.ID, o.Name, ok)
		}
	}
	if SourceUsable(SrcTMDB, &Config{}) || !SourceUsable(SrcTMDB, &Config{TmdbAPIKey: "k"}) {
		t.Error("TMDB is usable only with a key")
	}
	if !SourceUsable(SrcTVmaze, &Config{}) || SourceUsable("nothing", &Config{}) {
		t.Error("a service without a rule is always usable, an unknown one never")
	}
}
