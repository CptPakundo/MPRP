package stremio

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// These tests run the watcher on synctest's clock, so the minutes it waits through take no time. Every request goes
// to an in-memory network that answers by a script; the service's address is a .invalid name, so a request that
// missed the fake could reach no real service, and it would be missing from the requests each test compares in full.
// The address shows in the network problem's text (Go's error names the request), so the texts below carry it where
// the real one carries https://api.strem.io.

const fakeAPIBase = "https://stremio.invalid"

const (
	metaPath = "/api/datastoreMeta"
	getPath  = "/api/datastoreGet"
)

// roundTrip is an http.RoundTripper made of a function.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// errNoRoute stands for a service that cannot be reached.
var errNoRoute = errors.New("connection refused")

// try is one request of the watcher: when it came (fake time since the start), and what the watcher showed just
// before it, which is what it showed during the wait that ended with it.
type try struct {
	at      time.Duration
	path    string
	shows   string
	problem string
}

func (t try) String() string {
	return fmt.Sprintf("%v %s shows %s, problem %q", t.at, t.path, t.shows, t.problem)
}

// shows describes what Now returns: nil, nothing, or the video.
func shows(in *core.Info) string {
	switch {
	case in == nil:
		return "nil"
	case in.State == core.StateNone:
		return "nothing"
	}
	return fmt.Sprintf("%q state %d at %d ms", in.File, in.State, in.Position)
}

// bench runs a watcher inside a synctest bubble against scripted answers and records its requests and log lines.
type bench struct {
	t     *testing.T
	w     *Watcher
	start time.Time
	mu    sync.Mutex
	tries []try
	logs  []string
}

// newBench gives w a client on the fake network; answer gives the n-th request's answer (n from 0). Call it inside
// the bubble.
func newBench(t *testing.T, w *Watcher, answer func(n int, r *http.Request) (*http.Response, error)) *bench {
	b := &bench{t: t, w: w, start: time.Now()}
	host := strings.TrimPrefix(fakeAPIBase, "https://")
	w.Client = &Client{APIBase: fakeAPIBase, LinkBase: fakeAPIBase, HTTP: &http.Client{
		Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != host || (r.URL.Path != metaPath && r.URL.Path != getPath) {
				t.Errorf("a request the fake service does not know: %s %s", r.Method, r.URL)
				return nil, errors.New("not the fake service")
			}
			s := try{at: time.Since(b.start), path: r.URL.Path, shows: shows(w.Now()), problem: w.Problem()}
			b.mu.Lock()
			n := len(b.tries)
			b.tries = append(b.tries, s)
			b.mu.Unlock()
			return answer(n, r)
		})}}
	w.Log = func(level, msg string) { b.mu.Lock(); b.logs = append(b.logs, level+" "+msg); b.mu.Unlock() }
	return b
}

// run runs the watcher for d of fake time, then stops it and waits for it to end.
func (b *bench) run(d time.Duration) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { b.w.Run(ctx); close(done) }()
	time.Sleep(d)
	cancel()
	<-done
}

// check compares the requests and the log lines with what is wanted, whole.
func (b *bench) check(want []try, logs []string) {
	b.t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	same := len(b.tries) == len(want)
	for i := 0; same && i < len(want); i++ {
		same = b.tries[i] == want[i]
	}
	if !same {
		b.t.Errorf("requests:\n%s\nwant:\n%s", lines(b.tries), lines(want))
	}
	if strings.Join(b.logs, "\n") != strings.Join(logs, "\n") || len(b.logs) != len(logs) {
		b.t.Errorf("log:\n%s\nwant:\n%s", strings.Join(b.logs, "\n"), strings.Join(logs, "\n"))
	}
}

func lines(ts []try) string {
	var out []string
	for _, t := range ts {
		out = append(out, "  "+t.String())
	}
	return strings.Join(out, "\n")
}

func respond(r *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
}

func sec(n int) time.Duration { return time.Duration(n) * time.Second }

// The problem texts, whole.
const (
	libraryDown = `Could not reach Stremio's library (Post "https://stremio.invalid/api/datastoreMeta": connection refused).`
	keyRefused  = "Stremio refused the sign-in. Sign in to Stremio again (Players > Stremio)."
)

