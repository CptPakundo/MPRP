package engine

import (
	"errors"
	"fmt"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/discord"
)

// errStale is clearStatus's answer when the run ended while Discord was asked: nothing is booked or logged for it.
var errStale = errors.New("the run has ended")

// clearStatus asks Discord to take the status down and returns its answer. Called with e.mu released (Discord is
// asked without it); it takes e.mu for the bookkeeping, sets clearedAt when Discord took the clear, runs result
// with e.mu held, and releases e.mu before it returns. The caller logs. A run that ended meanwhile (r is no longer
// the current one) books nothing: the state belongs to the next run by then, and errStale says so.
func (e *Engine) clearStatus(r *run, c *discord.Client, result func(err error)) error {
	err := c.ClearActivity()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cur != r {
		return errStale
	}
	if err == nil {
		e.clearedAt = time.Now()
	}
	result(err)
	return err
}

// logClearResult logs a failed clear once until one works (clearStuck; e.mu released), and reports whether the
// clear failed.
func (e *Engine) logClearResult(err error, first bool) (failed bool) {
	if err != nil && first {
		e.logClearFailed(err)
	}
	return err != nil
}

// logClearFailed is the warning for a clear that Discord did not take.
func (e *Engine) logClearFailed(err error) {
	e.log("WARN", "Discord did not take the clearing of the status ("+err.Error()+"). Trying again at the next check.")
}

// clearWhenIdle is the tick when nothing plays, or the file is on the Never show list: it clears what is shown, and
// while nothing plays it clears again now and then (reclearEvery), so a clear Discord missed, or a status it applied
// although its answer never came, cannot stay up. Called with e.mu held; returns with it released. out is what the
// check queued: it is written once e.mu is released, before Discord is asked.
func (e *Engine) clearWhenIdle(r *run, hidden, ended bool, out pendingLog) {
	var clear *discord.Client
	shown := e.shown
	if e.disc.ready && (shown || time.Since(e.clearedAt) >= e.pace.reclearEvery) {
		clear = e.disc.rpc
	}
	e.mu.Unlock()
	e.writeLog(out)
	failed := false
	if clear != nil {
		first := false
		err := e.clearStatus(r, clear, func(err error) {
			first = err != nil && !e.clearStuck
			e.clearStuck = err != nil
		})
		if err == errStale {
			return
		}
		switch failed = e.logClearResult(err, first); {
		case failed || !shown:
		case hidden:
			e.log("INFO", "This file is on your don't-show list - status cleared.")
		case ended:
			e.log("INFO", "The video ended - status cleared.")
		default:
			e.log("INFO", "Nothing playing - status cleared.")
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cur != r {
		return
	}
	e.hidden, e.paused = hidden, false
	// A clear Discord did not take is tried again at the next check, unless that connection is gone meanwhile: then
	// Discord dropped the status with it.
	e.shown = shown && failed && e.disc.rpc == clear
	e.prev, e.resend, e.nowPlaying, e.preview = nil, false, nil, nil
	e.pausedSince, e.pauseCleared = time.Time{}, false
	e.lastError = nil // an error about a status that is no longer wanted says nothing any more
}

// pausedLongEnough reports whether the video has been paused for PauseClearMinutes. Called with e.mu held.
func (e *Engine) pausedLongEnough(info *core.Info, cfg *core.Config, now time.Time) bool {
	return info.State == core.StatePaused && cfg.PauseClearMinutes > 0 && now.Sub(e.pausedSince) >= time.Duration(cfg.PauseClearMinutes)*e.pace.pauseUnit
}

// clearWhenPausedLong takes the status down after a long pause, until something changes. Called with e.mu held;
// returns with it released. out is what the check queued: it is written once e.mu is released, before Discord is
// asked.
//
// The state changes once Discord took the clear, not before: while it is asked (a Discord that hangs takes ten
// seconds to fail), and when it refuses, the status is still up and the window goes on showing it; the next check
// tries again.
func (e *Engine) clearWhenPausedLong(r *run, rpc *discord.Client, minutes int, out pendingLog) {
	if e.pauseCleared || !e.shown {
		e.pauseCleared, e.preview = true, nil // nothing is up (any more): there is nothing to ask Discord
		e.mu.Unlock()
		e.writeLog(out)
		return
	}
	e.mu.Unlock()
	e.writeLog(out)
	first := false
	err := e.clearStatus(r, rpc, func(err error) {
		first = err != nil && !e.clearStuck
		e.clearStuck = err != nil
		if err == nil {
			e.pauseCleared, e.shown, e.preview = true, false, nil
		}
	})
	if err == errStale || e.logClearResult(err, first) {
		return
	}
	e.log("INFO", fmt.Sprintf("Paused for %d min - status cleared (it returns when you resume).", minutes))
}
