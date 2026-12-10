package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/kodi"
	"github.com/CptPakundo/MPRP/internal/potplayer"
	"github.com/CptPakundo/MPRP/internal/vlchttp"
)

// A reader is one kind of player (or the signed-in accounts). The table readers below is the one list of them, in the
// order they are asked: the check (fetchPlayer), Run a check (Probe) and the log line "Looking for a player on ..."
// (lookingOn) all follow it. A new player is one more row, after the existing ones (MPC-HC behaves as before).
type reader struct {
	// on says whether this kind is asked at all with these settings and options (a password set, the system, a test
	// hook).
	on func(cfg core.Config, opts *Options) bool
	// ask offers this kind's answers to the check, one at a time, until offer returns true.
	ask func(e *Engine, r *round, offer func(*core.Info) bool)
	// probe gives this kind's steps of Run a check; every step runs side by side with all the others.
	probe func(e *Engine, ctx context.Context, cfg core.Config) []probeStep
	// place names where this kind is looked for, for the log line; it leaves out what is not set.
	place func(cfg core.Config) []string
	// web is the web player this row is (webPlayer.row), nil for the other kinds: the engine keeps one asker and one
	// problem for each (web.go).
	web *webPlayer
	// answers are the players of the player table (core.Players) this kind can answer as. Every player is answered by
	// a row of its own, except those read only through MPRIS (TestEveryPlayerHasAReader).
	answers []core.PlayerID
}

// round is one check's look for a player: what the readers need, and what the MPC web interface found out for the
// pipes.
type round struct {
	ctx     context.Context
	cfg     core.Config
	pipes   func(core.Config) []PlayerPipe
	askedQt bool // the web interface was MPC-QT's and its pipe was asked already: the pipes leave it out
}

// probeStep asks one player for Run a check and gives its rows.
type probeStep func() []PlayerProbe

// readers are the kinds of player in the order they are asked. The MPC web interface comes first: when it is
// MPC-QT's, it asks MPC-QT's pipe too and says so in round.askedQt, which the pipes read. The accounts come last.
var readers = []reader{
	{on: always, ask: (*Engine).askMPCWeb, probe: (*Engine).probeMPCWeb, place: placeMPCWeb,
		answers: []core.PlayerID{core.MPCHC, core.MPCBE, core.MPCQT}},
	{on: always, ask: (*Engine).askPipes, probe: (*Engine).probePipes, place: placePipes,
		answers: []core.PlayerID{core.MPCQT, core.Mpv, core.IINA}},
	webPlayer{id: core.VLC, on: vlcOn, place: placeVLC, newQuery: newVLCQuery}.row(),
	{on: mprisOn, ask: (*Engine).askMPRIS, probe: (*Engine).probeMPRIS, place: placeMPRIS,
		answers: mprisPlayers()},
	{on: potPlayerOn, ask: (*Engine).askPotPlayer, probe: (*Engine).probePotPlayer, place: placePotPlayer,
		answers: []core.PlayerID{core.PotPlayer}},
	webPlayer{id: core.Kodi, on: kodiOn, place: placeKodi, newQuery: newKodiQuery}.row(),
	{on: always, ask: (*Engine).askRemotes, probe: (*Engine).probeAccounts, place: placeAccounts,
		answers: []core.PlayerID{core.Plex, core.Stremio, core.Jellyfin, core.Emby}},
}

// always is the on of the readers that are always asked.
func always(core.Config, *Options) bool { return true }

// lookingOn names the places a started engine looks for a player, for the log. It is written for the program's own
// options, without test hooks: PotPlayer is named on Windows only, whatever Options.PotPlayer says.
func lookingOn(cfg core.Config) string {
	var plain Options
	var places []string
	for _, r := range readers {
		if r.on(cfg, &plain) {
			places = append(places, r.place(cfg)...)
		}
	}
	return strings.Join(places[:len(places)-1], ", ") + " and " + places[len(places)-1]
}