// After a failure the wait doubles first and is then used: from the poll interval (20 s) it runs 40, 80, 160, 160 s
// (it doubles while below remote.RetryMax). A poll that works restarts it; the library is then asked every 20 s. A
// refused key waits 2 minutes and leaves the wait alone: after a success the next failure still waits 40 s, and
// between failures the next one goes on doubling. The window shows nil until the library first answered.
func TestWatcherWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &Watcher{Key: "sample-key"}
		b := newBench(t, w, func(n int, r *http.Request) (*http.Response, error) {
			switch {
			case n < 5, n == 9, n == 10, n == 12:
				return nil, errNoRoute
			case n == 8, n == 11:
				return respond(r, http.StatusUnauthorized, "{}"), nil
			}
			return respond(r, http.StatusOK, `{"result":[]}`), nil
		})
		b.run(sec(1201))
		at := func(s int, shown, problem string) try { return try{sec(s), metaPath, shown, problem} }
		b.check([]try{
			at(0, "nil", ""),
			at(40, "nil", libraryDown),
			at(120, "nil", libraryDown),
			at(280, "nil", libraryDown),
			at(440, "nil", libraryDown), // 160 s, twice
			at(600, "nil", libraryDown), // answers
			at(620, "nothing", ""),
			at(640, "nothing", ""),
			at(660, "nothing", ""),           // the key is refused
			at(780, "nothing", keyRefused),   // 2 minutes; fails
			at(820, "nothing", libraryDown),  // 40 s: the refused key left the wait at its start; fails
			at(900, "nothing", libraryDown),  // 80 s; the key is refused
			at(1020, "nothing", keyRefused),  // 2 minutes; fails
			at(1180, "nothing", libraryDown), // 160 s: the refused key did not restart the waits; answers
			at(1200, "nothing", ""),
		}, []string{"WARN " + libraryDown, "WARN " + keyRefused, "WARN " + libraryDown, "WARN " + keyRefused, "WARN " + libraryDown})
	})
}

// Stremio keeps showing the video through a failed poll and through a refused key (the position moves on), until its
// regular updates are late: 180 s + 2 polls + 15 s after the update.
func TestWatcherKeepsTheVideoThroughFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		mtime := start.UnixMilli() - 5000 // the player updated the entry 5 s before the first poll
		polls := 0
		w := &Watcher{Key: "sample-key"}
		b := newBench(t, w, func(_ int, r *http.Request) (*http.Response, error) {
			if r.URL.Path == getPath {
				return respond(r, http.StatusOK, `{"result":[{"_id":"tt0000002","name":"Sample Show","type":"series","state":{"timeOffset":600000,"duration":1500000,"video_id":"tt0000002:1:2"}}]}`), nil
			}
			polls++
			switch polls {
			case 1:
				return respond(r, http.StatusOK, fmt.Sprintf(`{"result":[["tt0000002",%d]]}`, mtime)), nil
			case 3:
				return respond(r, http.StatusUnauthorized, "{}"), nil
			}
			return nil, errNoRoute
		})
		b.run(sec(261))
		video := func(ms int) string {
			return fmt.Sprintf("%q state %d at %d ms", "Sample Show - S01E02", core.StatePlaying, ms)
		}
		b.check([]try{
			{sec(0), metaPath, "nil", ""},
			{sec(0), getPath, "nil", ""},
			{sec(20), metaPath, video(625_000), ""},          // fails
			{sec(60), metaPath, video(665_000), libraryDown}, // the key is refused
			{sec(180), metaPath, video(785_000), keyRefused}, // fails
			{sec(260), metaPath, "nothing", libraryDown},     // 265 s after the update: given up
		}, []string{"WARN " + libraryDown, "WARN " + keyRefused, "WARN " + libraryDown})
	})
}

// The other problems, whole: a refused key said with a status or in Stremio's own error answer, an HTTP error and
// another error answer. A refused key waits 2 minutes each time; the others wait 40 s, then 80 s.
func TestWatcherProblemTexts(t *testing.T) {
	for _, c := range []struct {
		name    string
		status  int
		body    string
		times   []int
		problem string
	}{
		{"403", 403, "{}", []int{0, 120, 240}, keyRefused},
		{"session error answer", 200, `{"error":{"message":"Session does not exist","code":1}}`, []int{0, 120, 240}, keyRefused},
		{"HTTP error", 500, "", []int{0, 40, 120}, "Could not reach Stremio's library (HTTP 500)."},
		{"other error answer", 200, `{"error":{"message":"Something went wrong","code":2}}`, []int{0, 40, 120},
			"Could not reach Stremio's library (Stremio: Something went wrong)."},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := &Watcher{Key: "sample-key"}
				b := newBench(t, w, func(_ int, r *http.Request) (*http.Response, error) { return respond(r, c.status, c.body), nil })
				b.run(sec(c.times[len(c.times)-1] + 1))
				var want []try
				for i, s := range c.times {
					p := c.problem
					if i == 0 {
						p = ""
					}
					want = append(want, try{sec(s), metaPath, "nil", p})
				}
				b.check(want, []string{"WARN " + c.problem})
			})
		})
	}
}
