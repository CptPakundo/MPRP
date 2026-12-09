package engine

import (
	"log/slog"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// observation is what one check found out, before the lock: the player's answer and what follows from it.
type observation struct {
	info   *core.Info
	at     time.Time   // when the player answered
	cfg    core.Config // with the player's app name and the stream form applied (appNameFor, "auto")
	active bool        // a file plays or is paused, not at its end
	hidden bool        // on the Never show list
	ended  bool        // paused at its end (endedAt)
	live   bool        // Discord shares the screen (asked only when it matters)
}

// pauseState is the pause clock of the status shown.
type pauseState struct {
	paused  bool
	since   time.Time // when the current pause began (zero: not paused)
	cleared bool      // the status was taken down because the pause lasted
}

// recheckState asks a catalog again for an episode shown without its title.
type recheckState struct {
	key string    // player/file
	at  time.Time // zero: none due
	n   int       // tries so far (the index into pace.recheckAfter)
}

// checkState is what the check decides on and changes (e.chk; e.mu).
type checkState struct {
	player   string     // the player that answered last ("": none)
	missed   bool       // the last check got no answer from any player while a status was up (see decide)
	live     bool       // the status is in its stream form: Discord shares the screen (StreamTitle "auto")
	prev     *core.Prev // the player's last report (core.NeedsUpdate)
	resend   bool       // the status must go out again although the player reports no change (a new connection, a cover that arrived, a send that failed)
	barShown string     // the stream form's progress text last sent (streamBar)
	pause    pauseState
	recheck  recheckState
}

// newRun is the check's state for a new run (start). The pause flag (the stop before reset it) and the bar text (a
// new run sends anyway: its prev is reset) are kept, as they always were.
func (s *checkState) newRun() {
	*s = checkState{pause: pauseState{paused: s.pause.paused}, barShown: s.barShown}
}

// dropPlayback forgets what the player reported and the pause clock: nothing is shown any more (stop, the clear when
// nothing plays).
func (s *checkState) dropPlayback() {
	s.prev, s.resend, s.pause = nil, false, pauseState{}
}

// dropPlayer forgets the player that answered, what it reported and the pause clock: no player is asked (rest). A
// resend that was due stays due.
func (s *checkState) dropPlayer() {
	s.player, s.prev, s.pause = "", nil, pauseState{}
}

// world is what decide reads from the rest of the engine and never changes.
type world struct {
	shown, ready bool          // a status may be up; Discord is connected
	retryAt      time.Time     // no send before this (sendBackoff.at)
	pauseUnit    time.Duration // one "minute" of PauseClearMinutes
}

// step is what the check does after deciding.
type step uint8

const (
	stepNothing     step = iota
	stepAskAgain         // the first silent check while a status is up: ask again after missWait
	stepClearIdle        // nothing plays, or the file is hidden: clearWhenIdle
	stepConnect          // something plays and Discord is not connected
	stepClearPaused      // paused past the limit while a status is up: ask Discord to clear
	stepSend             // the status is due
)

// decision is decide's answer: the step, the state after this check, and the lines to log (in order).
type decision struct {
	step          step
	next          checkState
	showLive      bool // a stream began or ended (logged, and the status goes out again)
	pauseCleared  bool // paused past the limit with nothing up: next is marked cleared; the preview is dropped, Discord is not asked
	activeVisible bool // something plays that is not hidden: e.shown.hidden turns false
	log           pendingLog
}

// decide is the check's logic without I/O, clock or lock: the same inputs give the same decision. s is the state
// before the check, w what it reads from the rest of the engine, o what the check found out.
// (core.NeedsUpdate, which it calls, is pure: it reads no clock and never changes the Prev it is given.)
func decide(s checkState, w world, o observation) decision {
	d := decision{next: s}
	n := &d.next
	// One check without any answer is not yet "the player is gone": a player that loads a file or seeks on a slow disk
	// can miss one. While a status is up, the first silent check changes nothing and the players are asked again a
	// moment later; only a second silent check in a row takes the status down. (A player that answers "stopped" is
	// believed at once.)
	if o.info == nil && w.shown && !s.missed {
		n.missed, d.step = true, stepAskAgain
		return d
	}
	n.missed = false
	n.notePlayer(o.info, &d.log)
	if !o.active || o.hidden {
		d.step = stepClearIdle
		return d
	}
	d.activeVisible = true
	if !w.ready {
		d.step = stepConnect // what the player reports is booked once Discord is there
		return d
	}
	if o.live != n.live {
		// a stream began or ended: the same file goes out again in the other form
		n.live, n.resend, d.showLive = o.live, true, true
		word := "ended: the usual status is back."
		if o.live {
			word = "began: the status is sent as Playing, so Discord names the stream after the title."
		}
		d.log.add(slog.LevelInfo, "Discord's screen share "+word)
	}
	update := n.notePlayback(o.info, &o.cfg, o.at)
	if !update && streamBar(o.info, &o.cfg) != n.barShown {
		update = true // the stream form's text bar filled another cell
	}
	if !update && n.pausedLongEnough(o.info, &o.cfg, o.at, w.pauseUnit) {
		if n.pause.cleared || !w.shown {
			n.pause.cleared, d.pauseCleared = true, true // nothing is up (any more): there is nothing to ask Discord
			return d
		}
		d.step = stepClearPaused
		return d
	}
	if update && o.at.Before(w.retryAt) {
		n.resend = true // Discord did not take the last status: this one waits its turn (sendUpdate) and stays due
		update = false
	}
	if update {
		d.step = stepSend
	}
	return d
}

// notePlayer remembers which player answers (none: "") and queues a line in out when it changes.
func (s *checkState) notePlayer(info *core.Info, out *pendingLog) {
	player := ""
	if info != nil {
		player = info.Player
	}
	if player != s.player {
		s.player = player
		if player != "" {
			out.add(slog.LevelInfo, player+" detected.")
		} else {
			out.add(slog.LevelInfo, "No player reachable (closed, or its web interface or IPC is off).")
		}
	}
}

// notePlayback books what the player reports (a playing or paused video, at now) and says whether the status must be
// sent again.
//
// Two things make a status due: the player reports a change (changed), or the same status must go out again (resend:
// a new connection to Discord, a cover that arrived late, a send Discord did not take). Only a change by the player
// restarts the pause clock and brings back a status that was cleared after a long pause: a Discord that restarts
// must not put a status back that the user left cleared.
func (s *checkState) notePlayback(info *core.Info, cfg *core.Config, now time.Time) (update bool) {
	changed, next := core.NeedsUpdate(s.prev, info, now.UnixMilli())
	s.prev = next
	update = changed || s.resend
	s.resend = false
	if !update && info.State == core.StatePlaying && !s.recheck.at.IsZero() && now.After(s.recheck.at) && s.recheck.key == info.Player+"/"+info.File {
		update = true // look the episode title up again (see after sending)
		s.recheck.at = time.Time{}
	}
	if s.pause.cleared {
		// the setting was switched off, or playback resumed: show the status again. Otherwise it stays cleared.
		update = changed || cfg.PauseClearMinutes <= 0 || info.State != core.StatePaused
	}
	s.pause.paused = info.State == core.StatePaused
	if info.State != core.StatePaused {
		s.pause.since = time.Time{}
	} else if changed || s.pause.since.IsZero() {
		s.pause.since = now // pausing, seeking or switching file restarts the wait
	}
	if update {
		s.pause.cleared = false
	}
	return update
}

// pausedLongEnough reports whether the video has been paused for PauseClearMinutes (unit: one of those minutes).
func (s *checkState) pausedLongEnough(info *core.Info, cfg *core.Config, now time.Time, unit time.Duration) bool {
	return info.State == core.StatePaused && cfg.PauseClearMinutes > 0 && now.Sub(s.pause.since) >= time.Duration(cfg.PauseClearMinutes)*unit
}
