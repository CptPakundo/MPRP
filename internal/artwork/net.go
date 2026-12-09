package artwork

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/remote"
)

// Every provider call goes through doRequest, which refuses a host switched off in the settings and sends the
// User-Agent. Most go through getJSON: responses are cached and shared between identical in-flight requests,
// a timeout / 5xx / 429 is retried once, requests to one host are spaced out, and a host that keeps failing is left
// alone for a minute (so rapid re-testing doesn't hammer a struggling service). A request with LateMs that is still
// waiting at its timeout is not retried or counted as a failure: it goes on in the background, its answer is cached
// and onLate is told, so the next lookup finds it (TVmaze's search answers a new query only after 30 to 60 s, then
// keeps it cached for an hour). The exception is Bulbapedia's page
// text (fetchText), which has none of that (no cache, spacing, retry or breaker); the Resolver keeps the page for
// six hours itself.

// userAgent is what every request says it is (Wikipedia answers 403 to Go's default client string). It names the
// program's version as Wikimedia's User-Agent policy shows (name/version, then a link); SetVersion fills it in.
var userAgent = agentFor("")

// agentFor is the User-Agent of version v ("": none known, as in the tests).
func agentFor(v string) string {
	name := "MPRP"
	if v != "" {
		name += "/" + v
	}
	return name + " (Discord Rich Presence for media players; https://github.com/CptPakundo/MPRP)"
}

// SetVersion puts the program's version in the User-Agent. Call it once at the start, before any request.
func SetVersion(v string) { userAgent = agentFor(v) }

const (
	respTTL    = 10 * time.Minute
	breakAfter = 3
	breakFor   = time.Minute
	cacheMax   = 400

	// maxRedirects is how many redirects one request follows.
	maxRedirects = 10
	// defaultTimeoutMs is the timeout of a request that names none.
	defaultTimeoutMs = 3500
	// maxJSONBody and maxPageBody cap how much of an answer is read (JSON, and a wiki page).
	maxJSONBody = 8 << 20
	maxPageBody = 16 << 20
	// retryWait is the pause before the single retry; retryWaitMax caps it when the service asks for longer.
	retryWait    = 400 * time.Millisecond
	retryWaitMax = 2 * time.Second
)

// FetchError describes a failed request; Name is one of the error names in the recorded data.
type FetchError struct {
	Name       string // "TimeoutError", "TypeError", "AbortError", "Error"
	Msg        string
	Status     int
	RetryAfter int  // seconds
	Pending    bool // a LateMs request still waiting in the background
}

func (e *FetchError) Error() string { return e.Msg }

// unavailable reports whether a request failed because the service was down, slow, unreachable or paused by the
// breaker, rather than answering.
func unavailable(err error) bool {
	return err != nil && (transient(err) || strings.HasSuffix(err.Error(), "; paused"))
}

func transient(err error) bool {
	var fe *FetchError
	if !errors.As(err, &fe) {
		return false
	}
	return fe.Name == "TimeoutError" || (fe.Name == "TypeError" && fe.Msg == "fetch failed") || fe.Name == "AbortError" ||
		fe.Status == http.StatusTooManyRequests || fe.Status >= http.StatusInternalServerError
}

type reqInit struct {
	Method           string
	Headers          map[string]string
	Body             string
	TimeoutMs        int
	NoRetryOnTimeout bool // retryTimeout: false
	LateMs           int  // keep waiting this long in the background after TimeoutMs, and cache a late answer
	NoRedirect       bool // hand back a redirect instead of following it
}

// errPending is what a caller gets while a LateMs request goes on in the background.
func errPending() error {
	return &FetchError{Name: "TimeoutError", Msg: "slow to answer; still waiting in the background", Pending: true}
}

func pending(err error) bool {
	var fe *FetchError
	return errors.As(err, &fe) && fe.Pending
}

type flight struct {
	done chan struct{}
	val  any
	err  error
}

type cacheEntry struct {
	val   any
	until time.Time
}

type failState struct {
	n     int
	until time.Time
}

// Net is the shared HTTP layer of one Artwork instance.
type Net struct {
	Client *http.Client
	gaps   map[string]int
	// blocked, when set, says that a host must not be contacted (a service switched off in the settings).
	blocked func(host string) bool
	// onLate, when set, is called after a LateMs request's answer arrived in the background and was cached.
	onLate func()
	// closed is set when the finder was replaced (the settings changed): nothing more is sent. A lookup that is
	// still trying title after title would otherwise go on naming the title to services under the old settings,
	// after the user hid it or switched a service off.
	closed atomic.Bool

	mu       sync.Mutex
	cache    map[string]cacheEntry
	order    []string
	inflight map[string]*flight
	slow     map[string]*flight // LateMs requests still going on in the background
	fails    map[string]failState
	next     map[string]time.Time
}

// clearCache drops the cached responses (not the failure breaker or the request spacing).
func (n *Net) clearCache() {
	n.mu.Lock()
	n.cache = map[string]cacheEntry{}
	n.order = nil
	n.mu.Unlock()
}

