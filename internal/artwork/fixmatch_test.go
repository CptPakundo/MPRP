package artwork

import (
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// A junk name (a bare number such as a Blu-ray's "00062") is never looked up, unless the user fixed it in Fix a match.
func TestFixAMatchWinsOverJunk(t *testing.T) {
	cfg := core.DefaultConfig()
	cfg.ArtworkSources, cfg.EpisodeSources, cfg.RichInfo = []string{}, []string{}, false // no catalog is asked
	media := core.ParseMedia("00062.m2ts", &cfg, nil)
	if !media.Junk {
		t.Fatalf("00062.m2ts should be a junk name: %+v", media)
	}
	if art := New(&cfg, Options{}).Lookup(media); art != nil {
		t.Fatalf("a junk name without a fix was looked up: %+v", art)
	}

	const poster = "https://images.example/sample-movie.jpg"
	cfg.MatchFixes = []core.MatchFix{{Match: "00062", Cover: poster}}
	art := New(&cfg, Options{}).Lookup(media)
	if art == nil || art.Poster != poster || art.Source != "override" {
		t.Fatalf("the pinned cover of a junk name was not used: %+v", art)
	}

	cfg.MatchFixes = []core.MatchFix{{Match: "00062", Search: "Sample Movie"}}
	a := New(&cfg, Options{})
	if a.FixFor(media) == nil || a.FixFor(core.ParseMedia("00063.m2ts", &cfg, nil)) != nil {
		t.Fatal("a fix should mark exactly its own title as fixed")
	}
}

// fakeCatalogs answers by path, counts requests per host and when they came.
type fakeCatalogs struct {
	mu     sync.Mutex
	routes []fakeRoute
	hosts  map[string][]time.Time
	paths  []string
}

type fakeRoute struct {
	re   *regexp.Regexp
	body string
}

func newFakeCatalogs(routes ...string) *fakeCatalogs {
	f := &fakeCatalogs{hosts: map[string][]time.Time{}}
	for i := 0; i+1 < len(routes); i += 2 {
		f.routes = append(f.routes, fakeRoute{regexp.MustCompile(routes[i]), routes[i+1]})
	}
	return f
}

func (f *fakeCatalogs) RoundTrip(req *http.Request) (*http.Response, error) {
	where := req.URL.Host + req.URL.RequestURI()
	if req.Body != nil {
		b, _ := io.ReadAll(req.Body)
		where += " " + string(b)
	}
	f.mu.Lock()
	f.hosts[req.URL.Host] = append(f.hosts[req.URL.Host], time.Now())
	f.paths = append(f.paths, where)
	f.mu.Unlock()
	body, status := "{}", 200
	for _, r := range f.routes {
		if r.re.MatchString(where) {
			body = r.body
			break
		}
	}
	if body == "404" {
		body, status = `{"status":404}`, 404
	}
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

func (f *fakeCatalogs) total() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.paths)
}

const (
	imdbEntryJSON  = `{"d":[{"id":"tt0000001","l":"The Sample Show","y":1998,"qid":"tvSeries","i":{"imageUrl":"https://img.example/ts.jpg"}}]}`
	tvmazeShowJSON = `{"id":42,"name":"Sample Show","premiered":"2019-01-01","url":"https://www.tvmaze.com/shows/42/sample-show","image":{"medium":"https://img.example/ss.jpg"},"externals":{}}`
	tvmazeSeasons  = `[{"number":1,"name":"","image":{"medium":"https://img.example/ss-s1.jpg"}}]`
)

func pinConfig() core.Config {
	cfg := core.DefaultConfig()
	cfg.RequestGapMs = map[string]int{}
	cfg.EpisodeTitles, cfg.RichInfo, cfg.LinkButton = false, false, false
	cfg.AnimeTitles = core.AnimeTitlesFile
	return cfg
}

