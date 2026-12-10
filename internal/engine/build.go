package engine

import (
	"math"
	"path/filepath"
	"time"

	"github.com/CptPakundo/MPRP/internal/artwork"
	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/songtags"
)

// appNameFor gives the default app name the playing player's name: the default describes Media Player Classic, other
// players are called what they are and get their own logo as the icon (see core.PlayerIcon). A name the user chose
// is kept.
func appNameFor(cfg core.Config, player string) core.Config {
	def := &defaultConfig
	if cfg.AppName != def.AppName {
		return cfg
	}
	if name, keep := core.PlayerAppName(player); !keep {
		cfg.AppName = name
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
// is hidden; a song is shown with its own tags, else its file name, and is not looked up. at is when the player
// reported its position: the progress bar is counted from it, not from the moment the lookup is done (a first lookup
// can take seconds). It touches no engine state but folders, the folder listing kept for folderEpisodeNumbers (nil:
// none is kept).
func buildActivity(info *core.Info, cfg *core.Config, art *artwork.Artwork, folders *folderNames, at time.Time) built {
	b := built{music: info.IsSong()}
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
		// a song: its own title, artist and album, else its file name; shown as "Listening to", never sent to the catalogs
		b.activity, b.display = core.SongActivity(info, cfg, at.UnixMilli(), songOf(info))
	default:
		dirs := info.Dir
		if cfg.UseFolderName {
			dirs = discDirs(dirs, info.FullDir, folders) // a disc at a drive's root names itself
		}
		media := core.ParseMedia(info.File, cfg, dirs)
		if info.Duration > 0 {
			media.DurationMin = int(math.Floor(float64(info.Duration)/float64(time.Minute/time.Millisecond) + 0.5))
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

// songOf is what a song says about itself: what the player told, else the tags in its file. Only a file this computer
// can open has tags to read: its folder must be known and a whole path.
func songOf(info *core.Info) core.Song {
	if info.Song != nil {
		return *info.Song
	}
	path := filepath.Join(info.FullDir, info.File)
	if info.FullDir == "" || !filepath.IsAbs(path) {
		return core.Song{}
	}
	return songtags.Read(path)
}

// streamBar is the stream form's progress text as it is now ("" when the status is not in that form): when it
// differs from what was sent (barShown), the status is sent again.
func streamBar(info *core.Info, cfg *core.Config) string {
	if cfg.StreamTitle != core.StreamAlways || cfg.HideTitle || info.IsSong() {
		return ""
	}
	return core.StreamProgress(info, cfg)
}

// hiddenWhere reports whether the Never show list matches where a server keeps the item (see core.Info.Where).
func hiddenWhere(where, entries []string) bool {
	for _, w := range where {
		if core.MatchesHideList(w, "", entries) {
			return true
		}
	}
	return false
}

// matchFinder is the cover and title finder the window's Fix this match dialog searches with: the running one (its
// request gaps and caches are shared with the lookups), else one made for the current settings, with no cache file.
func (e *Engine) matchFinder() *artwork.Artwork {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cur != nil && e.art != nil {
		return e.art
	}
	cfg := e.cfg
	return artwork.New(&cfg, artwork.Options{Log: e.log, Client: e.opts.HTTPClient})
}

// MatchSearch is the Fix this match dialog's search (artwork.Suggest), with the names of the catalogs it asks (none:
// every catalog is off under Privacy, or lookups are off).
func (e *Engine) MatchSearch(query string) (list []artwork.Suggestion, catalogs []string, err error) {
	f := e.matchFinder()
	for _, p := range f.SuggestCatalogs() {
		catalogs = append(catalogs, p.Label)
	}
	list, err = f.Suggest(query)
	return list, catalogs, err
}

// MatchCovers are the other catalogs' covers of a title pinned in the dialog (artwork.Covers).
func (e *Engine) MatchCovers(name string, year int, kind core.MediaKind, except string) []artwork.Cover {
	return e.matchFinder().Covers(name, year, kind, except)
}
