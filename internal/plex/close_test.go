package plex

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// closeRecorder is a response body that records whether it was closed.
type closeRecorder struct {
	io.ReadCloser
	closed atomic.Bool
}

func (c *closeRecorder) Close() error {
	c.closed.Store(true)
	return c.ReadCloser.Close()
}

// The event stream's body is closed by the time follow returns, however the stream ends: a body left open holds its
// connection, and the watcher reconnects for as long as it runs.
func TestStreamBodyIsClosed(t *testing.T) {
	for _, c := range []struct {
		name   string
		answer func(r *http.Request) *http.Response
		stop   time.Duration // when the caller ends follow (0: it ends by itself)
		want   error         // the error follow ends with, by errors.Is (nil: see text)
		text   string        // else the error's whole text ("": no error)
	}{
		{name: "the sign-in is refused", answer: func(r *http.Request) *http.Response { return respond(r, http.StatusUnauthorized, "") },
			want: ErrToken},
		{name: "the server answers with an error", answer: func(r *http.Request) *http.Response { return respond(r, http.StatusInternalServerError, "") },
			text: "The Plex server refused its notifications (HTTP 500)."},
		{name: "the stream ends", answer: func(r *http.Request) *http.Response { return eventStream(r, sec(10), true) },
			text: streamClosed},
		{name: "the watcher is stopped", answer: func(r *http.Request) *http.Response { return eventStream(r, 0, true) },
			stop: sec(10)},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var body *closeRecorder
				w := &Watcher{Token: "sample-token", Address: fakeServerBase}
				newBench(t, w, func(r *http.Request) (*http.Response, error) {
					if r.URL.Path == identityPath {
						return respond(r, http.StatusOK, sampleIdentity), nil
					}
					res := c.answer(r)
					body = &closeRecorder{ReadCloser: res.Body}
					res.Body = body
					return res, nil
				})
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				done := make(chan error, 1)
				go func() { done <- w.follow(ctx) }()
				if c.stop > 0 {
					time.Sleep(c.stop)
					cancel()
				}
				err := <-done
				switch {
				case c.want != nil && !errors.Is(err, c.want):
					t.Errorf("follow: %v; want %v", err, c.want)
				case c.want == nil && c.text == "" && err != nil:
					t.Errorf("follow: %v; want no error", err)
				case c.text != "" && (err == nil || err.Error() != c.text):
					t.Errorf("follow: %v; want %q", err, c.text)
				}
				if body == nil {
					t.Fatal("the event stream was not asked for")
				}
				if !body.closed.Load() {
					t.Error("the event stream's body is still open after follow returned")
				}
			})
		})
	}
}
