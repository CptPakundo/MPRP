package artwork

import (
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/CptPakundo/MPRP/internal/core"
)

// onlyHost checks that the recorder saw requests to host and to nothing else, or (host "") no request at all.
func onlyHost(t *testing.T, rec *hostRecorder, host string) {
	t.Helper()
	rec.mu.Lock()
	seen := map[string]int{}
	for k, v := range rec.hosts {
		seen[k] = v
	}
	rec.mu.Unlock()
	if host == "" {
		if len(seen) != 0 {
			t.Errorf("asked %v, want nothing", seen)
		}
		return
	}
	if rec.contacted(host) == 0 {
		t.Errorf("%s was never asked (asked: %v)", host, seen)
	}
	if rec.total() != rec.contacted(host) {
		t.Errorf("asked %v, want only %s", seen, host)
	}
}

// sourceHost is the host core.Sources gives for a catalog id.
func sourceHost(t *testing.T, id string) string {
	t.Helper()
	for _, s := range core.Sources {
		if s.ID == id {
			return s.Host
		}
	}
	t.Fatalf("%s is not in core.Sources", id)
	return ""
}

// What each catalog can do: with one catalog id alone in a list, its host is asked exactly when the catalog has that
// capability, and nothing else is asked.
func TestCatalogCapabilities(t *testing.T) {
	t.Run("covers", func(t *testing.T) {
		// Which catalogs answer cover searches (artworkSources). The fake answers every request with an empty object, so
		// no search finds a match and nothing is enriched (richInfo, altNames): only the searches themselves are asked.
		asks := map[string]bool{
			"tmdb": true, "imdb": true, "cinemeta": true, "tvmaze": true, "anilist": true, "kitsu": true,
			"jikan": true, "wikipedia": true,
			"bulbapedia": false, // episode titles only: never a cover source
		}
		for _, s := range core.Sources {
			want, ok := asks[s.ID]
			if !ok {
				t.Errorf("%s: no row in this test; add what it can do", s.ID)
				continue
			}
			t.Run(s.ID, func(t *testing.T) {
				cfg := core.DefaultConfig()
				cfg.ArtworkSources, cfg.EpisodeSources = []string{s.ID}, []string{}
				cfg.EpisodeTitles, cfg.RichInfo, cfg.AnimeTitles = false, false, core.AnimeTitlesFile
				if s.ID == "tmdb" {
					cfg.TmdbAPIKey = "test-key"
				}
				host := ""
				if want {
					host = s.Host
				}
				onlyHost(t, lookupAll(t, cfg), host)
			})
		}
		// TMDB is a cover source only with the user's own key.
		t.Run("tmdb without a key", func(t *testing.T) {
			cfg := core.DefaultConfig()
			cfg.ArtworkSources, cfg.EpisodeSources = []string{"tmdb"}, []string{}
			cfg.EpisodeTitles, cfg.RichInfo, cfg.AnimeTitles = false, false, core.AnimeTitlesFile
			cfg.TmdbAPIKey = ""
			onlyHost(t, lookupAll(t, cfg), "")
		})
	})

	t.Run("episodes", func(t *testing.T) {
		// Which catalogs answer episode titles (episodeSources), asked through Resolver.Find with a prepared cover match,
		// one catalog at a time. A catalog with the capability is asked only for the episodes it can number:
		const (
			show    = "Sample Show S01E02.mkv"                // an ordinary episode, season 1
			anime   = "[Group] Sample Anime - 05 [1080p].mkv" // an anime-style file
			pokemon = "Pokemon - BW001.mkv"                   // a production code (real title: Bulbapedia's lists are exempt from generic names)
		)
		cases := []struct {
			name, id, file string
			key            bool   // a TMDB key
			kitsuID        string // the match's Kitsu id
			asked          bool
		}{
			{"bulbapedia", "bulbapedia", pokemon, false, "", true},
			{"bulbapedia without a code", "bulbapedia", show, false, "", false}, // asked by production code only
			{"tmdb", "tmdb", show, true, "", true},
			{"tmdb without a key", "tmdb", show, false, "", false},
			{"tvmaze", "tvmaze", show, false, "", true},
			{"cinemeta", "cinemeta", show, false, "", true},
			{"kitsu", "kitsu", anime, false, "9", true},
			{"kitsu without a Kitsu id", "kitsu", anime, false, "", false},
			{"jikan", "jikan", anime, false, "", true},
			{"jikan not anime", "jikan", show, false, "", false}, // MyAnimeList is asked for anime only
			// no episode list at all
			{"imdb", "imdb", show, true, "", false},
			{"imdb anime", "imdb", anime, true, "9", false},
			{"anilist", "anilist", show, true, "", false},
			{"anilist anime", "anilist", anime, true, "9", false},
			{"wikipedia", "wikipedia", show, true, "", false},
			{"wikipedia anime", "wikipedia", anime, true, "9", false},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				cfg := core.DefaultConfig()
				cfg.RequestGapMs = map[string]int{}
				cfg.EpisodeTitles, cfg.EpisodeSources = true, []string{c.id}
				cfg.TmdbAPIKey = ""
				if c.key {
					cfg.TmdbAPIKey = "test-key"
				}
				rec := &hostRecorder{}
				a := New(&cfg, Options{Client: &http.Client{Transport: rec}})
				media := core.ParseMedia(c.file, &cfg, nil)
				if !media.IsEpisode || media.Episode == core.NA {
					t.Fatalf("%s does not read as an episode: %+v", c.file, media)
				}
				if c.file == pokemon && (media.Code == "" || media.CodePrefix != "BW") {
					t.Fatalf("%s does not read as a production code: %+v", c.file, media)
				}
				if c.file == anime && !media.Anime {
					t.Fatalf("%s does not read as anime: %+v", c.file, media)
				}
				// a whole show matched on a catalog that is not an anime one, so only the file says "anime"
				hit := &core.Art{Name: media.Title, Type: core.MediaSeries, Source: "IMDb", Year: core.NA, SeasonNo: core.NA,
					IDs: &core.ArtIDs{Kitsu: c.kitsuID}}
				a.res.Find(media, hit, "", func(string, string) {})
				host := ""
				if c.asked {
					host = sourceHost(t, c.id)
				}
				onlyHost(t, rec, host)
			})
		}
	})
}

