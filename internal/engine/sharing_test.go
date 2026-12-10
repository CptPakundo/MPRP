package engine_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/CptPakundo/MPRP/internal/core"

	"github.com/CptPakundo/MPRP/internal/engine"
)

// No test reads this computer's record of Discord's screen capture: a test that wants a stream sets Options.Sharing.
func init() {
	engine.SetDefaultSharing(func() bool { return false }, func(context.Context, func()) {})
}

// With the stream title on "auto" (the default) the status is the usual Watching one, turns into "Playing <title>"
// while Discord shares the screen, and turns back when the stream ends. The same file is sent again each time.
func TestStatusFollowsTheScreenShare(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		var sharing atomic.Bool
		m := newMPC(t)
		e, d, l := newTestEngine(t, withPort(m.port), func(_ *core.Config, o *engine.Options) { o.Sharing = sharing.Load })
		e.Start()
		eventually(t, "the Watching status", func() bool {
			s := d.showing()
			return len(s) == 1 && s[0]["type"] == float64(3)
		})
		sharing.Store(true)
		eventually(t, "the Playing status while the screen is shared", func() bool {
			s := d.showing()
			return len(s) == 1 && s[0]["type"] == nil && s[0]["name"] == "Show Name" && l.has("screen share began")
		})
		// booked when Discord's answer is there, a moment after Discord has the status
		eventually(t, "the window's preview in the Playing form", func() bool { p := e.Status().Preview; return p != nil && !p.Watching })
		sharing.Store(false)
		eventually(t, "the Watching status again", func() bool {
			s := d.showing()
			return len(s) == 1 && s[0]["type"] == float64(3) && l.has("screen share ended")
		})
	})
}
