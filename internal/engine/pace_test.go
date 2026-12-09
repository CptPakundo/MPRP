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

// The log names the file the title came from (a wrong title can only be traced back to it), but never its folder path.
func TestLogNamesTheFile(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d, l := setup(t)
		e.Start()
		eventually(t, "shown", func() bool { return len(d.list()) >= 1 && l.has("Playing: ") })
		if !l.has(`(MPC-HC: "Show.Name.S01E01.720p.mkv")`) {
			t.Fatalf("the log should name the file:\n%s", strings.Join(l.l, "\n"))
		}

		// a file that is just an episode number takes the show's name from its folder: the log says so
		n := len(d.list())
		m.set(func(m *mpc) { m.file, m.filepath = "E03.mkv", `C:\TV\Sample Show\Season 1\E03.mkv` })
		eventually(t, "the next file shown", func() bool { return len(d.list()) > n && l.has(`"E03.mkv"`) })
		if !l.has(`(MPC-HC: "E03.mkv", show name from its folder)`) {
			t.Fatalf("the log should say the name came from the folder:\n%s", strings.Join(l.l, "\n"))
		}
		l.mu.Lock()
		all := strings.Join(l.l, "\n")
		l.mu.Unlock()
		if strings.Contains(all, `C:\`) || strings.Contains(all, `TV\`) {
			t.Fatalf("the log must not record the folder path:\n%s", all)
		}
	})
}