// pageFake answers a pinned page's requests by route (a status and a body; unmatched: an empty object) and records
// what was asked, in order.
type pageFake struct {
	mu     sync.Mutex
	routes map[string]pageAnswer
	asked  []string
}

type pageAnswer struct {
	status int
	body   string
}

// pageRoutes names the requests an IMDb page tt0000010 can make.
var pageRoutes = []struct {
	name string
	re   *regexp.Regexp
}{
	{"imdb", regexp.MustCompile(`^v3\.sg\.media-imdb\.com/suggestion/t/tt0000010\.json$`)},
	{"cinemeta/series", regexp.MustCompile(`^v3-cinemeta\.strem\.io/meta/series/tt0000010\.json$`)},
	{"cinemeta/movie", regexp.MustCompile(`^v3-cinemeta\.strem\.io/meta/movie/tt0000010\.json$`)},
	{"tvmaze", regexp.MustCompile(`^api\.tvmaze\.com/lookup/shows\?imdb=tt0000010$`)},
}

func (f *pageFake) RoundTrip(req *http.Request) (*http.Response, error) {
	where := req.URL.Host + req.URL.RequestURI()
	name := where // anything else is recorded as it is, and fails the test
	for _, r := range pageRoutes {
		if r.re.MatchString(where) {
			name = r.name
		}
	}
	f.mu.Lock()
	// a 5xx is retried once: record the request once
	if n := len(f.asked); n == 0 || f.asked[n-1] != name {
		f.asked = append(f.asked, name)
	}
	ans, ok := f.routes[name]
	f.mu.Unlock()
	if !ok {
		ans = pageAnswer{200, "{}"}
	}
	return &http.Response{StatusCode: ans.status, Status: http.StatusText(ans.status), Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(ans.body)), Request: req}, nil
}

