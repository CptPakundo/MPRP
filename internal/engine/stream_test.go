package engine

import (
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// The stream title is for videos: a song stays "Listening to" with it on.
func TestStreamTitleLeavesMusicAlone(t *testing.T) {
	cfg := core.DefaultConfig()
	cfg.StreamTitle = core.StreamAlways
	song := &core.Info{File: "Sample Song.mp3", State: 2, Position: 1000, Duration: 200000, Rate: 1}
	if b := buildActivity(song, &cfg, nil, nil, time.Now()); b.activity == nil || b.activity.Type != 2 {
		t.Errorf("a song: %+v, want a Listening activity", b.activity)
	}
	video := &core.Info{File: "Sample Movie (2020).mkv", State: 2, Position: 1000, Duration: 6000000, Rate: 1}
	if b := buildActivity(video, &cfg, nil, nil, time.Now()); b.activity == nil || b.activity.Type != 0 || b.activity.Name != "Sample Movie" {
		t.Errorf("a video: %+v, want Playing with the title as its name", b.activity)
	}
}

// The stream form is sent again when its text bar fills another cell (streamBar against barShown); a song, a hidden
// title and the usual status have no such bar, so they are not sent more often.
func TestStreamBarOnlyForTheStreamForm(t *testing.T) {
	cfg := core.DefaultConfig()
	cfg.StreamTitle = core.StreamAlways
	video := &core.Info{File: "Sample Movie (2020).mkv", State: 2, Position: 0, Duration: 1200000, Rate: 1}
	start := streamBar(video, &cfg)
	if start == "" {
		t.Fatal("no bar for a video in the stream form")
	}
	video.Position = 40000 // under half a cell (100 s at 12 cells over 20 minutes): no new update
	if streamBar(video, &cfg) != start {
		t.Error("the bar changed within its first cell")
	}
	video.Position = 150000
	if streamBar(video, &cfg) == start {
		t.Error("the bar did not change after a cell filled")
	}
	song := &core.Info{File: "Sample Song.mp3", State: 2, Duration: 200000, Rate: 1}
	hidden := cfg
	hidden.HideTitle = true
	off := cfg
	off.StreamTitle = core.StreamOff
	if streamBar(song, &cfg) != "" || streamBar(video, &hidden) != "" || streamBar(video, &off) != "" {
		t.Error("a song, a hidden title or the usual status has a stream bar")
	}
}

// The progress bar is counted from the moment the player reported its position, not from the moment the title's
// lookup is done.
func TestProgressCountsFromWhenThePlayerAnswered(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000)
	info := &core.Info{File: "Sample Movie (2020).mkv", State: 2, Position: 60000, Duration: 6000000, Rate: 1}
	for _, hide := range []bool{false, true} {
		cfg := core.DefaultConfig()
		cfg.HideTitle = hide
		b := buildActivity(info, &cfg, nil, nil, at)
		if b.activity == nil || b.activity.Timestamps == nil {
			t.Fatalf("hidden=%v: %+v", hide, b.activity)
		}
		if ts := b.activity.Timestamps; ts.Start != at.UnixMilli()-60000 || ts.End != at.UnixMilli()+5940000 {
			t.Errorf("hidden=%v: start=%d end=%d", hide, ts.Start, ts.End)
		}
	}
}
