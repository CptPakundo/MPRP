package engine

import (
	"context"
	"fmt"
	"sync"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/kodi"
	"github.com/CptPakundo/MPRP/internal/vlchttp"
)

// Probe states of a player that answers.
const (
	ProbePlaying = "playing"
	ProbePaused  = "paused"
	ProbeIdle    = "idle"
)

// PlayerProbe is what "Run a check" learns about one player or account. It never holds a title or a file name.
type PlayerProbe struct {
	Name    string // what the window calls it ("MPC-HC", "VLC", "Plex")
	Account bool   // Plex, Stremio, Jellyfin or Emby: Answers then means "signed in", and nothing was asked
	Answers bool
	State   string // ProbePlaying, ProbePaused or ProbeIdle while Answers (players only)
	Problem string // why a player that seems to be there does not answer, when that is known
}

// DiscordRunning reports whether Discord's connection point exists. Like the engine's own look, it never connects.
func (e *Engine) DiscordRunning() bool { return e.discordRunning() }

// stateOf names what a player's answer says, without the file.
func stateOf(in *core.Info) string {
	switch in.State {
	case core.StatePlaying, core.StateSeeking:
		return ProbePlaying
	case core.StatePaused:
		return ProbePaused
	}
	return ProbeIdle
}

// Probe asks every player the engine would ask with the current settings once, and lists which answer and what they
// do. Unlike fetchPlayer it changes nothing in the engine (no problem hint, no log line, no watcher) and works
// whether or not the engine runs. It honours the same test hooks as the engine. The accounts are not asked: they are
// only reported as signed in or not.
func (e *Engine) Probe(ctx context.Context) []PlayerProbe {
	cfg := e.Config()
	// each reader gives its steps; they run side by side and are put back in the order the engine asks
	var steps []probeStep
	for _, r := range readers {
		if r.on(cfg, &e.opts) {
			steps = append(steps, r.probe(e, ctx, cfg)...)
		}
	}
	results := make([][]PlayerProbe, len(steps))
	var wg sync.WaitGroup
	for i, step := range steps {
		wg.Add(1)
		Go(e.log, "A player check", func() {
			defer wg.Done()
			results[i] = step()
		})
	}
	wg.Wait()
	var out []PlayerProbe
	for _, r := range results {
		out = append(out, r...)
	}
	return out
}

// probeRow is the row of one player: what it answered (in, nil = nothing) under its own name when it gave one, or
// why it did not answer.
func probeRow(name string, in *core.Info, problem string) []PlayerProbe {
	if in == nil {
		return []PlayerProbe{{Name: name, Problem: problem}}
	}
	if in.Player != "" {
		name = in.Player
	}
	return []PlayerProbe{{Name: name, Answers: true, State: stateOf(in)}}
}

// The rows of the readers table (readers.go) for Run a check. They never touch the check's own readers and problems
// (e.vlc, e.kodi): VLC and Kodi are asked through readers of their own.

func (e *Engine) probeMPCWeb(ctx context.Context, cfg core.Config) []probeStep {
	return []probeStep{func() []PlayerProbe {
		return probeRow(fmt.Sprintf("MPC-HC, MPC-BE or MPC-QT (web interface, port %d)", cfg.Port), e.fetchMPC(ctx, cfg.Port), "")
	}}
}

// probePipes asks every pipe, MPC-QT's too (the selfcheck leaves out a second MPC-QT row).
func (e *Engine) probePipes(_ context.Context, cfg core.Config) []probeStep {
	var steps []probeStep
	for _, p := range e.pipeList()(cfg) {
		steps = append(steps, func() []PlayerProbe { return probeRow(p.Name, askPipe(p), "") })
	}
	return steps
}

func (e *Engine) probeVLC(ctx context.Context, cfg core.Config) []probeStep {
	return []probeStep{func() []PlayerProbe {
		in, problem, _ := queryVLC(ctx, &vlchttp.Reader{Client: e.opts.HTTPClient}, cfg)
		return probeRow("VLC", in, problem)
	}}
}

func (e *Engine) probeMPRIS(context.Context, core.Config) []probeStep {
	return []probeStep{func() []PlayerProbe {
		var out []PlayerProbe
		for _, in := range e.mprisQuery()(localQueryTimeout) {
			out = append(out, probeRow("a player on D-Bus", in, "")...)
		}
		if len(out) == 0 {
			out = probeRow("video players on D-Bus (MPRIS)", nil, "")
		}
		return out
	}}
}

func (e *Engine) probePotPlayer(context.Context, core.Config) []probeStep {
	return []probeStep{func() []PlayerProbe {
		var out []PlayerProbe
		for _, in := range e.potPlayerQuery()() {
			in.Player = "PotPlayer"
			out = append(out, probeRow("PotPlayer", in, "")...)
		}
		if len(out) == 0 {
			out = probeRow("PotPlayer", nil, "")
		}
		return out
	}}
}

func (e *Engine) probeKodi(ctx context.Context, cfg core.Config) []probeStep {
	return []probeStep{func() []PlayerProbe {
		in, problem, _ := queryKodi(ctx, &kodi.Reader{Client: e.opts.HTTPClient}, cfg)
		return probeRow("Kodi", in, problem)
	}}
}

// probeAccounts reports the accounts from the settings, with no request: signed in or not.
func (e *Engine) probeAccounts(_ context.Context, cfg core.Config) []probeStep {
	return []probeStep{func() []PlayerProbe {
		out := []PlayerProbe{{Name: "Plex", Account: true, Answers: cfg.PlexToken != ""},
			{Name: "Stremio", Account: true, Answers: cfg.StremioKey != ""}}
		if cfg.JellyfinToken != "" && cfg.JellyfinAddress != "" {
			return append(out, PlayerProbe{Name: orJellyfin(cfg.JellyfinProduct), Account: true, Answers: true})
		}
		return append(out, PlayerProbe{Name: "Jellyfin or Emby", Account: true})
	}}
}
