package engine

import (
	"context"

	"github.com/CptPakundo/MPRP/internal/core"
)

// The engine's scenario tests are in package engine_test: they drive the engine as the program does (New, Options,
// Start, Status, ApplySettings) and reach inside only through this file. A refactor that changes the engine's
// insides changes these few lines, never the tests' checks. Each accessor takes the engine's lock.

// NudgeGap paces the early checks that a player's event asks for (events.go).
var NudgeGap = nudgeGap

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
