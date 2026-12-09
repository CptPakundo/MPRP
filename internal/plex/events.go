package plex

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/CptPakundo/MPRP/internal/remote"
)

// maxEvent bounds the data of one notification event (several data lines make one).
const maxEvent = 1 << 20

// follow connects and reads the event stream until it ends.
func (w *Watcher) follow(ctx context.Context) error {
	s, token, err := w.server(ctx)
	if err != nil {
		return err
	}
	base, err := w.reach(ctx, s, token)
	if err != nil {
		return err
	}
	// sctx is the stream's own: the headers timer and the silence watchdog end it, and so does returning
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	silence := w.silence()
	res, err := w.open(ctx, sctx, cancel, base, token, silence)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	w.connected(s, base, token)
	alive := watchSilence(sctx, cancel, silence)
	return w.readEvents(ctx, sctx, res.Body, alive)
}

// silence is how long the stream may stay silent, its headers included: streamTimeout unless a test shortened it.
func (w *Watcher) silence() time.Duration {
	if w.limits.stream > 0 {
		return w.limits.stream
	}
	return streamTimeout
}

// open asks base for its play notifications under sctx. The server has the silence limit to send its headers: one that
// takes the connection and never answers would otherwise hold the watcher for good (the stream client has no overall
// time limit), so a timer calls cancel. A refused stream's body is closed here, as nothing will read it.
func (w *Watcher) open(ctx, sctx context.Context, cancel context.CancelFunc, base, token string, silence time.Duration) (*http.Response, error) {
	req, err := http.NewRequestWithContext(sctx, "GET", base+"/:/eventsource/notifications?filters=playing", nil)
	if err != nil {
		return nil, err
	}
	w.Client.header(req, token)
	req.Header.Set("Accept", "text/event-stream")
	headers := time.AfterFunc(silence, cancel)
	res, err := w.Client.stream().Do(req)
	headers.Stop()
	if err != nil {
		if ctx.Err() == nil && sctx.Err() != nil {
			err = context.DeadlineExceeded // the timer ended it, not the caller: word it as a server that did not answer
		}
		return nil, fmt.Errorf("Could not open the Plex server's notifications (%s).", remote.Reason(err))
	}
	if res.StatusCode == http.StatusUnauthorized {
		res.Body.Close()
		return nil, ErrToken
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("The Plex server refused its notifications (HTTP %d).", res.StatusCode)
	}
	return res, nil
}

// connected records the open stream and clears the problem; the log says so only when the address changed, so a
// reconnect to the same server stays quiet.
func (w *Watcher) connected(s Server, base, token string) {
	w.mu.Lock()
	first := w.base != base
	w.conn, w.owned, w.base, w.srvToken = true, s.Owned, base, token
	w.players = map[string]*playback{} // what played before the connection dropped is not known to be playing now
	if w.items == nil {
		w.items = map[string]*Item{}
	}
	w.mu.Unlock()
	w.SetProblem("", w.Log)
	if first {
		w.Log.Print(slog.LevelInfo, "Following the Plex server"+quoted(s.Name)+".")
	}
}

// watchSilence reopens a stream that goes quiet (the server pings every few seconds): it calls cancel when silence
// passes without a send on the channel it returns. It ends with sctx, so cancel also ends it.
func watchSilence(sctx context.Context, cancel context.CancelFunc, silence time.Duration) chan<- struct{} {
	alive := make(chan struct{}, 1)
	go func() {
		t := time.NewTimer(silence)
		defer t.Stop()
		for {
			select {
			case <-sctx.Done():
				return
			case <-alive:
				if !t.Stop() {
					<-t.C
				}
				t.Reset(silence)
			case <-t.C:
				cancel()
				return
			}
		}
	}()
	return alive
}

// readEvents reads the stream's Server-Sent Events, telling the watchdog of every line, until the stream ends. An end
// the caller asked for (ctx) is no error; any other is, and the caller reconnects.
func (w *Watcher) readEvents(ctx, sctx context.Context, body io.Reader, alive chan<- struct{}) error {
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, eventLineStart), eventLineMax)
	event, data := "", ""
	for sc.Scan() {
		select {
		case alive <- struct{}{}:
		default:
		}
		line := sc.Text()
		switch {
		case line == "":
			if event == "playing" && data != "" {
				w.handle(sctx, data)
			}
			event, data = "", ""
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "data:"):
			if data != "" {
				data += "\n" // several data lines make one message
			}
			data += strings.TrimPrefix(line[5:], " ")
			if len(data) > maxEvent {
				// data lines with no blank line after them would grow for ever; the caller reconnects
				return errors.New("The Plex server sent a notification that is too large; reconnecting.")
			}
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	return errors.New("The Plex server closed its notifications; reconnecting.")
}

// stream is the HTTP client for the long-lived event stream: the same transport, but no overall time limit.
func (c *Client) stream() *http.Client {
	h := *c.http()
	h.Timeout = 0
	return &h
}
