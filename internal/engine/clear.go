package engine

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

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
	e.log(slog.LevelWarn, "Discord did not take the clearing of the status ("+err.Error()+"). Trying again at the next check.")
}

// clearWhenIdle is the check when nothing plays, or the file is on the Never show list: it clears what is shown, and
// while nothing plays it clears again now and then (reclearEvery), so a clear Discord missed, or a status it applied
// although its answer never came, cannot stay up. clear is the connection to clear (nil: none now) and shown whether a
// status may be up, both read with the decision (decideLocked). Called with e.mu released; it takes it for the
// bookkeeping.
func (e *Engine) clearWhenIdle(r *run, clear *discord.Client, shown, hidden, ended bool) {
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
			e.log(slog.LevelInfo, "This file is on your don't-show list - status cleared.")
		case ended:
			e.log(slog.LevelInfo, "The video ended - status cleared.")
		default:
			e.log(slog.LevelInfo, "Nothing playing - status cleared.")
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cur != r {
		return
	}
	e.hidden = hidden
	// A clear Discord did not take is tried again at the next check, unless that connection is gone meanwhile: then
	// Discord dropped the status with it.
	e.shown = shown && failed && e.disc.rpc == clear
	e.chk.prev, e.chk.resend, e.nowPlaying, e.preview = nil, false, nil, nil
	e.chk.pause = pauseState{}
	e.lastError = nil // an error about a status that is no longer wanted says nothing any more
}

// clearWhenPausedLong takes the status down after a long pause, until something changes (decide found a status up).
// Called with e.mu released; it takes it for the bookkeeping (clearStatus).
//
// The state changes once Discord took the clear, not before: while it is asked (a Discord that hangs takes ten
// seconds to fail), and when it refuses, the status is still up and the window goes on showing it; the next check
// tries again.
func (e *Engine) clearWhenPausedLong(r *run, rpc *discord.Client, minutes int) {
	first := false
	err := e.clearStatus(r, rpc, func(err error) {
		first = err != nil && !e.clearStuck
		e.clearStuck = err != nil
		if err == nil {
			e.chk.pause.cleared, e.shown, e.preview = true, false, nil
		}
	})
	if err == errStale || e.logClearResult(err, first) {
		return
	}
	e.log(slog.LevelInfo, fmt.Sprintf("Paused for %d min - status cleared (it returns when you resume).", minutes))
}
