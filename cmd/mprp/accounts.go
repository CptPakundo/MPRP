package main

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"time"

	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/jsonx"
	"github.com/CptPakundo/MPRP/internal/remote"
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
)

// signOutWith is a sign-out: under the saving lock it ends a sign-in that still waits for approval, tells the service
// (revoke) and forgets keys, so a sign-in or a renewal finishing at the same moment cannot write its token after the
// sign-out; then the engine follows and done is logged.
func signOutWith(a *remote.Approval, st *store.Store, eng *engine.Engine, log func(level slog.Level, msg string), keys []string,
	revoke func(), done string) error {
	if err := a.Forget(func() error { return st.SetHidden(keys, map[string]any{}) }, revoke); err != nil {
		return err
	}
	applySettings(st, eng)
	log(slog.LevelInfo, done)
	return nil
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
	StopWaiting()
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
		acc.StopWaiting()
	}
	for _, acc := range a.accounts() {
		acc.revoke()
	}
}

// addAccount adds the endpoints every sign-in has: <name> (what the window shows), <name>-cancel and <name>-signout.
func addAccount(h map[string]server.Handler, name string, a account) {
	h[name] = server.Handler{Get: true, Fn: func(*jsonx.Obj) (any, error) { return a.state(), nil }}
	h[name+"-cancel"] = server.Handler{Fn: func(*jsonx.Obj) (any, error) { a.StopWaiting(); return a.state(), nil }}
	h[name+"-signout"] = server.Handler{Fn: func(*jsonx.Obj) (any, error) {
		if err := a.signOut(); err != nil {
			return nil, err
		}
		return a.state(), nil
	}}
}
