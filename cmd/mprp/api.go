package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"strings"
	"time"

	"github.com/CptPakundo/MPRP/internal/assets"
	"github.com/CptPakundo/MPRP/internal/autostart"
	"github.com/CptPakundo/MPRP/internal/conns"
	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/diag"
	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/jsonx"
	"github.com/CptPakundo/MPRP/internal/playersetup"
	"github.com/CptPakundo/MPRP/internal/server"
	"github.com/CptPakundo/MPRP/internal/store"
	"github.com/CptPakundo/MPRP/internal/updater"
	"github.com/CptPakundo/MPRP/internal/winsys"
)

// Local API values.
const (
	// quitDelay is how long the quit request waits before the program ends, so its answer reaches the window.
	quitDelay = 100 * time.Millisecond
	// logLinesForLogView is how many log lines the log request returns.
	logLinesForLogView = 200
	// logLinesForState is how many log lines the state request includes.
	logLinesForState = 100
)

// decodeBody reads a request's body (parsed already, within the server's size limit) into the request type T by its
// json tags. A key that is missing or holds a value of another type leaves its field empty, as the handlers have always
// read it: the decoding error is not answered.
func decodeBody[T any](body *jsonx.Obj) T {
	var req T
	if body != nil {
		_ = json.Unmarshal([]byte(jsonx.Stringify(body, 0)), &req)
	}
	return req
}

// The request bodies the window sends (internal/assets/ui.js), each json tag the key the page sends
// (TestPageBodiesDecode).
type (
	plexServerRequest struct {
		ID string `json:"id"`
	}
	jellyfinSignInRequest struct {
		Address string `json:"address"`
	}
	jellyfinPasswordRequest struct {
		Address  string `json:"address"`
		User     string `json:"user"`
		Password string `json:"password"`
	}
	playerSetupRequest struct {
		ClosePlayers bool `json:"closePlayers"`
	}
)

// fn adapts a handler that needs no request body and cannot fail.
func fn(f func() any) func(*jsonx.Obj) (any, error) {
	return func(*jsonx.Obj) (any, error) { return f(), nil }
}

// handlers are the local API the settings window calls (/api/<name>).
func (a *app) handlers() map[string]server.Handler {
	eng, log := a.eng, a.log
	h := map[string]server.Handler{
		"state":  {Get: true, Fn: fn(func() any { return a.fullState() })},
		"status": {Get: true, Fn: fn(func() any { return a.statusNow() })},
		"log":    {Get: true, Fn: fn(func() any { return map[string]any{"lines": a.lg.last(logLinesForLogView)} })},
		"diagnostics": {Get: true, Fn: fn(func() any {
			return map[string]any{"text": diag.Report(diag.Input{
				Version: version, System: winsys.SystemInfo(), Players: playersetup.RunningNames(),
				Config: eng.Config(), App: a.st.App(), Status: eng.Status(), Log: a.lg.last(logLinesForState),
			})}
		})},
		"start":        {Fn: fn(func() any { eng.Start(); return eng.Status() })},
		"stop":         {Fn: fn(func() any { eng.Stop(); return eng.Status() })},
		"open":         {Fn: fn(func() any { a.openWindow(); return nil })},
		"quit":         {Fn: fn(func() any { time.AfterFunc(quitDelay, a.quit); return nil })},
		"open-folder":  {Fn: fn(func() any { winsys.OpenFolder(a.st.Dir); return nil })},
		"clear-cache":  {Fn: fn(func() any { eng.ClearArtworkCache(); log(slog.LevelInfo, "Cover cache cleared."); return nil })},
		"stats":        {Get: true, Fn: fn(func() any { return eng.Stats() })},
		"connections":  {Get: true, Fn: fn(func() any { return map[string]any{"hosts": conns.List()} })},
		"stats-reset":  {Fn: fn(func() any { eng.ResetStats(); log(slog.LevelInfo, "Stats reset."); return eng.Stats() })},
		"save":         {Fn: a.save},
		"reset":        {Fn: func(*jsonx.Obj) (any, error) { return a.reset() }},
		"player-setup": {Fn: a.setUpPlayers},
		"selfcheck":    {Fn: a.selfCheck},

		"update-check": {Fn: func(*jsonx.Obj) (any, error) {
			r, err := a.checkUpdates(true)
			if err != nil {
				return nil, err
			}
			return r, nil
		}},
		"update-install": {Fn: func(*jsonx.Obj) (any, error) { return nil, a.installUpdate(nil) }},

		"plex-signin": {Fn: func(*jsonx.Obj) (any, error) { return a.plex.signIn() }},
		"plex-servers": {Fn: func(*jsonx.Obj) (any, error) {
			list, err := a.plex.servers()
			if err != nil {
				return nil, err
			}
			return map[string]any{"servers": list}, nil
		}},
		"plex-server": {Fn: func(body *jsonx.Obj) (any, error) {
			req := decodeBody[plexServerRequest](body)
			if err := a.plex.choose(req.ID); err != nil {
				return nil, err
			}
			return a.plex.state(), nil
		}},
		"stremio-signin": {Fn: func(*jsonx.Obj) (any, error) { return a.stremio.signIn() }},
		"jellyfin-signin": {Fn: func(body *jsonx.Obj) (any, error) {
			return a.jellyfin.signIn(decodeBody[jellyfinSignInRequest](body).Address)
		}},
		"jellyfin-password": {Fn: func(body *jsonx.Obj) (any, error) {
			req := decodeBody[jellyfinPasswordRequest](body)
			return a.jellyfin.signInPassword(req.Address, strings.TrimSpace(req.User), req.Password)
		}},
	}
	a.matchHandlers(h)
	for _, acc := range a.accounts() {
		addAccount(h, acc.name, acc)
	}
	return h
}