// A pinned IMDb page is read from IMDb, else Cinemeta (as a series, then as a movie), else TVmaze. When none has it,
// the first error is kept, unless a later one says the service is unavailable (a 5xx, 429 or timeout): then the latest
// such error is. TestPinnedEntry covers the other catalogs' pages.
func TestPinnedPageFallback(t *testing.T) {
	var (
		imdbHas     = pageAnswer{200, `{"d":[{"id":"tt0000010","l":"Sample Show","y":2019,"qid":"tvSeries"}]}`}
		imdbNone    = pageAnswer{200, `{"d":[]}`}
		seriesHas   = pageAnswer{200, `{"meta":{"name":"Sample Show","releaseInfo":"2019-"}}`}
		movieHas    = pageAnswer{200, `{"meta":{"name":"Sample Film","releaseInfo":"2020"}}`}
		tvmazeHas   = pageAnswer{200, `{"id":42,"name":"Sample Show","premiered":"2019-01-01"}`}
		status      = func(n int) pageAnswer { return pageAnswer{n, `{}`} }
		allFour     = []string{"imdb", "cinemeta/series", "cinemeta/movie", "tvmaze"}
		cinemetaOff = []string{"cinemeta"}
	)
	cases := []struct {
		name    string
		answers map[string]pageAnswer
		off     []string
		catalog string // the provider that answered ("": none)
		typ     core.MediaKind
		title   string
		asked   []string
		err     string // the error returned ("": none)
	}{
		// the order: the first catalog that has the page answers, and the later ones are not asked
		{"imdb", map[string]pageAnswer{"imdb": imdbHas}, nil, "IMDb", "series", "Sample Show", []string{"imdb"}, ""},
		{"cinemeta series", map[string]pageAnswer{"imdb": imdbNone, "cinemeta/series": seriesHas},
			nil, "Cinemeta", "series", "Sample Show", []string{"imdb", "cinemeta/series"}, ""},
		{"cinemeta movie", map[string]pageAnswer{"imdb": imdbNone, "cinemeta/movie": movieHas},
			nil, "Cinemeta", core.MediaMovie, "Sample Film", []string{"imdb", "cinemeta/series", "cinemeta/movie"}, ""},
		{"tvmaze", map[string]pageAnswer{"imdb": imdbNone, "tvmaze": tvmazeHas}, nil, "TVmaze", core.MediaSeries, "Sample Show", allFour, ""},
		{"nowhere", map[string]pageAnswer{"imdb": imdbNone}, nil, "", "", "", allFour, ""},
		// a catalog that is off is skipped, not asked
		{"imdb off", map[string]pageAnswer{"cinemeta/series": seriesHas}, []string{"imdb"},
			"Cinemeta", "series", "Sample Show", []string{"cinemeta/series"}, ""},
		{"cinemeta off", map[string]pageAnswer{"imdb": imdbNone, "tvmaze": tvmazeHas}, cinemetaOff,
			"TVmaze", "series", "Sample Show", []string{"imdb", "tvmaze"}, ""},
		// an error does not stop the fallback, and a later answer drops it
		{"tvmaze after errors", map[string]pageAnswer{"imdb": status(503), "cinemeta/series": status(404), "cinemeta/movie": status(404), "tvmaze": tvmazeHas},
			nil, "TVmaze", core.MediaSeries, "Sample Show", allFour, ""},
		// error precedence when no catalog has the page
		{"first error kept", map[string]pageAnswer{"imdb": status(404), "cinemeta/series": status(410), "cinemeta/movie": status(403), "tvmaze": status(410)},
			nil, "", "", "", allFour, "HTTP 404"},
		{"later unavailable wins", map[string]pageAnswer{"imdb": status(404), "cinemeta/series": status(503), "tvmaze": status(410)},
			nil, "", "", "", allFour, "HTTP 503"},
		{"unavailable kept over later errors", map[string]pageAnswer{"imdb": status(503), "cinemeta/series": status(404), "cinemeta/movie": status(410), "tvmaze": status(404)},
			nil, "", "", "", allFour, "HTTP 503"},
		{"latest unavailable wins", map[string]pageAnswer{"imdb": status(503), "cinemeta/series": status(404), "tvmaze": status(500)},
			nil, "", "", "", allFour, "HTTP 500"},
		// the same between Cinemeta's two requests (as a series, then as a movie)
		{"cinemeta series unavailable", map[string]pageAnswer{"imdb": status(404), "cinemeta/series": status(503), "cinemeta/movie": status(404), "tvmaze": status(410)},
			nil, "", "", "", allFour, "HTTP 503"},
		{"cinemeta movie unavailable", map[string]pageAnswer{"imdb": status(404), "cinemeta/series": status(404), "cinemeta/movie": status(503), "tvmaze": status(410)},
			nil, "", "", "", allFour, "HTTP 503"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := pinConfig()
			cfg.DisabledSources = c.off
			fake := &pageFake{routes: c.answers}
			a := New(&cfg, Options{Client: &http.Client{Transport: fake}})
			p, typ, cand, err := a.entryCand(core.Entry{Catalog: "imdb", ID: "tt0000010"})
			label, title := "", ""
			if p != nil {
				label = p.Label
			}
			if cand != nil && len(cand.Titles) > 0 {
				title = cand.Titles[0]
			}
			if label != c.catalog || typ != c.typ || title != c.title || (cand == nil) != (c.catalog == "") {
				t.Errorf("read by %q as %q %q, want %q as %q %q", label, typ, title, c.catalog, c.typ, c.title)
			}
			got := ""
			if err != nil {
				got = err.Error()
			}
			if got != c.err {
				t.Errorf("error %q, want %q", got, c.err)
			}
			fake.mu.Lock()
			asked := slices.Clone(fake.asked)
			fake.mu.Unlock()
			if !slices.Equal(asked, c.asked) {
				t.Errorf("asked %v, want %v", asked, c.asked)
			}
		})
	}
}

