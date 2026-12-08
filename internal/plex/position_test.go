package plex

import (
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// Now moves a playing video on by the time since its report, only while it plays (not paused, not buffering), and
// never past its duration when that is known.
func TestNowPositionRunsOnUpToTheDuration(t *testing.T) {
	now := time.Unix(1000, 0)
	cases := []struct {
		name      string
		state     string
		offset    int
		ago       time.Duration
		dur       int
		wantState int
		wantPos   int
	}{
		{"playing", "playing", 1000, 2 * time.Second, 5000, core.StatePlaying, 3000},
		{"playing past the end", "playing", 1000, 10 * time.Second, 5000, core.StatePlaying, 5000},
		{"playing, length not known", "playing", 1000, 10 * time.Second, 0, core.StatePlaying, 11000},
		{"buffering", "buffering", 1000, 10 * time.Second, 60000, core.StatePlaying, 1000},
		{"paused", "paused", 1000, 10 * time.Second, 60000, core.StatePaused, 1000},
		{"paused past the end", "paused", 7000, 0, 5000, core.StatePaused, 5000},
	}
	for _, c := range cases {
		w := &Watcher{conn: true, now: func() time.Time { return now }, players: map[string]*playback{
			"player-1": {ratingKey: "101", state: c.state, offset: c.offset, at: now.Add(-c.ago),
				item: &Item{Type: "movie", Title: "Sample Movie", Year: 2020, Duration: c.dur}},
		}}
		in := w.Now()
		if in == nil || in.State != c.wantState || in.Position != c.wantPos || in.Duration != c.dur {
			t.Errorf("%s: %+v, want state %d, position %d, duration %d", c.name, in, c.wantState, c.wantPos, c.dur)
		}
	}
}
