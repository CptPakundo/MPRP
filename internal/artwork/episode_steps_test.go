package artwork

import (
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/CptPakundo/MPRP/internal/core"
)

// lookupJob.episode saves what it found under the episode's key and writes it to the log; when a source did not
// answer it records a soft miss instead. Each step is checked by its effect, against a fake MyAnimeList.
func TestEpisodeStepsSaveAndLog(t *testing.T) {
	for _, up := range []bool{true, false} {
		cfg := core.DefaultConfig()
		cfg.EpisodeSources = []string{"jikan"}
		var logged []string
		a := New(&cfg, Options{
			Client: &http.Client{Transport: &fakeAnimeCatalogs{jikanUp: up}},
			Log:    func(level slog.Level, msg string) { logged = append(logged, level.String()+" "+msg) },
		})
		j := a.newLookupJob(sagaEpisode(5))
		ep := j.episode(sagaHit())
		a.mu.Lock()
		e, saved := a.getEp(j.epKey)
		_, soft := a.soft[j.epKey]
		_, missed := a.misses[j.epKey]
		a.mu.Unlock()
		if up {
			if ep == nil || ep.Title != "MAL episode 5" {
				t.Fatalf("episode = %+v", ep)
			}
			if !saved || e.ep == nil || e.ep.Title != ep.Title {
				t.Errorf("found episode not saved: %v %+v", saved, e)
			}
			if !strings.Contains(strings.Join(logged, "\n"), `INFO Episode: "Sample Saga" S`) {
				t.Errorf("found episode not logged: %q", logged)
			}
			continue
		}
		if ep != nil || saved {
			t.Errorf("source down: ep %+v, saved %v", ep, saved)
		}
		if !soft && !missed {
			t.Error("source down: no miss recorded for the episode")
		}
	}
}
