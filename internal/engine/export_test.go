package engine

import (
	"context"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// The engine's scenario tests are in package engine_test: they drive the engine as the program does (New, Options,
// Start, Status, ApplySettings) and reach inside only through this file. A refactor that changes the engine's
// insides changes these few lines, never the tests' checks. Each accessor takes the engine's lock.

// NudgeDelay and NudgeGap pace the early checks that a player's event asks for (events.go).
var (
	NudgeDelay = nudgeDelay
	NudgeGap   = nudgeGap
)

// ReachNames are the names a setting's `reach` tag may hold (apply.go).
var ReachNames = reachNames

// SetDefaultSharing replaces where every engine reads Discord's screen sharing from, for the whole test binary.
func SetDefaultSharing(sharing func() bool, watch func(context.Context, func())) {
	defaultSharing, defaultWatchSharing = sharing, watch
}

// EditConfig changes the settings the engine runs with, without ApplySettings' reactions (a test's setup).
func (e *Engine) EditConfig(edit func(*core.Config)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	edit(&e.cfg)
}

// EditOptions changes the options the engine was made with.
func (e *Engine) EditOptions(edit func(*Options)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	edit(&e.opts)
}

// ReloadStats reads the counts again from Options.StatsFile.
func (e *Engine) ReloadStats() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stats = loadStats(e.opts.StatsFile, time.Now())
}

// NewBareEngine is an engine with nothing but its wake channel: enough for the nudger's own test.
func NewBareEngine() *Engine { return &Engine{wake: make(chan struct{}, 1)} }

// Nudge asks for an early check, as a player's event does.
func (e *Engine) Nudge() { e.nudge() }

// WakeSignal is where an early check is signalled to the engine's loop.
func (e *Engine) WakeSignal() <-chan struct{} { return e.wake }

// LinkModes says whether the status is sent in basic mode or without links.
func (e *Engine) LinkModes() (basic, noLinks bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.mode.basic, e.mode.noLinks
}

// PausedSince is when the shown playback was paused (zero: not paused).
func (e *Engine) PausedSince() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.chk.pause.since
}
