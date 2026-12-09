package engine

import (
	"context"
	"io"
	"net/http"
	"runtime"
	"strconv"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/dbus"
	"github.com/CptPakundo/MPRP/internal/mpris"
	"github.com/CptPakundo/MPRP/internal/mpvipc"
	"github.com/CptPakundo/MPRP/internal/pipe"
	httpremote "github.com/CptPakundo/MPRP/internal/remote"
)

// PlayerPipe is an mpv-style IPC endpoint: the player behind it, where it is, and whether the player tells of changes on
// it itself (mpv's events; MPC-QT's pipe is only asked).
type PlayerPipe struct {
	ID     core.PlayerID
	Path   string
	Events bool
}

// PlayerPipes are the endpoints asked when no web interface answers: MPC-QT's, which is always there, mpv's, which
// the user turns on with input-ipc-server (empty mpvPipe = don't look for mpv), and on macOS IINA's (an mpv option
// in IINA's settings; empty iinaPipe = don't look for IINA).
func PlayerPipes(cfg core.Config) []PlayerPipe {
	out := []PlayerPipe{{ID: core.MPCQT, Path: pipe.Path("cmdrkotori.mpc-qt.mpv")}}
	if cfg.MpvPipe != "" {
		out = append(out, PlayerPipe{ID: core.Mpv, Path: pipe.Path(cfg.MpvPipe), Events: true})
	}
	if runtime.GOOS == "darwin" && cfg.IinaPipe != "" {
		out = append(out, PlayerPipe{ID: core.IINA, Path: pipe.Path(cfg.IinaPipe), Events: true})
	}
	return out
}

// HasMPRIS is true where players are read through MPRIS (Linux and the other systems that use D-Bus).
const HasMPRIS = runtime.GOOS != "windows" && runtime.GOOS != "darwin"

// QueryMPRIS asks the video players on the user's session bus.
func QueryMPRIS(timeout time.Duration) []*core.Info {
	return mpris.Query(dbus.SessionAddress(), timeout)
}

// mpcPageMax is the most that is read of the MPC web interface's page. The real one is about 2 KB; whatever else
// answers on that port must not hand the page parser megabytes.
const mpcPageMax = 256 << 10

// Timeouts for asking a player. A web interface (HTTP) gets a little longer than a local pipe or D-Bus.
const (
	webQueryTimeout   = 2500 * time.Millisecond
	localQueryTimeout = 1500 * time.Millisecond
)

// The playback speeds that are believed: whatever lies outside is a meaningless report.
const (
	minRate = 0.05
	maxRate = 100
)

func (e *Engine) fetchMPC(ctx context.Context, port int) *core.Info {
	ctx, cancel := context.WithTimeout(ctx, webQueryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:"+strconv.Itoa(port)+"/variables.html", nil)
	if err != nil {
		return nil
	}
	res, err := e.client().Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if !httpremote.OK(res.StatusCode) {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, mpcPageMax))
	if err != nil {
		return nil
	}
	info := core.ParseVariables(string(body))
	if info != nil {
		info.Player = core.PlayerOf(string(body))
	}
	return info
}

// askPipe asks one mpv-style IPC endpoint; nil when the player is not running or not set up.
func askPipe(p PlayerPipe) *core.Info {
	conn, err := pipe.Dial(p.Path)
	if err != nil {
		return nil
	}
	in, err := mpvipc.Query(conn, localQueryTimeout)
	if err != nil {
		return nil
	}
	in.Player = p.ID.Name()
	return in
}

// picker chooses among the players that answered: the first that is playing a video wins; failing that, the first
// one playing music, then the first one that is paused, then the first one that answers (a paused or idle player that
// is open must not hide another that plays, and music in the background must not hide a video).
type picker struct{ first, music, paused *core.Info }

// offer takes one answer (nil = none) and reports whether it is a video that plays, which ends the search.
func (p *picker) offer(in *core.Info) (wins bool) {
	if in == nil {
		return false
	}
	if p.first == nil {
		p.first = in
	}
	if in.File != "" && in.State == core.StatePaused && p.paused == nil {
		p.paused = in
	}
	if in.File == "" || (in.State != core.StatePlaying && in.State != core.StateSeeking) {
		return false
	}
	if core.IsAudioFile(in.File) {
		if p.music == nil {
			p.music = in
		}
		return false // keep looking for a video
	}
	return true
}

// result is the best answer when no video wins: music, else a paused file, else whatever answered (nil if nothing did).
func (p *picker) result() *core.Info {
	switch {
	case p.music != nil:
		return p.music
	case p.paused != nil:
		return p.paused
	}
	return p.first
}

// fetchPlayer asks the readers in their order (readers.go): the web interface first (MPC-HC and MPC-BE only have
// that), then MPC-QT's pipe, mpv, IINA, VLC, the MPRIS players, PotPlayer, Kodi, Plex, Stremio and last
// Jellyfin/Emby. A reader is only asked when it is reached; the picker chooses among the answers.
func (e *Engine) fetchPlayer(ctx context.Context, cfg core.Config) *core.Info {
	rn := &round{ctx: ctx, cfg: cfg, pipes: e.pipeList()}
	var pk picker
	var info *core.Info
	offer := func(in *core.Info) bool {
		if !pk.offer(in) {
			return false
		}
		info = in
		return true
	}
	for i, r := range readers {
		if !r.on(cfg, &e.opts) {
			continue
		}
		if i > 0 && ctx.Err() != nil {
			return nil // the web interface is always asked; a check stopped meanwhile asks no other player
		}
		if r.ask(e, rn, offer); info != nil {
			break
		}
	}
	if info == nil {
		if ctx.Err() != nil {
			return nil
		}
		info = pk.result()
	}
	if info == nil {
		return nil
	}
	if info.State == core.StateSeeking {
		info.State = core.StatePlaying // MPC-QT reports a seek in progress as its own state; it is still playing
	}
	if !(info.Rate >= minRate && info.Rate <= maxRate) {
		info.Rate = 1 // MPC-QT's web interface can report a meaningless speed
	}
	return info
}

// fetchMPCOrQt asks the MPC web interface. When that is MPC-QT, its own connection is asked as well, and askedQt says
// that it was (the pipes then leave it out).
func (e *Engine) fetchMPCOrQt(ctx context.Context, cfg core.Config, pipes func(core.Config) []PlayerPipe) (info *core.Info, askedQt bool) {
	info = e.fetchMPC(ctx, cfg.Port)
	if info != nil && info.Player == core.MPCQT.Name() {
		// MPC-QT's page reports a meaningless speed; its own connection knows the real one
		web := info
		for _, p := range pipes(cfg) {
			if p.ID == core.MPCQT {
				askedQt = true
				if in := askPipe(p); in != nil {
					info = in
					break
				}
			}
		}
		if info == web {
			info.Rate = 1
		}
	}
	return info, askedQt
}

// orJellyfin names a signed-in server whose kind was not saved.
func orJellyfin(product string) string {
	if product == "" {
		return core.Jellyfin.Name()
	}
	return product
}
