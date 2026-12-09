//go:build windows

package winsys

import (
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// After a window was asked for, all windows are looked at often in its first seconds (so its button has the
	// program's icon from the start, should an event be missed) and less often after that; a window that has not
	// appeared after nameWindowWarn is reported (and still taken on when it does appear).
	nameWindowFast      = 3 * time.Second
	nameWindowFastEvery = 30 * time.Millisecond
	nameWindowEvery     = 250 * time.Millisecond
	nameWindowWarn      = 30 * time.Second

	// for a while after a window was taken on, all windows are looked at now and then too, in case the browser
	// changed its icon and an event was missed
	keepSettle      = 10 * time.Second
	keepSettleEvery = 250 * time.Millisecond

	// The keeping listens to the shell hook (every program's taskbar windows) only while it may have something to do:
	// while a window is taken on, for keepAskFor after a window was asked for, and for keepLinger after the last
	// window taken on went (a browser that replaces its window, or restarts itself, shows the new one within that).
	keepAskFor = 2 * time.Minute
	keepLinger = 30 * time.Second

	// a window whose icon had to be set again more than keepFixesMax times within keepFixesPer is left alone: its
	// browser puts its own back each time (or answers for it), and correcting it would never end
	keepFixesMax = 20
	keepFixesPer = 10 * time.Second

	keepForgetAll = 4096 // more windows remembered than this: forget them all (they are looked up again)
)

// keepAction is what an event means for the keeping.
type keepAction int

const (
	keepNothing keepAction = iota
	keepCheck              // a window may be new, or may have another icon now: take it on, or check its icon
	keepForget             // a window is gone (its handle may later be given to another)
)

// shellEvent says what a shell hook notification means: a window that got a taskbar button, or whose button was
// redrawn (as it is when the browser gives the window an icon of its own, which no WinEvent tells), is checked; a
// destroyed one is forgotten. It is about any window of any program: the keeping checks whose it is.
func shellEvent(code uintptr) keepAction {
	switch code & 0x7fff {
	case hshellWindowCreated, hshellRedraw:
		return keepCheck
	case hshellWindowDestroyed:
		return keepForget
	}
	return keepNothing
}

// iconEvent says what a WinEvent of a browser process with a window taken on means: a window that was shown, or whose
// title changed (after which the browser sets its own icon again), is checked; a destroyed one is forgotten. Only
// events about a window itself count, not about its contents.
func iconEvent(event uint32, idObject, idChild int32) keepAction {
	if idObject != objIDWindow || idChild != childIDSelf {
		return keepNothing
	}
	switch event {
	case eventObjectShow, eventObjectNameChange:
		return keepCheck
	case eventObjectDestroy:
		return keepForget
	}
	return keepNothing
}

// keepWait says how long the keeping may wait for an event before it looks at all windows again: often in the first
// seconds after a window was asked for (at asked; zero: none), less often until it appears or nameWindowWarn has
// passed, and for a while after a window was taken on (until settleEnd); otherwise until an event comes (negative).
// overdue: the window asked for has not appeared within nameWindowWarn, and that was not reported yet (warned).
func keepWait(now, asked, settleEnd time.Time, warned bool) (wait time.Duration, overdue bool) {
	wait = -1
	if !asked.IsZero() {
		switch since := now.Sub(asked); {
		case since >= nameWindowWarn:
			if !warned {
				return 0, true
			}
		case since < nameWindowFast:
			wait = nameWindowFastEvery
		default:
			wait = nameWindowEvery
		}
	}
	if left := settleEnd.Sub(now); left > 0 {
		if s := min(left, keepSettleEvery); wait < 0 || s < wait {
			wait = s
		}
	}
	return wait, false
}

// keepIdle says whether the keeping has nothing to listen for now (named windows taken on, a window asked for at
// asked, the last window taken on gone at gone; zero: none), else how long until it may have (negative: not by
// itself, a window is taken on).
func keepIdle(now time.Time, named int, asked, gone time.Time) (idle bool, until time.Duration) {
	if named > 0 {
		return false, -1
	}
	var end time.Time
	if !asked.IsZero() {
		end = asked.Add(keepAskFor)
	}
	if !gone.IsZero() && gone.Add(keepLinger).After(end) {
		end = gone.Add(keepLinger)
	}
	if left := end.Sub(now); left > 0 {
		return false, left
	}
	return true, 0
}

