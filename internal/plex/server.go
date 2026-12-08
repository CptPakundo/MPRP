package plex

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/CptPakundo/MPRP/internal/remote"
)

// server picks the server to follow and the token it is given.
func (w *Watcher) server(ctx context.Context) (Server, string, error) {
	var s Server
	if w.Address != "" && w.Server == "" {
		s = Server{} // a fixed address with no server chosen: take whatever answers there
	} else {
		var err error
		if s, err = w.find(ctx); err != nil {
			if w.Address == "" || errors.Is(err, ErrToken) {
				return Server{}, "", err
			}
			s = Server{ID: w.Server} // plex.tv is unreachable, but the address is known
		}
	}
	// the account's token is only for the user's own server or the address they set: a shared server gets the token
	// plex.tv made for it, so a friend's server (or whoever took it over) never holds the account's sign-in
	token := s.Token
	if token == "" {
		if !s.Owned && w.Address == "" {
			return Server{}, "", fmt.Errorf("plex.tv gave no sign-in for the shared Plex server%s. Sign out of Plex and in again (Players > Plex).", quoted(s.Name))
		}
		token = w.Token
	}
	return s, token, nil
}

// find looks up the server on plex.tv: its addresses, whether the user owns it, and the token for it.
func (w *Watcher) find(ctx context.Context) (Server, error) {
	wait := lookupTimeout
	if w.limits.lookup > 0 {
		wait = w.limits.lookup
	}
	lctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	list, err := w.Client.Servers(lctx, w.Token)
	if err != nil {
		if errors.Is(err, ErrToken) {
			return Server{}, err
		}
		return Server{}, fmt.Errorf("Could not ask plex.tv for your Plex servers (%s).", remote.Reason(err))
	}
	for _, s := range list {
		if w.Server == "" || s.ID == w.Server {
			return s, nil
		}
	}
	if w.Server == "" {
		return Server{}, errors.New("Your Plex account has no server to follow.")
	}
	return Server{}, errors.New("The chosen Plex server is no longer in your Plex account. Choose another one (Players > Plex).")
}

// reach finds an address of the server that answers as that server. The token goes only to an address that has
// shown it is that server: /identity is asked without it (a Plex server answers it to anyone), since a local address
// from plex.tv's list can belong to another computer on another network. A server that wants a sign-in even there
// gets the token only at an https address (a plex.direct certificate is the server's own) or the address the user set.
func (w *Watcher) reach(ctx context.Context, s Server, token string) (string, error) {
	addrs := s.Addresses()
	if w.Address != "" {
		addrs = []string{strings.TrimRight(w.Address, "/")}
	}
	for _, a := range addrs {
		var id struct {
			MediaContainer struct {
				MachineIdentifier string `json:"machineIdentifier"`
			} `json:"MediaContainer"`
		}
		c, cancel := context.WithTimeout(ctx, identityWait)
		_, err := w.Client.getJSON(c, "GET", a+"/identity", "", &id)
		if errors.Is(err, ErrToken) && (w.Address != "" || strings.HasPrefix(a, "https://")) {
			_, err = w.Client.getJSON(c, "GET", a+"/identity", token, &id)
		}
		cancel()
		if err == nil && (s.ID == "" || id.MediaContainer.MachineIdentifier == s.ID) {
			return a, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	if w.Address != "" {
		return "", fmt.Errorf("The Plex server%s does not answer at the address set in Players > Plex server address.", quoted(s.Name))
	}
	return "", fmt.Errorf("Could not reach the Plex server%s. Is it running, and can this computer reach it?", quoted(s.Name))
}

// quoted is "\"name\"" (or nothing): server names can be personal, and the diagnostics leave out what is quoted.
func quoted(name string) string {
	if name == "" {
		return ""
	}
	return ` "` + name + `"`
}
