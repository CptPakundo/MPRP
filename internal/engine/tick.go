package engine

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/CptPakundo/MPRP/internal/artwork"
	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/discord"
)

// appNameFor gives the default app name the playing player's name: the default describes Media Player Classic, other
// players are called what they are and get their own logo as the icon (see core.PlayerIcon). A name the user chose
// is kept.
func appNameFor(cfg core.Config, player string) core.Config {
	def := &defaultConfig
	if cfg.AppName != def.AppName {
		return cfg
	}
	switch player {
	case "MPC-HC", "MPC-BE", "MPC-QT", "":
	case "VLC":
		cfg.AppName = "VLC media player"
	default:
		cfg.AppName = player
	}
	if cfg.SmallImageKey == def.SmallImageKey {
		cfg.SmallImageKey = core.PlayerIcon(player) // every player gets its own logo as the corner icon, or none
	}
	if icon := core.PlayerIcon(player); icon != "" && cfg.LargeImageKey == def.LargeImageKey {
		cfg.LargeImageKey = icon // without a cover the large image is the player's logo
	}
	return cfg
}

// defaultConfig is what appNameFor compares with at every check. Read-only.
var defaultConfig = core.DefaultConfig()

// built is an activity ready to send and what the log, the window and the stats need to know about it.
type built struct {
	activity   *core.Activity
	display    string
	found      *core.Art
	music      bool
	noEpTitle  bool       // an episode whose title was wanted but did not come
	fromFolder bool       // the show's name came from the file's folder
	why        []string   // "Why this title?" (see Status.Why)
	match      *MatchInfo // see Status.Match
}

// buildActivity makes the activity for what plays: titles are parsed and looked up (art may be nil) unless the title
// is hidden; songs are shown as they are named. at is when the player reported its position: the progress bar is
// counted from it, not from the moment the lookup is done (a first lookup can take seconds). It touches no engine
// state but folders, the folder listing kept for folderEpisodeNumbers (nil: none is kept).
func buildActivity(info *core.Info, cfg *core.Config, art *artwork.Artwork, folders *folderNames, at time.Time) built {
	b := built{music: core.IsAudioFile(info.File)}
	switch {
	case cfg.HideTitle:
		// nothing about the file is used: no parsing, no lookups, and no title in the status, the window or the log
		b.activity = core.HiddenActivity(info, cfg, at.UnixMilli())
		b.display = "A video (title hidden)"
		if b.music && b.activity != nil {
			core.Listening(b.activity)
			b.activity.Details, b.display = "Listening to music", "Music (title hidden)"
		}
	case b.music:
		// a song: shown as it is named, as "Listening to"; never sent to the movie and TV catalogs
		media := core.MusicMedia(info.File)
		c := *cfg
		c.StreamTitle = "off"    // a song stays "Listening to": the stream title is for videos
		c.TextLines = "standard" // and its lines stay as they are: text lines are for videos
		b.activity = core.BuildActivity(info, &c, at.UnixMilli(), media, nil)
		core.Listening(b.activity)
		b.display = media.Display
	default:
		dirs := info.Dir
		if cfg.UseFolderName {
			dirs = discDirs(dirs, info.FullDir, folders) // a disc at a drive's root names itself
		}
		media := core.ParseMedia(info.File, cfg, dirs)
		if info.Duration > 0 {
			media.DurationMin = int(math.Floor(float64(info.Duration)/60000 + 0.5))
		}
		if cfg.FolderEpisodeNumbers && media.Code != "" && info.FullDir != "" {
			if n := core.FolderEpisode(media, folders.list(info.FullDir, info.File)); n != 0 && n != core.NA {
				media.BadgeEpisode = n
			}
		}
		media.File = baseName(info.File) // for a fix made for this file only (Fix a match)
		read := media
		shifted := false
		if art != nil {
			media, shifted = art.Offset(media) // a fix's season and episode offset: the catalog's numbers from here on
			b.found = art.Lookup(media)
		}
		b.activity = core.BuildActivity(info, cfg, at.UnixMilli(), media, b.found)
		core.AddLinks(b.activity, cfg, b.found)
		b.noEpTitle = cfg.ShowArtwork && cfg.EpisodeTitles && media.IsEpisode && media.Episode != core.NA && media.EpTitle == "" &&
			(b.found == nil || b.found.Episode == nil)
		b.display = media.Display
		b.fromFolder = media.FromFolder
		b.why = readAs(info, read)
		if shifted {
			b.why = append(b.why, "Your fix's offset moved the numbers: looked up as "+media.Label+".")
		}
		b.why = append(b.why, art.Explain(media, b.found)...)
		b.match = matchOf(read, b.found, art)
	}
	return b
}