// fixCount counts the times a window's icon had to be set again.
type fixCount struct {
	since time.Time
	n     int
}

// add counts one at now, and says whether there were more than keepFixesMax within keepFixesPer.
func (c *fixCount) add(now time.Time) bool {
	if now.Sub(c.since) > keepFixesPer {
		c.since, c.n = now, 0
	}
	c.n++
	return c.n > keepFixesMax
}

// iconKeeper gives the program's identity and icon to every taskbar window of a browser process that uses the
// window profile, and keeps the icon on it. Its functions are Windows' (tests give fakes): visible and inspect read a
// window, ours tells whether a process uses the profile, name gives a window the identity and icons (false: the
// identity was refused), check sets the icons again where the window has others, iconsLoaded tells whether the
// program's icons could be read, hook and unhook follow one process's WinEvents, listen and unlisten register and
// deregister the shell hook, wait waits for the hook thread's next message (run), end stops the hook thread (once,
// through stop). armed and done may be read by others (done is closed when the thread has ended); everything else
// belongs to the hook thread.
type iconKeeper struct {
	profile     string
	tid         uintptr
	self        uint32
	hidden      uintptr // the hidden window that gets the shell hook's notifications
	visible     func(hwnd uintptr) bool
	inspect     func(hwnd uintptr) topWindow
	ours        func(pid uint32) bool
	name        func(hwnd uintptr) bool
	check       func(hwnd uintptr) iconState
	iconsLoaded func() bool
	hook        func(pid uint32) []uintptr
	unhook      func(hooks []uintptr)
	listen      func() bool
	unlisten    func()
	wait        func(ms uintptr) uintptr
	log         func(level slog.Level, msg string)
	end         func()
	once        sync.Once
	armed       atomic.Bool // the shell hook is registered
	done        chan struct{}

	verdict   map[uintptr]bool     // taskbar windows looked up: whether their process uses the profile
	named     map[uintptr]uint32   // the windows given the identity, and their process
	hooks     map[uint32][]uintptr // the WinEvent hooks of the processes with a window taken on
	asked     time.Time            // when a window was asked for that has not appeared yet (zero: none)
	late      bool                 // that it has not appeared within nameWindowWarn was reported
	gone      time.Time            // when the last window taken on went (zero: one is there, or none was)
	settleEnd time.Time            // until when all windows are looked at now and then
	fixes     map[uintptr]*fixCount
	given     map[uintptr]bool // windows whose icon is no longer corrected (too many times)
	confirmed bool             // a window was seen with the program's icon (reported once)
	warned    map[string]bool  // failures reported (once each)
}

// event handles a WinEvent.
func (k *iconKeeper) event(event uint32, hwnd uintptr, idObject, idChild int32) {
	k.act(iconEvent(event, idObject, idChild), hwnd)
}

// shell handles a shell hook notification.
func (k *iconKeeper) shell(code, hwnd uintptr) { k.act(shellEvent(code), hwnd) }

func (k *iconKeeper) act(a keepAction, hwnd uintptr) {
	switch a {
	case keepCheck:
		if ours, seen := k.verdict[hwnd]; seen && !ours {
			return // another program's window: the cheap way out, as most events are about those
		}
		if !k.visible(hwnd) {
			return
		}
		k.consider(k.inspect(hwnd))
	case keepForget:
		k.forget(hwnd)
	}
}

// consider takes the window w on (a taskbar window of a process that uses the profile, not named yet) or checks its
// icon (one named before). Other programs' windows, and the browser's bubbles, menus and hidden windows, are left
// alone; whose a window is is looked up once.
func (k *iconKeeper) consider(w topWindow) {
	if w.Pid == 0 || w.Pid == k.self || !taskbarWindow(w) {
		return
	}
	if k.verdict == nil || len(k.verdict) > keepForgetAll {
		k.verdict = map[uintptr]bool{}
	}
	ours, seen := k.verdict[w.Handle]
	if !seen {
		ours = k.ours(w.Pid)
		k.verdict[w.Handle] = ours
	}
	if !ours {
		return
	}
	if _, done := k.named[w.Handle]; done {
		k.keepIcon(w.Handle)
		return
	}
	k.adopt(w)
}

