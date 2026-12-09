package jellyfin

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// These tests run the watcher on synctest's clock, so the minutes it waits through take no time. Every request goes
// to an in-memory network that answers by a script; the server's address is a .invalid name, so a request that missed
// the fake could reach no real server, and it would be missing from the requests each test compares in full.

const fakeServerBase = "http://jellyfin.invalid:8096"

// roundTrip is an http.RoundTripper made of a function.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// errNoRoute stands for a server that cannot be reached, errUntrusted for one whose certificate is not trusted.
var (
	errNoRoute   = errors.New("connection refused")
	errUntrusted = &tls.CertificateVerificationError{Err: errors.New("certificate signed by unknown authority")}
)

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
	end   try // what the watcher showed when it was stopped
	// probes counts the asks of /System/Info/Public: a run checks an http:// address before it sends the token, at its
	// start and again after a failure
	probes int
}

// newBench gives w a client on the fake network; answer gives the n-th request's answer (n from 0). Call it inside
// the bubble.
func newBench(t *testing.T, w *Watcher, answer func(n int, r *http.Request) (*http.Response, error)) *bench {
	b := &bench{t: t, w: w, start: time.Now()}
	host := strings.TrimPrefix(fakeServerBase, "http://")
	w.Client = &Client{Base: fakeServerBase, DeviceID: "sample-device", Version: "0.0.0", HTTP: &http.Client{
		Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == host && r.URL.Path == "/System/Info/Public" {
				if r.Header.Get("X-Emby-Token") != "" || strings.Contains(r.Header.Get("Authorization"), "Token=") {
					t.Error("the check of the address carries the token")
				}
				b.mu.Lock()
				b.probes++
				b.mu.Unlock()
				return respond(r, http.StatusOK, `{"Id":"sample-server","ProductName":"Jellyfin Server"}`), nil
			}
			if r.URL.Host != host || r.URL.Path != "/Sessions" {
				t.Errorf("a request the fake server does not know: %s %s", r.Method, r.URL)
				return nil, errors.New("not the fake server")
			}
			s := b.snapshot(r.URL.Path)
			b.mu.Lock()
			n := len(b.tries)
			b.tries = append(b.tries, s)
			b.mu.Unlock()
			return answer(n, r)
		})}}
	w.Log = func(level slog.Level, msg string) {
		b.mu.Lock()
		b.logs = append(b.logs, level.String()+" "+msg)
		b.mu.Unlock()
	}
	return b
}

func (b *bench) snapshot(path string) try {
	return try{at: time.Since(b.start), path: path, shows: shows(b.w.Now()), problem: b.w.Problem()}
}

// run runs the watcher for d of fake time, then stops it and waits for it to end.
func (b *bench) run(d time.Duration) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { b.w.Run(ctx); close(done) }()
	time.Sleep(d)
	b.end = b.snapshot("(stopped)")
	cancel()
	<-done
}

// check compares the requests and the log lines with what is wanted, whole.
func (b *bench) check(want []try, logs []string) {
	b.t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	probes := 1
	for _, w := range want {
		if w.problem != "" { // the request before this one failed
			probes++
		}
	}
	if b.probes != probes {
		b.t.Errorf("the address was checked %d times, want %d: at the start and after each failure", b.probes, probes)
	}
	if !sameTries(b.tries, want) {
		b.t.Errorf("requests:\n%s\nwant:\n%s", lines(b.tries), lines(want))
	}
	if strings.Join(b.logs, "\n") != strings.Join(logs, "\n") || len(b.logs) != len(logs) {
		b.t.Errorf("log:\n%s\nwant:\n%s", strings.Join(b.logs, "\n"), strings.Join(logs, "\n"))
	}
}

func sameTries(a, b []try) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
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

// noAnswer is a server that takes the connection and never answers: the request ends when its time is up.
func noAnswer(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}

func sec(n int) time.Duration { return time.Duration(n) * time.Second }