// tick is one check: ask the players, then take the status down (clearWhenIdle, clearWhenPausedLong), connect to
// Discord, or send an update (sendUpdate). e.mu is held between the reads and released around every call that does I/O
// (a player, Discord, the log), so each helper below says whether it expects it held.
func (e *Engine) tick(r *run) {
	if e.rest(r) {
		return
	}
	e.mu.Lock()
	cfg, st := e.cfg, stamp{cfg: e.cfgGen}
	save := e.statTime(time.Now(), e.pollInterval(cfg))
	e.mu.Unlock()
	e.writeStats(save)

	info := e.fetchPlayer(r.ctx, cfg)
	now := time.Now() // when the player reported its position
	if info != nil {
		cfg = appNameFor(cfg, info.Player)
	}
	// worked out before the lock is taken: a panic in here is logged by the loop and must not leave e.mu held
	ended := endedAt(info)
	active := info != nil && info.File != "" && (info.State == core.StatePaused || info.State == core.StatePlaying) && !ended
	hidden := active && (core.MatchesHideList(info.File, info.FullDir, cfg.HideFiles) || hiddenWhere(info.Where, cfg.HideFiles))
	// "auto": the stream form of the status while Discord shares the screen, the usual one otherwise
	live := false
	if cfg.StreamTitle == "auto" {
		live = active && !hidden && !cfg.HideTitle && e.sharing() // a hidden title has no stream form
		cfg.StreamTitle = "off"
		if live {
			cfg.StreamTitle = "always"
		}
	}

	e.mu.Lock()
	if e.cur != r || e.cfgGen != st.cfg {
		// stopped, or started again, while the players were asked: the answer is not this run's; or the settings changed
		// (ApplySettings asks for the next check at once)
		e.mu.Unlock()
		return
	}
	// One check without any answer is not yet "the player is gone": a player that loads a file or seeks on a slow disk
	// can miss one. While a status is up, the first silent check changes nothing and the players are asked again a
	// moment later; only a second silent check in a row takes the status down. (A player that answers "stopped" is
	// believed at once.)
	if info == nil && e.shown && !e.missed {
		e.missed = true
		e.mu.Unlock()
		time.AfterFunc(min(missWait, e.pollInterval(cfg)), e.Wake)
		return
	}
	e.missed = false
	e.notePlayer(info)
	if e.cur != r {
		e.mu.Unlock() // notePlayer lets go of the lock for its log line
		return
	}

	if !active || hidden {
		e.clearWhenIdle(r, hidden, ended)
		return
	}
	e.hidden = false
	if !e.ready {
		e.mu.Unlock()
		e.connectDiscord(r)
		return
	}
	rpc := e.rpc
	st.disc = e.discGen
	if live != e.live {
		// a stream began or ended: the same file goes out again in the other form
		e.live, e.resend = live, true
		word := "ended: the usual status is back."
		if live {
			word = "began: the status is sent as Playing, so Discord names the stream after the title."
		}
		e.mu.Unlock()
		e.log("INFO", "Discord's screen share "+word)
		e.mu.Lock()
		if e.cur != r {
			e.mu.Unlock()
			return
		}
	}
	update := e.notePlayback(info, &cfg, now)
	if !update && streamBar(info, &cfg) != e.barShown {
		update = true // the stream form's text bar filled another cell
	}
	if !update && e.pausedLongEnough(info, &cfg, now) {
		e.clearWhenPausedLong(r, rpc, cfg.PauseClearMinutes)
		return
	}
	if update && now.Before(e.retryAt) {
		e.resend = true // Discord did not take the last status: this one waits its turn (sendUpdate) and stays due
		update = false
	}
	art := e.art
	e.mu.Unlock()
	if !update {
		return
	}
	e.sendUpdate(r, rpc, st, info, &cfg, art, now)
}

// stamp is what a check read its settings (cfgGen) and its Discord connection (discGen) under: a send is let go
// when either changed meanwhile (ApplySettings).
type stamp struct{ cfg, disc uint64 }

