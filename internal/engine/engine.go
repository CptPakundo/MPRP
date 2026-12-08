// Package engine is the presence engine: it polls the player (MPC-HC, MPC-BE, MPC-QT, mpv, VLC, IINA, PotPlayer, a player
// found through MPRIS on Linux, Kodi, Plex, Jellyfin, Emby or Stremio), looks up artwork and keeps Discord up to date.
// It can be started, stopped and given new settings at any time (the settings window drives it).
package engine

import (
	"context"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/CptPakundo/MPRP/internal/artwork"
	"github.com/CptPakundo/MPRP/internal/capture"
	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/discord"
	"github.com/CptPakundo/MPRP/internal/kodi"
	"github.com/CptPakundo/MPRP/internal/vlchttp"
)

// Options are the engine's collaborators; all of them are optional.
type Options struct {
	Log          func(level, msg string)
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
	// KodiEvents replaces where Kodi's notifications are read from (tests): "none" reads none.
	KodiEvents string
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
	Player        string  `json:"player"`        // which one: MPC-HC, MPC-BE, MPC-QT, mpv, VLC, IINA, PotPlayer, a Linux player found through MPRIS, Kodi, Plex, Jellyfin, Emby or Stremio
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

// discordConn is the connection to Discord and its attempt (e.mu). Its zero value is "not connected".
type discordConn struct {
	rpc        *discord.Client
	ready      bool
	connecting bool
	warned     bool // the failure was logged (once until a connection works)
	refused    bool // the last attempt to reach Discord was refused (Discord running as administrator)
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
	log  func(level, msg string)
	pace pace

	mu         sync.Mutex
	cfg        core.Config
	cur        *run
	disc       discordConn
	discGen    uint64   // counts the Discord connections dropped for new settings: an attempt of an older one is let go (never reset)
	mode       linkMode // the link mode of the file that plays
	backoff    sendBackoff
	shown      bool      // a status may be up on Discord (also after a send whose answer did not come)
	clearedAt  time.Time // when the status was last cleared: while nothing plays it is cleared again now and then
	clearStuck bool      // the last clear failed (logged once until one works)
	prev       *core.Prev
	missed     bool   // the last check got no answer from any player while a status was up (see tick)
	live       bool   // the status is in its stream form: Discord shares the screen (StreamTitle "auto")
	resend     bool   // the status must go out again although the player reports no change (a new connection, a cover that arrived, a send that failed)
	barShown   string // the stream form's progress text last sent (streamBar)
	art        *artwork.Artwork
	player     string // the player that answered last
	vlc        *vlchttp.Reader
	vlcProblem string             // why VLC's web interface did not answer (logged once; the window shows it)
	remotes    []remote           // the Plex, Stremio and Jellyfin/Emby watchers of the run, in the order they are asked
	stopRemote context.CancelFunc // ends the remotes (they stop while resting)
	stopWatch  context.CancelFunc // ends the player watch (watchPlayers); a settings change for the players starts another
	stopShare  context.CancelFunc // ends the screen-share watch (nil: none runs; it runs while streamTitle is "auto")
	cfgGen     uint64             // counts the settings changes that reach the engine: a check that read older ones sends nothing
	resting    bool               // Discord is not running: nothing is asked until it is (see Options.MayRest)
	wake       chan struct{}      // makes the loop check at once (the window opened)
	nudges     nudger             // early checks after mpv or IINA reported a change (events.go)
	nowPlaying *string
	why        []string   // how the title shown was read and found (Status.Why; only while nowPlaying is set)
	match      *MatchInfo // what the Fix this match dialog starts from (Status.Match; only while nowPlaying is set)
	preview    *core.Preview
	paused     bool
	lastError  *string

	kodi        *kodi.Reader
	kodiProblem string // why Kodi did not answer (logged once; the window shows it)

	// pause handling: when the current pause began, and whether the status was cleared because of it
	pausedSince  time.Time
	pauseCleared bool
	hidden       bool // the playing file is on the user's "don't show" list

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

	// an episode shown without its title (a catalog did not answer) is asked about again a few times while it plays
	recheckKey string
	recheckAt  time.Time
	rechecks   int

	// stopMu serialises Start/Stop/ApplySettings.
	stopMu sync.Mutex
}

// New makes an engine with the given settings (not started).
func New(cfg core.Config, opts Options) *Engine {
	lg := opts.Log
	if lg == nil {
		lg = func(string, string) {}
	}
	unit := opts.PauseUnit
	if unit <= 0 {
		unit = time.Minute
	}
	e := &Engine{opts: opts, log: lg, cfg: cfg, pace: pace{pauseUnit: unit, minPoll: opts.MinPoll, reclearEvery: opts.ReclearEvery, recheckAfter: opts.RecheckAfter},
		vlc: &vlchttp.Reader{Client: opts.HTTPClient}, kodi: &kodi.Reader{Client: opts.HTTPClient}, wake: make(chan struct{}, 1)}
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
type logLine struct{ level, msg string }

// pendingLog collects the lines written while e.mu is held, in order.
type pendingLog []logLine

func (p *pendingLog) add(level, msg string) { *p = append(*p, logLine{level, msg}) }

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
	e.log("INFO", "Sending the status to Discord. Looking for a player on "+lookingOn(cfg)+".")
	go e.loop(r) // recovers from a panic in a check itself
}

// startLocked begins a run: it resets what the last run left and starts the watches (e.mu held). It returns the run
// and the settings it started with.
func (e *Engine) startLocked() (*run, core.Config) {
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{ctx: ctx, cancel: cancel}
	e.cur = r
	e.mode, e.backoff = linkMode{}, sendBackoff{}
	e.prev, e.shown, e.disc.warned, e.player = nil, false, false, ""
	e.pausedSince, e.pauseCleared, e.preview, e.hidden = time.Time{}, false, nil, false
	e.vlcProblem, e.kodiProblem, e.disc.refused = "", "", false
	e.lastError, e.nowPlaying, e.why = nil, nil, nil
	e.resend, e.live, e.missed = false, false, false
	e.clearStuck, e.clearedAt = false, time.Time{}
	e.recheckKey, e.recheckAt, e.rechecks = "", time.Time{}, 0
	cfg := e.cfg
	e.art = e.newArtwork(cfg)
	e.remotes, e.stopRemote, e.resting = nil, nil, false // the first check starts them (unless it rests)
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
		OnResolved: func(*core.Art) { e.locked(func(*pendingLog) { e.resend = true }) },
	})
}

