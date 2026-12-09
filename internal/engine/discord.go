package engine

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/discord"
)

// connectDiscord claims the attempt to connect to Discord for run r (none while one is under way or connected) and
// makes it on a goroutine of its own: loginResult books the answer, watchConnection the loss of the connection.
func (e *Engine) connectDiscord(r *run) {
	claimed := false
	var cfg core.Config
	var gen uint64
	e.locked(func(*pendingLog) {
		if e.disc.ready || e.disc.connecting || e.cur != r {
			return
		}
		e.disc.connecting = true
		cfg, gen, claimed = e.cfg, e.discGen, true
	})
	if !claimed {
		return
	}

	Go(e.log, "The Discord connection", func() {
		tried := false
		defer func() {
			if !tried { // a panic while connecting (Go logs it) must not leave the flag set: nothing would connect again
				e.locked(func(*pendingLog) {
					if e.cur == r && e.discGen == gen {
						e.disc.connecting = false
					}
				})
			}
		}()
		var client *discord.Client
		if e.opts.NewDiscord != nil {
			client = e.opts.NewDiscord()
		} else {
			client = discord.New(e.opts.DiscordPaths)
		}
		err := client.Login(cfg.ClientID, 0)
		tried = true

		if !e.loginResult(r, gen, client, err) {
			return
		}
		e.Wake() // the status goes up now, not at the next check
		Go(e.log, "The Discord connection watch", func() { e.watchConnection(r, client) })
	})
}

// loginResult books the answer of the login on client (err) for run r and Discord settings gen, and reports whether
// client is now the connection. A client that is not is closed, and a failure is logged once until a login works.
func (e *Engine) loginResult(r *run, gen uint64, client *discord.Client, err error) (connected bool) {
	drop, warn := false, false
	e.locked(func(out *pendingLog) {
		// A run that ended has had its flag reset by stop; a newer run may be connecting now, so only the current run's
		// attempt clears it, and only while the Discord settings are still the ones it started with (discGen).
		current := e.cur == r && e.discGen == gen
		if err != nil {
			if current {
				e.disc.connecting = false
				e.disc.refused = errors.Is(err, discord.ErrRefused)
			}
			warn = !e.disc.warned && current
			if warn {
				e.disc.warned = true
			}
			drop = true
			return
		}
		if !current {
			drop = true
			return
		}
		e.disc.rpc = client
		e.disc.ready = true
		e.disc.connecting = false
		e.disc.warned = false
		e.disc.refused = false
		e.chk.resend = true // what plays goes up on the new connection (a status cleared after a long pause stays cleared)
		e.lastError = nil
		e.backoff = sendBackoff{} // a new connection starts without the last one's waits
		connected = true
		out.add(slog.LevelInfo, "Connected to Discord.")
	})
	if drop {
		client.Close()
	}
	if warn {
		e.log(slog.LevelWarn, fmt.Sprintf("Could not reach Discord (is the desktop app running?). Retrying in the background. [%s]", err.Error()))
	}
	return connected
}

// watchConnection waits until Discord's connection client of run r ends, then books the loss (if client is still the
// connection by then).
func (e *Engine) watchConnection(r *run, client *discord.Client) {
	select {
	case <-client.Done():
	case <-r.ctx.Done():
		return
	}
	e.locked(func(out *pendingLog) {
		if e.disc.rpc != client {
			return
		}
		e.disc.ready, e.disc.rpc, e.shown, e.preview = false, nil, false, nil
		out.add(slog.LevelWarn, "Lost connection to Discord. Will reconnect when needed.")
	})
}

// sendActivity shows a on Discord and returns what was sent. Only a refusal by Discord changes the mode: one that
// refuses the clickable title and cover gets them without links from then on; a refused button is left out of that
// update; one that refuses the Watching activity gets the basic one. Any other error (a timeout, a closed
// connection) changes nothing; the next tick retries. "From then on" is for the file that plays (key): a refusal may
// be about that one title (a text or an address Discord does not like), so the next file is tried in full again. A
// Discord that takes none of it costs one refused request per file.
func (e *Engine) sendActivity(rpc *discord.Client, cfg *core.Config, a *core.Activity, key string) (*core.Activity, error) {
	var basic, noLinks bool
	e.locked(func(*pendingLog) {
		if e.mode.key != key {
			e.mode.key, e.mode.basic, e.mode.noLinks = key, false, false
		}
		basic, noLinks = e.mode.basic, e.mode.noLinks
	})
	if !basic {
		if noLinks && core.HasLinks(a) {
			a = core.WithoutLinks(a)
		}
		err := rpc.SetActivity(a)
		if err == nil {
			return a, nil
		}
		var refused *discord.Error
		if !errors.As(err, &refused) {
			return a, err
		}
		if core.HasLinks(a) {
			e.log(slog.LevelWarn, fmt.Sprintf("Discord rejected the clickable title and cover (%s). Sending them without links.", err.Error()))
			plain := core.WithoutLinks(a)
			err = rpc.SetActivity(plain)
			if err == nil {
				e.locked(func(*pendingLog) { e.mode.noLinks = true })
				return plain, nil
			}
			a = plain
			if !errors.As(err, &refused) {
				return a, err
			}
		}
		if len(a.Buttons) > 0 {
			// a button Discord does not like (an odd catalog address) must not cost the Watching activity for good
			bare := *a
			bare.Buttons = nil
			if err = rpc.SetActivity(&bare); err == nil {
				e.log(slog.LevelWarn, "Discord rejected the button; sent this title without it.")
				return &bare, nil
			}
			a = &bare
			if !errors.As(err, &refused) {
				return a, err
			}
		}
		e.log(slog.LevelWarn, fmt.Sprintf("Discord rejected the Watching activity (%s). Falling back to basic mode.", err.Error()))
	}
	l := core.LegacyActivity(a, cfg)
	err := rpc.SetActivity(l)
	if err == nil && !basic {
		e.locked(func(*pendingLog) {
			e.mode.basic = true // only once the basic one was taken: a Discord that refuses that too is not in "basic mode"
		})
	}
	return l, err
}
