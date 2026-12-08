package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

func TestStatsFileThatIsBrokenStartsOver(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "stats.json")
	os.WriteFile(file, []byte("{not json"), 0o644)
	if s := New(core.DefaultConfig(), Options{StatsFile: file}).Stats(); s.Videos != 0 || s.Since == "" || s.Players == nil {
		t.Errorf("%+v", s)
	}
}

// The file is written after the engine's lock is released, so two writes can arrive in the wrong order: the older
// counts must not replace the newer ones.
func TestStatsFileNeverGoesBackToOlderCounts(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "stats.json")
	e := New(core.DefaultConfig(), Options{StatsFile: file})
	snapshot := func(videos int) *statWrite {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.stats.Videos, e.statDirty = videos, true
		return e.statSnapshot(time.Now())
	}
	older, newer := snapshot(1), snapshot(2)
	e.writeStats(newer)
	e.writeStats(older)
	if s := New(core.DefaultConfig(), Options{StatsFile: file}).Stats(); s.Videos != 2 {
		t.Errorf("the file holds %d videos, want the newer 2", s.Videos)
	}
	e.mu.Lock()
	again := e.statSnapshot(time.Now())
	e.mu.Unlock()
	if again != nil {
		t.Error("counts that were written are due again")
	}
}

// A write that fails (here: the data folder is missing) is not waited for under the engine's lock, leaves the
// counts due, and the next write brings them to the file.
func TestStatsWriteThatFailsIsTriedAgain(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "gone")
	file := filepath.Join(dir, "stats.json")
	e := New(core.DefaultConfig(), Options{StatsFile: file})
	e.ResetStats() // fails: there is no such folder
	e.mu.Lock()
	e.stats.Videos = 3
	due := e.statDirty
	e.mu.Unlock()
	if !due {
		t.Fatal("after a failed write the counts are not due")
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	save := e.statSnapshot(time.Now())
	e.mu.Unlock()
	e.writeStats(save)
	if s := New(core.DefaultConfig(), Options{StatsFile: file}).Stats(); s.Videos != 3 {
		t.Errorf("the file holds %d videos, want 3", s.Videos)
	}
}

// A stop brings a state another goroutine took but has not written yet (statLast), and writing a state twice is
// harmless.
func TestStatsStopFlushesAStateStillOnItsWay(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "stats.json")
	e := New(core.DefaultConfig(), Options{StatsFile: file})
	e.mu.Lock()
	e.stats.Videos, e.statDirty = 4, true
	taken := e.statSnapshot(time.Now()) // taken, not yet written
	again := e.statSnapshot(time.Now()) // what stop() sees: nothing new...
	last := e.statLast                  // ...so it writes the newest state taken
	e.mu.Unlock()
	if again != nil || last != taken {
		t.Fatalf("again=%v last==taken:%v", again, last == taken)
	}
	e.writeStats(last)
	e.writeStats(taken) // the other goroutine arrives later: nothing to do
	if s := New(core.DefaultConfig(), Options{StatsFile: file}).Stats(); s.Videos != 4 {
		t.Errorf("the file holds %d videos, want 4", s.Videos)
	}
}
