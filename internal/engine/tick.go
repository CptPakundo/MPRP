package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// tick is one check: ask the players (observe), decide what to do (decide, under e.mu), then take the status down
// (clearWhenIdle, clearWhenPausedLong), connect to Discord, or send an update (sendUpdate). e.mu is released around
// every call that does I/O (a player, Discord, the log), so each helper below says whether it expects it held. Its
// main section is the one place that takes e.mu by hand rather than in a locked block: it hands the held lock to the
// two clears.
func (e *Engine) tick(r *run) {
	if e.rest(r) {
		return
	}
	cfg, st := e.startCheck()
	o := e.observe(r.ctx, cfg)

	e.mu.Lock()
	if e.cur != r || e.cfgGen != st.cfg {
		// stopped, or started again, while the players were asked: the answer is not this run's; or the settings changed
		// (ApplySettings asks for the next check at once)
		e.mu.Unlock()
		return
	}
	d := decide(e.chk, e.world(), o)
	// The lines decide queued wait in out until e.mu is released: every exit writes them right after its Unlock
	// (clearWhenIdle and clearWhenPausedLong after theirs), before Discord is asked.
	out := d.log
	e.chk = d.next
	if d.activeVisible {
		e.hidden = false
	}
	if d.pauseCleared {
		e.preview = nil // the status is marked cleared after a long pause although nothing was up
	}
	switch d.step {
	case stepClearIdle:
		e.clearWhenIdle(r, o.hidden, o.ended, out)
		return
	case stepClearPaused:
		e.clearWhenPausedLong(r, e.disc.rpc, o.cfg.PauseClearMinutes, out)
		return
	}
	rpc, art := e.disc.rpc, e.art
	st.disc = e.discGen
	e.mu.Unlock()
	e.writeLog(out)
	switch d.step {
	case stepAskAgain:
		time.AfterFunc(min(missWait, e.pollInterval(o.cfg)), e.Wake)
	case stepConnect:
		e.connectDiscord(r)
	case stepSend:
		e.sendUpdate(r, rpc, st, o.info, &o.cfg, art, o.at)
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
	o.hidden = o.active && (core.MatchesHideList(o.info.File, o.info.FullDir, cfg.HideFiles) || hiddenWhere(o.info.Where, cfg.HideFiles))
	// "auto": the stream form of the status while Discord shares the screen, the usual one otherwise
	if cfg.StreamTitle == "auto" {
		o.live = o.active && !o.hidden && !cfg.HideTitle && e.sharing() // a hidden title has no stream form
		cfg.StreamTitle = "off"
		if o.live {
			cfg.StreamTitle = "always"
		}
	}
	o.cfg = cfg
	return o
}

// world is what decide reads from the rest of the engine (e.mu held).
func (e *Engine) world() world {
	return world{shown: e.shown, ready: e.disc.ready, retryAt: e.backoff.at, pauseUnit: e.pace.pauseUnit}
}

// stamp is what a check read its settings (cfgGen) and its Discord connection (discGen) under: a send is let go
// when either changed meanwhile (ApplySettings).
type stamp struct{ cfg, disc uint64 }

func (e *Engine) loop(r *run) {
	for {
		func() {
			defer func() {
				if p := recover(); p != nil {
					e.log("ERROR", fmt.Sprintf("%v", p))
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
// the previous try): a catalog that did not answer gets another chance while the episode plays. Read-only; tests
// replace it through Options.RecheckAfter.
var recheckAfter = []float64{2.5, 5, 15}
