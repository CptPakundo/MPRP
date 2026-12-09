package plex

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
// to an in-memory network that answers by a script; plex.tv and the server have .invalid names, so a request that
// missed the fake could reach no real service, and it would be missing from the requests each test compares in full.

const (
	fakeTVBase     = "https://plextv.invalid"
	fakeServerBase = "http://pms.invalid:32400"
)

const (
	resourcesPath = "/api/v2/resources"
	identityPath  = "/identity"
	eventsPath    = "/:/eventsource/notifications"
)

// sampleServers is plex.tv's list with the user's own server (no token of its own: it takes the account's).
const sampleServers = `[{"name":"Sample Server","provides":"server","owned":true,"clientIdentifier":"sample-id","accessToken":"",` +
	`"connections":[{"uri":"` + fakeServerBase + `","local":true,"relay":false}]}]`

const sampleIdentity = `{"MediaContainer":{"machineIdentifier":"sample-id"}}`

// roundTrip is an http.RoundTripper made of a function.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// errNoRoute stands for a host that cannot be reached, errUntrusted for one whose certificate is not trusted.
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
	t      *testing.T
	w      *Watcher
	start  time.Time
	mu     sync.Mutex
	tries  []try
	logs   []string
	probes []try // what the watcher showed at the times run was given
	end    try   // what it showed when it was stopped
}

// newBench gives w a client on the fake network; answer answers each request. Call it inside the bubble.
func newBench(t *testing.T, w *Watcher, answer func(r *http.Request) (*http.Response, error)) *bench {
	b := &bench{t: t, w: w, start: time.Now()}
	w.Client = &Client{ClientID: "sample-client", Version: "0.0.0", TVBase: fakeTVBase, ResourcesBase: fakeTVBase, HTTP: &http.Client{
		Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			base := r.URL.Scheme + "://" + r.URL.Host
			if !(base == fakeTVBase && r.URL.Path == resourcesPath) && !(base == fakeServerBase && (r.URL.Path == identityPath || r.URL.Path == eventsPath)) {
				t.Errorf("a request the fake network does not know: %s %s", r.Method, r.URL)
				return nil, errors.New("not on the fake network")
			}
			s := b.snapshot(r.URL.Path)
			b.mu.Lock()
			b.tries = append(b.tries, s)
			b.mu.Unlock()
			return answer(r)
		})}}
	w.Log = func(level slog.Level, msg string) {
		b.mu.Lock()
		b.logs = append(b.logs, level.String()+" "+msg)
		b.mu.Unlock()
	}
	return b
}

func (b *bench) snapshot(what string) try {
	return try{at: time.Since(b.start), path: what, shows: shows(b.w.Now()), problem: b.w.Problem()}
}

// run runs the watcher for d of fake time, looking at what it shows at each of probes on the way, then stops it and
// waits for it to end.
func (b *bench) run(d time.Duration, probes ...time.Duration) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { b.w.Run(ctx); close(done) }()
	for _, p := range probes {
		time.Sleep(p - time.Since(b.start))
		b.probes = append(b.probes, b.snapshot("(probe)"))
	}
	time.Sleep(d - time.Since(b.start))
	b.end = b.snapshot("(stopped)")
	cancel()
	<-done
}

// check compares the requests and the log lines with what is wanted, whole.
func (b *bench) check(want []try, logs []string) {
	b.t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	if !sameTries(b.tries, want) {
		b.t.Errorf("requests:\n%s\nwant:\n%s", lines(b.tries), lines(want))
	}
	b.checkLogs(logs)
}

