// Package remotetest is a fake server for the tests of the readers that sign in to a server: one made-up host name that
// answers on both http and https, as a server at the default ports does (remote.SameOrigin compares the port, so two
// local servers could not stand for it), and that can redirect from http to https. It records every request, and
// which of them carried a secret over plain http.
package remotetest

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/remote"
)

// Host is the made-up server name; a request to it goes to the Site's server, on either scheme.
const Host = "media.test"

// schemeHeader tells the Site's server which scheme the client asked for.
const schemeHeader = "X-Remotetest-Scheme"

// Request is one request the server got.
type Request struct {
	Scheme string // what the client asked for: "http" or "https"
	Method string
	Path   string
	Leaked bool // it carried one of the Site's Secrets
}

// Site is the fake server.
type Site struct {
	// Secrets are texts that must never travel over http (a password, a token): a request carrying one is recorded as
	// Leaked. Set them before the first request.
	Secrets []string

	srv      *httptest.Server
	base     *http.Transport // reaches the server; not http.DefaultTransport, which a test may replace with Transport
	mu       sync.Mutex
	reqs     []Request
	redirect int
	noTLS    bool // https does not answer
}

// New starts the server. A request over http is answered with a redirect to https, with that status (0: none, and the
// handler answers it as it does a request over https).
func New(t *testing.T, h http.Handler, redirect int) *Site {
	s := &Site{redirect: redirect, base: &http.Transport{}}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme := r.Header.Get(schemeHeader)
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		redirect, noTLS := s.mode()
		s.record(Request{Scheme: scheme, Method: r.Method, Path: r.URL.Path, Leaked: s.carries(r, body)})
		if scheme == "http" && redirect != 0 {
			http.Redirect(w, r, "https://"+Host+r.URL.RequestURI(), redirect)
			return
		}
		if scheme == "https" && noTLS {
			panic(http.ErrAbortHandler) // the connection is cut
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { s.base.CloseIdleConnections(); s.srv.Close() })
	return s
}

// Change sets anew how the server answers: the redirect as in New, and whether https answers at all.
func (s *Site) Change(redirect int, https bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.redirect, s.noTLS = redirect, !https
}

func (s *Site) mode() (redirect int, noTLS bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.redirect, s.noTLS
}

func (s *Site) record(r Request) { s.mu.Lock(); s.reqs = append(s.reqs, r); s.mu.Unlock() }

func (s *Site) carries(r *http.Request, body []byte) bool {
	text := r.URL.RequestURI() + string(body)
	for k, v := range r.Header {
		text += k + strings.Join(v, ",")
	}
	for _, secret := range s.Secrets {
		if strings.Contains(text, secret) {
			return true
		}
	}
	return false
}

// Requests are all the requests so far, in order.
func (s *Site) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.reqs...)
}

// PlainLeaks are the requests over http that carried a secret: there must be none.
func (s *Site) PlainLeaks() []Request {
	var out []Request
	for _, r := range s.Requests() {
		if r.Scheme == "http" && r.Leaked {
			out = append(out, r)
		}
	}
	return out
}

// Transport sends a request to Host to the server, on either scheme. Set it as http.DefaultTransport where a client
// is made without one.
func (s *Site) Transport() http.RoundTripper { return transport{s} }

// Client is the readers' own client (remote.NewClient: same-origin redirects only) on that transport.
func (s *Site) Client() *http.Client {
	c := remote.NewClient(10 * time.Second)
	c.Transport = s.Transport()
	return c
}

type transport struct{ s *Site }

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	u, _ := url.Parse(t.s.srv.URL)
	out := r.Clone(r.Context())
	out.URL.Scheme, out.URL.Host, out.Host = "http", u.Host, ""
	out.Header.Set(schemeHeader, r.URL.Scheme)
	res, err := t.s.base.RoundTrip(out)
	if res != nil {
		res.Request = r // as a real transport does: the request that was answered, with the address that was asked
	}
	return res, err
}
