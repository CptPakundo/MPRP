package engine

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/CptPakundo/MPRP/internal/artwork"
	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/discord"
)

// sendUpdate builds the activity for what plays (at: when the player reported it), sends it, and records and logs
// what was shown. A status Discord did not take stays due, but the next try waits: retryAfter, doubling up to twelve
// times that while Discord keeps failing, so a Discord that refuses everything is not asked at every check (it
// limits a status to five changes in 20 seconds), and the log names a repeated failure once. Called with e.mu
// released (it takes it only for the bookkeeping). st is what the check read cfg and rpc under: nothing is sent with
// settings that changed meanwhile.
func (e *Engine) sendUpdate(r *run, rpc *discord.Client, st stamp, info *core.Info, cfg *core.Config, art *artwork.Artwork, at time.Time) {
	b := buildActivity(info, cfg, art, &e.folders, at)
	var stale bool
	e.locked(func(*pendingLog) { stale = e.cur != r || e.cfgGen != st.cfg })
	if stale {
		return // the run ended, or the settings changed (a title hidden now must not go out): the next check sends
	}
	sent, err := e.sendActivity(rpc, cfg, b.activity, info.Player+"/"+info.File)
	if err != nil {
		msg := err.Error()
		e.locked(func(out *pendingLog) { e.sendFailed(r, rpc, st, msg, out) })
		return
	}
	if e.recordShown(r, info, cfg, b, sent) {
		e.logShown(info, cfg, b)
	}
}

// sendFailed books a status Discord did not take (msg: its error): it stays due, and the next try waits (backoff).
// The error is logged once until another one comes (e.mu held; the line goes to out).
func (e *Engine) sendFailed(r *run, rpc *discord.Client, st stamp, msg string, out *pendingLog) {
	if e.cur != r || e.discGen != st.disc {
		// the run ended while Discord was asked, or a settings change let its connection go (the status goes out again
		// on the next one): not an error of what runs now
		return
	}
	again := e.lastError != nil && *e.lastError == msg
	e.lastError = &msg
	e.chk.resend = true
	if e.disc.rpc == rpc {
		e.shown.up = true // Discord may have applied it although its answer did not come: it must be cleared later
	}
	wait := e.pace.retryAfter << min(e.backoff.fails, sendBackoffMaxDoublings)
	e.backoff.fails++
	e.backoff.at = time.Now().Add(min(wait, sendBackoffCap*e.pace.retryAfter))
	if !again {
		out.add(slog.LevelError, "Failed to update the status: "+msg)
	}
}

// recordShown books a status Discord took: what is shown, the stats, and when to look an episode title up again.
// Called with e.mu released (it takes it itself). It books nothing, and says so, when the run ended meanwhile.
func (e *Engine) recordShown(r *run, info *core.Info, cfg *core.Config, b built, sent *core.Activity) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cur != r {
		return false
	}
	e.shown.up = true
	e.lastError = nil
	e.backoff = sendBackoff{}
	d := b.display
	if !b.music {
		e.statShown(info.Player+"/"+info.File, info.Player, b.found != nil) // player names have no slash; songs are not videos
	}
	if key := info.Player + "/" + info.File; b.noEpTitle {
		rc := &e.chk.recheck
		if rc.key != key {
			*rc = recheckState{key: key}
		}
		if rc.at.IsZero() && rc.n < len(e.pace.recheckAfter) {
			rc.at = time.Now().Add(time.Duration(float64(e.pace.pauseUnit) * e.pace.recheckAfter[rc.n]))
			rc.n++
		}
	} else if e.chk.recheck.key == key {
		e.chk.recheck.at = time.Time{}
	}
	e.shown.nowPlaying = &d
	e.shown.why = b.why
	e.shown.match = b.match
	e.chk.pause.paused = info.State == core.StatePaused
	e.shown.preview = core.PreviewOf(sent, cfg) // what Discord actually got (the basic fallback carries less)
	e.chk.barShown = streamBar(info, cfg)
	return true
}

// logShown logs what was sent. Called with e.mu released.
func (e *Engine) logShown(info *core.Info, cfg *core.Config, b built) {
	word := "Paused"
	if info.State == core.StatePlaying {
		word = "Playing"
	}
	if cfg.HideTitle {
		e.log(slog.LevelInfo, fmt.Sprintf("%s: (title hidden)", word))
		return
	}
	tag := ""
	if b.found != nil {
		tag = " [artwork]"
	}
	// The name the player gave is logged too (never the folder path): a wrong title can only be traced back to it.
	src := info.Player + `: "` + info.File + `"`
	if b.fromFolder {
		src += ", show name from its folder"
	}
	e.log(slog.LevelInfo, fmt.Sprintf("%s: %s%s (%s)", word, b.display, tag, src))
}
