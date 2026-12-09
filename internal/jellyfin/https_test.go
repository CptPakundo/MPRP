package jellyfin

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/remote/remotetest"
)

// A server typed without a scheme gets http://. When it redirects to https, the password, the Quick Connect secret and
// the token must go over https only: nothing but the question who the server is may ever be sent over plain http.

// secureSite is a Jellyfin server at remotetest.Host that redirects from http with the given status (0: it does not),
// and a client with an http:// base on it. While down is set, the question who the server is gets no answer.
func secureSite(t *testing.T, redirect int) (site *remotetest.Site, c *Client, down *atomic.Bool) {
	f := newFake(t, false)
	down = &atomic.Bool{}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() && r.URL.Path == "/System/Info/Public" {
			panic(http.ErrAbortHandler)
		}
		f.Config.Handler.ServeHTTP(w, r)
	})
	site = remotetest.New(t, h, redirect)
	site.Secrets = []string{"secret", "tok-pw", "tok-qc"} // the password, and the Quick Connect secret ends in it
	c = &Client{Base: "http://" + remotetest.Host, DeviceID: "sample-device", Version: "0.0.0", HTTP: site.Client()}
	return site, c, down
}

var redirects = map[string]int{"301": http.StatusMovedPermanently, "308": http.StatusPermanentRedirect}

func TestSignInOverHTTPSWhenTheServerRedirectsThere(t *testing.T) {
	for name, code := range redirects {
		t.Run(name, func(t *testing.T) {
			site, c, _ := secureSite(t, code)
			ctx := context.Background()
			if _, err := c.Find(ctx); err != nil || c.Base != "https://"+remotetest.Host {
				t.Fatalf("Find: %v, base %q", err, c.Base)
			}
			a, err := c.SignIn(ctx, "sample", "secret")
			if err != nil || a.Token != "tok-pw" {
				t.Fatalf("password sign-in: %+v %v", a, err)
			}
			p, err := c.StartQuickConnect(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if a, err = c.CheckQuickConnect(ctx, p); err != nil || a != nil { // approved on the second check
				t.Fatalf("first check: %+v %v", a, err)
			}
			if a, err = c.CheckQuickConnect(ctx, p); err != nil || a == nil || a.Token != "tok-qc" {
				t.Fatalf("Quick Connect: %+v %v", a, err)
			}
			if err := c.SignOut(ctx, a.Token); err != nil {
				t.Fatal(err)
			}
			noPlainSecrets(t, site)
			for _, r := range site.Requests() {
				if r.Scheme == "http" && r.Path != "/System/Info/Public" {
					t.Errorf("only the check of the address may go over http, but %s %s did", r.Method, r.Path)
				}
			}
		})
	}
}

func noPlainSecrets(t *testing.T, site *remotetest.Site) {
	t.Helper()
	if l := site.PlainLeaks(); len(l) > 0 {
		t.Errorf("a password or token went over plain http: %+v", l)
	}
}

// A server on plain http (a home server) keeps working: the address stays http://, and the token goes there.
func TestAPlainHTTPServerStillWorks(t *testing.T) {
	site, c, _ := secureSite(t, 0)
	ctx := context.Background()
	if _, err := c.Find(ctx); err != nil || c.Base != "http://"+remotetest.Host {
		t.Fatalf("Find: %v, base %q", err, c.Base)
	}
	if a, err := c.SignIn(ctx, "sample", "secret"); err != nil || a.Token != "tok-pw" {
		t.Fatalf("sign-in: %+v %v", a, err)
	}
	w := newSecureWatcher(c)
	n := len(site.Requests())
	runFor(t, w, func() bool { return countRequests(site, n, "/Sessions", "http") >= 3 })
	if got := countRequests(site, n, "/System/Info/Public", "http"); got != 1 {
		t.Errorf("one check of the address at the start of the run, got %d", got)
	}
	if first := site.Requests()[n]; first.Path != "/System/Info/Public" || first.Leaked {
		t.Errorf("a run starts with the check of the address, without the token: %+v", first)
	}
	if w.Now() == nil {
		t.Error("the server answers, so the watcher shows it")
	}
}

// A proxy in front of a home server may block the page that says who the server is: the answer still shows that the
// address is plain http, so the token goes there as before.
func TestABlockedPublicPageDoesNotStopTheWatcher(t *testing.T) {
	f := newFake(t, false)
	site := remotetest.New(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == publicInfo {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.Config.Handler.ServeHTTP(w, r)
	}), 0)
	w := newSecureWatcher(&Client{Base: "http://" + remotetest.Host, DeviceID: "sample-device", Version: "0.0.0", HTTP: site.Client()})
	runFor(t, w, func() bool { return countRequests(site, 0, "/Sessions", "http") >= 2 })
	if w.Now() == nil {
		t.Error("the server answers, so the watcher shows it")
	}
}

