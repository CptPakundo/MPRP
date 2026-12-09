package main

import (
	"context"
	"log/slog"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/CptPakundo/MPRP/internal/capture"
	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/jsonx"
	"github.com/CptPakundo/MPRP/internal/updater"
)

// checkItem is one line of "Run a check" (Help tab). Its text never holds a title or a file name.
type checkItem struct {
	Group string `json:"group"`
	State string `json:"state"` // ok | problem | info
	Text  string `json:"text"`
}

// checkWait is how long one address gets to answer.
const checkWait = 5 * time.Second

// checkTotalWait is how long the whole check gets (the player, catalog and update checks run side by side).
const checkTotalWait = 2 * checkWait

// parallelChecks is how many checks selfCheck runs side by side (players, catalogs, updates).
const parallelChecks = 3

// selfCheck is the window's "Run a check": what works and what does not, in plain lines. It looks at Discord's
// connection point without connecting (Discord is only contacted once something plays), asks each player once, and
// asks each catalog and the update server with a plain request that carries no title.
func (a *app) selfCheck(*jsonx.Obj) (any, error) {
	cfg, set := a.eng.Config(), a.st.App()
	ctx, cancel := context.WithTimeout(context.Background(), checkTotalWait)
	defer cancel()
	var (
		wg      sync.WaitGroup
		players []engine.PlayerProbe
		covers  []checkItem
		updates []checkItem
	)
	wg.Add(parallelChecks)
	engine.Go(a.log, "The player check", func() { defer wg.Done(); players = a.eng.Probe(ctx) })
	engine.Go(a.log, "The catalog check", func() { defer wg.Done(); covers = coverLines(ctx, a.log, cfg) })
	engine.Go(a.log, "The update check", func() { defer wg.Done(); updates = updateLines(ctx, a.log, set.CheckUpdates && set.UpdateRepo != "") })
	items := discordLines(a.eng.DiscordRunning(), a.eng.Status())
	wg.Wait()
	items = append(items, playerLines(players, runtime.GOOS)...)
	items = append(items, streamLine(cfg.StreamTitle, capture.Supported(), capture.DiscordSharing()))
	items = append(items, covers...)
	items = append(items, updates...)
	return map[string]any{"items": items}, nil
}

// streamLine says what "Show the title on my streams" does here: whether this system can tell when Discord shares the
// screen, and whether it does so now.
func streamLine(mode core.StreamMode, supported, sharing bool) checkItem {
	line := func(state, text string) checkItem { return checkItem{"Streams", state, text} }
	switch {
	case mode == core.StreamAlways:
		return line("info", "The title is shown on your streams all the time (your status reads Playing).")
	case mode != core.StreamAuto:
		return line("info", "Show the title on my streams is off.")
	case !supported:
		return line("info", "This system cannot tell when Discord shares your screen, so the title is not shown on streams. Choose Always (Look tab) to show it.")
	case sharing:
		return line("ok", "Discord is sharing your screen now: your status is sent as Playing, so the stream is named after the title.")
	}
	return line("ok", "Discord is not sharing your screen now. When it does, the stream is named after the title.")
}

// discordLines says whether Discord's app is there and what the engine knows of the connection.
func discordLines(running bool, s engine.Status) []checkItem {
	line := func(state, text string) []checkItem { return []checkItem{{"Discord", state, text}} }
	switch {
	case !running:
		return line("problem", "Discord's desktop app was not found. Open Discord (the app, not the browser).")
	case s.DiscordProblem != "":
		return line("problem", s.DiscordProblem)
	case !s.Running:
		return line("ok", "Discord is running. Show on Discord is off.")
	case s.Discord == "connected":
		return line("ok", "Discord is running and connected. Not on your profile? In Discord, turn on Share my activity (User Settings > Activity Privacy).")
	case s.Discord == "waiting":
		return line("problem", "Discord is running, but did not take the connection yet.")
	}
	return line("ok", "Discord is running. It is contacted once something plays. Not on your profile? In Discord, turn on Share my activity (User Settings > Activity Privacy).")
}

// noPlayerHint names the players of the running system, and what to do when none answers.
func noPlayerHint(goos string) string {
	names := map[string]string{
		"windows": "MPC-HC, MPC-BE, MPC-QT, mpv, VLC, PotPlayer or Kodi",
		"darwin":  "IINA, mpv, VLC, MPC-QT or Kodi",
	}[goos]
	if names == "" {
		names = "VLC, mpv, Celluloid, Haruna, SMPlayer, MPC-QT, Kodi or another video player"
	}
	return "No player answers. Open " + names + " and play something. If it still does not answer, press Set up the player connection (Players tab)."
}

