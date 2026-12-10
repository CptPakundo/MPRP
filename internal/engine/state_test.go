package engine_test

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"

	"github.com/CptPakundo/MPRP/internal/engine"
)

// count is how many log lines contain sub.
func (l *logs) count(sub string) (n int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range l.l {
		if strings.Contains(s, sub) {
			n++
		}
	}
	return n
}

// dropConnections closes every connection of the fake Discord, as a Discord that restarts does.
func dropConnections(d *disc) {
	d.mu.Lock()
	for _, c := range d.conns {
		c.Close()
	}
	d.mu.Unlock()
}

// How TestStatusConverges waits for the quiet state: it looks every settlePoll, at most settleBudget times, and the
// state counts only once it holds for settleHolds looks in a row (200 ms). One look is not enough: after a change of
// the Discord application the old connection is cleared in the background (closeDiscord), so its last status can
// still be up for a moment (about 13 ms seen) and pass for the right one, and the new connection's status then joins
// it.
const (
	settlePoll   = 20 * time.Millisecond
	settleBudget = 400
	settleHolds  = 10
)

// The engine's state is spread over many fields that several goroutines change. Whatever happens in whatever order
// (the player pauses, seeks, changes file, stops or goes away; Discord refuses, answers late, fails clears or
// restarts; the settings change, the Discord application too; the engine is stopped and started), once things are
// quiet Discord must show exactly what the player's last state calls for: one status for the file that plays, or none.
//
// Eight fixed orders run every time. MPRP_CONVERGE_SEEDS=500 tries that many (for a hunt after a change to the tick).
func TestStatusConverges(t *testing.T) {
	seeds := int64(8)
	if n, err := strconv.ParseInt(os.Getenv("MPRP_CONVERGE_SEEDS"), 10, 64); err == nil && n > 0 {
		seeds = n
	}
	for seed := int64(1); seed <= seeds; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			inBubble(t, func(t *testing.T) {
				rng := rand.New(rand.NewSource(seed))
				m := newMPC(t)
				e, d, l := newTestEngine(t, withPort(m.port), func(_ *core.Config, o *engine.Options) { o.ReclearEvery = 8 * testPoll })
				episode := 1
				m.set(func(m *mpc) {
					m.file, m.filepath = "Sample.Show.S01E01.mkv", `C:\TV\Sample Show\Season 1\Sample.Show.S01E01.mkv`
				})
				steps := []struct {
					name string
					do   func()
				}{
					{"play", func() { m.set(func(m *mpc) { m.state, m.down = 2, false }) }},
					{"pause", func() { m.set(func(m *mpc) { m.state = 1 }) }},
					{"seek", func() { m.set(func(m *mpc) { m.pos = 60000 + rng.Intn(1200000) }) }},
					{"next file", func() {
						episode = episode%9 + 1
						name := fmt.Sprintf("Sample.Show.S01E%02d.mkv", episode)
						m.set(func(m *mpc) { m.file, m.filepath, m.pos = name, `C:\TV\Sample Show\Season 1\`+name, 60000 })
					}},
					{"stop", func() { m.set(func(m *mpc) { m.state = 0 }) }},
					{"player closed", func() { m.set(func(m *mpc) { m.down = true }) }},
					{"player back", func() { m.set(func(m *mpc) { m.down = false }) }},
					{"Discord refuses Watching", func() { d.set(func(d *disc) { d.reject = !d.reject }) }},
					{"Discord refuses everything", func() { d.set(func(d *disc) { d.rejectAll = !d.rejectAll }) }},
					{"Discord fails clears", func() { d.set(func(d *disc) { d.failClears = !d.failClears }) }},
					{"Discord answers late", func() {
						d.set(func(d *disc) {
							if d.slow == 0 {
								d.slow = 3 * testPoll
							} else {
								d.slow = 0
							}
						})
					}},
					{"Discord drops the next request", func() { d.set(func(d *disc) { d.dropNext = true }) }},
					{"Discord restarts", func() { dropConnections(d) }},
					{"settings change", func() {
						cfg := e.Config()
						cfg.TextProgressBar = !cfg.TextProgressBar
						e.ApplySettings(cfg)
					}},
					{"another Discord application", func() {
						cfg := e.Config()
						if cfg.ClientID == "1" {
							cfg.ClientID = core.DefaultConfig().ClientID
						} else {
							cfg.ClientID = "1"
						}
						e.ApplySettings(cfg)
					}},
					{"stop and start", func() { e.Stop(); e.Start() }},
					{"wake", func() { e.Wake() }},
				}
				e.Start()
				var done []string
				for i := 0; i < 40; i++ {
					s := steps[rng.Intn(len(steps))]
					done = append(done, s.name)
					s.do()
					time.Sleep(time.Duration(rng.Intn(3*int(testPoll))) + time.Millisecond)
				}
				// quiet: Discord behaves again, the player keeps its last state
				d.set(func(d *disc) { d.reject, d.rejectAll, d.failClears, d.slow, d.dropNext = false, false, false, 0, false })
				e.Start()
				m.mu.Lock()
				active, paused := !m.down && (m.state == 1 || m.state == 2), m.state == 1
				m.mu.Unlock()
				problem := ""
				settled := func() bool {
					shown := d.showing()
					s := e.Status()
					if !active {
						if problem = fmt.Sprintf("nothing plays, but Discord shows %v (status %+v)", shown, s); len(shown) != 0 {
							return false
						}
						return s.NowPlaying == nil && s.Preview == nil
					}
					if problem = fmt.Sprintf("episode %d plays (paused: %v), but Discord shows %v (status %+v)", episode, paused, shown, s); len(shown) != 1 {
						return false
					}
					b, _ := json.Marshal(shown[0])
					txt := string(b)
					// The basic status (sent to a Discord that refused the Watching one for this file) carries the show's
					// name only: its form is pinned by the recorded data (core.LegacyActivity).
					rightFile := strings.Contains(txt, fmt.Sprintf("Episode %d", episode)) || strings.Contains(txt, fmt.Sprintf("E%02d", episode))
					if shown[0]["type"] == nil {
						rightFile = strings.Contains(txt, "Sample Show")
					}
					showsPause := strings.Contains(txt, "Paused") || strings.Contains(txt, "⏸")
					return rightFile && showsPause == paused && s.NowPlaying != nil && s.LastError == nil && s.Paused == paused
				}
				stable := 0
				for i := 0; i < settleBudget && stable < settleHolds; i++ {
					if settled() {
						stable++
					} else {
						stable = 0
					}
					time.Sleep(settlePoll)
				}
				if stable < settleHolds {
					l.mu.Lock()
					tail := l.l[max(0, len(l.l)-25):]
					l.mu.Unlock()
					t.Fatalf("%s\nsteps: %s\nlog tail:\n%s", problem, strings.Join(done, ", "), strings.Join(tail, "\n"))
				}
			})
		})
	}
}

// One check in which no player answers does not take the status down (a player that is busy for a moment); the
// players are asked again at once, and only a second silent check clears it.
func TestOneMissedAnswerKeepsTheStatus(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d, l := setup(t)
		e.Start()
		eventually(t, "a status", func() bool { return len(d.showing()) == 1 })
		sent := len(d.list())
		asked := func() (n int) { m.set(func(m *mpc) { n = m.asked }); return n }

		before := asked()
		m.set(func(m *mpc) { m.skip = 1 })
		eventually(t, "the player asked again after the miss", func() bool { return asked() >= before+3 })
		if n := len(d.list()); n != sent || len(d.showing()) != 1 {
			t.Fatalf("one missed answer sent %d requests to Discord; it should change nothing", n-sent)
		}
		if l.has("No player reachable") || e.Status().NowPlaying == nil {
			t.Errorf("one missed answer was taken for a closed player")
		}

		m.set(func(m *mpc) { m.skip = 4 })
		eventually(t, "the status cleared after two silent checks", func() bool { return len(d.showing()) == 0 })
		eventually(t, "the status back when the player answers again", func() bool { return len(d.showing()) == 1 })
	})
}
