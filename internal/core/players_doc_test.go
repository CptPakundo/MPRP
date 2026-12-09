package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every supported player and service is named in the texts that list them all (the README's Players table, Players in
// detail, the page script): a new player missing from one fails here, instead of being found in the docs by a user.
// The names come from the players table, without the players read only through MPRIS (no text names them one by one;
// the texts say "another video player"). The exe description is built from the table (tools/mkrsrc). The other pages
// say "and more" or link to the README's Players table; the test after this one checks that they still do.
func TestPlayersAreNamedEverywhere(t *testing.T) {
	var names []string
	for _, p := range players {
		if !p.MPRISOnly {
			names = append(names, p.Name)
		}
	}
	if len(names) < 12 {
		t.Fatalf("only %d players named; the players table or the skip list is broken", len(names))
	}
	files := []string{
		"README.md",              // its Players table
		"docs/how-it-works.md",   // Players in detail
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
		if f == "README.md" {
			b = playersSection(t, b)
		}
		for _, n := range names {
			if !strings.Contains(string(b), n) {
				t.Errorf("%s does not name %s", f, n)
			}
		}
	}
}

// playersTableLink is the link every page that no longer lists the players uses, as written in that page.
var playersTableLink = map[string]string{
	"README.md":      "(#-players)",             // the tagline
	"SECURITY.md":    "(README.md#-players)",    // the players it talks to
	"docs/config.md": "(../README.md#-players)", // the players with a logo
}

// A page that left the players out sends the reader to the README's Players table; tools/doclinks checks that the
// anchor exists.
func TestPagesLinkToThePlayersTable(t *testing.T) {
	for f, link := range playersTableLink {
		b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(f)))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), link) {
			t.Errorf("%s no longer links to the Players table (%s)", f, link)
		}
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "## 📺 Players") {
		t.Error("README.md has no Players heading for the links to land on")
	}
}

// playersSection is the README's Players section: the table is where the players are named once, so a name that is
// only found in another section does not count.
func playersSection(t *testing.T, readme []byte) []byte {
	t.Helper()
	const heading = "## 📺 Players"
	s := string(readme)
	i := strings.Index(s, heading)
	if i < 0 {
		t.Fatal("README.md has no Players section")
	}
	s = s[i+len(heading):]
	if j := strings.Index(s, "\n## "); j >= 0 {
		s = s[:j]
	}
	return []byte(s)
}
