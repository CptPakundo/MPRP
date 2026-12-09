package engine_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/engine"
)

// holdLookups serves the fake MPC-HC and holds every other request (the cover lookup) until release is closed; held
// is closed when the first one arrives.
type holdLookups struct {
	next    http.RoundTripper
	held    chan struct{}
	release chan struct{}
	once    sync.Once
}

func (h *holdLookups) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.HasPrefix(req.URL.Host, "127.0.0.1") || strings.HasPrefix(req.URL.Host, "localhost") {
		return h.next.RoundTrip(req)
	}
	h.once.Do(func() { close(h.held) })
	<-h.release // not the request's context: the lookup must outlast the settings change
	return nil, fmt.Errorf("no network in this test")
}

// Hide title is switched on while a check is still looking up the cover: that check read the settings before, and
// what it built holds the title. sendUpdate must drop it (the settings changed since), and the hidden status follows.
func TestTitleIsNotSentWhenHideTitleIsSwitchedOnDuringTheLookup(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		h := &holdLookups{next: transportFor(t), held: make(chan struct{}), release: make(chan struct{})}
		m := newMPC(t)
		e, d, _ := newTestEngine(t, withPort(m.port), func(cfg *core.Config, o *engine.Options) {
			cfg.ShowArtwork = true
			o.HTTPClient = &http.Client{Transport: h}
		})
		e.Start()
		select {
		case <-h.held:
		case <-time.After(6 * time.Second):
			t.Fatal("the cover lookup never started")
		}
		if n := len(d.list()); n != 0 {
			t.Fatalf("%d message(s) sent before the lookup ended", n)
		}
		cfg := e.Config()
		cfg.HideTitle = true
		e.ApplySettings(cfg)
		close(h.release)

		eventually(t, "the hidden status arrives", func() bool {
			l := d.list()
			if len(l) == 0 {
				return false
			}
			b, _ := json.Marshal(l[len(l)-1])
			return strings.Contains(strings.ToLower(string(b)), "watching a video")
		})
		time.Sleep(500 * time.Millisecond) // a late send of the old status would land by now
		for i, msg := range d.list() {
			b, _ := json.Marshal(msg)
			if js := strings.ToLower(string(b)); strings.Contains(js, "show") || strings.Contains(js, "s01e01") {
				t.Errorf("message %d holds the title: %s", i, b)
			}
		}
	})
}