// A pinned TMDB page is read from TMDB by its kind and id, only with a key; a show gets its season's poster and keeps
// its TMDB id for the episode side (a movie's id is of another list, so it is not kept).
func TestPinnedTMDBEntry(t *testing.T) {
	fake := newFakeCatalogs(
		`^api\.themoviedb\.org/3/movie/11\?`, `{"id":11,"title":"Sample Movie","release_date":"2020-05-01","poster_path":"/sm.jpg"}`,
		`^api\.themoviedb\.org/3/tv/12/season/1\?`, `{"name":"Season 1","poster_path":"/ss-s1.jpg"}`,
		`^api\.themoviedb\.org/3/tv/12\?`, `{"id":12,"name":"Sample Show","first_air_date":"2019-01-01","poster_path":"/ss.jpg"}`,
	)
	cases := []struct {
		entry, file, name string
		typ               core.MediaKind
		poster, tmdbID    string
	}{
		{"https://www.themoviedb.org/movie/11", "Sample Movie (2020).mkv", "Sample Movie", core.MediaMovie, "https://image.tmdb.org/t/p/w500/sm.jpg", ""},
		{"https://www.themoviedb.org/tv/12", "Sample Show S01E02.mkv", "Sample Show", core.MediaSeries, "https://image.tmdb.org/t/p/w500/ss-s1.jpg", "12"},
	}
	for _, c := range cases {
		cfg := pinConfig()
		cfg.TmdbAPIKey = "sample-key"
		media := core.ParseMedia(c.file, &cfg, nil)
		cfg.MatchFixes = []core.MatchFix{{Match: media.Title, Entry: c.entry}}
		art := New(&cfg, Options{Client: &http.Client{Transport: fake}}).Lookup(media)
		if art == nil || art.Name != c.name || art.Source != "TMDB" || art.Type != c.typ || art.Poster != c.poster ||
			art.IDs == nil || art.IDs.Tmdb != c.tmdbID {
			t.Errorf("%s: %+v", c.entry, art)
		}
	}
	// without a key TMDB is never asked: the read title is searched instead
	cfg := pinConfig()
	media := core.ParseMedia("Sample Movie (2020).mkv", &cfg, nil)
	cfg.MatchFixes = []core.MatchFix{{Match: media.Title, Entry: "https://www.themoviedb.org/movie/11"}}
	before := fake.count("api.themoviedb.org")
	if art := New(&cfg, Options{Client: &http.Client{Transport: fake}}).Lookup(media); (art != nil && art.Source == "TMDB") || fake.count("api.themoviedb.org") != before {
		t.Errorf("without a key: %+v", art)
	}
}