// A saved http:// address of a server that redirects to https: the token goes to https from the first request of a run.
func TestWatcherSendsTheTokenOverHTTPSOnly(t *testing.T) {
	for name, code := range redirects {
		t.Run(name, func(t *testing.T) {
			site, c, _ := secureSite(t, code)
			w := newSecureWatcher(c)
			runFor(t, w, func() bool { return countRequests(site, 0, "/Sessions", "https") >= 3 })
			noPlainSecrets(t, site)
			if first := site.Requests()[0]; first.Scheme != "http" || first.Path != "/System/Info/Public" {
				t.Errorf("a run starts with the check of the address: %+v", first)
			}
			if got := countRequests(site, 0, "/Sessions", "http"); got != 0 {
				t.Errorf("%d session request(s) over http", got)
			}
			if c.Base != "http://"+remotetest.Host {
				t.Errorf("the saved address is not changed: %q", c.Base)
			}
		})
	}
}

// When the address cannot be checked, the token is not sent in that round; the watcher tries again as after any failure.
func TestWatcherDoesNotSendTheTokenWhenTheAddressCannotBeChecked(t *testing.T) {
	site, c, down := secureSite(t, http.StatusMovedPermanently)
	down.Store(true)
	w := newSecureWatcher(c)
	runFor(t, w, func() bool { return countRequests(site, 0, "/System/Info/Public", "") >= 3 && w.Problem() != "" })
	if got := countRequests(site, 0, "/Sessions", ""); got != 0 {
		t.Fatalf("%d session request(s) with the token while the address could not be checked", got)
	}
	if p := w.Problem(); !strings.Contains(p, "Could not reach") {
		t.Errorf("the watcher says it cannot reach the server, not that the sign-in was refused: %q", p)
	}
	down.Store(false)
	runFor(t, w, func() bool { return countRequests(site, 0, "/Sessions", "https") >= 2 })
	noPlainSecrets(t, site)
}

// A server that changes while the watcher runs is followed: one that no longer offers https is asked over http again,
// and one that begins to redirect gets the token over https from the next request on.
func TestWatcherFollowsAServerThatChanges(t *testing.T) {
	site, c, _ := secureSite(t, http.StatusMovedPermanently)
	w := newSecureWatcher(c)
	sessions := func(scheme string, n int) func() bool {
		from := len(site.Requests())
		return func() bool { return countRequests(site, from, "/Sessions", scheme) >= n }
	}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { w.Run(ctx); close(ended) }()
	defer func() { cancel(); <-ended }()
	waitUntil(t, sessions("https", 2))

	site.Change(0, false)
	waitUntil(t, sessions("http", 3))
	waitUntil(t, func() bool { return w.Now() != nil })

	site.Change(http.StatusMovedPermanently, true)
	from := len(site.Requests())
	waitUntil(t, sessions("https", 5))
	if n := countRequests(site, from, "/Sessions", "http"); n > 2 { // one that was under way, and the one that meets the redirect
		t.Errorf("%d requests with the token over http after the server began to redirect, want 2 at most", n)
	}
}

func newSecureWatcher(c *Client) *Watcher {
	return &Watcher{Client: c, Token: "tok-pw", UserID: me, Every: 10 * time.Millisecond, retry: 5 * time.Millisecond,
		Log: func(slog.Level, string) {}}
}

// runFor runs the watcher until done is true (or fails after a few seconds), then stops it.
func runFor(t *testing.T, w *Watcher, done func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { w.Run(ctx); close(ended) }()
	defer func() { cancel(); <-ended }()
	waitUntil(t, done)
}

// waitUntil waits until done is true, and fails the test after a few seconds.
func waitUntil(t *testing.T, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the watcher")
		}
	}
}

// countRequests counts the requests from the n-th on that went to path ("" any) over scheme ("" any).
func countRequests(site *remotetest.Site, from int, path, scheme string) int {
	n := 0
	for _, r := range site.Requests()[from:] {
		if (path == "" || r.Path == path) && (scheme == "" || r.Scheme == scheme) {
			n++
		}
	}
	return n
}
