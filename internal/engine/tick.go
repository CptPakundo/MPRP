package engine

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/CptPakundo/MPRP/internal/artwork"
	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/discord"
)

// tick is one check: it reads the settings (startCheck) and asks the players (observe), decides what to do under e.mu
// (decideLocked; the logic is decide, a pure function), then does it with e.mu released (act): ask again soon, take
// the status down, connect to Discord, or send an update.
func (e *Engine) tick(r *run) {
	if e.rest(r) {
		return
	}
	cfg, st := e.startCheck()
	o := e.observe(r.ctx, cfg)
	if d, a, ok := e.decideLocked(r, st, o); ok {
		e.act(r, a, o, d)
	}
}

// acting is what act needs from the engine, read in the same critical section as the decision: act must not read it
// again, or ApplySettings could swap the connection in between.
type acting struct {
	st    stamp            // cfgGen and discGen as the decision saw them
	rpc   *discord.Client  // the connection the send or the clear after a long pause goes to
	art   *artwork.Artwork // the finder the send looks up with
	shown bool             // a status may be up (the idle clear books it)
	clear *discord.Client  // the idle clear's connection: nil when Discord is not connected, or nothing is to be cleared now
}

// decideLocked decides in one locked block. A check whose run ended, or whose settings changed, while the players
// were asked decides nothing (ok false). Otherwise it books the decision and reads what act needs. The lines decide
// queued are written once e.mu is released, before act asks Discord.
func (e *Engine) decideLocked(r *run, st stamp, o observation) (d decision, a acting, ok bool) {
	e.locked(func(out *pendingLog) {
		if e.cur != r || e.cfgGen != st.cfg {
			// stopped, or started again, while the players were asked: the answer is not this run's; or the settings
			// changed (ApplySettings asks for the next check at once)
			return
		}
		d, ok = decide(e.chk, e.world(), o), true
		e.chk = d.next
		if d.activeVisible {
			e.shown.hidden = false
		}
		if d.pauseCleared {
			e.shown.preview = nil // the status is marked cleared after a long pause although nothing was up
		}
		st.disc = e.discGen
		a = acting{st: st, rpc: e.disc.rpc, art: e.art, shown: e.shown.up}
		// nothing plays: what is shown is cleared, and while nothing plays it is cleared again now and then
		if d.step == stepClearIdle && e.disc.ready && (e.shown.up || time.Since(e.clears.at) >= e.pace.reclearEvery) {
			a.clear = e.disc.rpc
		}
		*out = d.log
	})
	return d, a, ok
}

// act does what the check decided (e.mu released).
func (e *Engine) act(r *run, a acting, o observation, d decision) {
	switch d.step {
	case stepAskAgain:
		time.AfterFunc(min(missWait, e.pollInterval(o.cfg)), e.Wake)
	case stepClearIdle:
		e.clearWhenIdle(r, a.clear, a.shown, o.hidden, o.ended)
	case stepConnect:
		e.connectDiscord(r)
	case stepClearPaused:
		e.clearWhenPausedLong(r, a.rpc, o.cfg.PauseClearMinutes)
	case stepSend:
		e.sendUpdate(r, a.rpc, a.st, o.info, &o.cfg, a.art, o.at)
	}
}

// startCheck reads the settings the check works with, and what they were read under (st.cfg); it counts the time
// shown, and writes the stats file once e.mu is released.
func (e *Engine) startCheck() (cfg core.Config, st stamp) {
	var save *statWrite
	e.locked(func(*pendingLog) {
		cfg, st = e.cfg, stamp{cfg: e.cfgGen}
		save = e.statTime(time.Now(), e.pollInterval(cfg))
	})
	e.writeStats(save)
	return cfg, st
}

