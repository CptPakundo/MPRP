// Package engine is the presence engine: it polls the players in the readers table (readers.go), looks up artwork and
// keeps Discord up to date. It can be started, stopped and given new settings at any time (the settings window drives
// it).
package engine

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/CptPakundo/MPRP/internal/artwork"
	"github.com/CptPakundo/MPRP/internal/capture"
	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/discord"
)

// Options are the engine's collaborators; all of them are optional.
type Options struct {
	Log          func(level slog.Level, msg string)
	CacheFile    string
	DiscordPaths []string     // nil = the usual IPC locations
	HTTPClient   *http.Client // used for MPC-HC, VLC, Plex, Stremio, Jellyfin and artwork lookups
	// PauseUnit is how long one "minute" of Config.PauseClearMinutes lasts (zero = a real minute; tests shorten it).
	PauseUnit time.Duration
	// NewDiscord, when set, replaces the Discord login (tests).
	NewDiscord func() *discord.Client
	// Pipes, when not nil, replaces the IPC endpoints asked after the web interface (tests); see PlayerPipes.
	Pipes func(cfg core.Config) []PlayerPipe
	// MPRIS, when not nil, replaces the MPRIS players asked on Linux (tests); see QueryMPRIS.
	MPRIS func(timeout time.Duration) []*core.Info
	// MPRISBus, when set, is the bus watched for MPRIS players' changes (tests; see events.go). Without it the real
	// session bus is watched only when MPRIS is nil.
	MPRISBus string
	// KodiEvents, when not nil, replaces where Kodi's notifications are read from (tests): the address it returns, or ""
	// for none.
	KodiEvents func() string
	// PotPlayer, when not nil, replaces the PotPlayer windows asked on Windows (tests); see potplayer.Query.
	PotPlayer func() []*core.Info
	// Version is the program's version (Plex and Jellyfin are told it).
	Version string
	// PlexTV, when set, replaces plex.tv and clients.plex.tv (tests).
	PlexTV string
	// StatsFile keeps the counts of what was shown (see Stats; "" = counted in memory only).
	StatsFile string
	// StremioAPI, when set, replaces Stremio's account services (tests).
	StremioAPI string
	// JellyfinEvery, when set, replaces how often a Jellyfin or Emby server is asked (tests).
	JellyfinEvery time.Duration
	// MayRest, when set, says whether the engine may rest while Discord is not running (the program: while the
	// settings window is closed). Resting, it asks no player and follows no Plex, Jellyfin or Emby server or Stremio
	// account; it only looks for Discord's connection every check. nil = never rest.
	MayRest func() bool
	// OnRest is called when the engine starts resting (the program hands memory back to the system).
	OnRest func()
	// The engine's pace, for tests (zero values are the real ones): MinPoll is the shortest interval between checks
	// (250 ms), ReclearEvery how often an idle status is cleared again (a minute), RecheckAfter when an episode shown
	// without its title is looked up again, in pause units after it was shown (2.5, 5 and 15 minutes).
	MinPoll      time.Duration
	ReclearEvery time.Duration
	RecheckAfter []float64
	// Sharing reports whether Discord is sharing the screen right now (nil: capture.DiscordSharing, Windows' own
	// record). WatchSharing calls its function when that may have changed, until the context ends (nil:
	// capture.Watch). Tests replace both, so that no test reads this computer's record.
	Sharing      func() bool
	WatchSharing func(ctx context.Context, changed func())
	// RetryAfter is how long the engine waits before it sends a status again after Discord did not take one (5 s; it
	// doubles up to a minute while Discord keeps failing).
	RetryAfter time.Duration
}

// Status is what the settings window shows.
type Status struct {
	Running       bool    `json:"running"`
	Discord       string  `json:"discord"`       // off | standby (nothing played yet) | waiting (Discord not found yet) | connected
	PlayerAnswers bool    `json:"playerAnswers"` // some player answers
	Player        string  `json:"player"`        // which one: the name core's players table gives it, or a Linux player found through MPRIS
	NowPlaying    *string `json:"nowPlaying"`
	Paused        bool    `json:"paused"`
	// PauseCleared is true while the status is hidden because the video stayed paused (see Config.PauseClearMinutes).
	PauseCleared bool `json:"pauseCleared"`
	// Hidden is true while the playing file is on the user's "don't show" list (nothing is shown or looked up).
	Hidden bool `json:"hidden"`
	// Preview is how the current status looks on Discord (nil when nothing is shown).
	Preview *core.Preview `json:"preview"`
	// Hint explains why a player that seems to be there does not answer (VLC refusing the password, for example).
	Hint      string  `json:"hint,omitempty"`
	LastError *string `json:"lastError"`
	// Resting is true while Discord is not running and nothing is asked (see Options.MayRest; never while the
	// window is open).
	Resting bool `json:"resting,omitempty"`
	// DiscordProblem says why Discord cannot be reached when the reason is known (it refused the connection).
	DiscordProblem string `json:"discordProblem,omitempty"`
	// Why is "Why this title?" for Copy diagnostics: how the title shown was read from the file and found in the
	// catalogs. Never for a hidden title or a song. Not sent to the window.
	Why []string `json:"-"`
	// Match is what the window's Fix this match dialog starts from: the file's name (never its folder), what it was read
	// as and what it matched. Never for a hidden title or a song.
	Match *MatchInfo `json:"match,omitempty"`
}