// A pinned page is read by its id, from the catalog it belongs to, and a show gets its season's poster.
func TestPinnedEntry(t *testing.T) {
	fake := newFakeCatalogs(
		`^v3\.sg\.media-imdb\.com/suggestion/t/tt0000001\.json`, imdbEntryJSON,
		`^api\.tvmaze\.com/shows/42/seasons`, tvmazeSeasons,
		`^api\.tvmaze\.com/shows/42$`, tvmazeShowJSON,
		`^graphql\.anilist\.co.*Media\(id`, `{"data":{"Media":{"siteUrl":"https://anilist.co/anime/7","format":"MOVIE","title":{"romaji":"Sample Eiga","english":"Sample Movie"},"startDate":{"year":2020},"coverImage":{"large":"https://img.example/sm.jpg"}}}}`,
		`^kitsu\.io/api/edge/anime\?filter\[slug\]=sample-anime`, `{"data":[{"id":"9","attributes":{"subtype":"TV","canonicalTitle":"Sample Anime","slug":"sample-anime","startDate":"2018-04-01","posterImage":{"large":"https://img.example/sa.jpg"}}}]}`,
	)
	cases := []struct {
		entry, file, name, source string
		typ                       core.MediaKind
		poster                    string
	}{
		{"https://www.imdb.com/title/tt0000001/", "Sample Show S01E02.mkv", "The Sample Show", "IMDb", core.MediaSeries, "https://img.example/ts.jpg"},
		{"https://www.tvmaze.com/shows/42/sample-show", "Sample Show S01E02.mkv", "Sample Show", "TVmaze", core.MediaSeries, "https://img.example/ss-s1.jpg"},
		{"https://anilist.co/anime/7/sample-eiga", "Sample Eiga.mkv", "Sample Eiga", "AniList", core.MediaMovie, "https://img.example/sm.jpg"},
		{"https://kitsu.io/anime/sample-anime", "Sample Anime - 03.mkv", "Sample Anime", "Kitsu", core.MediaSeries, "https://img.example/sa.jpg"},
	}
	for _, c := range cases {
		cfg := pinConfig()
		media := core.ParseMedia(c.file, &cfg, nil)
		cfg.MatchFixes = []core.MatchFix{{Match: media.Title, Entry: c.entry}}
		before := fake.total()
		art := New(&cfg, Options{Client: &http.Client{Transport: fake}}).Lookup(media)
		if art == nil || art.Name != c.name || art.Source != c.source || art.Type != c.typ || art.Poster != c.poster {
			t.Errorf("%s: %+v", c.entry, art)
			continue
		}
		if fake.total()-before > 2 {
			t.Errorf("%s: %d requests, want one or two (no search)", c.entry, fake.total()-before)
		}
		if !isPinned(&cfg.MatchFixes[0], art) {
			t.Errorf("%s: not recognised as the pinned entry: %+v", c.entry, art)
		}
	}

	// a user's image over a pinned entry
	cfg := pinConfig()
	media := core.ParseMedia("Sample Show S01E02.mkv", &cfg, nil)
	cfg.MatchFixes = []core.MatchFix{{Match: "sample show", Entry: "https://www.imdb.com/title/tt0000001/", Cover: "https://img.example/mine.jpg"}}
	if art := New(&cfg, Options{Client: &http.Client{Transport: fake}}).Lookup(media); art == nil || art.Name != "The Sample Show" || art.Poster != "https://img.example/mine.jpg" {
		t.Errorf("cover over a pinned entry: %+v", art)
	}
}

// Offsets move the numbers read from the file (after the folder's count), and 0 and 0 change nothing.
func TestOffsets(t *testing.T) {
	cfg := core.DefaultConfig()
	m := core.ParseMedia("Sample Show S02E02.mkv", &cfg, nil)
	cfg.MatchFixes = []core.MatchFix{{Match: "Sample Show", EpisodeOffset: 12}}
	a := New(&cfg, Options{})
	got, shifted := a.Offset(m)
	if !shifted || got.Season != 2 || got.Episode != 14 || got.Label != "S02E14" || m.Episode != 2 {
		t.Errorf("offset: %+v (shifted %v); the original must stay %d", got, shifted, m.Episode)
	}

	withFolder := *m
	withFolder.BadgeEpisode = 5 // folderEpisodeNumbers counted this file as the fifth
	if got, _ := a.Offset(&withFolder); got.BadgeEpisode != 17 || got.Episode != 14 {
		t.Errorf("with the folder's count: %+v", got)
	}

	var warned []string
	cfg.MatchFixes = []core.MatchFix{{Match: "Sample Show", SeasonOffset: -5}}
	a = New(&cfg, Options{Log: func(_ slog.Level, msg string) { warned = append(warned, msg) }})
	if got, shifted := a.Offset(m); shifted || got != m || len(warned) != 1 {
		t.Errorf("below 1: %+v %v %q", got, shifted, warned)
	}

	cfg.MatchFixes = []core.MatchFix{{Match: "Sample Show", Search: "Sample Series"}}
	if got, shifted := New(&cfg, Options{}).Offset(m); shifted || got != m {
		t.Error("0 and 0 must be today's path")
	}
	film := core.ParseMedia("Sample Show (2020).mkv", &cfg, nil)
	cfg.MatchFixes = []core.MatchFix{{Match: "Sample Show", EpisodeOffset: 3}}
	if got, shifted := New(&cfg, Options{}).Offset(film); shifted || got != film {
		t.Error("a film has no episode to move")
	}
}
