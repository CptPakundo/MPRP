package jellyfin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/remote"
)

// Watcher asks one server's session list what the user plays there, every few seconds. Run it in a goroutine; Now is
// safe to call at any time.
type Watcher struct {
	remote.Base // Problem: why the server cannot be followed (for the window)
	Client      *Client
	Token       string // the sign-in
	UserID      string // whose playback counts (an administrator sees everyone's sessions)
	Product     string // Jellyfin or Emby, for messages
	Every       time.Duration
	Log         remote.LogFunc

	mu    sync.Mutex
	conn  bool // the last request was answered
	play  *playback
	now   remote.Clock
	retry time.Duration // the first wait after a failure (tests shorten it)
	// secured is the client the token goes with: Client, with its base on https when the server redirects there (see
	// Client.Upgraded). It is kept in memory only, until a request fails or the server begins to redirect: the next
	// request is then checked anew. Only poll uses it.
	secured *Client
}

type playback struct {
	key    string // the session and item
	item   Item
	paused bool
	offset int       // ms, at "at"
	at     time.Time // local time of offset
}

// session is one entry of /Sessions (the parts used).
type session struct {
	ID                  string `json:"Id"`
	UserID              string `json:"UserId"`
	LastPlaybackCheckIn string `json:"LastPlaybackCheckIn"`
	NowPlayingItem      *Item  `json:"NowPlayingItem"`
	PlayState           struct {
		PositionTicks *int64 `json:"PositionTicks"`
		IsPaused      bool   `json:"IsPaused"`
	} `json:"PlayState"`
}

func (s *session) rank() int {
	return remote.Rank(s.PlayState.IsPaused, s.NowPlayingItem.Song() != nil)
}

func (w *Watcher) product() string {
	if w.Product != "" {
		return w.Product
	}
	return "Jellyfin"
}

// Now is what the user plays on the server: nil while the server does not answer, an Info with State -1 when nothing
// of theirs plays, else the video or song.
func (w *Watcher) Now() *core.Info {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.conn {
		return nil
	}
	p := w.play
	if p == nil {
		return core.NewInfo("", "", "", core.StateNone, 0, 0, 1)
	}
	var elapsed time.Duration
	state := core.StatePaused
	if !p.paused {
		state = core.StatePlaying
		elapsed = w.now.Now().Sub(p.at) // players report every few seconds; the time runs on between
	}
	dur := p.item.Duration()
	in := core.NewInfo(p.item.FileName(), "", "", state, remote.Position(p.offset, elapsed, dur), dur, 1)
	if p.item.Path != "" {
		in.Where = []string{p.item.Path}
	}
	in.Song = p.item.Song()
	return in
}

// Run asks the server until ctx ends, waiting longer after each failure.
func (w *Watcher) Run(ctx context.Context) {
	every := w.Every
	if every <= 0 {
		every = pollEvery
	}
	first := remote.RetryFirst
	if w.retry > 0 {
		first = w.retry
	}
	b := remote.NewBackoff(first)
	ok, seen := false, false // ok: the last poll worked; seen: one has worked since the start
	for ctx.Err() == nil {
		err := w.poll(ctx)
		if ctx.Err() != nil {
			return
		}
		next := every
		if err != nil {
			w.mu.Lock()
			w.conn, w.play = false, nil
			w.mu.Unlock()
			if errors.Is(err, ErrToken) {
				w.SetProblem(w.product()+" refused the sign-in. Sign in again (Players > Jellyfin / Emby).", w.Log)
			} else {
				w.SetProblem(fmt.Sprintf("Could not reach your %s server (%v). Is it running, and can this computer reach it?", w.product(), Reason(err)), w.Log)
			}
			next, ok = b.Wait(), false
			b.Grow()
		} else {
			if !ok && !seen {
				w.Log.Print(slog.LevelInfo, "Following your "+w.product()+" server.")
			} else if !ok {
				w.Log.Print(slog.LevelInfo, "Your "+w.product()+" server answers again.")
			}
			seen = true
			w.SetProblem("", w.Log)
			ok = true
			b.Reset()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(next):
		}
	}
}

// sameID compares two ids the way servers write them (with or without dashes, in any case).
func sameID(a, b string) bool {
	n := func(s string) string { return strings.ToLower(strings.ReplaceAll(s, "-", "")) }
	return a != "" && n(a) == n(b)
}

// Timing of the watcher.
const (
	// pollEvery is how often the server is asked, unless the watcher sets its own.
	pollEvery = 5 * time.Second
	// pollWait is how long one poll may take.
	pollWait = 10 * time.Second
	// maxReportAge is the longest time since a player's last report that still moves the position on; an older
	// report is taken as it is.
	maxReportAge = time.Minute
)

// staleAfter is how long a playing session may go without a report before it no longer counts (Jellyfin keeps the
// session of a player that crashed or lost its network until it times out itself).
const staleAfter = 5 * time.Minute

// poll asks the server once and remembers what the user plays.
func (w *Watcher) poll(ctx context.Context) error {
	c, cancel := context.WithTimeout(ctx, pollWait)
	defer cancel()
	var list []session
	if w.secured == nil {
		cl, err := w.Client.Upgraded(c)
		if err != nil {
			return err // the token does not go to an address that could not be checked; the next round tries again
		}
		w.secured = cl
	}
	res, err := w.secured.do(c, "GET", "/Sessions", w.Token, nil, &list)
	if err != nil || secureBase(w.secured.Base, res) != w.secured.Base {
		w.secured = nil
	}
	if err != nil {
		return err
	}
	date := serverDate(res)
	now := w.now.Now()
	var best *session
	bestAt := time.Time{}
	for i := range list {
		s := &list[i]
		if s.NowPlayingItem == nil || !s.NowPlayingItem.IsVideo() && s.NowPlayingItem.Song() == nil || !sameID(s.UserID, w.UserID) {
			continue
		}
		at, _ := time.Parse(time.RFC3339Nano, s.LastPlaybackCheckIn)
		if !s.PlayState.IsPaused && !at.IsZero() && !date.IsZero() && date.Sub(at) > staleAfter {
			continue // a player that went away without saying so: playing players report every few seconds
		}
		if best == nil || s.rank() > best.rank() || s.rank() == best.rank() && at.After(bestAt) {
			best, bestAt = s, at
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.conn = true
	if best == nil {
		w.play = nil
		return nil
	}
	pos := 0
	if t := best.PlayState.PositionTicks; t != nil {
		pos = int(*t / ticksPerMillisecond)
	}
	// The position is the one the player last reported. How long ago that was, by the server's clock, moves it on to
	// now (both times come from the server, so this computer's clock does not matter).
	at := now
	if !bestAt.IsZero() && !date.IsZero() {
		if age := date.Sub(bestAt); age > 0 && age < maxReportAge {
			at = now.Add(-age)
		}
	}
	key := best.ID + "/" + best.NowPlayingItem.ID
	if p := w.play; p != nil && p.key == key && p.offset == pos && p.paused == best.PlayState.IsPaused {
		// no new report since the last poll: the time keeps running from when that report came (Emby says nothing
		// about when it was, so without this the time would jump back to the report at every poll)
		at = p.at
	}
	w.play = &playback{key: key, item: *best.NowPlayingItem, paused: best.PlayState.IsPaused, offset: pos, at: at}
	return nil
}