// keepIcon checks the icons of a window taken on, and stops correcting them when that happened too often.
func (k *iconKeeper) keepIcon(hwnd uintptr) {
	if k.given[hwnd] {
		return
	}
	switch k.check(hwnd) {
	case iconsOurs:
		if !k.confirmed {
			k.confirmed = true
			k.log(slog.LevelInfo, "The settings window got the program's taskbar icon.")
		}
	case iconsSet:
		if k.fixes == nil {
			k.fixes = map[uintptr]*fixCount{}
		}
		c := k.fixes[hwnd]
		if c == nil {
			c = &fixCount{}
			k.fixes[hwnd] = c
		}
		if c.add(time.Now()) {
			if k.given == nil {
				k.given = map[uintptr]bool{}
			}
			k.given[hwnd] = true
			k.warn("loop", fmt.Sprintf("The settings window keeps the browser's icon: the browser put it back more than %d times in %d s.",
				keepFixesMax, int(keepFixesPer/time.Second)))
		}
	}
}

// adopt gives the window w the identity and icons, and follows its process's events.
func (k *iconKeeper) adopt(w topWindow) {
	if k.named == nil {
		k.named = map[uintptr]uint32{}
	}
	k.named[w.Handle] = w.Pid
	if !k.iconsLoaded() {
		k.warn("icons", "The settings window keeps the browser's icon: the program's icon could not be loaded.")
	}
	if !k.name(w.Handle) && k.visible(w.Handle) { // (a window that went meanwhile refuses it too)
		k.warn("store", "The settings window's taskbar button could not be given the program's name (its property store refused it).")
	}
	if k.hooks == nil {
		k.hooks = map[uint32][]uintptr{}
	}
	if _, ok := k.hooks[w.Pid]; !ok {
		k.hooks[w.Pid] = k.hook(w.Pid)
	}
	k.asked, k.late, k.gone = time.Time{}, false, time.Time{}
	k.settleEnd = time.Now().Add(keepSettle)
}

// forget drops a window that is gone, and its process's hooks with its last window taken on.
func (k *iconKeeper) forget(hwnd uintptr) {
	delete(k.verdict, hwnd)
	pid, was := k.named[hwnd]
	if !was {
		return
	}
	delete(k.named, hwnd)
	delete(k.fixes, hwnd)
	delete(k.given, hwnd)
	if len(k.named) == 0 {
		k.gone = time.Now()
	}
	for _, p := range k.named {
		if p == pid {
			return
		}
	}
	if hooks, ok := k.hooks[pid]; ok {
		k.unhook(hooks)
		delete(k.hooks, pid)
	}
}

// sweep looks at every window in hwnds (all top-level windows).
func (k *iconKeeper) sweep(hwnds []uintptr) {
	for _, h := range hwnds {
		k.act(keepCheck, h)
	}
}

// windowAsked notes that a window was asked for (NameWindow), and listens for it.
func (k *iconKeeper) windowAsked(now time.Time) {
	k.asked, k.late = now, false
	k.setListening(true)
}

// overdue reports the window asked for that has not appeared (it is still taken on if it does, for a while).
func (k *iconKeeper) overdue() {
	k.late = true
	k.log(slog.LevelWarn, "The settings window was not found within 30 s; it gets the program's taskbar icon if it appears in the next minutes.")
}

// setListening registers the shell hook, or deregisters it and drops what the keeping knew (with the hook off, the
// handles of windows that go are not heard of, and may be given to others).
func (k *iconKeeper) setListening(on bool) {
	switch {
	case on && !k.armed.Load():
		if k.listen() {
			k.armed.Store(true)
		} else {
			k.warn("hook", "The settings window's icon is only set while it opens: the shell hook could not be set up.")
		}
	case !on && k.armed.Load():
		k.unlisten()
		k.armed.Store(false)
		k.unhookAll()
		k.verdict, k.named, k.fixes, k.given = nil, nil, nil, nil
		k.asked, k.late, k.gone, k.settleEnd = time.Time{}, false, time.Time{}, time.Time{}
	}
}

// warn logs a failure once.
func (k *iconKeeper) warn(kind, msg string) {
	if k.warned == nil {
		k.warned = map[string]bool{}
	}
	if !k.warned[kind] {
		k.warned[kind] = true
		k.log(slog.LevelWarn, msg)
	}
}

// unhookAll ends every process's hooks.
func (k *iconKeeper) unhookAll() {
	for pid, hooks := range k.hooks {
		k.unhook(hooks)
		delete(k.hooks, pid)
	}
}

func (k *iconKeeper) stop() { k.once.Do(k.end) }