func (b *bench) checkLogs(logs []string) {
	b.t.Helper()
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

// noAnswer is a host that takes the connection and never answers: the request ends when its time is up.
func noAnswer(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}

// The server's ping event, and how often the fake server sends it (the server pings every few seconds; the watcher
// reopens a stream that stays silent for 45 s).
const (
	pingEvent = "event: ping\ndata: {}\n\n"
	pingEvery = 30 * time.Second
)

// eventStream answers the event stream request with a stream that pings every pingEvery when ping is set, ends by
// itself after open (0: never), and ends when the request's context does (the watcher stops reading).
func eventStream(r *http.Request, open time.Duration, ping bool) *http.Response {
	pr, pw := io.Pipe()
	go func() {
		var end, tick <-chan time.Time
		if open > 0 {
			end = time.After(open)
		}
		if ping {
			tk := time.NewTicker(pingEvery)
			defer tk.Stop()
			tick = tk.C
		}
		for {
			select {
			case <-r.Context().Done():
				pw.CloseWithError(r.Context().Err())
				return
			case <-end:
				pw.Close()
				return
			case <-tick:
				if _, err := io.WriteString(pw, pingEvent); err != nil {
					return
				}
			}
		}
	}()
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: pr, Request: r}
}

func sec(n int) time.Duration { return time.Duration(n) * time.Second }

// The texts the window shows and the log holds, whole.
const (
	plexTVDown     = "Could not ask plex.tv for your Plex servers (no connection)."
	signInRefused  = "Plex refused the sign-in. Sign in to Plex again (Players > Plex)."
	streamClosed   = "The Plex server closed its notifications; reconnecting."
	addressDown    = "The Plex server does not answer at the address set in Players > Plex server address."
	following      = "Following the Plex server."
	followingNamed = `Following the Plex server "Sample Server".`
)

// After a failure the watcher waits 5 s, then twice as long after each further failure up to 160 s (it doubles while
// the wait is below remote.RetryMax). While it is not connected it shows nil; the problem is logged once.
func TestWatcherWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &Watcher{Token: "sample-token"}
		b := newBench(t, w, func(*http.Request) (*http.Response, error) { return nil, errNoRoute })
		b.run(sec(636))
		at := func(s int, problem string) try { return try{sec(s), resourcesPath, "nil", problem} }
		b.check([]try{
			at(0, ""), at(5, plexTVDown), at(15, plexTVDown), at(35, plexTVDown), at(75, plexTVDown), at(155, plexTVDown),
			at(315, plexTVDown), at(475, plexTVDown), at(635, plexTVDown), // 160 s, three times
		}, []string{"WARN " + plexTVDown})
	})
}

// The wait starts over at 5 s only after a connection that stayed open for more than 2 minutes (healthyRun, by the
// clock since the connection began); after a shorter one, even one that worked for 110 s, it keeps growing. The gaps
// from each stream's end to the next try are 5, 10, 20, then 5 after the 140 s run, then 10 and 20.
func TestWatcherWaitStartsOverAfterAHealthyRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		open := []time.Duration{sec(10), sec(10), sec(110), sec(140)} // each connection's stream, then the server is gone
		conns := 0
		w := &Watcher{Token: "sample-token", Address: fakeServerBase}
		b := newBench(t, w, func(r *http.Request) (*http.Response, error) {
			switch {
			case r.URL.Path == identityPath && conns < len(open):
				return respond(r, http.StatusOK, sampleIdentity), nil
			case r.URL.Path == eventsPath:
				conns++
				return eventStream(r, open[conns-1], true), nil
			}
			return nil, errNoRoute
		})
		b.run(sec(341), sec(100))
		pair := func(s int, problem string) []try {
			return []try{{sec(s), identityPath, "nil", problem}, {sec(s), eventsPath, "nil", problem}}
		}
		var want []try
		want = append(want, pair(0, "")...)                                   // open until 10
		want = append(want, pair(15, streamClosed)...)                        // 5 s later; open until 25
		want = append(want, pair(35, streamClosed)...)                        // 10 s later; open until 145
		want = append(want, pair(165, streamClosed)...)                       // 20 s later; open until 305
		want = append(want, try{sec(310), identityPath, "nil", streamClosed}) // 5 s later: the run was healthy
		want = append(want, try{sec(320), identityPath, "nil", addressDown})  // 10 s
		want = append(want, try{sec(340), identityPath, "nil", addressDown})  // 20 s
		b.check(want, []string{
			"INFO " + following,
			"WARN " + streamClosed, "WARN " + streamClosed, "WARN " + streamClosed, "WARN " + streamClosed,
			"WARN " + addressDown,
		})
		if p := b.probes[0]; p.shows != "nothing" || p.problem != "" {
			t.Errorf("while connected: %v", p)
		}
	})
}