// fullState is everything the window draws itself from.
func (a *app) fullState() map[string]any {
	var upd any
	if u := a.upd.newer(); u != nil {
		upd = u
	}
	return map[string]any{
		"version": version, "schema": store.SectionsFor(runtime.GOOS), "os": runtime.GOOS, "values": a.st.Values(), "app": a.st.App(),
		"status": a.eng.Status(), "autoStart": autostart.Get(a.exePath()), "dataDir": a.st.Dir, "update": upd,
		"changelog": json.RawMessage(assets.Changelog), "stats": a.eng.Stats(),
		"tray": a.getTray() != nil, // macOS: whether the menu bar icon is there (a build without it runs in the background)
	}
}

// status is what the window polls every second.
type status struct {
	engine.Status
	HideTitle   bool            `json:"hideTitle"`   // the window follows a switch made from the tray or the menu bar
	StreamTitle core.StreamMode `json:"streamTitle"` // and "Show the title on my streams" (auto, always or off)
	Update      *updater.Info   `json:"update,omitempty"`
}

func (a *app) statusNow() status {
	return status{Status: a.eng.Status(), HideTitle: a.eng.Config().HideTitle, StreamTitle: a.eng.Config().StreamTitle, Update: a.upd.newer()}
}

// save stores what the window changed (one setting at a time) and hands it to the engine.
func (a *app) save(body *jsonx.Obj) (any, error) {
	before := a.st.App()
	if err := a.st.Update(body); err != nil {
		return nil, err
	}
	applySettings(a.st, a.eng)
	after := a.st.App()
	if pa, ok := body.M["app"].(*jsonx.Obj); ok {
		if _, has := pa.M["autoStart"]; has {
			if err := autostart.Set(after.AutoStart, a.exePath()); err != nil {
				return nil, a.autoStartRefused(after.AutoStart, err)
			}
		}
	}
	if after.UpdateRepo != before.UpdateRepo {
		a.upd.set(nil)
	}
	if after.CheckUpdates && !before.CheckUpdates {
		// switched on: look now, not at the next turn of the clock
		engine.Go(a.log, "The update check", func() { _, _ = a.checkUpdates(false) })
	}
	a.log(slog.LevelInfo, "Settings saved.")
	return a.fullState(), nil
}

// autoStartRefused handles the system refusing to change run-at-login (cause says why): the switch would only flip
// back at the next redraw, with "Saved." shown, so the saved value is put back to match the system, the refusal is
// logged with its cause and the window gets the error.
func (a *app) autoStartRefused(want bool, cause error) error {
	if err := a.st.ChangeApp(func(s *store.App) { s.AutoStart = !want }); err != nil {
		a.log(slog.LevelWarn, "Could not set the saved value back ("+err.Error()+").")
	}
	name := "Start at login"
	if winsys.IsWindows {
		name = "Start with Windows"
	}
	a.log(slog.LevelWarn, "Could not change "+name+": "+cause.Error()+".")
	return errors.New("Could not change " + name + ": the system refused it.")
}

// reset is Restore defaults: every setting back to its default, signed out everywhere.
func (a *app) reset() (any, error) {
	a.signOutAll() // a sign-in waiting for approval must not save a token after the reset; the reset forgets the keys
	if err := a.st.Reset(); err != nil {
		return nil, err
	}
	applySettings(a.st, a.eng)
	autostart.Set(a.st.App().AutoStart, a.exePath())
	a.upd.set(nil)
	a.log(slog.LevelInfo, "Settings restored to their defaults.")
	return a.fullState(), nil
}

// setUpPlayers is "Set up the player connection". A player that was already set up its own way (an mpv or IINA
// connection name, VLC's password and port) is adopted into the settings.
func (a *app) setUpPlayers(body *jsonx.Obj) (any, error) {
	req := decodeBody[playerSetupRequest](body)
	cfg := a.eng.Config()
	r := playersetup.SetUp(playersetup.Request{Port: cfg.Port, MayClose: req.ClosePlayers, MpvPipe: cfg.MpvPipe,
		VlcPort: cfg.VlcPort, VlcPassword: cfg.VlcPassword, IinaPipe: cfg.IinaPipe})
	take := map[string]any{}
	var adopted []string
	if r.MpvPipe != "" && r.MpvPipe != cfg.MpvPipe {
		take["mpvPipe"] = r.MpvPipe
		adopted = append(adopted, "Looking for mpv under the name it is set up with: "+r.MpvPipe+".")
	}
	if r.IinaPipe != "" && r.IinaPipe != cfg.IinaPipe {
		take["iinaPipe"] = r.IinaPipe
		adopted = append(adopted, "Looking for IINA under the name it is set up with: "+r.IinaPipe+".")
	}
	if r.VlcPassword != "" && (r.VlcPassword != cfg.VlcPassword || r.VlcPort != cfg.VlcPort) {
		take["vlcPassword"], take["vlcPort"] = r.VlcPassword, r.VlcPort
		adopted = append(adopted, fmt.Sprintf("Looking for VLC's web interface on port %d with its password.", r.VlcPort))
	}
	if len(take) > 0 && a.st.SetSettings(take) == nil {
		applySettings(a.st, a.eng)
		r.SettingsChanged = true
		for _, m := range adopted {
			a.log(slog.LevelInfo, m)
		}
	}
	return r, nil
}
