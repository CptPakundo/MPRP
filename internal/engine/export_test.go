package engine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/CptPakundo/MPRP/internal/artwork"
	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/discord"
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

// The reset table (resets_test.go). resetFields are the fields of the engine's run state it records, by the name the
// table gives each (a pointer to the field); a regrouping of the fields changes these accessors, never the table.
var resetFields = []struct {
	name string
	at   func(e *Engine) any
}{
	{"run", func(e *Engine) any { return &e.cur }},
	{"discord connection", func(e *Engine) any { return &e.disc.rpc }},
	{"discord ready", func(e *Engine) any { return &e.disc.ready }},
	{"discord connecting", func(e *Engine) any { return &e.disc.connecting }},
	{"discord failure logged", func(e *Engine) any { return &e.disc.warned }},
	{"discord refused", func(e *Engine) any { return &e.disc.refused }},
	{"discord generation", func(e *Engine) any { return &e.discGen }},
	{"link mode file", func(e *Engine) any { return &e.mode.key }},
	{"link mode basic", func(e *Engine) any { return &e.mode.basic }},
	{"link mode no links", func(e *Engine) any { return &e.mode.noLinks }},
	{"send failures", func(e *Engine) any { return &e.backoff.fails }},
	{"send wait until", func(e *Engine) any { return &e.backoff.at }},
	{"status up", func(e *Engine) any { return &e.shown.up }},
	{"idle cleared at", func(e *Engine) any { return &e.clears.at }},
	{"idle clear stuck", func(e *Engine) any { return &e.clears.stuck }},
	{"cover finder", func(e *Engine) any { return &e.art }},
	{"check player", func(e *Engine) any { return &e.chk.player }},
	{"check missed", func(e *Engine) any { return &e.chk.missed }},
	{"check live", func(e *Engine) any { return &e.chk.live }},
	{"check prev", func(e *Engine) any { return &e.chk.prev }},
	{"check resend", func(e *Engine) any { return &e.chk.resend }},
	{"check bar shown", func(e *Engine) any { return &e.chk.barShown }},
	{"pause paused", func(e *Engine) any { return &e.chk.pause.paused }},
	{"pause since", func(e *Engine) any { return &e.chk.pause.since }},
	{"pause cleared", func(e *Engine) any { return &e.chk.pause.cleared }},
	{"recheck file", func(e *Engine) any { return &e.chk.recheck.key }},
	{"recheck at", func(e *Engine) any { return &e.chk.recheck.at }},
	{"recheck tries", func(e *Engine) any { return &e.chk.recheck.n }},
	{"web player problem", func(e *Engine) any { return &e.webs[0].problem }},
	{"remotes", func(e *Engine) any { return &e.work.remotes }},
	{"remotes stop", func(e *Engine) any { return &e.work.stopRemote }},
	{"player watch stop", func(e *Engine) any { return &e.work.stopWatch }},
	{"share watch stop", func(e *Engine) any { return &e.work.stopShare }},
	{"settings generation", func(e *Engine) any { return &e.cfgGen }},
	{"resting", func(e *Engine) any { return &e.work.resting }},
	{"now playing", func(e *Engine) any { return &e.shown.nowPlaying }},
	{"why", func(e *Engine) any { return &e.shown.why }},
	{"match", func(e *Engine) any { return &e.shown.match }},
	{"preview", func(e *Engine) any { return &e.shown.preview }},
	{"last error", func(e *Engine) any { return &e.lastError }},
	{"hidden", func(e *Engine) any { return &e.shown.hidden }},
	{"stats tick", func(e *Engine) any { return &e.statTick }},
	{"stats video", func(e *Engine) any { return &e.statKey }},
	{"stats video found", func(e *Engine) any { return &e.statFound }},
}

// ResetSites are the places the reset table records, in its column order: Start, Stop, the start of resting, a
// settings change that reaches the players, one that reaches Discord, the check's clear when nothing plays (no
// Discord connection to clear), a lost Discord connection, and a login that worked.
var ResetSites = []string{"start", "stop", "rest", "players", "discord", "idle", "lost", "login"}

// resetSite runs one site on an engine whose fields are seeded (e.cur is a run of its own).
var resetSite = map[string]func(e *Engine){
	"start": func(e *Engine) { e.locked(func(*pendingLog) { e.startLocked() }) },
	"stop":  func(e *Engine) { e.Stop() },
	"rest": func(e *Engine) {
		e.work.resting = false // a rest that began already begins nothing
		e.rest(e.cur)
	},
	"players": func(e *Engine) {
		cfg := e.Config()
		cfg.Port++ // reach "players" only
		e.ApplySettings(cfg)
	},
	"discord": func(e *Engine) {
		cfg := e.Config()
		cfg.ClientID = "123456789012345678" // reach "discord" only
		e.ApplySettings(cfg)
	},
	"idle": func(e *Engine) { e.clearWhenIdle(e.cur, nil, true, false, false) },
	"lost": func(e *Engine) {
		c := e.disc.rpc
		c.Close()
		e.watchConnection(e.cur, c)
	},
	"login": func(e *Engine) { e.loginResult(e.cur, e.discGen, discord.New([]string{}), nil) },
}