// run is one start..stop period; a stale run can never touch the newer one's state.
type run struct {
	ctx    context.Context
	cancel context.CancelFunc
}

// discordConn is the connection to Discord and its attempt (e.mu). Its zero value is "not connected": a change of the
// Discord settings resets it whole; the other places by the methods below.
type discordConn struct {
	rpc        *discord.Client
	ready      bool
	connecting bool
	warned     bool // the failure was logged (once until a connection works)
	refused    bool // the last attempt to reach Discord was refused (Discord running as administrator)
}

// newRun forgets the last run's failure notes (start).
func (c *discordConn) newRun() { c.warned, c.refused = false, false }

// stopped lets the connection and its attempt go (stop); the failure notes stay until the next start.
func (c *discordConn) stopped() { c.rpc, c.ready, c.connecting = nil, false, false }

// lost books a connection that ended (an attempt cannot be under way while one was there).
func (c *discordConn) lost() { c.rpc, c.ready = nil, false }

// runWork is what a run has running besides the check (e.mu): the watches and the remotes, which end with the run's
// context, and whether it rests (then the remotes are let go). Stop resets it whole.
type runWork struct {
	remotes    []remote           // the Plex, Stremio and Jellyfin/Emby watchers of the run, in the order they are asked
	stopRemote context.CancelFunc // ends the remotes (they stop while resting)
	stopWatch  context.CancelFunc // ends the player watch (watchPlayers); a settings change for the players starts another
	stopShare  context.CancelFunc // ends the screen-share watch (nil: none runs; it runs while streamTitle is "auto")
	resting    bool               // Discord is not running: nothing is asked until it is (see Options.MayRest)
}

// dropRemotes forgets the remotes and returns what ends them (nil: none run); the caller calls it or knows they ended.
func (w *runWork) dropRemotes() context.CancelFunc {
	stop := w.stopRemote
	w.remotes, w.stopRemote = nil, nil
	return stop
}

// clearState is how the last clears went (e.mu); start resets it whole.
type clearState struct {
	at    time.Time // when the status was last cleared: while nothing plays it is cleared again now and then
	stuck bool      // the last clear failed (logged once until one works)
}

// shownStatus is the status as it was put up, for Discord's sake and the window's (e.mu).
type shownStatus struct {
	up         bool // a status may be up on Discord (also after a send whose answer did not come)
	nowPlaying *string
	why        []string   // how the title shown was read and found (Status.Why; only while nowPlaying is set)
	match      *MatchInfo // what the Fix this match dialog starts from (Status.Match; only while nowPlaying is set; reset nowhere)
	preview    *core.Preview
	hidden     bool // the playing file is on the user's "don't show" list
}

// takenDown books a status that is no longer up on Discord (a lost connection, a new one, a clear after a long
// pause); the window goes on naming what plays.
func (s *shownStatus) takenDown() { s.up, s.preview = false, nil }

// forget drops what was shown (stop, rest); why and match stay, read only while nowPlaying is set.
func (s *shownStatus) forget() {
	s.takenDown()
	s.nowPlaying, s.hidden = nil, false
}

// newRun is forget for a new run (start), which drops why too.
func (s *shownStatus) newRun() {
	s.forget()
	s.why = nil
}

// linkMode is what Discord refused for the file that plays (key): the next file is tried in full again (e.mu).
type linkMode struct {
	key     string // the file basic and noLinks were found out for
	basic   bool   // Discord refused the Watching activity: the basic one is sent
	noLinks bool   // Discord refused the clickable title and cover: they are sent without links
}

