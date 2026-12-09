package engine

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/CptPakundo/MPRP/internal/core"
)

// A webPlayer is a player asked over the network with settings the user can get wrong (VLC's web interface, Kodi's
// web server). Its row in readers is webPlayer{...}.row(). The engine keeps one asker per web player for its whole life
// and the problem that needs the user: logged once, shown in the window (Status.Hint) until an answer without one, a
// settings change that reaches the players, a new run or a rest.
type webPlayer struct {
	id       core.PlayerID                  // the player; Run a check shows its name ("VLC")
	on       func(cfg core.Config) bool     // asked at all (its password is set)
	place    func(cfg core.Config) []string // its part of "Looking for a player on ..."
	newQuery func(c *http.Client) webQuery  // a new asker: the check keeps one, Run a check makes its own each time
}

// webQuery asks once, within webQueryTimeout. A problem that needs the user comes back as two texts: short for Run a
// check, long for the log and the window.
type webQuery func(ctx context.Context, cfg core.Config) (in *core.Info, short, long string)

// webState is the check's side of one web player: its asker (fixed in New) and its problem (e.mu).
type webState struct {
	id      core.PlayerID
	query   webQuery
	problem string
}

// row is the web player's row in readers: the check asks it through the engine's own asker, Run a check through a new
// one that touches neither the problem nor the log.
func (w webPlayer) row() reader {
	return reader{
		on:  func(cfg core.Config, _ *Options) bool { return w.on(cfg) },
		ask: func(e *Engine, r *round, offer func(*core.Info) bool) { offer(e.fetchWeb(r.ctx, r.cfg, w.id)) },
		probe: func(e *Engine, ctx context.Context, cfg core.Config) []probeStep {
			return []probeStep{func() []PlayerProbe {
				in, short, _ := w.newQuery(e.opts.HTTPClient)(ctx, cfg)
				return probeRow(w.id.Name(), in, short)
			}}
		},
		place:   w.place,
		web:     &w,
		answers: []core.PlayerID{w.id},
	}
}

// newWebStates makes the engine's askers, one per web row of readers, in table order. The slice is never changed
// afterwards: it is read without e.mu (only a state's problem is under it).
func newWebStates(c *http.Client) []*webState {
	var webs []*webState
	for _, r := range readers {
		if r.web != nil {
			webs = append(webs, &webState{id: r.web.id, query: r.web.newQuery(c)})
		}
	}
	return webs
}

// fetchWeb asks the web player id for the check. A problem that needs the user is logged once and kept for the window.
func (e *Engine) fetchWeb(ctx context.Context, cfg core.Config, id core.PlayerID) *core.Info {
	var w *webState
	for _, s := range e.webs {
		if s.id == id {
			w = s
		}
	}
	in, _, problem := w.query(ctx, cfg)
	e.locked(func(out *pendingLog) {
		if problem != w.problem && problem != "" {
			out.add(slog.LevelWarn, problem)
		}
		w.problem = problem
	})
	return in
}

// clearWebProblems forgets every web player's problem (e.mu held).
func (e *Engine) clearWebProblems() {
	for _, w := range e.webs {
		w.problem = ""
	}
}

// webHints are the problems that are set, in the order the readers are asked (e.mu held).
func (e *Engine) webHints() []string {
	var hints []string
	for _, w := range e.webs {
		if w.problem != "" {
			hints = append(hints, w.problem)
		}
	}
	return hints
}
