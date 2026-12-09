package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readOnlyThroughMPRIS are the players in the players table that no text names one by one: they are only ever found
// through MPRIS on Linux, so the texts say "a player found through MPRIS" instead.
var readOnlyThroughMPRIS = map[string]bool{"SMPlayer": true}

// Every supported player and service is named in every text that lists them: a new player that is missing from one
// fails here, instead of being found in the docs by a user. The names come from the players table.
func TestPlayersAreNamedEverywhere(t *testing.T) {
	var names []string
	for _, p := range players {
		if !readOnlyThroughMPRIS[p.Name] {
			names = append(names, p.Name)
		}
	}
	if len(names) < 12 {
		t.Fatalf("only %d players named; the players table or the skip list is broken", len(names))
	}
	files := []string{
		"README.md", "SECURITY.md",
		"docs/how-it-works.md", "docs/troubleshooting.md", "docs/development.md", "docs/config.md",
		"tools/mkrsrc/main.go",   // the exe's file description
		"internal/assets/ui*.js", // the welcome and help texts (the page script's four files, read as one text)
	}
	for _, f := range files {
		matches, err := filepath.Glob(filepath.Join("..", "..", filepath.FromSlash(f)))
		if err != nil || len(matches) == 0 {
			t.Fatalf("%s: no file (%v)", f, err)
		}
		var b []byte
		for _, m := range matches {
			part, err := os.ReadFile(m)
			if err != nil {
				t.Fatal(err)
			}
			b = append(b, part...)
		}
		for _, n := range names {
			if !strings.Contains(string(b), n) {
				t.Errorf("%s does not name %s", f, n)
			}
		}
	}
}
