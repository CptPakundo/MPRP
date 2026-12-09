package artwork

import (
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// Options configures an Artwork finder.
type Options struct {
	CacheFile  string                             // JSON file the answers are kept in (optional)
	Log        func(level slog.Level, msg string) // INFO / WARN lines for the log file
	OnResolved func(art *core.Art)                // a lookup the caller stopped waiting for has arrived
	Client     *http.Client                       // HTTP client (tests plug a transport in)
}

type diskEntry struct {
	art  *core.Art
	ep   *core.ArtEpisode
	isEp bool
	seq  int64 // when it was added in this run (0 = read from the file): the oldest go first when the file is trimmed
	used int   // the day (since the Unix epoch) it was last put or hit: see cacheDays
}

type lookupFlight struct {
	done chan struct{}
	res  *core.Art
}

// Artwork finds a poster (and catalog data / episode titles) for the title being watched.
// It never fails: any problem gives nil.
type Artwork struct {
	cfg  *core.Config
	opts Options
	net  *Net
	res  *Resolver

	closed  atomic.Bool  // Close was called: this finder was replaced (see Close)
	unavail atomic.Int64 // provider searches that failed because a service was down, slow or paused (see search)
	seq     int64        // the last diskEntry.seq handed out (a.mu)
	saveMu  sync.Mutex   // one cache write at a time (and none while the cache is being cleared)
	today   func() int   // the current day since the Unix epoch (tests replace it)

	mu        sync.Mutex
	disk      map[string]*diskEntry
	dirty     bool // put added an answer that save has not written yet
	misses    map[string]time.Time
	soft      map[string]bool     // misses set by softMiss
	closest   map[string][]string // the closest results of a title nothing matched (Explain)
	inflight  map[string]*lookupFlight
	late      map[string]bool
	warned    map[string]bool
	runtimes  map[string]int
	fixes     fixIndex
	suggested map[string]suggestEntry // Suggest's and Covers' answers of the last minutes (see fixes.go)
}

// New creates a finder for the given settings.
func New(cfg *core.Config, opts Options) *Artwork {
	if opts.Log == nil {
		opts.Log = func(slog.Level, string) {}
	}
	if opts.OnResolved == nil {
		opts.OnResolved = func(*core.Art) {}
	}
	a := &Artwork{cfg: cfg, opts: opts, net: newNet(opts.Client, cfg.RequestGapMs), today: unixDay,
		disk: map[string]*diskEntry{}, misses: map[string]time.Time{}, soft: map[string]bool{}, closest: map[string][]string{}, inflight: map[string]*lookupFlight{}, late: map[string]bool{},
		warned: map[string]bool{}, runtimes: map[string]int{}, fixes: newFixIndex(cfg.Fixes()), suggested: map[string]suggestEntry{}}
	a.net.blocked = blockedHostFilter(cfg)
	a.net.onLate = a.lateAnswer
	a.res = newResolver(a)
	a.load()
	return a
}

// Limits of the saved cache and of the lookups.
const (
	// maxDiskEntries is how many answers the cache file keeps (the least recently used go first).
	maxDiskEntries = 2000
	// renameTries and renameRetryWait: on Windows a rename can fail while another program holds the file, so the
	// cache file's replacement is tried again a few times.
	renameTries     = 5
	renameRetryWait = 20 * time.Millisecond
	// maxPosterLen is the longest cover address (in UTF-16 units) the program accepts and shows.
	maxPosterLen = 256
	// maxGenres is how many genres of a title are kept.
	maxGenres = 3
	// maxSeenNames is how many names of one catalog the explanation lists.
	maxSeenNames = 3
	// maxClosestNames is how many of the closest names are kept for the explanation; maxClosestTitles is how many
	// titles the explanation remembers before it starts over.
	maxClosestNames  = 6
	maxClosestTitles = 50
	// minRuntimeLookupMin is the shortest file (in minutes) whose runtime is compared with the candidates'.
	minRuntimeLookupMin = 5
	// maxRuntimeGroup is how many candidates are asked for their runtime at once; minRuntimeGroup is the fewest
	// for which it is worth asking.
	maxRuntimeGroup = 4
	minRuntimeGroup = 2
	// minAlternateWords is the fewest words of a title that another catalog's alternate name must all contain.
	minAlternateWords = 3
	// durationBucketMin is the width (in minutes) of the runtime groups a cached answer is keyed by.
	durationBucketMin = 10
	// cinemetaRuntimeTimeoutMs and cinemetaInfoTimeoutMs are the timeouts of Cinemeta's runtime and info requests.
	cinemetaRuntimeTimeoutMs = 3500
	cinemetaInfoTimeoutMs    = 7000
	// softMissTTL is how long a miss caused by a service that was down or slow is remembered; missTTL is how long
	// a real "not found" is; retryMissTTL is how long a title with no genres or rating waits before it is asked
	// again.
	softMissTTL  = 2 * time.Minute
	missTTL      = 30 * time.Minute
	retryMissTTL = 5 * time.Minute
)

func unixDay() int { return int(time.Now().Unix() / int64(24*time.Hour/time.Second)) }

// Close marks this finder as replaced (the settings changed and a new one took over). Lookups still running send
// nothing more (the title may be hidden now, or a service switched off) and end quietly: they no longer write to the
// log, save or call OnResolved.
func (a *Artwork) Close() {
	a.closed.Store(true)
	a.net.closed.Store(true)
}

func (a *Artwork) log(level slog.Level, msg string) {
	if a.closed.Load() {
		return
	}
	a.opts.Log(level, msg)
}

func (a *Artwork) warnOnce(k, msg string) {
	a.mu.Lock()
	seen := a.warned[k]
	a.warned[k] = true
	a.mu.Unlock()
	if !seen {
		a.log(slog.LevelWarn, msg)
	}
}
