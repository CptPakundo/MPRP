package engine

import (
	"slices"
	"testing"

	"github.com/CptPakundo/MPRP/internal/core"
)

// permutations returns every ordering of the indexes 0..n-1.
func permutations(n int) [][]int {
	if n == 0 {
		return [][]int{{}}
	}
	var out [][]int
	for _, rest := range permutations(n - 1) {
		for at := 0; at <= len(rest); at++ {
			p := append(append(append([]int{}, rest[:at]...), n-1), rest[at:]...)
			out = append(out, p)
		}
	}
	return out
}

// pick offers the answers in the given order the way fetchPlayer does and returns what it settles on.
func pick(answers []*core.Info) *core.Info {
	var pk picker
	for _, in := range answers {
		if pk.offer(in) {
			return in
		}
	}
	return pk.result()
}

// TestPickerOrder pins the invariant: the first player that plays a video wins, then music, then paused, then the first
// that answers, whatever order the players answer in.
func TestPickerOrder(t *testing.T) {
	video := &core.Info{Player: "video", File: "Sample Show S01E02.mkv", State: core.StatePlaying}
	seeking := &core.Info{Player: "seeking", File: "Sample Movie (2020).mkv", State: core.StateSeeking}
	music := &core.Info{Player: "music", File: "Sample Artist - Sample Song.flac", State: core.StatePlaying}
	pausedVideo := &core.Info{Player: "paused video", File: "Sample Show S01E03.mkv", State: core.StatePaused}
	pausedMusic := &core.Info{Player: "paused music", File: "Sample Song.mp3", State: core.StatePaused}
	idle := &core.Info{Player: "idle", State: core.StateStopped}
	idle2 := &core.Info{Player: "idle 2", State: core.StateStopped}

	// the candidates in rank order: any one of them beats every later one; a later group is only taken when no
	// earlier one answered
	ranks := [][]*core.Info{{video, seeking}, {music}, {pausedVideo, pausedMusic}, {idle, idle2}}
	// every non-empty choice of ranks (one answer from each chosen rank), in every order of answering
	for mask := 1; mask < 1<<len(ranks); mask++ {
		var chosen []*core.Info
		best := -1
		for r, group := range ranks {
			if mask&(1<<r) != 0 {
				chosen = append(chosen, group[0])
				if best < 0 {
					best = r
				}
			}
		}
		want := ranks[best][0]
		for _, order := range permutations(len(chosen)) {
			answers := make([]*core.Info, len(order))
			for i, o := range order {
				answers[i] = chosen[o]
			}
			if got := pick(answers); got != want {
				t.Errorf("answers %v: got %s, want %s", names(answers), label(got), want.Player)
			}
		}
	}

	// within a rank the first to answer wins
	for _, c := range []struct {
		name    string
		answers []*core.Info
		want    *core.Info
	}{
		{"two videos, a seeking one first", []*core.Info{seeking, video}, seeking},
		{"two videos, the other way", []*core.Info{video, seeking}, video},
		{"music, then a paused video", []*core.Info{music, pausedVideo}, music},
		{"a paused video, then music", []*core.Info{pausedVideo, music}, music},
		{"two paused ones", []*core.Info{pausedMusic, pausedVideo}, pausedMusic},
		{"an idle one first, then a paused one", []*core.Info{idle, pausedVideo}, pausedVideo},
		{"only idle ones", []*core.Info{idle2, idle}, idle2},
		{"a gap in the answers", []*core.Info{nil, idle, nil}, idle},
		{"a video after music and a paused one", []*core.Info{pausedVideo, music, video}, video},
	} {
		if got := pick(c.answers); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, label(got), c.want.Player)
		}
	}
	if pick(nil) != nil || pick([]*core.Info{nil, nil}) != nil {
		t.Error("no answer, no player")
	}
}

func names(in []*core.Info) (out []string) {
	for _, i := range in {
		out = append(out, i.Player)
	}
	return out
}

func label(in *core.Info) string {
	if in == nil {
		return "nothing"
	}
	return in.Player
}

// Every player of the player table is answered by a reader row of its own, except the players read only through MPRIS,
// which only the MPRIS row answers; the rows keep their order (MPC-HC's web interface first, the accounts last).
func TestEveryPlayerHasAReader(t *testing.T) {
	var viaMPRIS []core.PlayerID
	for _, p := range core.Players() {
		if len(p.MPRIS) > 0 {
			viaMPRIS = append(viaMPRIS, p.ID)
		}
	}
	want := [][]core.PlayerID{
		{core.MPCHC, core.MPCBE, core.MPCQT},
		{core.MPCQT, core.Mpv, core.IINA},
		{core.VLC},
		viaMPRIS,
		{core.PotPlayer},
		{core.Kodi},
		{core.Plex, core.Stremio, core.Jellyfin, core.Emby},
	}
	if len(readers) != len(want) {
		t.Fatalf("%d reader rows, want %d", len(readers), len(want))
	}
	own := map[core.PlayerID]int{}   // rows of its own that answer as the player
	mpris := map[core.PlayerID]int{} // the MPRIS row
	for i, r := range readers {
		if !slices.Equal(r.answers, want[i]) {
			t.Errorf("row %d answers as %v, want %v", i, r.answers, want[i])
		}
		for _, id := range r.answers {
			if i == 3 {
				mpris[id]++
			} else {
				own[id]++
			}
		}
	}
	for _, p := range core.Players() {
		switch {
		case p.MPRISOnly && (own[p.ID] > 0 || mpris[p.ID] == 0):
			t.Errorf("%s is read only through MPRIS: %d rows of its own, MPRIS %d", p.Name, own[p.ID], mpris[p.ID])
		case !p.MPRISOnly && own[p.ID] == 0:
			t.Errorf("%s has no reader row of its own", p.Name)
		}
	}
}