// After a failure the watcher waits 5 s, then twice as long after each further failure up to 160 s (it doubles while
// the wait is below remote.RetryMax). A poll that works restarts the waits at 5 s; while the server answers it is asked
// every 5 s. While the server cannot be reached the watcher shows nil; the problem is logged when it changes.
func TestWatcherWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &Watcher{Token: "sample-token", UserID: "sample-user"}
		b := newBench(t, w, func(n int, r *http.Request) (*http.Response, error) {
			if n < 8 || n == 12 || n == 13 {
				return nil, errNoRoute
			}
			return respond(r, http.StatusOK, "[]"), nil
		})
		b.run(sec(676))
		const down = "Could not reach your Jellyfin server (no connection). Is it running, and can this computer reach it?"
		at := func(s int, shown, problem string) try { return try{sec(s), "/Sessions", shown, problem} }
		b.check([]try{
			at(0, "nil", ""),
			at(5, "nil", down),
			at(15, "nil", down),
			at(35, "nil", down),
			at(75, "nil", down),
			at(155, "nil", down),
			at(315, "nil", down),
			at(475, "nil", down),
			at(635, "nil", down), // 160 s, three times
			at(640, "nothing", ""),
			at(645, "nothing", ""),
			at(650, "nothing", ""),
			at(655, "nothing", ""), // fails
			at(660, "nil", down),   // back to 5 s, fails again
			at(670, "nil", down),   // 10 s
			at(675, "nothing", ""),
		}, []string{
			"WARN " + down,
			"INFO Following your Jellyfin server.",
			"WARN " + down,
			"INFO Your Jellyfin server answers again.",
		})
	})
}

// Every problem the watcher shows, whole, with the waits around it. A refused sign-in waits as a failure does.
func TestWatcherProblemTexts(t *testing.T) {
	for _, c := range []struct {
		name, product string
		answer        func(r *http.Request) (*http.Response, error)
		run           int // seconds
		times         []int
		problem       string
	}{
		{"no connection, Emby", "Emby", func(*http.Request) (*http.Response, error) { return nil, errNoRoute }, 16, []int{0, 5, 15},
			"Could not reach your Emby server (no connection). Is it running, and can this computer reach it?"},
		{"no answer within the poll's 10 s", "", noAnswer, 16, []int{0, 15},
			"Could not reach your Jellyfin server (no answer in time). Is it running, and can this computer reach it?"},
		{"HTTP error", "", func(r *http.Request) (*http.Response, error) { return respond(r, 500, ""), nil }, 16, []int{0, 5, 15},
			"Could not reach your Jellyfin server (HTTP 500). Is it running, and can this computer reach it?"},
		{"certificate not trusted", "", func(*http.Request) (*http.Response, error) { return nil, errUntrusted }, 16, []int{0, 5, 15},
			"Could not reach your Jellyfin server (the server's certificate is not trusted (use its http:// address, or give it a valid certificate)). Is it running, and can this computer reach it?"},
		{"401", "", func(r *http.Request) (*http.Response, error) { return respond(r, 401, ""), nil }, 16, []int{0, 5, 15},
			"Jellyfin refused the sign-in. Sign in again (Players > Jellyfin / Emby)."},
		{"403, Emby", "Emby", func(r *http.Request) (*http.Response, error) { return respond(r, 403, ""), nil }, 16, []int{0, 5, 15},
			"Emby refused the sign-in. Sign in again (Players > Jellyfin / Emby)."},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := &Watcher{Token: "sample-token", UserID: "sample-user", Product: c.product}
				b := newBench(t, w, func(_ int, r *http.Request) (*http.Response, error) { return c.answer(r) })
				b.run(sec(c.run))
				var want []try
				for i, s := range c.times {
					p := c.problem
					if i == 0 {
						p = ""
					}
					want = append(want, try{sec(s), "/Sessions", "nil", p})
				}
				b.check(want, []string{"WARN " + c.problem})
				if b.end.shows != "nil" || b.end.problem != c.problem {
					t.Errorf("while waiting: %v", b.end)
				}
			})
		})
	}
}

// A successful poll shows the server again and logs that it answers; the Emby product name is used in both lines.
func TestWatcherAnswersAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &Watcher{Token: "sample-token", UserID: "sample-user", Product: "Emby"}
		b := newBench(t, w, func(n int, r *http.Request) (*http.Response, error) {
			if n == 1 {
				return nil, errNoRoute
			}
			return respond(r, http.StatusOK, "[]"), nil
		})
		b.run(sec(11))
		const down = "Could not reach your Emby server (no connection). Is it running, and can this computer reach it?"
		b.check([]try{
			{sec(0), "/Sessions", "nil", ""},
			{sec(5), "/Sessions", "nothing", ""},
			{sec(10), "/Sessions", "nil", down},
		}, []string{"INFO Following your Emby server.", "WARN " + down, "INFO Your Emby server answers again."})
	})
}