// startPlayerWatch starts the player watch of run r (watchPlayers), ending the one before (e.mu held).
func (e *Engine) startPlayerWatch(r *run) {
	if e.stopWatch != nil {
		e.stopWatch()
	}
	ctx, cancel := context.WithCancel(r.ctx)
	e.stopWatch = cancel
	Go(e.log, "The player watch", func() { e.watchPlayers(ctx) })
}

// startShareWatch starts the screen-share watch of run r when streamTitle is "auto", ending the one before (e.mu
// held): a stream that begins or ends then shows at once, not at the next check.
func (e *Engine) startShareWatch(r *run, cfg core.Config) {
	if e.stopShare != nil {
		e.stopShare()
		e.stopShare = nil
	}
	if cfg.StreamTitle != "auto" {
		return
	}
	ctx, cancel := context.WithCancel(r.ctx)
	e.stopShare = cancel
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
		e.disc.rpc, e.disc.ready, e.disc.connecting = nil, false, false // warned and refused stay until the next start
		e.shown, e.prev, e.resend = false, nil, false
		e.nowPlaying, e.preview = nil, nil
		e.pausedSince, e.pauseCleared, e.hidden, e.paused = time.Time{}, false, false, false
		e.remotes, e.stopRemote, e.resting = nil, nil, false // their runs ended with the run's context
		e.stopWatch, e.stopShare = nil, nil                  // so did the watches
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
	e.log("INFO", "Stopped sending the status to Discord.")
}

// ClearArtworkCache forgets every cover and title that was looked up (in memory and on disk). While presence is
// running the current title is looked up again, so its card is refreshed.
func (e *Engine) ClearArtworkCache() {
	var art *artwork.Artwork
	e.locked(func(*pendingLog) {
		art = e.art
		e.resend = true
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
		s.Paused = e.paused
		s.PlayerAnswers = e.player != ""
		s.Player = e.player
		s.NowPlaying = e.nowPlaying
		if e.nowPlaying != nil {
			s.Why, s.Match = e.why, e.match
		}
		s.PauseCleared = e.pauseCleared
		s.Hidden = e.hidden
		s.Preview = e.preview
		var hints []string
		if e.vlcProblem != "" {
			hints = append(hints, e.vlcProblem)
		}
		if e.kodiProblem != "" {
			hints = append(hints, e.kodiProblem)
		}
		for _, r := range e.remotes {
			if p := r.w.Problem(); p != "" {
				hints = append(hints, p)
			}
		}
		s.Hint = strings.Join(hints, " ")
		s.Resting = e.resting
	}
	return s
}