// The rows of the readers table: when each kind is asked, how the check asks it and where the log line says it
// looks. Run a check's side is in probe.go, the accounts' ask in remote.go, the pipes' and the MPC web interface's queries
// in players.go, and what the web players' rows share (their asker, their problem) in web.go.

// pipeList is where the pipes come from: PlayerPipes, or the tests' Options.Pipes.
func (e *Engine) pipeList() func(core.Config) []PlayerPipe {
	if e.opts.Pipes != nil {
		return e.opts.Pipes
	}
	return PlayerPipes
}

// askMPCWeb asks the MPC web interface and, when it is MPC-QT's, MPC-QT's pipe too (noted in r.askedQt).
func (e *Engine) askMPCWeb(r *round, offer func(*core.Info) bool) {
	var in *core.Info
	in, r.askedQt = e.fetchMPCOrQt(r.ctx, r.cfg, r.pipes)
	offer(in)
}

func placeMPCWeb(cfg core.Config) []string {
	return []string{fmt.Sprintf("the web interface on port %d (MPC-HC, MPC-BE, MPC-QT)", cfg.Port)}
}

// askPipes asks the pipes in their order; MPC-QT's only when the web interface did not ask it already.
func (e *Engine) askPipes(r *round, offer func(*core.Info) bool) {
	for _, p := range r.pipes(r.cfg) {
		if r.ctx.Err() != nil {
			return
		}
		if r.askedQt && p.ID == core.MPCQT {
			continue
		}
		if offer(askPipe(p)) {
			return
		}
	}
}

// placePipes names the pipes the settings ask for (MPC-QT's is always there).
func placePipes(cfg core.Config) []string {
	places := []string{"MPC-QT's own connection"}
	if cfg.MpvPipe != "" {
		places = append(places, fmt.Sprintf("mpv's (%s)", cfg.MpvPipe))
	}
	if runtime.GOOS == "darwin" && cfg.IinaPipe != "" {
		places = append(places, fmt.Sprintf("IINA's (%s)", cfg.IinaPipe))
	}
	return places
}

// VLC's web interface: asked when its password is set.

func vlcOn(cfg core.Config) bool { return cfg.VlcPassword != "" }

func placeVLC(cfg core.Config) []string {
	return []string{fmt.Sprintf("VLC's web interface on port %d", cfg.VlcPort)}
}

// newVLCQuery is VLC's asker: its reader keeps the file VLC played between checks.
func newVLCQuery(c *http.Client) webQuery {
	r := &vlchttp.Reader{Client: c}
	return func(ctx context.Context, cfg core.Config) (*core.Info, string, string) { return queryVLC(ctx, r, cfg) }
}

// queryVLC asks VLC's web interface through r (nil when it does not answer). A problem that needs the user (a wrong
// password, a port taken by another program) comes back in two texts: short for Run a check, long for the log and the
// window.
func queryVLC(ctx context.Context, r *vlchttp.Reader, cfg core.Config) (in *core.Info, short, long string) {
	ctx, cancel := context.WithTimeout(ctx, webQueryTimeout)
	defer cancel()
	in, err := r.Query(ctx, cfg.VlcPort, cfg.VlcPassword)
	switch {
	case errors.Is(err, vlchttp.ErrPassword):
		short = "VLC refused the password."
		long = "VLC refused the password. It has to match the one in VLC (Preferences > All > Interface > Main interfaces > Lua); Set up the player connection fills it in."
	case errors.Is(err, vlchttp.ErrNoPassword):
		short = "VLC's web interface has no password, so VLC keeps it closed."
		long = "VLC's web interface has no password, so VLC keeps it closed. Press Set up the player connection, then restart VLC."
	case errors.Is(err, vlchttp.ErrNotVLC):
		short = fmt.Sprintf("Port %d answers, but not as VLC.", cfg.VlcPort)
		long = fmt.Sprintf("Port %d answers, but not as VLC. Another program may be using it (Players > Connection details > VLC web interface port).", cfg.VlcPort)
	}
	if err != nil {
		return nil, short, long
	}
	in.Player = core.VLC.Name()
	return in, short, long
}