// sendBackoff paces the sends after Discord did not take one (sendUpdate; e.mu).
type sendBackoff struct {
	fails int       // sends in a row that Discord did not take
	at    time.Time // no send before this
}

// pace is the engine's timing (Options or the defaults); fixed after New, so it is read without e.mu.
type pace struct {
	pauseUnit    time.Duration // one "minute" of PauseClearMinutes (shortened in tests)
	minPoll      time.Duration // see Options.MinPoll, ReclearEvery, RecheckAfter and RetryAfter
	reclearEvery time.Duration
	recheckAfter []float64
	retryAfter   time.Duration
}

type Engine struct {
	opts Options
	log  func(level slog.Level, msg string)
	pace pace

	// The run state, under mu, in groups; what each place resets of them is in docs/development.md, "The engine's
	// state" (and TestResetTable).
	mu        sync.Mutex
	cfg       core.Config
	cfgGen    uint64 // counts the settings changes that reach the engine: a check that read older ones sends nothing (never reset)
	cur       *run
	art       *artwork.Artwork
	webs      []*webState // the web players (web.go): fixed in New; only a problem is under e.mu
	work      runWork     // the run's watches and remotes, and whether it rests
	disc      discordConn
	discGen   uint64   // counts the Discord connections dropped for new settings: an attempt of an older one is let go (never reset)
	mode      linkMode // the link mode of the file that plays
	backoff   sendBackoff
	clears    clearState
	chk       checkState // what the check decides on and changes (decide.go)
	shown     shownStatus
	lastError *string

	wake   chan struct{} // makes the loop check at once (the window opened)
	nudges nudger        // early checks after mpv or IINA reported a change (events.go)

	// the counts kept for the window (stats.go): what was shown and for how long; the key only tells videos apart
	stats     Stats
	statDirty bool
	statSaved time.Time
	statTick  time.Time
	statKey   string
	statFound bool
	statSeq   uint64 // the last state of the counts taken for the file (statSnapshot)
	// statFileMu serialises the writes of the stats file and guards statWritten, the last state that reached it.
	// It is taken without e.mu and may take e.mu, never the other way round.
	statFileMu  sync.Mutex
	statWritten uint64
	statLast    *statWrite // the newest state taken (e.mu), so a stop can bring a write still on its way to the file

	// the folder last listed for folderEpisodeNumbers (folder.go; it has its own lock)
	folders folderNames

	// stopMu serialises Start/Stop/ApplySettings.
	stopMu sync.Mutex
}

// New makes an engine with the given settings (not started).
func New(cfg core.Config, opts Options) *Engine {
	lg := opts.Log
	if lg == nil {
		lg = func(slog.Level, string) {}
	}
	unit := opts.PauseUnit
	if unit <= 0 {
		unit = time.Minute
	}
	e := &Engine{opts: opts, log: lg, cfg: cfg, pace: pace{pauseUnit: unit, minPoll: opts.MinPoll, reclearEvery: opts.ReclearEvery, recheckAfter: opts.RecheckAfter},
		webs: newWebStates(opts.HTTPClient), wake: make(chan struct{}, 1)}
	if e.pace.minPoll <= 0 {
		e.pace.minPoll = minPoll
	}
	if e.pace.reclearEvery <= 0 {
		e.pace.reclearEvery = reclearEvery
	}
	if e.pace.recheckAfter == nil {
		e.pace.recheckAfter = recheckAfter
	}
	if e.pace.retryAfter = opts.RetryAfter; e.pace.retryAfter <= 0 {
		e.pace.retryAfter = retryAfter
	}
	now := time.Now()
	e.stats, e.statSaved = loadStats(opts.StatsFile, now), now
	return e
}

// sharing and watchSharing are Options.Sharing and Options.WatchSharing, or what they stand for.
func (e *Engine) sharing() bool {
	if e.opts.Sharing != nil {
		return e.opts.Sharing()
	}
	return defaultSharing()
}

func (e *Engine) watchSharing(ctx context.Context, changed func()) {
	if e.opts.WatchSharing != nil {
		e.opts.WatchSharing(ctx, changed)
		return
	}
	defaultWatchSharing(ctx, changed)
}

// defaultSharing and defaultWatchSharing look at this computer's Discord (its threads, Windows' capture record).
// Variables only so that the package's tests can put stand-ins there once, before any test runs: no test looks at
// this computer's Discord.
var (
	defaultSharing      = capture.DiscordSharing
	defaultWatchSharing = capture.Watch
)

// logLine is a line the engine writes once e.mu is released: the log writes a file, and the window waits for e.mu.
type logLine struct {
	level slog.Level
	msg   string
}

