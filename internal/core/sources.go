package core

import "strings"

// Catalog ids: the names in artworkSources, animeSources, episodeSources, disabledSources and Entry.Catalog. They are
// stored in config.json: never renamed.
const (
	SrcTMDB       = "tmdb"
	SrcIMDb       = "imdb"
	SrcCinemeta   = "cinemeta"
	SrcTVmaze     = "tvmaze"
	SrcAniList    = "anilist"
	SrcKitsu      = "kitsu"
	SrcJikan      = "jikan"
	SrcWikipedia  = "wikipedia"
	SrcBulbapedia = "bulbapedia"
)

// Match names: what Art.Source and ArtEpisode.Source say (also the log and Fix this match). They are saved in the
// cover cache and the replay data: never renamed.
const (
	NameTMDB       = "TMDB"
	NameIMDb       = "IMDb"
	NameCinemeta   = "Cinemeta"
	NameTVmaze     = "TVmaze"
	NameAniList    = "AniList"
	NameKitsu      = "Kitsu"
	NameJikan      = "MyAnimeList"
	NameWikipedia  = "Wikipedia"
	NameBulbapedia = "Bulbapedia"
	NameOverride   = "override" // the user's own cover (Fix a match), not a catalog
)

// SourceInfo describes an online service the program can ask about a title (to find cover art, episode names,
// genres and ratings). The settings window lists them with a switch each.
type SourceInfo struct {
	ID    string `json:"id"`
	Label string `json:"label"` // the window's name ("MyAnimeList (via Jikan)")
	Used  string `json:"used"`  // what it is used for
	Host  string `json:"host"`  // where requests go (for display)
	// Name is the match name (Name* above).
	Name string `json:"-"`
	// Base is the root address: what Run a check asks and what the host filter blocks when the service is off.
	Base func(c *Config) string `json:"-"`
	// Usable reports whether the service can be asked with these settings; nil: always.
	Usable func(c *Config) bool `json:"-"`
}

// Sources is every online service the program can contact about titles, in the order the window shows them.
var Sources = []SourceInfo{
	{ID: SrcTMDB, Label: "TMDB", Used: "Cover art and episode names. Only used if you add your own API key.", Host: "api.themoviedb.org",
		Name: NameTMDB, Base: func(*Config) string { return "https://api.themoviedb.org" },
		Usable: func(c *Config) bool { return c.TmdbAPIKey != "" }},
	{ID: SrcIMDb, Label: "IMDb", Used: "Title search.", Host: "v3.sg.media-imdb.com",
		Name: NameIMDb, Base: func(c *Config) string { return c.ImdbSuggestBase }},
	{ID: SrcCinemeta, Label: "Cinemeta", Used: "An IMDb-based catalog: titles, genres, ratings and runtimes.", Host: "v3-cinemeta.strem.io",
		Name: NameCinemeta, Base: func(c *Config) string { return c.CinemetaBase }},
	{ID: SrcTVmaze, Label: "TVmaze", Used: "TV shows, seasons and episode names.", Host: "api.tvmaze.com",
		Name: NameTVmaze, Base: func(c *Config) string { return c.TvmazeBase }},
	{ID: SrcAniList, Label: "AniList", Used: "Anime titles and covers.", Host: "graphql.anilist.co",
		Name: NameAniList, Base: func(c *Config) string { return c.AnilistURL }},
	{ID: SrcKitsu, Label: "Kitsu", Used: "Anime titles, covers and episode names.", Host: "kitsu.io",
		Name: NameKitsu, Base: func(c *Config) string { return c.KitsuBase }},
	{ID: SrcJikan, Label: "MyAnimeList (via Jikan)", Used: "Anime titles, covers and episode names. Only used if you add your own Jikan server (the public one closed).", Host: "api.jikan.moe",
		Name: NameJikan, Base: func(c *Config) string { return c.JikanBase }},
	{ID: SrcWikipedia, Label: "Wikipedia", Used: "A last-resort cover image from the article.", Host: "wikipedia.org",
		Name: NameWikipedia, Base: func(c *Config) string { return c.WikipediaBase }}, // "{lang}" stands for every edition
	{ID: SrcBulbapedia, Label: "Bulbapedia", Used: "Episode names for files named with a production code.", Host: "bulbapedia.bulbagarden.net",
		Name: NameBulbapedia, Base: func(c *Config) string { return c.BulbapediaBase }},
}

// SourceOf returns the service with this id.
func SourceOf(id string) (SourceInfo, bool) {
	for _, s := range Sources {
		if s.ID == id {
			return s, true
		}
	}
	return SourceInfo{}, false
}

// SourceUsable reports whether the service with this id can be asked with these settings (TMDB only with a key),
// whether or not it is switched off (that is SourceOn). An unknown id is not usable.
func SourceUsable(id string, c *Config) bool {
	s, ok := SourceOf(id)
	return ok && (s.Usable == nil || s.Usable(c))
}

// SourceOn reports whether a service may be contacted: it is not listed in DisabledSources.
func (c *Config) SourceOn(id string) bool {
	for _, d := range c.DisabledSources {
		if strings.EqualFold(strings.TrimSpace(d), id) {
			return false
		}
	}
	return true
}

// IsSourceID reports whether id names one of Sources.
func IsSourceID(id string) bool {
	_, ok := SourceOf(id)
	return ok
}