func mprisOn(cfg core.Config, _ *Options) bool { return HasMPRIS && cfg.Mpris }

// mprisPlayers are the players of the table that internal/mpris's allowlist knows.
func mprisPlayers() []core.PlayerID {
	var ids []core.PlayerID
	for _, p := range core.Players() {
		if len(p.MPRIS) > 0 {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// mprisQuery asks the MPRIS players: QueryMPRIS, or the tests' Options.MPRIS.
func (e *Engine) mprisQuery() func(time.Duration) []*core.Info {
	if e.opts.MPRIS != nil {
		return e.opts.MPRIS
	}
	return QueryMPRIS
}

func (e *Engine) askMPRIS(_ *round, offer func(*core.Info) bool) {
	for _, in := range e.mprisQuery()(localQueryTimeout) {
		if offer(in) {
			return
		}
	}
}

func placeMPRIS(core.Config) []string { return []string{"the video players on D-Bus (MPRIS)"} }

// potPlayerOn: PotPlayer is Windows only; tests stand in for it anywhere.
func potPlayerOn(_ core.Config, opts *Options) bool {
	return runtime.GOOS == "windows" || opts.PotPlayer != nil
}

// potPlayerQuery asks PotPlayer's windows: potplayer.Query, or the tests' Options.PotPlayer.
func (e *Engine) potPlayerQuery() func() []*core.Info {
	if e.opts.PotPlayer != nil {
		return e.opts.PotPlayer
	}
	return potplayer.Query
}

func (e *Engine) askPotPlayer(_ *round, offer func(*core.Info) bool) {
	for _, in := range e.potPlayerQuery()() {
		in.Player = core.PotPlayer.Name()
		if offer(in) {
			return
		}
	}
}

func placePotPlayer(core.Config) []string { return []string{"PotPlayer"} }

// Kodi's web server: asked when its password is set.

func kodiOn(cfg core.Config) bool { return cfg.KodiPassword != "" }

func placeKodi(core.Config) []string { return []string{"Kodi's web server"} }

func newKodiQuery(c *http.Client) webQuery {
	r := &kodi.Reader{Client: c}
	return func(ctx context.Context, cfg core.Config) (*core.Info, string, string) { return queryKodi(ctx, r, cfg) }
}

// queryKodi asks Kodi's web server through r (nil when it does not answer). A problem (a refused password, another
// program at the address) comes back in two texts: short for Run a check, long for the log and the window.
func queryKodi(ctx context.Context, r *kodi.Reader, cfg core.Config) (in *core.Info, short, long string) {
	ctx, cancel := context.WithTimeout(ctx, webQueryTimeout)
	defer cancel()
	in, err := r.Query(ctx, cfg.KodiAddress, cfg.KodiUser, cfg.KodiPassword)
	switch {
	case errors.Is(err, kodi.ErrPassword):
		short = "Kodi refused the user name or password."
		long = "Kodi refused the user name or password. They have to match the ones in Kodi (Settings > Services > Control)."
	case errors.Is(err, kodi.ErrNotKodi):
		short = "The Kodi address answers, but not as Kodi."
		long = "The Kodi address answers, but not as Kodi. Check the address and port (Players > Kodi web server address)."
	}
	if err != nil {
		return nil, short, long
	}
	in.Player = core.Kodi.Name()
	return in, short, long
}

// placeAccounts names the accounts and servers the user signed in to.
func placeAccounts(cfg core.Config) []string {
	var places []string
	if cfg.PlexToken != "" {
		places = append(places, "your Plex server")
	}
	if cfg.StremioKey != "" {
		places = append(places, "your Stremio account")
	}
	if cfg.JellyfinToken != "" && cfg.JellyfinAddress != "" {
		places = append(places, "your "+orJellyfin(cfg.JellyfinProduct)+" server")
	}
	return places
}