// A stream that opens and then says nothing is given up after 45 s (streamTimeout) and reopened after the first wait.
func TestQuietStreamIsReopened(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &Watcher{Token: "sample-token", Address: fakeServerBase}
		b := newBench(t, w, func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == identityPath {
				return respond(r, http.StatusOK, sampleIdentity), nil
			}
			return eventStream(r, 0, false), nil
		})
		b.run(sec(51), sec(44), sec(46))
		b.check([]try{
			{sec(0), identityPath, "nil", ""},
			{sec(0), eventsPath, "nil", ""},
			{sec(50), identityPath, "nil", streamClosed},
			{sec(50), eventsPath, "nil", streamClosed},
		}, []string{"INFO " + following, "WARN " + streamClosed})
		if p := b.probes[0]; p.shows != "nothing" || p.problem != "" {
			t.Errorf("at 44 s: %v", p)
		}
		if p := b.probes[1]; p.shows != "nil" || p.problem != streamClosed {
			t.Errorf("at 46 s: %v", p)
		}
	})
}

// Every problem the watcher shows, whole, through Run, with the requests that lead to it and the waits around it. A
// refused sign-in waits as a failure does.
func TestWatcherProblemTexts(t *testing.T) {
	fail := func(*http.Request) (*http.Response, error) { return nil, errNoRoute }
	status := func(code int) func(r *http.Request) (*http.Response, error) {
		return func(r *http.Request) (*http.Response, error) { return respond(r, code, ""), nil }
	}
	list := func(js string) func(r *http.Request) (*http.Response, error) {
		return func(r *http.Request) (*http.Response, error) { return respond(r, http.StatusOK, js), nil }
	}
	// two data lines without the blank line that ends an event, over maxEvent together
	tooLarge := func(r *http.Request) (*http.Response, error) {
		half := strings.Repeat("x", maxEvent/2+1)
		return respond(r, http.StatusOK, "event: playing\ndata: "+half+"\ndata: "+half+"\n"), nil
	}
	const (
		res = " " + resourcesPath
		id  = " " + identityPath
		ev  = " " + eventsPath
	)
	for _, c := range []struct {
		name                       string
		server, address            string
		resources, identity, event func(r *http.Request) (*http.Response, error) // nil: it answers as it should
		run                        int
		requests                   []string
		problem                    string
		logs                       []string // nil: the problem, once
	}{
		{name: "plex.tv takes more than 15 s", resources: noAnswer, run: 21, requests: []string{"0s" + res, "20s" + res},
			problem: "Could not ask plex.tv for your Plex servers (no answer in time)."},
		{name: "plex.tv refuses the sign-in", resources: status(401), run: 16, requests: []string{"0s" + res, "5s" + res, "15s" + res},
			problem: signInRefused},
		{name: "plex.tv says the sign-in ran out", resources: status(498), run: 6, requests: []string{"0s" + res, "5s" + res},
			problem: "Could not ask plex.tv for your Plex servers (the Plex sign-in ran out)."},
		{name: "plex.tv answers with an error", resources: status(500), run: 6, requests: []string{"0s" + res, "5s" + res},
			problem: "Could not ask plex.tv for your Plex servers (HTTP 500)."},
		{name: "no server", resources: list("[]"), run: 6, requests: []string{"0s" + res, "5s" + res},
			problem: "Your Plex account has no server to follow."},
		{name: "the chosen server is gone", server: "another-id", run: 6, requests: []string{"0s" + res, "5s" + res},
			problem: "The chosen Plex server is no longer in your Plex account. Choose another one (Players > Plex)."},
		{name: "a shared server without a sign-in", resources: list(strings.Replace(sampleServers, `"owned":true`, `"owned":false`, 1)),
			run: 6, requests: []string{"0s" + res, "5s" + res},
			problem: `plex.tv gave no sign-in for the shared Plex server "Sample Server". Sign out of Plex and in again (Players > Plex).`},
		{name: "the server cannot be reached", identity: fail, run: 6, requests: []string{"0s" + res, "0s" + id, "5s" + res, "5s" + id},
			problem: `Could not reach the Plex server "Sample Server". Is it running, and can this computer reach it?`},
		{name: "the address set does not answer", address: fakeServerBase, identity: fail, run: 6, requests: []string{"0s" + id, "5s" + id},
			problem: addressDown},
		{name: "the address set does not answer for the chosen server", server: "sample-id", address: fakeServerBase, identity: fail,
			run: 6, requests: []string{"0s" + res, "0s" + id, "5s" + res, "5s" + id},
			problem: `The Plex server "Sample Server" does not answer at the address set in Players > Plex server address.`},
		{name: "the notifications refuse the sign-in", event: status(401), run: 6,
			requests: []string{"0s" + res, "0s" + id, "0s" + ev, "5s" + res, "5s" + id, "5s" + ev}, problem: signInRefused},
		{name: "the notifications answer with an error", event: status(500), run: 6,
			requests: []string{"0s" + res, "0s" + id, "0s" + ev, "5s" + res, "5s" + id, "5s" + ev},
			problem:  "The Plex server refused its notifications (HTTP 500)."},
		{name: "the notifications cannot be opened", event: fail, run: 6,
			requests: []string{"0s" + res, "0s" + id, "0s" + ev, "5s" + res, "5s" + id, "5s" + ev},
			problem:  "Could not open the Plex server's notifications (no connection)."},
		{name: "the server's certificate is not trusted", event: func(*http.Request) (*http.Response, error) { return nil, errUntrusted }, run: 6,
			requests: []string{"0s" + res, "0s" + id, "0s" + ev, "5s" + res, "5s" + id, "5s" + ev},
			problem:  "Could not open the Plex server's notifications (the server's certificate is not trusted (use its http:// address, or give it a valid certificate))."},
		{name: "the notifications do not start within 45 s", event: noAnswer, run: 51,
			requests: []string{"0s" + res, "0s" + id, "0s" + ev, "50s" + res, "50s" + id, "50s" + ev},
			problem:  "Could not open the Plex server's notifications (no answer in time)."},
		{name: "a notification is too large", event: tooLarge, run: 6,
			requests: []string{"0s" + res, "0s" + id, "0s" + ev, "5s" + res, "5s" + id, "5s" + ev},
			problem:  "The Plex server sent a notification that is too large; reconnecting.",
			logs: []string{"INFO " + followingNamed, "WARN The Plex server sent a notification that is too large; reconnecting.",
				"WARN The Plex server sent a notification that is too large; reconnecting."}},
		{name: "connected", run: 1, requests: []string{"0s" + res, "0s" + id, "0s" + ev}, logs: []string{"INFO " + followingNamed}},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := &Watcher{Token: "sample-token", Server: c.server, Address: c.address}
				b := newBench(t, w, func(r *http.Request) (*http.Response, error) {
					var answer func(r *http.Request) (*http.Response, error)
					switch r.URL.Path {
					case resourcesPath:
						answer = c.resources
						if answer == nil {
							answer = list(sampleServers)
						}
					case identityPath:
						answer = c.identity
						if answer == nil {
							answer = list(sampleIdentity)
						}
					default:
						answer = c.event
						if answer == nil {
							answer = func(r *http.Request) (*http.Response, error) { return eventStream(r, 0, false), nil }
						}
					}
					return answer(r)
				})
				b.run(sec(c.run))
				b.mu.Lock()
				defer b.mu.Unlock()
				var got []string
				for _, tr := range b.tries {
					got = append(got, fmt.Sprintf("%v %s", tr.at, tr.path))
				}
				if strings.Join(got, ", ") != strings.Join(c.requests, ", ") {
					t.Errorf("requests: %s\nwant:     %s", strings.Join(got, ", "), strings.Join(c.requests, ", "))
				}
				shown := "nil"
				if c.problem == "" {
					shown = "nothing"
				}
				if b.end.problem != c.problem || b.end.shows != shown {
					t.Errorf("shows %s, problem %q\nwant  %s, problem %q", b.end.shows, b.end.problem, shown, c.problem)
				}
				logs := c.logs
				if logs == nil {
					logs = []string{"WARN " + c.problem}
				}
				b.checkLogs(logs)
			})
		})
	}
}