// playerLines turns the probes into lines: each player that answers, each problem that is known, one line for the
// rest, and the accounts.
func playerLines(probes []engine.PlayerProbe, goos string) []checkItem {
	var out []checkItem
	add := func(state, text string) { out = append(out, checkItem{"Players", state, text}) }
	var seen, silent, signedIn, signedOut []string
	for _, p := range probes {
		switch {
		case p.Account && p.Answers:
			signedIn = append(signedIn, p.Name)
		case p.Account:
			signedOut = append(signedOut, p.Name)
		case p.Answers:
			if slices.Contains(seen, p.Name) {
				continue // MPC-QT answers on its web interface and on its own connection
			}
			seen = append(seen, p.Name)
			switch p.State {
			case engine.ProbePlaying:
				add("ok", p.Name+" answers and is playing.")
			case engine.ProbePaused:
				add("ok", p.Name+" answers and is paused.")
			default:
				add("ok", p.Name+" answers. Nothing is playing.")
			}
		case p.Problem != "":
			add("problem", p.Name+": "+p.Problem)
		default:
			silent = append(silent, p.Name)
		}
	}
	if len(seen) == 0 {
		add("problem", noPlayerHint(goos))
	}
	if len(silent) > 0 {
		add("info", "No answer from: "+strings.Join(silent, ", ")+". That is fine for players you do not use.")
	}
	if len(signedIn) > 0 {
		add("ok", "Signed in: "+strings.Join(signedIn, ", ")+".")
	}
	if len(signedOut) > 0 {
		add("info", "Not signed in: "+strings.Join(signedOut, ", ")+". Only needed if you use them (Players tab).")
	}
	return out
}

// target is one address the check asks.
type target struct{ label, url string }

// catalogTargets lists the catalogs the program would use with these settings: switched on, in one of the lists,
// with an address (TMDB only with a key, MyAnimeList only through a server of your own).
func catalogTargets(cfg core.Config) []target {
	used := func(id string) bool {
		return slices.Contains(cfg.ArtworkSources, id) || slices.Contains(cfg.EpisodeSources, id) || slices.Contains(cfg.AnimeSources, id)
	}
	var out []target
	for _, s := range core.Sources {
		base := s.Base(&cfg)
		if s.ID == core.SrcWikipedia {
			base = strings.ReplaceAll(base, "{lang}", "en") // the English edition stands for every language
		}
		if !cfg.SourceOn(s.ID) || !used(s.ID) || base == "" || !core.SourceUsable(s.ID, &cfg) {
			continue
		}
		out = append(out, target{s.Label, base})
	}
	return out
}

// reaches asks every target at once with a plain GET (no title, no query, no key); any HTTP answer counts. The
// client is the program's own, so the request is listed under Recent connections. A crash in one ask goes to log.
func reaches(ctx context.Context, log func(level slog.Level, msg string), targets []target) []bool {
	client := &http.Client{Timeout: checkWait, Transport: http.DefaultTransport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ok := make([]bool, len(targets))
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		engine.Go(log, "A reachability check", func() {
			defer wg.Done()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.url, nil)
			if err != nil {
				return
			}
			res, err := client.Do(req)
			if err != nil {
				return
			}
			res.Body.Close()
			ok[i] = true
		})
	}
	wg.Wait()
	return ok
}

// coverLines asks the catalogs the settings use (log: where a crash in an ask goes).
func coverLines(ctx context.Context, log func(level slog.Level, msg string), cfg core.Config) []checkItem {
	if !cfg.ShowArtwork {
		return []checkItem{{"Covers", "info", "Cover lookups are off, so no catalog is asked."}}
	}
	targets := catalogTargets(cfg)
	if len(targets) == 0 {
		return []checkItem{{"Covers", "info", "No catalog is switched on."}}
	}
	var up, down []string
	for i, ok := range reaches(ctx, log, targets) {
		if ok {
			up = append(up, targets[i].label)
		} else {
			down = append(down, targets[i].label)
		}
	}
	var out []checkItem
	if len(up) > 0 {
		out = append(out, checkItem{"Covers", "ok", "Answering: " + strings.Join(up, ", ") + "."})
	}
	if len(down) > 0 {
		out = append(out, checkItem{"Covers", "problem", "Not answering: " + strings.Join(down, ", ") + ". Titles and covers from them may be missing."})
	}
	return out
}

// updateLines asks the update server when update checks are on. /rate_limit is GitHub's free question: it does not
// use up the hourly allowance the real check needs (log: where a crash in the ask goes).
func updateLines(ctx context.Context, log func(level slog.Level, msg string), on bool) []checkItem {
	if !on {
		return []checkItem{{"Updates", "info", "Update checks are off."}}
	}
	if reaches(ctx, log, []target{{"GitHub", updater.APIBase + "/rate_limit"}})[0] {
		return []checkItem{{"Updates", "ok", "The update server answers."}}
	}
	return []checkItem{{"Updates", "problem", "The update server does not answer."}}
}
