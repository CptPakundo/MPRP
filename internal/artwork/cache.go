// The saved cache of answers (the cache file, its limits and clean-up) and the remembered misses of a lookup.

package artwork

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// keyVersion starts every key of the saved answers; a key of another version is an old format and is not loaded.
const keyVersion = "v3|"

// cacheDays is how long an answer stays in the saved cache after the title was last played. The cache speeds up
// lookups, but it must not become a history of everything that was ever watched.
const cacheDays = 90

// usedKey is the one reserved key of the cache file: it maps each answer's key to the day it was last used. It does
// not start with keyVersion, so an older version of the program skips it and loads the answers as before.
const usedKey = "@used"

// ---- disk cache -----------------------------------------------------------------------

func (a *Artwork) load() {
	if a.opts.CacheFile == "" {
		return
	}
	b, err := os.ReadFile(a.opts.CacheFile)
	if err != nil {
		return
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		return
	}
	// A file from an older version has no days: every answer in it counts as used today.
	today := a.today()
	days := map[string]int{}
	if v, ok := raw[usedKey]; ok {
		_ = json.Unmarshal(v, &days)
	}
	for k, v := range raw {
		if !strings.HasPrefix(k, keyVersion) && !strings.HasPrefix(k, "ep|"+keyVersion) {
			continue // another key version: not used any more, so it must not take one of the saved places
		}
		used, ok := days[k]
		if !ok {
			used = today
		}
		if today-used > cacheDays {
			a.dirty = true // forgotten: the file is rewritten without it at the next save
			continue
		}
		if strings.HasPrefix(k, "ep|") {
			e := &diskEntry{isEp: true, used: used}
			if string(v) != "null" {
				var ep core.ArtEpisode
				if json.Unmarshal(v, &ep) == nil {
					if ep.Source == core.NameCinemeta && ep.Absolute {
						continue // counted through Cinemeta's seasons, which can be off for anime: looked up again
					}
					e.ep = &ep
				}
			}
			a.disk[k] = e
		} else {
			var art core.Art
			if json.Unmarshal(v, &art) == nil {
				a.disk[k] = &diskEntry{art: &art, used: used}
			}
		}
	}
}

// put adds an answer to the cache (a.mu held).
func (a *Artwork) put(key string, e *diskEntry) {
	a.seq++
	e.seq = a.seq
	e.used = a.today()
	a.disk[key] = e
	a.dirty = true
}

// touch counts a hit as a use today (a.mu held). The first use on a new day must reach the file even when no lookup
// follows, so it is saved in the background; a title that keeps playing costs one small save a day.
func (a *Artwork) touch(e *diskEntry) {
	if day := a.today(); e.used != day {
		e.used = day
		a.dirty = true
		if a.opts.CacheFile != "" {
			go a.save()
		}
	}
}

func (a *Artwork) save() {
	// A finder that was replaced (presence restarted, or the cache cleared) must not write its older map over the file.
	if a.opts.CacheFile == "" || a.closed.Load() {
		return
	}
	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	a.mu.Lock()
	if !a.dirty {
		a.mu.Unlock() // nothing was added since the last save: a lookup that found nothing new writes no file
		return
	}
	a.dirty = false
	today := a.today()
	keys := make([]string, 0, len(a.disk))
	for k, e := range a.disk {
		if today-e.used > cacheDays {
			delete(a.disk, k) // not played for cacheDays: forgotten
			continue
		}
		keys = append(keys, k)
	}
	// when huge, the entries used longest ago go first; among those, the ones read from the file (in a fixed
	// order), then the oldest of this run. The title playing now was used today, so it is never the one dropped.
	sort.Slice(keys, func(i, j int) bool {
		if ui, uj := a.disk[keys[i]].used, a.disk[keys[j]].used; ui != uj {
			return ui < uj
		}
		if si, sj := a.disk[keys[i]].seq, a.disk[keys[j]].seq; si != sj {
			return si < sj
		}
		return keys[i] < keys[j]
	})
	if len(keys) > maxDiskEntries {
		for _, k := range keys[:len(keys)-maxDiskEntries] {
			delete(a.disk, k)
		}
	}
	out := make(map[string]any, len(a.disk)+1)
	usedDays := make(map[string]int, len(a.disk))
	out[usedKey] = usedDays
	for k, e := range a.disk {
		usedDays[k] = e.used
		switch {
		case e.isEp && e.ep == nil:
			out[k] = nil
		case e.isEp:
			out[k] = e.ep
		default:
			out[k] = e.art
		}
	}
	a.mu.Unlock()
	b, err := json.Marshal(out)
	if err == nil {
		writeFileAtomic(a.opts.CacheFile, b)
	}
}

// writeFileAtomic writes next to the file and renames over it, so a crash never leaves half a cache file. On Windows
// the rename can fail for a moment (a virus scanner or indexer has the file open), so it is tried a few times.
func writeFileAtomic(path string, b []byte) {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return
	}
	tmp := f.Name()
	_, werr := f.Write(b)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(tmp)
		return
	}
	for i := 0; i < renameTries; i++ {
		if err = os.Rename(tmp, path); err == nil {
			return
		}
		if runtime.GOOS != "windows" {
			break
		}
		time.Sleep(renameRetryWait)
	}
	_ = os.Remove(tmp)
}

// ClearCache forgets everything that was looked up: the saved answers (and the file they live in), the remembered
// misses, the episode lists kept in memory and the short-lived network cache. The next lookups ask the services again.
// It waits for a cache write in progress, and a write started later saves only what is in memory by then, so a
// lookup that was running cannot bring the cleared file back with the old answers.
func (a *Artwork) ClearCache() {
	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	a.mu.Lock()
	a.disk = map[string]*diskEntry{}
	a.dirty = false // a background save of a day change must not write the cleared cache back as an empty file
	a.misses = map[string]time.Time{}
	a.soft = map[string]bool{}
	a.closest = map[string][]string{}
	a.runtimes = map[string]int{}
	a.mu.Unlock()
	a.res.clearCaches()
	a.net.clearCache()
	if a.opts.CacheFile != "" {
		_ = os.Remove(a.opts.CacheFile)
	}
}

func (a *Artwork) getBase(key string) *core.Art {
	if e := a.disk[key]; e != nil && !e.isEp {
		a.touch(e)
		return e.art
	}
	return nil
}

func (a *Artwork) getEp(key string) (*diskEntry, bool) {
	e, ok := a.disk[key]
	if !ok || !e.isEp {
		return nil, false
	}
	a.touch(e)
	return e, true
}

func (a *Artwork) missed(key string) bool {
	return a.misses[key].After(time.Now())
}

// softMiss remembers for two minutes that key found nothing because a service was down or slow. A slow answer
// that arrives later (Net.onLate) clears these, so the next tick asks again at once. a.mu must be held.
func (a *Artwork) softMiss(key string) {
	a.misses[key] = time.Now().Add(softMissTTL)
	a.soft[key] = true
}

// lateAnswer runs when a slow catalog answer was cached in the background: titles that missed for want of it are
// asked again on the next tick.
func (a *Artwork) lateAnswer() {
	a.mu.Lock()
	for k := range a.soft {
		delete(a.misses, k)
	}
	clear(a.soft)
	a.mu.Unlock()
}
