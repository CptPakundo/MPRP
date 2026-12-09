package core

import (
	"math"
	"testing"
)

// TestPlaybackRateFallback: a player that reports no usable speed (0, negative or not a number) is taken as playing at
// 1x, so the progress bar's start and end are the position and the rest of the length from now.
func TestPlaybackRateFallback(t *testing.T) {
	const (
		now      = 1_700_000_000_000
		position = 600_000
		duration = 2_700_000
	)
	cfg := DefaultConfig()
	for _, c := range []struct {
		name string
		rate float64
	}{{"1x", 1}, {"unreported", 0}, {"negative", -1}, {"not a number", math.NaN()}} {
		info := &Info{File: "Sample Show S01E02.mkv", State: StatePlaying, Position: position, Duration: duration, Rate: c.rate}
		a := BuildActivity(info, &cfg, now, nil, nil)
		if a == nil || a.Timestamps == nil {
			t.Fatalf("%s: no timestamps: %+v", c.name, a)
		}
		if want := (Timestamps{Start: now - position, End: now + duration - position}); *a.Timestamps != want {
			t.Errorf("%s: timestamps %+v, want %+v", c.name, *a.Timestamps, want)
		}
	}
	// a real speed still scales them: at 2x the rest of the video takes half as long
	info := &Info{File: "Sample Show S01E02.mkv", State: StatePlaying, Position: position, Duration: duration, Rate: 2}
	a := BuildActivity(info, &cfg, now, nil, nil)
	if want := (Timestamps{Start: now - position/2, End: now + (duration-position)/2}); a == nil || a.Timestamps == nil || *a.Timestamps != want {
		t.Errorf("2x: %+v, want %+v", a, want)
	}
}
