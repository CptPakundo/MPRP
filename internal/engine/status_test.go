package engine_test

import (
	"testing"
	"time"
)

// Discord is only contacted once something plays: until then the window must not claim it is missing.
func TestDiscordOnStandbyUntilSomethingPlays(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, _, _ := setup(t)
		m.set(func(m *mpc) { m.state = -1 })
		e.Start()
		time.Sleep(600 * time.Millisecond)
		if s := e.Status(); s.Discord != "standby" {
			t.Fatalf("nothing played yet: %+v", s)
		}
		m.set(func(m *mpc) { m.state = 2 })
		eventually(t, "connected", func() bool { return e.Status().Discord == "connected" })
	})
}

func (l *logs) list() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.l...)
}