// pendingLog collects the lines written while e.mu is held, in order.
type pendingLog []logLine

func (p *pendingLog) add(level slog.Level, msg string) { *p = append(*p, logLine{level, msg}) }

// locked runs fn with e.mu held (released by defer, also when fn panics), then writes the lines fn queued. Inside fn
// nothing that takes e.mu (it is not reentrant), logs, or waits for Discord or a player (docs/development.md, The
// engine's state, rule 9).
func (e *Engine) locked(fn func(out *pendingLog)) {
	var out pendingLog
	func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		fn(&out)
	}()
	e.writeLog(out)
}

// writeLog writes lines queued under e.mu (called with it released).
func (e *Engine) writeLog(out pendingLog) {
	for _, l := range out {
		e.log(l.level, l.msg)
	}
}

// Config returns the settings the engine is using.
func (e *Engine) Config() core.Config {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg
}

func (e *Engine) client() *http.Client {
	if e.opts.HTTPClient != nil {
		return e.opts.HTTPClient
	}
	return http.DefaultClient
}

// Start begins watching for a player (no-op when already running).
func (e *Engine) Start() {
	e.stopMu.Lock()
	defer e.stopMu.Unlock()
	e.start()
}

func (e *Engine) start() {
	var r *run
	var cfg core.Config
	e.locked(func(*pendingLog) {
		if e.cur == nil {
			r, cfg = e.startLocked()
		}
	})
	if r == nil {
		return // already running
	}
	e.log(slog.LevelInfo, "Sending the status to Discord. Looking for a player on "+lookingOn(cfg)+".")
	go e.loop(r) // recovers from a panic in a check itself
}

// startLocked begins a run: it resets what the last run left and starts the watches (e.mu held). It returns the run
// and the settings it started with.
func (e *Engine) startLocked() (*run, core.Config) {
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{ctx: ctx, cancel: cancel}
	e.cur = r
	e.mode, e.backoff, e.clears = linkMode{}, sendBackoff{}, clearState{}
	e.chk.newRun()
	e.shown.newRun()
	e.disc.newRun() // the connection: stop let it go
	e.clearWebProblems()
	e.lastError = nil
	cfg := e.cfg
	e.art = e.newArtwork(cfg)
	e.work.dropRemotes() // the first check starts them (unless it rests)
	e.work.resting = false
	e.startPlayerWatch(r)
	e.startShareWatch(r, cfg)
	return r, cfg
}

// newArtwork makes the cover and title finder for the settings cfg (it keeps a copy of them).
func (e *Engine) newArtwork(cfg core.Config) *artwork.Artwork {
	return artwork.New(&cfg, artwork.Options{
		CacheFile:  e.opts.CacheFile,
		Log:        e.log,
		Client:     e.opts.HTTPClient,
		OnResolved: func(*core.Art) { e.locked(func(*pendingLog) { e.chk.resend = true }) },
	})
}

// startPlayerWatch starts the player watch of run r (watchPlayers), ending the one before (e.mu held).
func (e *Engine) startPlayerWatch(r *run) {
	if e.work.stopWatch != nil {
		e.work.stopWatch()
	}
	ctx, cancel := context.WithCancel(r.ctx)
	e.work.stopWatch = cancel
	Go(e.log, "The player watch", func() { e.watchPlayers(ctx) })
}

// startShareWatch starts the screen-share watch of run r when streamTitle is "auto", ending the one before (e.mu
// held): a stream that begins or ends then shows at once, not at the next check.
func (e *Engine) startShareWatch(r *run, cfg core.Config) {
	if e.work.stopShare != nil {
		e.work.stopShare()
		e.work.stopShare = nil
	}
	if cfg.StreamTitle != core.StreamAuto {
		return
	}
	ctx, cancel := context.WithCancel(r.ctx)
	e.work.stopShare = cancel
	Go(e.log, "The screen share watch", func() { e.watchSharing(ctx, e.Wake) })
}

// Stop clears the presence (waiting at most 1.5 s for Discord) and disconnects.
func (e *Engine) Stop() {
	e.stopMu.Lock()
	defer e.stopMu.Unlock()
	e.stop()
}

