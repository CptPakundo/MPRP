package main

import (
	"testing"
	"testing/synctest"
	"time"
)

// inBubble runs a test's body in a testing/synctest bubble: the bubble's clock is fake, and it moves on only when
// every goroutine of the test (the program's timers and watchers included) is blocked, so a wait takes no real time
// and "quits within 100 ms" is exact on every machine.
//
// A test goes in a bubble when it waits only on timers and on in-memory fakes. A test that uses a real socket, pipe,
// process or the file system watcher stays on the real clock: a goroutine blocked in real I/O is not "durably
// blocked", so the fake clock would never move. Fakes must not block on a sync.Mutex the test holds, either.
//
// A parallel test keeps t.Parallel() first, outside the bubble. t.Run cannot be called in a bubble: a test with
// subtests has the bubble inside each subtest.
func inBubble(t *testing.T, f func(t *testing.T)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		// registered first, so it runs last: what the program's timers still have under way finishes (see
		// bubbleWindDown)
		t.Cleanup(func() { time.Sleep(bubbleWindDown) })
		f(t)
	})
}

// bubbleWindDown is how long the fake clock runs on after a bubbled test has ended: a bubble ends only when every
// goroutine in it has returned, and its clock does not move once the test's own goroutine is done. Fake time costs
// nothing.
const bubbleWindDown = time.Minute
