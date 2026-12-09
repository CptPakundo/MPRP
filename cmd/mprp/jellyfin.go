package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/jellyfin"
	"github.com/CptPakundo/MPRP/internal/remote"
	"github.com/CptPakundo/MPRP/internal/store"
)

// jellyfinSignIn are the settings the Jellyfin / Emby sign-in writes and a sign-out forgets; jellyfinDevice, this
// install's id towards the server, is kept beside them.
var jellyfinSignIn = []string{"jellyfinAddress", "jellyfinToken", "jellyfinUser", "jellyfinUserName", "jellyfinServerName", "jellyfinProduct"}

// jellyfinAccount drives the Jellyfin / Emby sign-in: the user types their server's address, then approves a Quick
// Connect code in a Jellyfin app they are signed in to, or (Emby, or Quick Connect off) types their user name and
// password. Only the server's token is kept, never the password. While a code waits, Approval.Shown is the code.
type jellyfinAccount struct {
	remote.Approval
	st    *store.Store
	eng   *engine.Engine
	log   func(level slog.Level, msg string)
	every time.Duration // how often a Quick Connect code is checked (0 = every two seconds)

	// guarded by Approval.Mu
	password bool // the server wants a user name and password (no Quick Connect)
	found    *jellyfin.Server
	address  string // the address the sign-in is for (as found: Emby may need /emby)
}

// state is what the window shows. The token never leaves the program.
func (j *jellyfinAccount) state() map[string]any {
	cfg := j.st.Config()
	j.Mu.Lock()
	defer j.Mu.Unlock()
	s := map[string]any{"signedIn": cfg.JellyfinToken != "", "user": cfg.JellyfinUserName, "server": cfg.JellyfinServerName,
		"product": cfg.JellyfinProduct, "address": cfg.JellyfinAddress, "waiting": j.Waiting, "code": j.Shown,
		"password": j.password, "problem": j.Problem}
	if j.found != nil && cfg.JellyfinToken == "" {
		s["server"], s["product"], s["address"] = j.found.Name, j.found.Product, j.address
	}
	return s
}

func (j *jellyfinAccount) client(base string) (*jellyfin.Client, error) {
	id, err := installID(j.st, "jellyfinDevice", j.st.Config().JellyfinDevice)
	if err != nil {
		return nil, err
	}
	return &jellyfin.Client{Base: base, DeviceID: id, Version: version}, nil
}

// signIn finds the server at the address and starts a Quick Connect sign-in; a server without Quick Connect asks for
// a user name and password instead (the state says so).
func (j *jellyfinAccount) signIn(address string) (map[string]any, error) {
	j.StopWaiting()
	base, err := jellyfin.Address(address)
	if err != nil {
		return nil, err
	}
	c, err := j.client(base)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), serviceRequestWait)
	defer cancel()
	srv, err := c.Find(ctx)
	if err != nil {
		if errors.Is(err, jellyfin.ErrNotServer) {
			return nil, errors.New("That address answers, but not as a Jellyfin or Emby server. Check the address and port (Jellyfin and Emby use 8096 unless changed).")
		}
		return nil, fmt.Errorf("Could not reach a server at that address (%s). Check the address, and that the server is running.", jellyfin.Reason(err))
	}
	j.Mu.Lock()
	j.found, j.address, j.Problem, j.password = srv, c.Base, "", srv.Product == "Emby"
	j.Mu.Unlock()
	if srv.Product == "Emby" {
		return j.state(), nil
	}
	p, err := c.StartQuickConnect(ctx)
	if err != nil {
		j.Mu.Lock()
		j.password = true // Quick Connect is off on this server
		j.Mu.Unlock()
		if !errors.Is(err, jellyfin.ErrNoQuickConnect) {
			j.log(slog.LevelWarn, "Jellyfin's Quick Connect did not answer ("+jellyfin.Reason(err)+"); asking for a password instead.")
		}
		return j.state(), nil
	}
	wctx, wcancel := j.Begin(jellyfinSignInLimit, p.Code)
	incomplete := 0
	engine.Go(j.log, "The Quick Connect sign-in", func() {
		j.Poll(wctx, wcancel, j.every, j.log, "The Quick Connect code was not approved in time. Press Sign in to try again.",
			func() (bool, string) { return j.check(wctx, c, p, &incomplete) })
	})
	j.log(slog.LevelInfo, "Waiting for the Jellyfin Quick Connect code to be approved.")
	return j.state(), nil
}

// incompleteLimit is how many "incomplete" answers in a row end a Quick Connect sign-in as failed.
const incompleteLimit = 3

