// Package remote holds the shared pieces of the Plex, Stremio and Jellyfin readers.
package remote

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"runtime"
	"sync"
	"time"
)

// RetryFirst is the first wait after a failure of a watcher that reaches a server of its own (Plex, Jellyfin).
const RetryFirst = 5 * time.Second

// RetryMax: a watcher's wait doubles after each failure while it is below this, so from RetryFirst the waits are 5,
// 10, 20, 40, 80 s and 160 s after that.
const RetryMax = 2 * time.Minute

// Backoff is a watcher's wait before its next try after a failure. Each watcher calls Wait, Grow and Reset in its own
// order.
type Backoff struct{ first, wait time.Duration }

// NewBackoff is a Backoff whose wait starts, and starts over, at first.
func NewBackoff(first time.Duration) Backoff { return Backoff{first, first} }

// Wait is the current wait.
func (b *Backoff) Wait() time.Duration { return b.wait }

// Grow doubles the wait while it is below RetryMax.
func (b *Backoff) Grow() {
	if b.wait < RetryMax {
		b.wait *= 2
	}
}

// Reset starts the wait over at its first value.
func (b *Backoff) Reset() { b.wait = b.first }

// LogFunc is where a watcher writes its log lines. A nil LogFunc discards them.
type LogFunc func(level slog.Level, msg string)

// Print writes one line.
func (f LogFunc) Print(level slog.Level, msg string) {
	if f != nil {
		f(level, msg)
	}
}

// Clock is a watcher's time source; a nil Clock is the real time. Tests set one to move time by hand.
type Clock func() time.Time

// Now is the clock's time.
func (c Clock) Now() time.Time {
	if c != nil {
		return c()
	}
	return time.Now()
}

// Base is embedded in a watcher. It keeps the reason the service cannot be followed, which the window shows.
type Base struct {
	mu      sync.Mutex
	problem string
}

// Problem says why the service cannot be followed right now ("" when all is well).
func (b *Base) Problem() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.problem
}

// SetProblem records why the service cannot be followed and logs a warning when the text changes.
func (b *Base) SetProblem(p string, log LogFunc) {
	b.mu.Lock()
	changed := p != b.problem
	b.problem = p
	b.mu.Unlock()
	if changed && p != "" {
		log.Print(slog.LevelWarn, p)
	}
}

// OSName is the operating system as the services are told about it.
func OSName() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	}
	return "Linux"
}

// NoConnection is the wording for a request that did not get through.
const NoConnection = "no connection"

// NetReason words the failures every service reports alike, without the server's address (a failed connection is a
// *url.Error that carries it). It returns "" for any other error.
func NetReason(err error) string {
	var ne net.Error
	switch {
	case errors.As(err, new(*tls.CertificateVerificationError)):
		return "the server's certificate is not trusted (use its http:// address, or give it a valid certificate)"
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		return "no answer in time"
	}
	return ""
}

// Reason says briefly why a request failed, without the server's address (which the window and the log must not
// hold): a failed connection is a *url.Error that carries it. An error that is not a network failure keeps its own
// wording.
func Reason(err error) string {
	if s := NetReason(err); s != "" {
		return s
	}
	if errors.As(err, new(net.Error)) {
		return NoConnection
	}
	return err.Error()
}

// SameOrigin tells whether a redirect stays on the host of the first request and does not drop from https to http.
func SameOrigin(req *http.Request, via []*http.Request) bool {
	return req.URL.Host == via[0].URL.Host && !(via[0].URL.Scheme == "https" && req.URL.Scheme != "https")
}

// NewClient is the HTTP client of the Plex, Stremio and Jellyfin readers. It has no Transport of its own, so every
// request goes through http.DefaultTransport as it is at that moment (internal/conns wraps it at start-up to count
// connections: never set or clone a transport here). A redirect to another host, or from https to http, is refused:
// Go would send the headers that carry a sign-in on to the new address, and a POST body (a key, a password) again on a
// 307 or 308. timeout limits a whole request; 0 means none (an event stream).
func NewClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: sameServer}
}

// maxRedirects is how many redirects a request follows.
const maxRedirects = 10

func sameServer(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return errors.New("too many redirects")
	}
	if !SameOrigin(req, via) {
		return errors.New("the server sent the request to another address")
	}
	return nil
}

// Fetch sends req on c under ctx and reads at most limit bytes of the answer. The response is nil when no answer came;
// otherwise its status and headers are valid (its body is read and closed), also with a read error. What the status
// means is up to the caller.
func Fetch(ctx context.Context, c *http.Client, req *http.Request, limit int64) (*http.Response, []byte, error) {
	res, err := c.Do(req.WithContext(ctx))
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, limit))
	return res, body, err
}

