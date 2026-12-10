package main

import (
	"strings"
	"testing"

	"github.com/CptPakundo/MPRP/internal/assets"
	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/engine"
)

// A line never carries a title: the wording comes from the check, and the player lines hold names of players only.
func TestPlayerLines(t *testing.T) {
	items := playerLines([]engine.PlayerProbe{
		{Name: "MPC-HC", Answers: true, State: engine.ProbePlaying},
		{Name: "MPC-HC", Answers: true, State: engine.ProbePlaying},
		{Name: "VLC", Problem: "VLC refused the password."},
		{Name: "Kodi"},
		{Name: "Plex", Account: true, Answers: true},
		{Name: "Stremio", Account: true},
	}, "windows")
	want := []checkItem{
		{"Players", "ok", "MPC-HC answers and is playing."},
		{"Players", "problem", "VLC: VLC refused the password."},
		{"Players", "info", "No answer from: Kodi. That is fine for players you do not use."},
		{"Players", "ok", "Signed in: Plex."},
		{"Players", "info", "Not signed in: Stremio. Only needed if you use them (Players tab)."},
	}
	if len(items) != len(want) {
		t.Fatalf("%+v", items)
	}
	for i := range want {
		if items[i] != want[i] {
			t.Errorf("line %d: %+v, want %+v", i, items[i], want[i])
		}
	}
	for _, goos := range []string{"windows", "darwin", "linux"} {
		if got := playerLines(nil, goos); len(got) != 1 || got[0].State != "problem" {
			t.Errorf("%s: %+v", goos, got)
		}
	}
	if noPlayerHint("darwin") == noPlayerHint("linux") || noPlayerHint("linux") == noPlayerHint("windows") {
		t.Error("the hint should name the players of each system")
	}
	// The window names the same players as Run a check does, on every system.
	for _, goos := range []string{"windows", "darwin", "linux"} {
		hint := noPlayerHint(goos)
		names := strings.TrimSuffix(strings.TrimPrefix(hint, "No player answers. Open "), " and play something. If it still does not answer, press Set up the player connection (Players tab).")
		if !strings.Contains(assets.JS, "'"+names+"'") {
			t.Errorf("%s: the window's script does not name the players %q", goos, names)
		}
		// every player of the table that runs there and is read on its own (not an account, not only through MPRIS)
		for _, p := range core.Players() {
			if p.Systems.Has(goos) && !p.MPRISOnly && len(p.Procs) > 0 && !strings.Contains(names, p.Name) {
				t.Errorf("%s: the hint does not name %s", goos, p.Name)
			}
		}
	}
}
