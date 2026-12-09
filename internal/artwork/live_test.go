package artwork

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// The weekly canary (.github/workflows/canary.yml) asks every keyless catalog about one long-known title, through the
// same search and episode code the program uses, and fails when a service stops answering or changes the shape of
// its answer: no match, a wrong year, no link, no cover, no episode names. It contacts the real services, so it is
// opt-in (MPRP_LIVE_CATALOGS=1). TMDB needs a key and the public Jikan closed, so neither is asked.
//
// A catalog check needs real titles: these are chosen because they are old, listed by every catalog, and unlikely to
// be renamed.
type liveTitle struct {
	file, title string
	year        int
}

var (
	liveMovie  = liveTitle{"Night of the Living Dead (1968).mkv", "Night of the Living Dead", 1968}
	liveSeries = liveTitle{"The Twilight Zone (1959) - S01E01.mkv", "The Twilight Zone", 1959}
	liveAnime  = liveTitle{"Cowboy Bebop - 01.mkv", "Cowboy Bebop", 1998}
)

func TestLiveCatalogs(t *testing.T) {
	if os.Getenv("MPRP_LIVE_CATALOGS") != "1" {
		t.Skip("set MPRP_LIVE_CATALOGS=1 to ask the real catalog services")
	}
	cfg := core.DefaultConfig()
	// ask retries a service that is down or slow twice, half a minute apart, each time with a fresh finder (a failing
	// host is paused by the first one), so one bad minute does not open an issue. Any other error, or an answer, ends it.
	// A slow answer still coming in the background (TVmaze's search) keeps the finder, whose cache gets it, as the
	// program's next lookup would.
	ask := func(t *testing.T, f func(a *Artwork) error) {
		t.Helper()
		var a *Artwork
		for try := 1; ; try++ {
			if a == nil {
				a = New(&cfg, Options{Log: func(level slog.Level, msg string) { t.Logf("%s: %s", level, msg) }})
			}
			err := f(a)
			if !pending(err) {
				a = nil
			}
			if !unavailable(err) || try == 3 {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			t.Logf("try %d: %v; again in 30 s", try, err)
			time.Sleep(30 * time.Second)
		}
	}

	// search asks one catalog the way a lookup does and returns the candidate the program would pick.
	search := func(t *testing.T, id string, typ core.MediaKind, lt liveTitle) *Cand {
		t.Helper()
		p := catalogOf(id)
		var cands []*Cand
		ask(t, func(a *Artwork) (err error) {
			if cands, err = p.Search(a, typ, lt.title, core.ParseMedia(lt.file, &cfg, nil)); err != nil {
				err = fmt.Errorf("%s search: %w", p.Label, err)
			}
			return err
		})
		if len(cands) == 0 {
			t.Fatalf("%s search for %q: no results", p.Label, lt.title)
		}
		c := pickMatch(cands, lt.title, lt.year, false, PickOpts{Earliest: p.Earliest, ExactOnly: p.ExactOnly, TrustAlias: p.TrustAlias, Ranked: p.Ranked})
		if c == nil {
			var seen []string
			for _, x := range cands {
				seen = append(seen, x.Titles...)
			}
			t.Fatalf("%s search for %q (%d): nothing matched among %q", p.Label, lt.title, lt.year, seen)
		}
		if c.Year != 0 && c.Year != lt.year {
			t.Errorf("%s: %q matched with year %d, want %d", p.Label, lt.title, c.Year, lt.year)
		}
		if c.URL == "" {
			t.Errorf("%s: %q has no link", p.Label, lt.title)
		}
		if c.Poster == "" {
			t.Errorf("%s: %q has no cover", p.Label, lt.title)
		}
		t.Logf("%s: %q (%d) %s, cover %s", p.Label, c.Titles[0], c.Year, c.URL, c.Poster)
		return c
	}
	// firstEpisode asks one episode source for the first episode and wants a usable name for it.
	firstEpisode := func(t *testing.T, id string, lt liveTitle, ids core.ArtIDs, ctx epCtx) {
		t.Helper()
		media := core.ParseMedia(lt.file, &cfg, nil)
		ctx.query, ctx.seasonNo = lt.title, media.Season
		var list []EpItem
		label := ""
		ask(t, func(a *Artwork) (err error) {
			p := catalogOf(id)
			label = p.Label
			if list, err = p.Episodes(a.res, media, ids, ctx); err != nil {
				err = fmt.Errorf("%s episodes: %w", p.Label, err)
			}
			return err
		})
		for _, e := range list {
			if e.Season == 1 && e.Number == 1 {
				if !usable(e.Name) {
					t.Fatalf("%s: episode 1 of %q has no usable name (%q)", label, lt.title, e.Name)
				}
				t.Logf("%s: %d episodes listed, episode 1 is %q", label, len(list), e.Name)
				return
			}
		}
		t.Fatalf("%s: episode 1 of %q is not in its list of %d", label, lt.title, len(list))
	}

	t.Run("cinemeta", func(t *testing.T) {
		c := search(t, "cinemeta", core.MediaMovie, liveMovie)
		var info *core.ArtInfo
		ask(t, func(a *Artwork) (err error) {
			if info, err = a.fetchInfo(core.MediaMovie, imdbIDFrom(c.URL)); err != nil {
				err = fmt.Errorf("Cinemeta details: %w", err)
			}
			return err
		})
		if !hasInfoData(info) {
			t.Errorf("Cinemeta details for %q: no genres or rating", liveMovie.title)
		} else {
			t.Logf("Cinemeta details: %s", infoSummary(info))
		}
		sc := search(t, "cinemeta", core.MediaSeries, liveSeries)
		firstEpisode(t, "cinemeta", liveSeries, core.ArtIDs{Imdb: imdbIDFrom(sc.URL)}, epCtx{})
		// specials are season 0 there (S00E01), the only keyless source of their names
		special := liveTitle{"The Twilight Zone (1959) - S00E01.mkv", liveSeries.title, liveSeries.year}
		media := core.ParseMedia(special.file, &cfg, nil)
		var list []EpItem
		ask(t, func(a *Artwork) (err error) {
			if list, err = catalogOf("cinemeta").Episodes(a.res, media, core.ArtIDs{Imdb: imdbIDFrom(sc.URL)}, epCtx{query: special.title, seasonNo: media.Season}); err != nil {
				err = fmt.Errorf("Cinemeta specials: %w", err)
			}
			return err
		})
		found := false
		for _, e := range list {
			if e.Season == 0 && e.Number == 1 && usable(e.Name) {
				found = true
				t.Logf("Cinemeta: special S00E01 of %q is %q", special.title, e.Name)
			}
		}
		if !found {
			t.Errorf("Cinemeta: no usable special S00E01 for %q", special.title)
		}
		// a special named in words goes through the whole lookup: the name as a title first, then the show's season 0
		named := "The Twilight Zone (1959) - Special 01.mkv"
		scfg := cfg
		scfg.ArtworkSources, scfg.EpisodeSources, scfg.RichInfo, scfg.ArtworkWaitMs = []string{"cinemeta"}, []string{"cinemeta"}, false, 30000
		var art *core.Art
		ask(t, func(*Artwork) error {
			a := New(&scfg, Options{Log: func(level slog.Level, msg string) { t.Logf("%s: %s", level, msg) }})
			if art = a.Lookup(core.ParseMedia(named, &scfg, nil)); art == nil && a.unavail.Load() > 0 {
				return &FetchError{Name: "TimeoutError", Msg: "Cinemeta did not answer"}
			}
			return nil
		})
		if art == nil || !art.Special || art.Episode == nil || !usable(art.Episode.Title) {
			t.Errorf("Cinemeta: %q not found as the show's special: %+v", named, art)
		} else {
			t.Logf("Cinemeta: %q is %q, %q", named, art.Name, art.Episode.Title)
		}
	})
	t.Run("imdb", func(t *testing.T) {
		search(t, "imdb", core.MediaMovie, liveMovie)
		search(t, "imdb", core.MediaSeries, liveSeries)
	})
	t.Run("tvmaze", func(t *testing.T) {
		c := search(t, "tvmaze", core.MediaSeries, liveSeries)
		firstEpisode(t, "tvmaze", liveSeries, core.ArtIDs{Tvmaze: c.Ref}, epCtx{})
	})
	t.Run("anilist", func(t *testing.T) {
		search(t, "anilist", core.MediaSeries, liveAnime)
	})
	t.Run("kitsu", func(t *testing.T) {
		c := search(t, "kitsu", core.MediaSeries, liveAnime)
		firstEpisode(t, "kitsu", liveAnime, core.ArtIDs{Kitsu: c.Ref}, epCtx{anime: true})
	})
	t.Run("wikipedia", func(t *testing.T) {
		search(t, "wikipedia", core.MediaSeries, liveSeries) // its article's lead image is free to use (the film's is not)
	})
	t.Run("bulbapedia", func(t *testing.T) {
		for prefix, page := range bulbapediaPages {
			var pg *bulbaPage
			refused := false
			ask(t, func(a *Artwork) (err error) {
				var fe *FetchError
				if pg, err = a.res.bulbaList(page); errors.As(err, &fe) && fe.Status == 403 {
					refused, err = true, nil
				} else if err != nil {
					err = fmt.Errorf("Bulbapedia %s: %w", page, err)
				}
				return err
			})
			if refused {
				// Its firewall turns away data-centre addresses such as GitHub's runners; home connections get the page.
				t.Skipf("Bulbapedia refuses this machine (HTTP 403), as it does every data-centre address: not checked")
			}
			if name := pg.titles[prefix+"001"]; !usable(name) {
				t.Errorf("Bulbapedia %s: no name for %s001 among %d codes", page, prefix, len(pg.titles))
			} else {
				t.Logf("Bulbapedia %s: %d codes, %s001 is %q", page, len(pg.titles), prefix, name)
			}
		}
	})
}