// NewJSONRequest is a request to u with v as its JSON body (nil: none, and no Content-Type). The caller adds its
// service's headers and sends it with Fetch.
func NewJSONRequest(method, u string, v any) (*http.Request, error) {
	var body io.Reader
	if v != nil {
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, u, body)
	if err != nil {
		return nil, err
	}
	if v != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

// OK tells whether an answer's status is a success (2xx).
func OK(status int) bool {
	return status >= 200 && status <= 299
}

// Rank orders what a user plays on several devices at once, as the check orders players: a video that plays (highest),
// then a song that plays, then what is paused. Of two alike the most recent report wins.
func Rank(paused, song bool) int {
	switch {
	case paused:
		return 0
	case song:
		return 1
	}
	return 2
}

// Position is a playback position (ms) moved on by elapsed, never past dur (ms; 0: not known).
func Position(offset int, elapsed time.Duration, dur int) int {
	pos := offset + int(elapsed/time.Millisecond)
	if dur > 0 && pos > dur {
		pos = dur
	}
	return pos
}

// Approval is the part the Plex, Stremio and Jellyfin sign-ins share: a sign-in that waits until the user approves it
// somewhere else (a page in their browser, or a code in a Jellyfin app), checked every few seconds in the background.
// Each sign-in embeds one. Its exported fields are read and written by the embedding sign-in under Mu.
type Approval struct {
	Saving sync.Mutex // held while a finished sign-in is saved, so a sign-out cannot slip in between

	Mu      sync.Mutex // guards the fields below (and the account's own state)
	Waiting bool       // a sign-in waits for the user's approval
	Shown   string     // what the window shows meanwhile: the page to approve it on, or the code
	Problem string     // why the last sign-in did not work
	cancel  context.CancelFunc
	cur     context.Context // the sign-in that owns the state above (nil: none)
}

// approvalCheckEvery is how often a waiting sign-in asks whether it was approved, unless the account sets its own.
const approvalCheckEvery = 2 * time.Second

// Begin starts waiting for an approval of shown, for at most limit; a sign-in still waiting is replaced.
func (a *Approval) Begin(limit time.Duration, shown string) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	a.Mu.Lock()
	if a.cancel != nil {
		a.cancel()
	}
	a.cancel, a.cur, a.Waiting, a.Shown, a.Problem = cancel, ctx, true, shown, ""
	a.Mu.Unlock()
	return ctx, cancel
}

// During registers a sign-in that does not wait for an approval (a password sent to the server): like Begin it
// replaces a sign-in that waits, and a sign-out or a newer sign-in cancels it, but the window shows no waiting.
func (a *Approval) During(limit time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	a.Mu.Lock()
	if a.cancel != nil {
		a.cancel()
	}
	a.cancel, a.cur, a.Waiting, a.Shown = cancel, ctx, false, ""
	a.Mu.Unlock()
	return ctx, cancel
}

// finish ends the wait with problem ("" when it worked), unless the sign-in was cancelled or replaced by a newer one,
// which then owns the state.
func (a *Approval) finish(ctx context.Context, problem string, log func(level slog.Level, msg string)) {
	a.Mu.Lock()
	defer a.Mu.Unlock()
	// Not by the context's error: a sign-in whose time ran out is not "cancelled" by the newer one that replaces it,
	// and would write its "not approved in time" over the newer one's state.
	if a.cur != ctx {
		return
	}
	a.cur = nil
	a.Waiting, a.Shown, a.Problem = false, "", problem
	if problem != "" {
		log(slog.LevelWarn, problem)
	}
}

// End stops a waiting sign-in (Mu held).
func (a *Approval) End() {
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
	a.cur = nil
	a.Waiting, a.Shown = false, ""
}

// StopWaiting cancels a sign-in that waits for approval.
func (a *Approval) StopWaiting() {
	a.Saving.Lock()
	defer a.Saving.Unlock()
	a.Mu.Lock()
	a.End()
	a.Mu.Unlock()
}

// ClearProblem forgets why the last sign-in did not work.
func (a *Approval) ClearProblem() {
	a.Mu.Lock()
	a.Problem = ""
	a.Mu.Unlock()
}

// Poll calls check every interval (two seconds when 0) until it reports done, the time limit passes (the window then
// shows expired) or the sign-in is cancelled. check returns done with the problem to show ("" when it worked).
func (a *Approval) Poll(ctx context.Context, cancel context.CancelFunc, every time.Duration, log func(level slog.Level, msg string),
	expired string, check func() (done bool, problem string)) {
	defer cancel() // ends this sign-in's time limit
	if every <= 0 {
		every = approvalCheckEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				a.finish(ctx, expired, log)
			}
			return
		case <-t.C:
		}
		if done, problem := check(); done {
			a.finish(ctx, problem, log)
			return
		}
	}
}

// Forget is a sign-out's part under the saving lock: it ends a sign-in that still waits for approval, tells the
// service (revoke) and forgets the saved keys (clear), so a sign-in or a renewal finishing at the same moment cannot
// write its token after the sign-out.
func (a *Approval) Forget(clear func() error, revoke func()) error {
	a.Saving.Lock()
	defer a.Saving.Unlock()
	a.Mu.Lock()
	a.End()
	a.Problem = ""
	a.Mu.Unlock()
	revoke()
	return clear()
}

// Save runs fn under the saving lock, unless the sign-in was cancelled meanwhile (signed out, or replaced by a newer
// sign-in): then it reports false and fn does not run.
func (a *Approval) Save(ctx context.Context, fn func() error) (bool, error) {
	a.Saving.Lock()
	defer a.Saving.Unlock()
	if ctx.Err() != nil {
		return false, nil
	}
	return true, fn()
}
