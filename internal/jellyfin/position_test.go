package jellyfin

import (
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// Now moves a playing video on by the time since its report, only while it is not paused, and never past its
// duration when that is known.
func TestNowPositionRunsOnUpToTheDuration(t *testing.T) {
	now := time.Unix(1000, 0)
	cases := []struct {
		name      string
		paused    bool
		offset    int
		ago       time.Duration
		dur       int
		wantState int
		wantPos   int
	}{
		{"playing", false, 1000, 2 * time.Second, 5000, core.StatePlaying, 3000},
		{"playing past the end", false, 1000, 10 * time.Second, 5000, core.StatePlaying, 5000},
		{"playing, length not known", false, 1000, 10 * time.Second, 0, core.StatePlaying, 11000},
		{"paused", true, 1000, 10 * time.Second, 60000, core.StatePaused, 1000},
		{"paused past the end", true, 7000, 0, 5000, core.StatePaused, 5000},
	}
	for _, c := range cases {
		w := &Watcher{conn: true, now: func() time.Time { return now }, play: &playback{key: "s1/i1", paused: c.paused,
			offset: c.offset, at: now.Add(-c.ago),
			item: Item{Name: "Sample Movie", Type: "Movie", ProductionYear: 2020, RunTimeTicks: int64(c.dur) * ticksPerMillisecond}}}
		in := w.Now()
		if in == nil || in.State != c.wantState || in.Position != c.wantPos || in.Duration != c.dur {
			t.Errorf("%s: %+v, want state %d, position %d, duration %d", c.name, in, c.wantState, c.wantPos, c.dur)
		}
	}
}