func (e *Engine) stop() {
	var r *run
	var c *discord.Client
	var ready bool
	e.locked(func(*pendingLog) {
		if r = e.cur; r != nil {
			e.cur = nil
			c, ready = e.disc.rpc, e.disc.ready
		}
	})
	if r == nil {
		return
	}
	r.cancel()

	if c != nil {
		closeDiscord(e.log, c, ready)
	}
	var save *statWrite
	e.locked(func(*pendingLog) {
		e.disc.stopped()
		e.chk.dropPlayback()
		e.shown.forget()
		e.work = runWork{} // the watches and remotes ended with the run's context
		save = e.statSnapshot(time.Now())
		if save == nil {
			save = e.statLast // a write another goroutine took but has not finished: wait for it, so Quit loses nothing
		}
		e.statTick = time.Time{}
		if e.art != nil {
			e.art.Close() // lookups still under way finish quietly: no title in the log, no refresh (hideTitle may be on now)
		}
	})
	e.writeStats(save)
	e.folders.forget()
	e.log(slog.LevelInfo, "Stopped sending the status to Discord.")
}

// ClearArtworkCache forgets every cover and title that was looked up (in memory and on disk). While presence is
// running the current title is looked up again, so its card is refreshed.
func (e *Engine) ClearArtworkCache() {
	var art *artwork.Artwork
	e.locked(func(*pendingLog) {
		art = e.art
		e.chk.resend = true
	})
	if art != nil {
		art.ClearCache()
	} else if e.opts.CacheFile != "" {
		_ = os.Remove(e.opts.CacheFile)
	}
}

// Status is a snapshot for the settings window.
func (e *Engine) Status() Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	running := e.cur != nil
	s := Status{Running: running, Discord: "off", LastError: e.lastError}
	if running {
		// Discord is only contacted once something plays; until then it is on standby, not missing
		switch {
		case e.disc.ready:
			s.Discord = "connected"
		case e.disc.connecting || e.disc.warned:
			s.Discord = "waiting"
		default:
			s.Discord = "standby"
		}
		if e.disc.refused && !e.disc.ready {
			s.DiscordProblem = "Discord refused the connection. It is probably running as administrator: start it normally."
		}
		s.Paused = e.chk.pause.paused
		s.PlayerAnswers = e.chk.player != ""
		s.Player = e.chk.player
		s.NowPlaying = e.shown.nowPlaying
		if e.shown.nowPlaying != nil {
			s.Why, s.Match = e.shown.why, e.shown.match
		}
		s.PauseCleared = e.chk.pause.cleared
		s.Hidden = e.shown.hidden
		s.Preview = e.shown.preview
		hints := e.webHints()
		for _, r := range e.work.remotes {
			if p := r.w.Problem(); p != "" {
				hints = append(hints, p)
			}
		}
		s.Hint = strings.Join(hints, " ")
		s.Resting = e.work.resting
	}
	return s
}

// Go runs fn on a goroutine of its own through Safe: a panic in it is logged and only that goroutine ends (the check
// loop does the same for a check). Everything the program runs in the background goes through it, so a crash leaves a
// line in the log instead of a tray icon that vanished.
func Go(log func(level slog.Level, msg string), what string, fn func()) {
	go Safe(log, what, fn)
}

// Safe runs fn and keeps a panic in it from ending the program: the panic is logged at ERROR, named by what, with
// where it happened (panicSite), and Safe returns. The program's tray actions and a click on a notification run
// through it, so a crash in one ends only that action.
func Safe(log func(level slog.Level, msg string), what string, fn func()) {
	defer func() {
		if p := recover(); p != nil && log != nil {
			log(slog.LevelError, fmt.Sprintf("%s stopped after an error: %v (at %s)", what, p, panicSite()))
		}
	}()
	fn()
}

// panicFrames is how many functions a logged panic names.
const panicFrames = 4

// panicSite names where the panic being recovered happened: the functions on the stack from the one that panicked
// towards Safe, at most panicFrames, each by its package-qualified name and line. No file path: the log goes into
// Copy diagnostics. Called by Safe's deferred function only.
func panicSite() string {
	pc := make([]uintptr, 32)
	frames := runtime.CallersFrames(pc[:runtime.Callers(3, pc)]) // past Callers, panicSite and Safe's deferred function
	var out []string
	for len(out) < panicFrames {
		f, more := frames.Next()
		if strings.HasSuffix(f.Function, "/internal/engine.Safe") {
			break // what called Safe is not where it went wrong
		}
		if f.Function != "" && !strings.HasPrefix(f.Function, "runtime.") { // the panic itself, a nil pointer, an index
			name := f.Function[strings.LastIndex(f.Function, "/")+1:]
			out = append(out, fmt.Sprintf("%s:%d", name, f.Line))
		}
		if !more {
			break
		}
	}
	return strings.Join(out, " < ")
}
