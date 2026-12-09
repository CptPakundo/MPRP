package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/jsonx"
	"github.com/CptPakundo/MPRP/internal/server"
	"github.com/CptPakundo/MPRP/internal/store"
	"github.com/CptPakundo/MPRP/internal/winsys"
)

// Time limits of the sign-ins (Plex, Stremio, Jellyfin).
const (
	// serviceRequestWait is how long one request to the service (a sign-in code or link, a server list, a token renewal) may take.
	serviceRequestWait = 15 * time.Second
	// signOutWait is how long telling a service about a sign-out may take; the sign-in is forgotten here anyway.
	signOutWait = 5 * time.Second
	// plexSignInLimit is how long a Plex sign-in waits for approval: plex.tv's codes last 30 minutes.
	plexSignInLimit = 30 * time.Minute
	// stremioSignInLimit is how long a Stremio sign-in waits for approval.
	stremioSignInLimit = 15 * time.Minute
	// jellyfinSignInLimit is how long a Quick Connect sign-in waits for approval: Jellyfin forgets a code after 10 minutes.
	jellyfinSignInLimit = 10 * time.Minute
	// approvalCheckEvery is how often a waiting sign-in asks whether it was approved, unless the account sets its own.
	approvalCheckEvery = 2 * time.Second
)

// approval is the part the Plex, Stremio and Jellyfin sign-ins share: a sign-in that waits until the user approves it
// somewhere else (a page in their browser, or a code in a Jellyfin app), checked every few seconds in the background.
type approval struct {
	saving sync.Mutex // held while a finished sign-in is saved, so a sign-out cannot slip in between

	mu      sync.Mutex // guards the fields below (and the account's own state)
	waiting bool       // a sign-in waits for the user's approval
	shown   string     // what the window shows meanwhile: the page to approve it on, or the code
	problem string     // why the last sign-in did not work
	cancel  context.CancelFunc
	cur     context.Context // the sign-in that owns the state above (nil: none)
}

// begin starts waiting for an approval of shown, for at most limit; a sign-in still waiting is replaced.
func (a *approval) begin(limit time.Duration, shown string) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	a.mu.Lock()
	if a.cancel != nil {
		a.cancel()
	}
	a.cancel, a.cur, a.waiting, a.shown, a.problem = cancel, ctx, true, shown, ""
	a.mu.Unlock()
	return ctx, cancel
}

// during registers a sign-in that does not wait for an approval (a password sent to the server): like begin it
// replaces a sign-in that waits, and a sign-out or a newer sign-in cancels it, but the window shows no waiting.
func (a *approval) during(limit time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	a.mu.Lock()
	if a.cancel != nil {
		a.cancel()
	}
	a.cancel, a.cur, a.waiting, a.shown = cancel, ctx, false, ""
	a.mu.Unlock()
	return ctx, cancel
}

// finish ends the wait with problem ("" when it worked), unless the sign-in was cancelled or replaced by a newer one,
// which then owns the state.
func (a *approval) finish(ctx context.Context, problem string, log func(level slog.Level, msg string)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	// Not by the context's error: a sign-in whose time ran out is not "cancelled" by the newer one that replaces it,
	// and would write its "not approved in time" over the newer one's state.
	if a.cur != ctx {
		return
	}
	a.cur = nil
	a.waiting, a.shown, a.problem = false, "", problem
	if problem != "" {
		log(slog.LevelWarn, problem)
	}
}

// end stops a waiting sign-in (a.mu held).
func (a *approval) end() {
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
	a.cur = nil
	a.waiting, a.shown = false, ""
}

// stopWaiting cancels a sign-in that waits for approval.
func (a *approval) stopWaiting() {
	a.saving.Lock()
	defer a.saving.Unlock()
	a.mu.Lock()
	a.end()
	a.mu.Unlock()
}

func (a *approval) clearProblem() {
	a.mu.Lock()
	a.problem = ""
	a.mu.Unlock()
}