func newNet(client *http.Client, gaps map[string]int) *Net {
	n := &Net{gaps: gaps, cache: map[string]cacheEntry{}, inflight: map[string]*flight{}, slow: map[string]*flight{}, fails: map[string]failState{}, next: map[string]time.Time{}}
	if client == nil {
		// a redirect to a service that is switched off is not followed either
		client = &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			if n.blocked != nil && n.blocked(req.URL.Host) {
				return errors.New("redirected to a service that is turned off in the privacy settings")
			}
			return nil
		}}
	}
	n.Client = client
	return n
}

func hostOf(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return p.Host
}

func (n *Net) doRequest(ctx context.Context, u string, in reqInit) (*http.Response, error) {
	method := in.Method
	if method == "" {
		method = "GET"
	}
	if n.blocked != nil && n.blocked(hostOf(u)) {
		return nil, &FetchError{Name: "Disabled", Msg: "turned off in the privacy settings"}
	}
	if n.closed.Load() {
		return nil, &FetchError{Name: "Disabled", Msg: "the settings changed"}
	}
	var body io.Reader
	if in.Body != "" {
		body = strings.NewReader(in.Body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, &FetchError{Name: "TypeError", Msg: err.Error()}
	}
	// send a descriptive User-Agent unless the caller sets its own
	req.Header.Set("User-Agent", userAgent)
	for k, v := range in.Headers {
		req.Header.Set(k, v)
	}
	client := n.Client
	if in.NoRedirect {
		c := *client
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &c
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, classify(ctx, err)
	}
	return res, nil
}

func classify(ctx context.Context, err error) error {
	var fe *FetchError
	if errors.As(err, &fe) { // a transport that already names its error (a test transport)
		return fe
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return &FetchError{Name: "TimeoutError", Msg: "The operation was aborted due to timeout"}
	}
	if errors.Is(err, context.Canceled) {
		return &FetchError{Name: "AbortError", Msg: "This operation was aborted"}
	}
	return &FetchError{Name: "TypeError", Msg: "fetch failed"}
}

func (n *Net) reserveGap(host string) {
	gap := n.gaps[host]
	if gap == 0 {
		return
	}
	n.mu.Lock()
	now := time.Now()
	at := n.next[host]
	if at.Before(now) {
		at = now
	}
	n.next[host] = at.Add(time.Duration(gap) * time.Millisecond)
	n.mu.Unlock()
	if d := time.Until(at); d > 0 {
		time.Sleep(d)
	}
}

func (n *Net) fetchOnce(u string, in reqInit) (any, error) {
	n.reserveGap(hostOf(u))
	ms := in.TimeoutMs
	if ms == 0 {
		ms = defaultTimeoutMs
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(ms)*time.Millisecond)
	defer cancel()
	res, err := n.doRequest(ctx, u, in)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if !remote.OK(res.StatusCode) {
		ra, _ := strconv.Atoi(res.Header.Get("Retry-After"))
		return nil, &FetchError{Name: "Error", Msg: fmt.Sprintf("HTTP %d", res.StatusCode), Status: res.StatusCode, RetryAfter: ra}
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxJSONBody))
	if err != nil {
		return nil, classify(ctx, err)
	}
	v, err := parseJSON(string(b))
	if err != nil {
		return nil, &FetchError{Name: "SyntaxError", Msg: err.Error()}
	}
	return v, nil
}

// getJSON fetches and decodes JSON, with caching, de-duplication, one retry and a per-host circuit breaker.
func (n *Net) getJSON(u string, in reqInit) (any, error) {
	method := in.Method
	if method == "" {
		method = "GET"
	}
	key := method + " " + u + " " + in.Body
	n.mu.Lock()
	if hit, ok := n.cache[key]; ok && hit.until.After(time.Now()) {
		n.mu.Unlock()
		return hit.val, nil
	}
	if f, ok := n.inflight[key]; ok {
		n.mu.Unlock()
		<-f.done
		return f.val, f.err
	}
	if f, ok := n.slow[key]; ok { // the same slow request is still going on: wait as long as this one may
		n.mu.Unlock()
		t := time.NewTimer(timeoutOf(in))
		defer t.Stop()
		select {
		case <-f.done:
			return f.val, f.err
		case <-t.C:
			return nil, errPending()
		}
	}
	host := hostOf(u)
	if n.paused(host) {
		n.mu.Unlock()
		return nil, errors.New(host + " is failing; paused")
	}
	fl := &flight{done: make(chan struct{})}
	n.inflight[key] = fl
	n.mu.Unlock()

	val, err := n.fetchRetrying(key, host, u, in)

	n.mu.Lock()
	n.settle(key, host, val, err)
	delete(n.inflight, key)
	fl.val, fl.err = val, err
	n.mu.Unlock()
	close(fl.done)
	return val, err
}

// paused says whether the circuit breaker holds host's requests back; it forgets a pause that is over. n.mu must be
// held.
func (n *Net) paused(host string) bool {
	if f, ok := n.fails[host]; ok && f.n >= breakAfter {
		if f.until.After(time.Now()) {
			return true
		}
		delete(n.fails, host) // the pause is over: start counting again, so one new failure does not trip it at once
	}
	return false
}

