package engine_test

import (
	"strings"
	"testing"
	"time"
)

// A Discord that refuses every status is not asked at every check: the engine waits longer after each failure, names
// the failure once in the log, and shows the status as soon as Discord takes it again.
func TestFailedSendsArePaced(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, _, d, l := setup(t)
		d.set(func(d *disc) { d.rejectAll = true })
		e.Start()
		failures := func() (n int) {
			l.mu.Lock()
			defer l.mu.Unlock()
			for _, s := range l.l {
				if strings.Contains(s, "Failed to update the status") {
					n++
				}
			}
			return n
		}
		eventually(t, "a first refusal", func() bool { return failures() >= 1 })
		eventually(t, "the refusal in the window", func() bool { return e.Status().LastError != nil })
		// 40 checks pass: unpaced, each would send. The waits are 4, 8, 16 and 32 checks long (Options.RetryAfter).
		time.Sleep(40 * testPoll)
		if n := len(d.list()); n < 3 || n > 9 {
			t.Errorf("%d requests in 40 checks: a refused status is tried again, but after a growing wait", n)
		}
		if n := failures(); n != 1 {
			t.Errorf("the same failure was logged %d times", n)
		}
		d.set(func(d *disc) { d.rejectAll = false })
		eventually(t, "the status once Discord takes it", func() bool {
			s := e.Status()
			return s.NowPlaying != nil && s.LastError == nil
		})
	})
}