// poll calls check every interval (two seconds when 0) until it reports done, the time limit passes (the window then
// shows expired) or the sign-in is cancelled. check returns done with the problem to show ("" when it worked).
func (a *approval) poll(ctx context.Context, cancel context.CancelFunc, every time.Duration, log func(level slog.Level, msg string),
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

// signOutWith is a sign-out: under the saving lock it ends a sign-in that still waits for approval, tells the service
// (revoke) and forgets keys, so a sign-in or a renewal finishing at the same moment cannot write its token after the
// sign-out; then the engine follows and done is logged.
func (a *approval) signOutWith(st *store.Store, eng *engine.Engine, log func(level slog.Level, msg string), keys []string,
	revoke func(), done string) error {
	if err := a.forget(st, keys, revoke); err != nil {
		return err
	}
	applySettings(st, eng)
	log(slog.LevelInfo, done)
	return nil
}

// forget is signOutWith's part under the saving lock.
func (a *approval) forget(st *store.Store, keys []string, revoke func()) error {
	a.saving.Lock()
	defer a.saving.Unlock()
	a.mu.Lock()
	a.end()
	a.problem = ""
	a.mu.Unlock()
	revoke()
	return st.SetHidden(keys, map[string]any{})
}

// save runs fn under the saving lock, unless the sign-in was cancelled meanwhile (signed out, or replaced by a newer
// sign-in): then it reports false and fn does not run.
func (a *approval) save(ctx context.Context, fn func() error) (bool, error) {
	a.saving.Lock()
	defer a.saving.Unlock()
	if ctx.Err() != nil {
		return false, nil
	}
	return true, fn()
}

// openPage opens u with open, or in the default browser when open is nil (tests replace the browser).
func openPage(open func(string) bool, u string) {
	if open == nil {
		open = winsys.OpenURL
	}
	open(u)
}

// installIDBytes is how many random bytes an install's id has (it is shown as twice as many hex characters).
const installIDBytes = 16

// installID is this install's identifier towards a service (the setting key; current is its saved value), made once.
// It outlives a sign-out, so signing in again is the same device to the service.
func installID(st *store.Store, key, current string) (string, error) {
	if current != "" {
		return current, nil
	}
	b := make([]byte, installIDBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	id := hex.EncodeToString(b)
	return id, st.SetHidden([]string{key}, map[string]any{key: id})
}

// account is what the app needs from each sign-in: the window's endpoints, the quit and Restore defaults.
type account interface {
	state() map[string]any
	stopWaiting()
	signOut() error
	revoke() // ends the saved sign-in at the service, when there is one and it answers
}

// namedAccount is a sign-in under the name the window calls it by (the <name> of its endpoints).
type namedAccount struct {
	name string
	account
}

// accounts are the sign-ins under the names the window calls them by, in the window's order.
func (a *app) accounts() []namedAccount {
	return []namedAccount{{"plex", a.plex}, {"stremio", a.stremio}, {"jellyfin", a.jellyfin}}
}

// signOutAll is the accounts half of Restore defaults: it stops every sign-in that waits for approval, so none can save
// a token after the reset, then tells each service. The keys themselves go with the settings (store.Reset).
func (a *app) signOutAll() {
	for _, acc := range a.accounts() {
		acc.stopWaiting()
	}
	for _, acc := range a.accounts() {
		acc.revoke()
	}
}

// addAccount adds the endpoints every sign-in has: <name> (what the window shows), <name>-cancel and <name>-signout.
func addAccount(h map[string]server.Handler, name string, a account) {
	h[name] = server.Handler{Get: true, Fn: func(*jsonx.Obj) (any, error) { return a.state(), nil }}
	h[name+"-cancel"] = server.Handler{Fn: func(*jsonx.Obj) (any, error) { a.stopWaiting(); return a.state(), nil }}
	h[name+"-signout"] = server.Handler{Fn: func(*jsonx.Obj) (any, error) {
		if err := a.signOut(); err != nil {
			return nil, err
		}
		return a.state(), nil
	}}
}