// fetchRetrying is the request itself: the first attempt, and one more after a wait when the failure may pass.
func (n *Net) fetchRetrying(key, host, u string, in reqInit) (v any, err error) {
	defer func() {
		if r := recover(); r != nil {
			v, err = nil, errors.New("the answer could not be read") // waiting requests must still be released
		}
	}()
	v, err = n.fetchFirst(key, host, u, in)
	if err != nil {
		var fe *FetchError
		errors.As(err, &fe)
		if !transient(err) || fe.Pending || (in.NoRetryOnTimeout && fe.Status == 0) {
			return nil, err
		}
		wait := retryWait
		if fe.RetryAfter > 0 {
			wait = time.Duration(fe.RetryAfter) * time.Second
		}
		if wait > retryWaitMax {
			wait = retryWaitMax
		}
		time.Sleep(wait)
		v, err = n.fetchOnce(u, in)
		if err != nil {
			return nil, err
		}
	}
	return v, nil
}

func timeoutOf(in reqInit) time.Duration {
	if in.TimeoutMs == 0 {
		return defaultTimeoutMs * time.Millisecond
	}
	return time.Duration(in.TimeoutMs) * time.Millisecond
}

// settle caches an answer, or counts a failure for the breaker (not a request still waiting in the background).
// n.mu must be held.
func (n *Net) settle(key, host string, val any, err error) {
	if err == nil {
		delete(n.fails, host)
		if _, exists := n.cache[key]; !exists {
			if len(n.cache) >= cacheMax && len(n.order) > 0 {
				delete(n.cache, n.order[0])
				n.order = n.order[1:]
			}
			n.order = append(n.order, key)
		}
		n.cache[key] = cacheEntry{val, time.Now().Add(respTTL)}
	} else if transient(err) && !pending(err) {
		c := n.fails[host]
		n.fails[host] = failState{c.n + 1, time.Now().Add(breakFor)}
	}
}

// fetchFirst is the first attempt. With LateMs, an answer that is not there after TimeoutMs is waited for in the
// background (up to LateMs), cached when it comes and announced through onLate; the caller gets errPending.
func (n *Net) fetchFirst(key, host, u string, in reqInit) (any, error) {
	if in.LateMs <= 0 {
		return n.fetchOnce(u, in)
	}
	type answer struct {
		v   any
		err error
	}
	ch := make(chan answer, 1)
	long := in
	long.TimeoutMs = in.LateMs
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- answer{nil, errors.New("the answer could not be read")}
			}
		}()
		v, err := n.fetchOnce(u, long)
		ch <- answer{v, err}
	}()
	t := time.NewTimer(timeoutOf(in))
	defer t.Stop()
	select {
	case a := <-ch:
		return a.v, a.err
	case <-t.C:
	}
	sf := &flight{done: make(chan struct{})}
	n.mu.Lock()
	n.slow[key] = sf
	n.mu.Unlock()
	go func() {
		a := <-ch
		n.mu.Lock()
		n.settle(key, host, a.v, a.err)
		delete(n.slow, key)
		sf.val, sf.err = a.v, a.err
		onLate := n.onLate
		n.mu.Unlock()
		close(sf.done)
		if a.err == nil && onLate != nil {
			onLate()
		}
	}()
	return nil, errPending()
}

// fetchText is a plain GET that returns the body text (used for the wiki pages).
func (n *Net) fetchText(u string, headers map[string]string, timeout time.Duration) (status int, text string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	res, err := n.doRequest(ctx, u, reqInit{Headers: headers})
	if err != nil {
		return 0, "", err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxPageBody))
	if err != nil {
		return 0, "", classify(ctx, err)
	}
	return res.StatusCode, string(b), nil
}

// blockedHostFilter returns a function that reports whether a host belongs to a service switched off in the
// settings (Config.DisabledSources), or nil when none is. It is the last line of defence: the lookups already skip
// disabled services, and this makes sure that no code path can reach one anyway.
func blockedHostFilter(cfg *core.Config) func(host string) bool {
	if len(cfg.DisabledSources) == 0 {
		return nil
	}
	var hosts []string
	for _, s := range core.Sources {
		if cfg.SourceOn(s.ID) {
			continue
		}
		if h := baseHost(s.Base(cfg)); h != "" {
			hosts = append(hosts, strings.ToLower(h))
		}
	}
	if len(hosts) == 0 {
		return nil
	}
	return func(host string) bool {
		host = strings.ToLower(host)
		for _, h := range hosts {
			if host == h || strings.HasSuffix(host, "."+h) {
				return true
			}
		}
		return false
	}
}

// baseHost is the host part of a base URL ("{lang}." placeholders, as in the Wikipedia address, are dropped so that
// every language edition matches).
func baseHost(base string) string {
	s := base
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+len("://"):]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	s = strings.ReplaceAll(s, "{lang}.", "")
	s = strings.ReplaceAll(s, "{lang}", "")
	return strings.Trim(s, ".")
}