// notePlayer remembers which player answers (none: "") and logs when it changes. Called with e.mu held; it is
// released around the log and returned with it held.
func (e *Engine) notePlayer(info *core.Info) {
	player := ""
	if info != nil {
		player = info.Player
	}
	if player != e.player {
		e.player = player
		e.mu.Unlock()
		if player != "" {
			e.log("INFO", player+" detected.")
		} else {
			e.log("INFO", "No player reachable (closed, or its web interface or IPC is off).")
		}
		e.mu.Lock()
	}
}

// errStale is clearStatus's answer when the run ended while Discord was asked: nothing is booked or logged for it.
var errStale = errors.New("the run has ended")

// clearStatus asks Discord to take the status down and returns its answer. Called with e.mu released (Discord is
// asked without it); it takes e.mu for the bookkeeping, sets clearedAt when Discord took the clear, runs result
// with e.mu held, and releases e.mu before it returns. The caller logs. A run that ended meanwhile (r is no longer
// the current one) books nothing: the state belongs to the next run by then, and errStale says so.
func (e *Engine) clearStatus(r *run, c *discord.Client, result func(err error)) error {
	err := c.ClearActivity()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cur != r {
		return errStale
	}
	if err == nil {
		e.clearedAt = time.Now()
	}
	result(err)
	return err
}

// logClearResult logs a failed clear once until one works (clearStuck; e.mu released), and reports whether the
// clear failed.
func (e *Engine) logClearResult(err error, first bool) (failed bool) {
	if err != nil && first {
		e.logClearFailed(err)
	}
	return err != nil
}

// logClearFailed is the warning for a clear that Discord did not take.
func (e *Engine) logClearFailed(err error) {
	e.log("WARN", "Discord did not take the clearing of the status ("+err.Error()+"). Trying again at the next check.")
}