// A show matched on a catalog that lists only anime is anime even without its other names (a match cached without
// them, say), so Cinemeta's count through its seasons is not used for it; a match from IMDb keeps that count.
func TestAnimeCatalogMatchIsAnime(t *testing.T) {
	r, fake := animeResolver(t, []string{"cinemeta"}, true)
	for _, source := range []string{"AniList", "Kitsu", "MyAnimeList", "IMDb"} {
		m := sagaEpisode(120)
		m.Anime = false
		hit := sagaHit()
		hit.Source, hit.Alt = source, nil
		ep := r.Find(m, hit, "Sample Saga", func(string, string) {})
		if anime := source != "IMDb"; (ep == nil) != anime {
			t.Errorf("%s: anime %v, got %+v (requests %v)", source, anime, ep, fake.urls)
		}
	}
}

// Kitsu and MyAnimeList number one entry's episodes, not a franchise's seasons: for a season split off as an entry
// of its own and named by a production code, each is asked once, by its own entry and the file's episode number.
func TestEntryNumberedCatalogsAskedByTheirEntry(t *testing.T) {
	r, fake := animeResolver(t, []string{"kitsu", "jikan"}, true)
	m := sagaEpisode(5)
	m.Season, m.Code = 2, "SG205"
	hit := sagaHit()
	hit.Name, hit.Source, hit.Split, hit.IDs = "Sample Saga Second Stage", "Kitsu", true, &core.ArtIDs{Kitsu: "77"}
	_ = r.Find(m, hit, "Sample Saga", func(string, string) {})
	fake.mu.Lock()
	urls := slices.Clone(fake.urls)
	fake.mu.Unlock()
	if len(urls) != 2 || fake.asked("kitsu.io/api/edge/anime/77/episodes?filter[number]=5&") != 1 ||
		fake.asked("api.jikan.moe/v4/anime?q=Sample%20Saga%20Second%20Stage") != 1 {
		t.Errorf("requests %v", urls)
	}
}

// The catalog table and core.Sources describe the same catalogs: the same ids in the same order, and each catalog's
// match name is its source's Name.
func TestCatalogsMatchSources(t *testing.T) {
	if len(catalogs) != len(core.Sources) {
		t.Fatalf("%d catalogs, %d sources", len(catalogs), len(core.Sources))
	}
	for i, c := range catalogs {
		s := core.Sources[i]
		if c.ID != s.ID || c.Label != s.Name {
			t.Errorf("catalog %d is %s (%s), source %d is %s (%s)", i, c.ID, c.Label, i, s.ID, s.Name)
		}
		if catalogOf(s.ID) != c {
			t.Errorf("catalogOf(%q) is not the table's entry", s.ID)
		}
	}
}