// observe asks the players and works out what their answer means with the settings cfg. Called with e.mu released:
// a panic in here is logged by the loop and must not leave e.mu held.
func (e *Engine) observe(ctx context.Context, cfg core.Config) observation {
	o := observation{info: e.fetchPlayer(ctx, cfg)}
	o.at = time.Now() // when the player reported its position
	if o.info != nil {
		cfg = appNameFor(cfg, o.info.Player)
	}
	o.ended = endedAt(o.info)
	o.active = o.info != nil && o.info.File != "" && (o.info.State == core.StatePaused || o.info.State == core.StatePlaying) && !o.ended
	// a song with "Show songs" off is kept off like a listed file: no status, no lookup, and it is not opened
	o.hidden = o.active && (!cfg.ShowSongs && o.info.IsSong() || listed(o.info, cfg.HideFiles))
	if !o.active {
		e.songs.forget()
	} else if !o.hidden { // a file that is listed by its name is never opened; its tags may be listed too
		var ready bool
		o.info, ready = e.withSong(ctx, o.info)
		// with a list to check, nothing is shown before the tags are there
		o.hidden = !ready && len(cfg.HideFiles) > 0 || listed(o.info, cfg.HideFiles)
	}
	// "auto": the stream form of the status while Discord shares the screen, the usual one otherwise
	if cfg.StreamTitle == core.StreamAuto {
		o.live = o.active && !o.hidden && !cfg.HideTitle && e.sharing() // a hidden title has no stream form
		cfg.StreamTitle = core.StreamOff
		if o.live {
			cfg.StreamTitle = core.StreamAlways
		}
	}
	o.cfg = cfg
	return o
}

// world is what decide reads from the rest of the engine (e.mu held).
func (e *Engine) world() world {
	return world{shown: e.shown.up, ready: e.disc.ready, retryAt: e.backoff.at, pauseUnit: e.pace.pauseUnit}
}

// stamp is what a check read its settings (cfgGen) and its Discord connection (discGen) under: a send is let go
// when either changed meanwhile (ApplySettings).
type stamp struct{ cfg, disc uint64 }

func (e *Engine) loop(r *run) {
	for {
		func() {
			defer func() {
				if p := recover(); p != nil {
					e.log(slog.LevelError, fmt.Sprintf("%v", p))
				}
			}()
			e.tick(r)
		}()
		var interval time.Duration
		e.locked(func(*pendingLog) {
			interval = e.pollInterval(e.cfg) // read each time: a settings change takes effect without a restart
		})
		t := time.NewTimer(interval)
		select {
		case <-r.ctx.Done():
			t.Stop()
			return
		case <-t.C:
		case <-e.wake:
			t.Stop()
		}
	}
}

// pollInterval is how often the players are asked: the setting, but never more often than minPoll.
func (e *Engine) pollInterval(cfg core.Config) time.Duration {
	interval := time.Duration(cfg.PollInterval) * time.Millisecond
	if interval < e.pace.minPoll {
		interval = e.pace.minPoll
	}
	return interval
}

// minPoll is the shortest interval between checks (tests shorten it: Options.MinPoll).
const minPoll = 250 * time.Millisecond

// reclearEvery is how often the status is cleared again while nothing plays and Discord is connected (tests shorten
// it: Options.ReclearEvery): Discord limits a status to five changes in 20 seconds, and once a minute keeps far below that.
const reclearEvery = time.Minute

// missWait is how soon the players are asked again after a check in which none answered while a status is up.
const missWait = time.Second

// Backoff after a status Discord did not take: the wait doubles at most this many times, and never passes
// sendBackoffCap times the first wait.
const (
	sendBackoffMaxDoublings = 4
	sendBackoffCap          = 12
)

// retryAfter is the first wait after a status Discord did not take (tests shorten it: Options.RetryAfter).
const retryAfter = 5 * time.Second

// endSlack: a player paused this close to the end of the file has finished it (some stay paused on the last frame).
const endSlack = 3000 // ms

// endedAt reports whether the player is paused at the end of its file: that is a finished video, not a pause.
func endedAt(info *core.Info) bool {
	return info != nil && info.State == core.StatePaused && info.Duration > 0 && info.Position >= info.Duration-endSlack
}

// recheckAfter is when an episode shown without its title is looked up again, in minutes after it was shown (or after
// the previous try): a catalog that did not answer gets another chance while the episode plays.
var recheckAfter = []float64{2.5, 5, 15}