// clearWhenIdle is the tick when nothing plays, or the file is on the Never show list: it clears what is shown, and
// while nothing plays it clears again now and then (reclearEvery), so a clear Discord missed, or a status it applied
// although its answer never came, cannot stay up. Called with e.mu held; returns with it released.
func (e *Engine) clearWhenIdle(r *run, hidden, ended bool) {
	var clear *discord.Client
	shown := e.shown
	if e.ready && (shown || time.Since(e.clearedAt) >= e.reclearEvery) {
		clear = e.rpc
	}
	e.mu.Unlock()
	failed := false
	if clear != nil {
		first := false
		err := e.clearStatus(r, clear, func(err error) {
			first = err != nil && !e.clearStuck
			e.clearStuck = err != nil
		})
		if err == errStale {
			return
		}
		switch failed = e.logClearResult(err, first); {
		case failed || !shown:
		case hidden:
			e.log("INFO", "This file is on your don't-show list - status cleared.")
		case ended:
			e.log("INFO", "The video ended - status cleared.")
		default:
			e.log("INFO", "Nothing playing - status cleared.")
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cur != r {
		return
	}
	e.hidden, e.paused = hidden, false
	// A clear Discord did not take is tried again at the next check, unless that connection is gone meanwhile: then
	// Discord dropped the status with it.
	e.shown = shown && failed && e.rpc == clear
	e.prev, e.resend, e.nowPlaying, e.preview = nil, false, nil, nil
	e.pausedSince, e.pauseCleared = time.Time{}, false
	e.lastError = nil // an error about a status that is no longer wanted says nothing any more
}

// notePlayback books what the player reports (a playing or paused video) and says whether the status must be sent
// again. Called with e.mu held; returns with it held.
//
// Two things make a status due: the player reports a change (changed), or the same status must go out again (resend:
// a new connection to Discord, a cover that arrived late, a send Discord did not take). Only a change by the player
// restarts the pause clock and brings back a status that was cleared after a long pause: a Discord that restarts
// must not put a status back that the user left cleared.
func (e *Engine) notePlayback(info *core.Info, cfg *core.Config, now time.Time) (update bool) {
	changed, next := core.NeedsUpdate(e.prev, info, now.UnixMilli())
	e.prev = next
	update = changed || e.resend
	e.resend = false
	if !update && info.State == core.StatePlaying && !e.recheckAt.IsZero() && now.After(e.recheckAt) && e.recheckKey == info.Player+"/"+info.File {
		update = true // look the episode title up again (see after sending)
		e.recheckAt = time.Time{}
	}
	if e.pauseCleared {
		// the setting was switched off, or playback resumed: show the status again. Otherwise it stays cleared.
		update = changed || cfg.PauseClearMinutes <= 0 || info.State != core.StatePaused
	}
	e.paused = info.State == core.StatePaused
	if info.State != core.StatePaused {
		e.pausedSince = time.Time{}
	} else if changed || e.pausedSince.IsZero() {
		e.pausedSince = now // pausing, seeking or switching file restarts the wait
	}
	if update {
		e.pauseCleared = false
	}
	return update
}

// pausedLongEnough reports whether the video has been paused for PauseClearMinutes. Called with e.mu held.
func (e *Engine) pausedLongEnough(info *core.Info, cfg *core.Config, now time.Time) bool {
	return info.State == core.StatePaused && cfg.PauseClearMinutes > 0 && now.Sub(e.pausedSince) >= time.Duration(cfg.PauseClearMinutes)*e.pauseUnit
}

// clearWhenPausedLong takes the status down after a long pause, until something changes. Called with e.mu held;
// returns with it released.
//
// The state changes once Discord took the clear, not before: while it is asked (a Discord that hangs takes ten
// seconds to fail), and when it refuses, the status is still up and the window goes on showing it; the next check
// tries again.
func (e *Engine) clearWhenPausedLong(r *run, rpc *discord.Client, minutes int) {
	if e.pauseCleared || !e.shown {
		e.pauseCleared, e.preview = true, nil // nothing is up (any more): there is nothing to ask Discord
		e.mu.Unlock()
		return
	}
	e.mu.Unlock()
	first := false
	err := e.clearStatus(r, rpc, func(err error) {
		first = err != nil && !e.clearStuck
		e.clearStuck = err != nil
		if err == nil {
			e.pauseCleared, e.shown, e.preview = true, false, nil
		}
	})
	if err == errStale || e.logClearResult(err, first) {
		return
	}
	e.log("INFO", fmt.Sprintf("Paused for %d min - status cleared (it returns when you resume).", minutes))
}

// sendUpdate builds the activity for what plays (at: when the player reported it), sends it, and records and logs
// what was shown. A status Discord did not take stays due, but the next try waits: retryAfter, doubling up to twelve
// times that while Discord keeps failing, so a Discord that refuses everything is not asked at every check (it
// limits a status to five changes in 20 seconds), and the log names a repeated failure once. Called with e.mu
// released (it takes it only for the bookkeeping). st is what the check read cfg and rpc under: nothing is sent with
// settings that changed meanwhile.
func (e *Engine) sendUpdate(r *run, rpc *discord.Client, st stamp, info *core.Info, cfg *core.Config, art *artwork.Artwork, at time.Time) {
	b := buildActivity(info, cfg, art, &e.folders, at)
	e.mu.Lock()
	stale := e.cur != r || e.cfgGen != st.cfg
	e.mu.Unlock()
	if stale {
		return // the run ended, or the settings changed (a title hidden now must not go out): the next check sends
	}
	sent, err := e.sendActivity(rpc, cfg, b.activity, info.Player+"/"+info.File)
	if err != nil {
		msg := err.Error()
		e.mu.Lock()
		if e.cur != r || e.discGen != st.disc {
			// the run ended while Discord was asked, or a settings change let its connection go (the status goes out again
			// on the next one): not an error of what runs now
			e.mu.Unlock()
			return
		}
		again := e.lastError != nil && *e.lastError == msg
		e.lastError = &msg
		e.resend = true
		if e.rpc == rpc {
			e.shown = true // Discord may have applied it although its answer did not come: it must be cleared later
		}
		wait := e.retryAfter << min(e.sendFails, sendBackoffMaxDoublings)
		e.sendFails++
		e.retryAt = time.Now().Add(min(wait, sendBackoffCap*e.retryAfter))
		e.mu.Unlock()
		if !again {
			e.log("ERROR", "Failed to update the status: "+msg)
		}
		return
	}
	if e.recordShown(r, info, cfg, b, sent) {
		e.logShown(info, cfg, b)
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
	e.shown = true
	e.lastError = nil
	e.sendFails, e.retryAt = 0, time.Time{}
	d := b.display
	if !b.music {
		e.statShown(info.Player+"/"+info.File, info.Player, b.found != nil) // player names have no slash; songs are not videos
	}
	if key := info.Player + "/" + info.File; b.noEpTitle {
		if e.recheckKey != key {
			e.recheckKey, e.rechecks, e.recheckAt = key, 0, time.Time{}
		}
		if e.recheckAt.IsZero() && e.rechecks < len(e.recheckAfter) {
			e.recheckAt = time.Now().Add(time.Duration(float64(e.pauseUnit) * e.recheckAfter[e.rechecks]))
			e.rechecks++
		}
	} else if e.recheckKey == key {
		e.recheckAt = time.Time{}
	}
	e.nowPlaying = &d
	e.why = b.why
	e.match = b.match
	e.paused = info.State == core.StatePaused
	e.preview = core.PreviewOf(sent, cfg) // what Discord actually got (the basic fallback carries less)
	e.barShown = streamBar(info, cfg)
	return true
}

// streamBar is the stream form's progress text as it is now ("" when the status is not in that form): when it
// differs from what was sent (barShown), the status is sent again.
func streamBar(info *core.Info, cfg *core.Config) string {
	if cfg.StreamTitle != "always" || cfg.HideTitle || core.IsAudioFile(info.File) {
		return ""
	}
	return core.StreamProgress(info, cfg)
}

// logShown logs what was sent. Called with e.mu released.
func (e *Engine) logShown(info *core.Info, cfg *core.Config, b built) {
	word := "Paused"
	if info.State == core.StatePlaying {
		word = "Playing"
	}
	if cfg.HideTitle {
		e.log("INFO", fmt.Sprintf("%s: (title hidden)", word))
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
	e.log("INFO", fmt.Sprintf("%s: %s%s (%s)", word, b.display, tag, src))
}

func (e *Engine) loop(r *run) {
	for {
		func() {
			defer func() {
				if p := recover(); p != nil {
					e.log("ERROR", fmt.Sprintf("%v", p))
				}
			}()
			e.tick(r)
		}()
		e.mu.Lock()
		interval := e.pollInterval(e.cfg) // read each time: a settings change takes effect without a restart
		e.mu.Unlock()
		t := time.NewTimer(interval)
		select {
		case <-r.ctx.Done():
			t.Stop()
			return
		case <-t.C:
		case <-e.wake:
			t.Stop()
		}
	}
}

// pollInterval is how often the players are asked: the setting, but never more often than minPoll.
func (e *Engine) pollInterval(cfg core.Config) time.Duration {
	interval := time.Duration(cfg.PollInterval) * time.Millisecond
	if interval < e.minPoll {
		interval = e.minPoll
	}
	return interval
}

// minPoll is the shortest interval between checks (tests shorten it: Options.MinPoll).
const minPoll = 250 * time.Millisecond

// reclearEvery is how often the status is cleared again while nothing plays and Discord is connected (tests shorten
// it: Options.ReclearEvery): Discord limits a status to five changes in 20 seconds, and once a minute keeps far below that.
const reclearEvery = time.Minute

// missWait is how soon the players are asked again after a check in which none answered while a status is up.
const missWait = time.Second

// Backoff after a status Discord did not take: the wait doubles at most this many times, and never passes
// sendBackoffCap times the first wait.
const (
	sendBackoffMaxDoublings = 4
	sendBackoffCap          = 12
)

// retryAfter is the first wait after a status Discord did not take (tests shorten it: Options.RetryAfter).
const retryAfter = 5 * time.Second

// endSlack: a player paused this close to the end of the file has finished it (some stay paused on the last frame).
const endSlack = 3000 // ms

// endedAt reports whether the player is paused at the end of its file: that is a finished video, not a pause.
func endedAt(info *core.Info) bool {
	return info != nil && info.State == core.StatePaused && info.Duration > 0 && info.Position >= info.Duration-endSlack
}

// recheckAfter is when an episode shown without its title is looked up again, in minutes after it was shown (or after
// the previous try): a catalog that did not answer gets another chance while the episode plays. Read-only; tests
// replace it through Options.RecheckAfter.
var recheckAfter = []float64{2.5, 5, 15}

// hiddenWhere reports whether the Never show list matches where a server keeps the item (see core.Info.Where).
func hiddenWhere(where, entries []string) bool {
	for _, w := range where {
		if core.MatchesHideList(w, "", entries) {
			return true
		}
	}
	return false
}