// check asks the server whether the Quick Connect code was approved; once it is, the sign-in is saved.
func (j *jellyfinAccount) check(ctx context.Context, c *jellyfin.Client, p *jellyfin.Pending, incomplete *int) (done bool, problem string) {
	a, err := c.CheckQuickConnect(ctx, p)
	if errors.Is(err, jellyfin.ErrExpired) {
		return true, "The Quick Connect code expired. Press Sign in to try again."
	}
	if errors.Is(err, jellyfin.ErrIncomplete) {
		if *incomplete++; *incomplete >= incompleteLimit {
			return true, "Sign-in failed: " + err.Error() + ". Press Sign in to try again."
		}
		return false, ""
	}
	if err != nil || a == nil {
		return false, "" // not approved yet (or the server did not answer this time)
	}
	saved, err := j.Save(ctx, func() error {
		j.Mu.Lock()
		srv := j.found
		j.Mu.Unlock()
		return j.keep(c, srv, a)
	})
	if saved && err != nil {
		return true, "Could not save the sign-in: " + err.Error()
	}
	return true, ""
}

// signInPassword signs in with a user name and password at the address found by signIn (or a new one).
func (j *jellyfinAccount) signInPassword(address, user, password string) (map[string]any, error) {
	if user == "" {
		return nil, errors.New("Enter your user name.")
	}
	base, err := jellyfin.Address(address)
	if err != nil {
		return nil, err
	}
	c, err := j.client(base)
	if err != nil {
		return nil, err
	}
	// Only a Quick Connect that is waiting ends here: StopWaiting would also forget the server found and the password
	// form, and after a wrong password the box would fall back to the address form. This sign-in takes its place, so
	// a sign-out, Cancel or a newer sign-in ends it too, and nothing of it is saved after that.
	ctx, cancel := j.During(serviceRequestWait)
	defer cancel()
	srv, err := c.Find(ctx)
	if err != nil {
		return nil, fmt.Errorf("Could not reach a server at that address (%s).", jellyfin.Reason(err))
	}
	a, err := c.SignIn(ctx, user, password)
	if errors.Is(err, jellyfin.ErrLogin) {
		return nil, errors.New("The server refused that user name or password.")
	} else if err != nil {
		return nil, fmt.Errorf("Could not sign in (%s).", jellyfin.Reason(err))
	}
	if saved, err := j.Save(ctx, func() error { return j.keep(c, srv, a) }); err != nil {
		return nil, errors.New("Could not save the sign-in: " + err.Error())
	} else if !saved {
		return nil, errors.New("The sign-in was cancelled.")
	}
	j.ClearProblem()
	return j.state(), nil
}

// keep saves the sign-in and starts following the server.
func (j *jellyfinAccount) keep(c *jellyfin.Client, srv *jellyfin.Server, a *jellyfin.Auth) error {
	err := j.st.SetHidden(append(jellyfinSignIn, "jellyfinDevice"), map[string]any{"jellyfinAddress": c.Base, "jellyfinToken": a.Token,
		"jellyfinUser": a.UserID, "jellyfinUserName": a.UserName, "jellyfinServerName": srv.Name, "jellyfinProduct": srv.Product,
		"jellyfinDevice": c.DeviceID})
	if err != nil {
		return err
	}
	j.Mu.Lock()
	j.found, j.address, j.password = nil, "", false
	j.Mu.Unlock()
	applySettings(j.st, j.eng)
	j.log(slog.LevelInfo, "Signed in to "+srv.Product+".")
	return nil
}

// StopWaiting cancels a sign-in that waits for approval, and forgets a server found for a sign-in.
func (j *jellyfinAccount) StopWaiting() {
	j.Saving.Lock()
	defer j.Saving.Unlock()
	j.Mu.Lock()
	j.End()
	j.password, j.found, j.address = false, nil, ""
	j.Mu.Unlock()
}

// revoke ends the saved sign-in's session on the server, when there is one and the server answers (signing out, and
// Restore defaults, which forgets the sign-in).
func (j *jellyfinAccount) revoke() {
	cfg := j.st.Config()
	if cfg.JellyfinToken == "" || cfg.JellyfinAddress == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), signOutWait)
	defer cancel()
	c := &jellyfin.Client{Base: cfg.JellyfinAddress, DeviceID: cfg.JellyfinDevice, Version: version}
	sc, err := c.Upgraded(ctx) // the token goes only to an address that was checked
	if err == nil {
		err = sc.SignOut(ctx, cfg.JellyfinToken)
	}
	if err != nil && !errors.Is(err, jellyfin.ErrToken) {
		j.log(slog.LevelWarn, "The server did not confirm the sign-out ("+jellyfin.Reason(err)+"); the sign-in is forgotten here anyway.")
	}
}

// signOut ends the session on the server (when it answers) and forgets the sign-in.
func (j *jellyfinAccount) signOut() error {
	product := j.st.Config().JellyfinProduct // read before the sign-in is forgotten
	if product == "" {
		product = "Jellyfin"
	}
	return signOutWith(&j.Approval, j.st, j.eng, j.log, jellyfinSignIn, j.revoke, "Signed out of "+product+".")
}
