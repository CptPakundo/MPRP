package engine

import (
	"fmt"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// tick is one check: ask the players, then take the status down (clearWhenIdle, clearWhenPausedLong), connect to
// Discord, or send an update (sendUpdate). e.mu is held between the reads and released around every call that does I/O
// (a player, Discord, the log), so each helper below says whether it expects it held. Its main section is the one place
// that takes e.mu by hand rather than in a locked block: it hands the held lock to the two clears.
func (e *Engine) tick(r *run) {
	if e.rest(r) {
		return
	}
	var cfg core.Config
	var st stamp
	var save *statWrite
	e.locked(func(*pendingLog) {
		cfg, st = e.cfg, stamp{cfg: e.cfgGen}
		save = e.statTime(time.Now(), e.pollInterval(cfg))
	})
	e.writeStats(save)

	info := e.fetchPlayer(r.ctx, cfg)
	now := time.Now() // when the player reported its position
	if info != nil {
		cfg = appNameFor(cfg, info.Player)
	}
	// worked out before the lock is taken: a panic in here is logged by the loop and must not leave e.mu held
	ended := endedAt(info)
	active := info != nil && info.File != "" && (info.State == core.StatePaused || info.State == core.StatePlaying) && !ended
	hidden := active && (core.MatchesHideList(info.File, info.FullDir, cfg.HideFiles) || hiddenWhere(info.Where, cfg.HideFiles))
	// "auto": the stream form of the status while Discord shares the screen, the usual one otherwise
	live := false
	if cfg.StreamTitle == "auto" {
		live = active && !hidden && !cfg.HideTitle && e.sharing() // a hidden title has no stream form
		cfg.StreamTitle = "off"
		if live {
			cfg.StreamTitle = "always"
		}
	}

	// The lines this section logs wait in out until e.mu is released: every exit writes them right after its Unlock
	// (clearWhenIdle and clearWhenPausedLong after theirs), before Discord is asked.
	var out pendingLog
	e.mu.Lock()
	if e.cur != r || e.cfgGen != st.cfg {
		// stopped, or started again, while the players were asked: the answer is not this run's; or the settings changed
		// (ApplySettings asks for the next check at once)
		e.mu.Unlock()
		e.writeLog(out)
		return
	}
	// One check without any answer is not yet "the player is gone": a player that loads a file or seeks on a slow disk
	// can miss one. While a status is up, the first silent check changes nothing and the players are asked again a
	// moment later; only a second silent check in a row takes the status down. (A player that answers "stopped" is
	// believed at once.)
	if info == nil && e.shown && !e.missed {
		e.missed = true
		e.mu.Unlock()
		e.writeLog(out)
		time.AfterFunc(min(missWait, e.pollInterval(cfg)), e.Wake)
		return
	}
	e.missed = false
	e.notePlayer(info, &out)

	if !active || hidden {
		e.clearWhenIdle(r, hidden, ended, out)
		return
	}
	e.hidden = false
	if !e.disc.ready {
		e.mu.Unlock()
		e.writeLog(out)
		e.connectDiscord(r)
		return
	}
	rpc := e.disc.rpc
	st.disc = e.discGen
	if live != e.live {
		// a stream began or ended: the same file goes out again in the other form
		e.live, e.resend = live, true
		word := "ended: the usual status is back."
		if live {
			word = "began: the status is sent as Playing, so Discord names the stream after the title."
		}
		out.add("INFO", "Discord's screen share "+word)
	}
	update := e.notePlayback(info, &cfg, now)
	if !update && streamBar(info, &cfg) != e.barShown {
		update = true // the stream form's text bar filled another cell
	}
	if !update && e.pausedLongEnough(info, &cfg, now) {
		e.clearWhenPausedLong(r, rpc, cfg.PauseClearMinutes, out)
		return
	}
	if update && now.Before(e.backoff.at) {
		e.resend = true // Discord did not take the last status: this one waits its turn (sendUpdate) and stays due
		update = false
	}
	art := e.art
	e.mu.Unlock()
	e.writeLog(out)
	if !update {
		return
	}
	e.sendUpdate(r, rpc, st, info, &cfg, art, now)
}

// stamp is what a check read its settings (cfgGen) and its Discord connection (discGen) under: a send is let go
// when either changed meanwhile (ApplySettings).
type stamp struct{ cfg, disc uint64 }

// notePlayer remembers which player answers (none: "") and queues a line in out when it changes. Called with e.mu
// held; returns with it held.
func (e *Engine) notePlayer(info *core.Info, out *pendingLog) {
	player := ""
	if info != nil {
		player = info.Player
	}
	if player != e.player {
		e.player = player
		if player != "" {
			out.add("INFO", player+" detected.")
		} else {
			out.add("INFO", "No player reachable (closed, or its web interface or IPC is off).")
		}
	}
}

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