// ResetOutcomes runs every site of ResetSites and says, for each field of the table, what became of it there, in
// the order of ResetSites: "kept", "reset" (its zero value) or "new" (another value). Each site runs twice on a fresh
// engine whose fields are all seeded with a value that is not their zero, once with every flag true and once with
// every flag false, so that a flag that is reset and one that is set both show. The engine asks no player, Discord,
// catalog or screen share of this computer.
func ResetOutcomes() map[string][]string {
	out := map[string][]string{}
	for _, site := range ResetSites {
		var runs [2][]string
		for i, flag := range []bool{true, false} {
			runs[i] = resetRun(site, flag)
		}
		for j, f := range resetFields {
			a, b := runs[0][j], runs[1][j]
			got := a + "/" + b
			switch {
			case a == b:
				got = a
			case a == "reset" && b == "kept": // a flag the site sets false
				got = "reset"
			case a == "kept" && b == "new": // a flag the site sets true
				got = "new"
			}
			out[f.name] = append(out[f.name], got)
		}
	}
	return out
}

// resetRun runs site once on a fresh seeded engine (flags: the seed of every bool) and classifies each field.
func resetRun(site string, flags bool) []string {
	none := filepath.Join(os.TempDir(), "mprp-reset-table-no-discord") // no Discord here: the engine may rest
	e := New(core.DefaultConfig(), Options{
		Pipes:        func(core.Config) []PlayerPipe { return nil },
		MPRIS:        func(time.Duration) []*core.Info { return nil },
		PotPlayer:    func() []*core.Info { return nil },
		KodiEvents:   func() string { return "" },
		Sharing:      func() bool { return false },
		WatchSharing: func(ctx context.Context, _ func()) { <-ctx.Done() },
		DiscordPaths: []string{none},
		MayRest:      func() bool { return true },
	})
	seeded := e.newArtwork(e.cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, f := range resetFields {
		switch p := f.at(e).(type) {
		case **run:
			*p = &run{ctx: ctx, cancel: cancel}
		case **discord.Client:
			*p = discord.New([]string{})
		case **artwork.Artwork:
			*p = seeded
		case *time.Time:
			*p = time.Unix(1_000_000_000, 0)
		default:
			seedValue(reflect.ValueOf(p).Elem(), flags)
		}
	}
	before := resetSnapshot(e)
	resetSite[site](e)
	after := resetSnapshot(e)
	e.locked(func(*pendingLog) {
		if e.cur != nil {
			e.cur.cancel() // the run start made, and its watches
		}
		if e.art != nil {
			e.art.Close()
		}
	})
	seeded.Close()
	out := make([]string, len(resetFields))
	for i := range resetFields {
		out[i] = resetOutcome(before[i], after[i])
	}
	return out
}

// seedValue gives v a value that is not its zero (flags for a bool).
func seedValue(v reflect.Value, flags bool) {
	switch v.Kind() {
	case reflect.Bool:
		v.SetBool(flags)
	case reflect.String:
		v.SetString("seeded")
	case reflect.Int:
		v.SetInt(3)
	case reflect.Uint64:
		v.SetUint(3)
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
	case reflect.Func:
		v.Set(reflect.MakeFunc(v.Type(), func([]reflect.Value) []reflect.Value { return nil }))
	default:
		panic("the reset table cannot seed a " + v.Type().String())
	}
}

// resetSnapshot is the value of every field of the table.
func resetSnapshot(e *Engine) []any {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]any, len(resetFields))
	for i, f := range resetFields {
		out[i] = reflect.ValueOf(f.at(e)).Elem().Interface()
	}
	return out
}

// resetOutcome says what became of a field: kept (the same value; for a pointer or a function, the same one), reset
// (its zero value) or new.
func resetOutcome(before, after any) string {
	b, a := reflect.ValueOf(before), reflect.ValueOf(after)
	same := reflect.DeepEqual(before, after)
	if k := a.Kind(); k == reflect.Pointer || k == reflect.Func {
		same = a.Pointer() == b.Pointer()
	}
	switch {
	case same:
		return "kept"
	case a.IsZero():
		return "reset"
	default:
		return "new"
	}
}
