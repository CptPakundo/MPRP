package engine_test

import (
	"io"
	"net/http"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/CptPakundo/MPRP/internal/discord"
)

// inBubble runs a test's body in a testing/synctest bubble: the bubble's clock is fake, and it moves on only when
// every goroutine of the test (the engine's included) is blocked, so a wait takes no real time and "nothing was sent
// for N" is exact (N/25 ms checks on every machine). The bubble gets a network of its own (netFor, clientFor,
// transportFor give a test its network; outside a bubble they give the shared memNet), and newTestEngine has the
// engine's Discord client dial the fake Discord on it (discord.Client.Dial) instead of a real pipe.
//
// A test goes in a bubble when every fake it uses lives on that network. These stay on the real clock, the first three
// groups because a goroutine blocked in real I/O or on a sync.Mutex is not "durably blocked", so the fake clock would
// never move:
//   - a player's real pipe or socket (newFakeMpv): TestMpvPauseShowsAtOnce, TestIinaNamedAsItself, TestMpvOverItsPipe,
//     TestWebInterfaceWinsOverPipes, TestPlayingPlayerWinsOverIdleOnes, TestPlayingPlayerWinsOverPausedOne,
//     TestMusicIsListening, TestMpcQtPipePreferredOverItsWebPage, TestPotPlayerInThePlayerOrder,
//     TestVLCInThePlayerOrder; Kodi's notification port (TestKodiPauseShowsAtOnce); MPRIS events on a fake D-Bus
//     (TestMPRISPauseShowsAtOnce);
//   - Discord on a real pipe, which keeps the real wire tested: TestDiscordLateAndReconnect (Discord starts later),
//     TestStopDoesNotHangOnAStuckDiscord (a pipe that stops reading);
//   - a fake that waits on a sync.Mutex the test holds (TestSettingsChangedDuringACheckGoOut);
//   - resting with a fake Discord (Options.MayRest: TestRestWhileDiscordIsClosed, TestRemotesStopWhileResting): the
//     engine looks for Discord's endpoint with pipe.Exists, which only a real pipe answers (with Options.NewDiscord
//     set, as newTestEngine sets it in a bubble, Discord always counts as running);
//   - a late answer after a shortened discord.RequestTimeout (TestStatusClearedAfterALateAnswer): the bubble's
//     connection is a net.Pipe, which takes a write only when the other end reads, so the engine's next request
//     times out while the fake Discord still holds back its answer, and the connection is dropped; a real pipe
//     buffers the request, as the test needs.
//
// A parallel test keeps t.Parallel() first, outside the bubble; inside, everything uses the bubble's t. t.Run cannot be
// called in a bubble: a test with subtests has the bubble inside each subtest. Tests that start no engine and wait
// for nothing (TestEverySettingHasAReach, TestSettingsReachWhatReadsThem) need none.
func inBubble(t *testing.T, f func(t *testing.T)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		n := newMemNetwork()
		tr := &http.Transport{DialContext: n.dial, MaxIdleConns: 100, IdleConnTimeout: 90 * time.Second}
		bubbles.Store(t, &bubbleNet{net: n, transport: tr, client: &http.Client{Transport: tr}})
		// registered first, so it runs last: the engine and the fakes have stopped; what is still under way finishes
		// (see bubbleWindDown), and no connection is left waiting
		t.Cleanup(func() {
			time.Sleep(bubbleWindDown)
			tr.CloseIdleConnections()
			bubbles.Delete(t)
		})
		f(t)
	})
}

// bubbleWindDown is how long the fake clock runs on after a bubbled test has ended and stopped its engine and fakes. On
// the real clock, work still under way then (an artwork lookup's wait before its retry, a fake Discord's late answer)
// simply finishes after the test; a bubble ends only when every goroutine in it has returned, and its clock does not
// move once the test's own goroutine is done. The wait is fake time: it costs nothing.
const bubbleWindDown = time.Minute

// bubbleNet is the network of one bubble.
type bubbleNet struct {
	net       *memNetwork
	transport *http.Transport
	client    *http.Client
}

// discListener is a listener of a bubble's network as the fake Discord's (pipetest.Listener).
type discListener struct{ l *memListener }

func (d discListener) Accept() (io.ReadWriteCloser, error) { return d.l.Accept() }
func (d discListener) Close() error                        { return d.l.Close() }

// bubbles holds the network of each running bubble, by the bubble's t (bubbles run in parallel).
var bubbles sync.Map

// bubbleOf is the network of t's bubble, nil outside a bubble.
func bubbleOf(t *testing.T) *bubbleNet {
	b, _ := bubbles.Load(t)
	n, _ := b.(*bubbleNet)
	return n
}

// netFor is the network a test's fakes listen on.
func netFor(t *testing.T) *memNetwork {
	if b := bubbleOf(t); b != nil {
		return b.net
	}
	return memNet
}

// clientFor is the HTTP client that reaches the test's fakes.
func clientFor(t *testing.T) *http.Client {
	if b := bubbleOf(t); b != nil {
		return b.client
	}
	return memClient
}

// discordFor is a Discord client for the given paths that reaches the test's fake Discord: in a bubble it dials the
// bubble's network, outside one the real pipe.
func discordFor(t *testing.T, paths []string) *discord.Client {
	c := discord.New(paths)
	if b := bubbleOf(t); b != nil {
		c.Dial = b.net.dialPath
	}
	return c
}

// transportFor is the transport that reaches the test's fakes (for a RoundTripper of the test's own).
func transportFor(t *testing.T) http.RoundTripper {
	if b := bubbleOf(t); b != nil {
		return b.transport
	}
	return memTransport
}
