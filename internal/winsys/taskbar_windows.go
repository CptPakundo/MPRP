//go:build windows

package winsys

import (
	"log/slog"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/CptPakundo/MPRP/internal/core"
)

// NameWindow is called when a settings window was just opened with profileDir: its taskbar button gets the program's
// own identity and icon. It starts the keeping (keepWindowIcons) the first time and tells it a window is coming; the
// keeping then gives every taskbar window of a browser process that uses profileDir the identity and icon the moment
// it appears, whenever that is and whichever process it is in, and keeps the program's icon on it (the browser puts
// its own back now and then), until StopWindowIcon. log gets a line when the window first has the program's icon,
// when something fails, and when the keeping ends. It reports whether the keeping runs.
func NameWindow(profileDir string, log func(level slog.Level, msg string)) bool {
	exe, err := executable()
	if err != nil || profileDir == "" {
		return false
	}
	if log == nil {
		log = func(slog.Level, string) {}
	}
	loadWindowIcons(exe) // read now, so they are set the moment the window is there
	k := ensureKeeper(profileDir, exe, log)
	if k == nil {
		return false
	}
	r, _, _ := pPostThreadMessage.Call(k.tid, wmWindowAsked, 0, 0)
	return r != 0
}

// executable is the program file: the path SetProgramFile gave, else os.Executable.
func executable() (string, error) {
	if p := programFile.Load(); p != nil {
		return *p, nil
	}
	return os.Executable()
}

// taskbarWindow says whether a window gets a taskbar button (Windows' own rule): a visible top-level window that is
// not a tool window and has no owner, unless it asks for a button. The browser's bubbles and menus have none.
func taskbarWindow(w topWindow) bool {
	return w.Visible && !w.Child && (w.AppWindow || (!w.Owned && !w.Tool))
}

// processUsesProfile says whether the process pid was started with the browser profile profileDir.
func processUsesProfile(pid uint32, profileDir string) bool {
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, pid)
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	return usesProfile(commandLine(h), profileDir)
}

var (
	// made once: callbacks are never freed (onWinEvent and the shell window's procedure find the keeping they are for
	// in iconKeeperNow)
	winEventCallback = sync.OnceValue(func() uintptr { return syscall.NewCallback(onWinEvent) })
	// the message the shell hook's notifications come as
	shellHookMessage = sync.OnceValue(func() uintptr {
		name, _ := syscall.UTF16PtrFromString("SHELLHOOK")
		m, _, _ := pRegisterWindowMessage.Call(uintptr(unsafe.Pointer(name)))
		return m
	})
	// the class of the hidden window that gets them (nil: it could not be registered)
	shellWindowClass = sync.OnceValue(func() *uint16 {
		name, _ := syscall.UTF16PtrFromString(core.Name + "-icon-keeper")
		inst, _, _ := pGetModuleHandle.Call(0)
		wc := wndClassEx{lpfnWndProc: syscall.NewCallback(shellWindowProc), hInstance: inst, lpszClassName: name}
		wc.cbSize = uint32(unsafe.Sizeof(wc))
		if r, _, _ := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
			return nil
		}
		return name
	})

	keeperMu      sync.Mutex
	ensureMu      sync.Mutex   // one ensureKeeper at a time
	iconKeeperNow *iconKeeper  // the keeping now (nil: none)
	iconGen       atomic.Int64 // counts StopWindowIcon: a keeping that starts after one is not taken
)

// WinEvents (SetWinEventHook) and what they are for.
const (
	eventObjectDestroy    = 0x8001
	eventObjectShow       = 0x8002
	eventObjectNameChange = 0x800C
	objIDWindow           = 0      // idObject of an event about the window itself
	childIDSelf           = 0      // and its idChild
	winEventOutOfContext  = 0x0000 // the events come to this process's hook thread, through its message loop
	winEventSkipOwn       = 0x0002 // and none of this process's own
	pmNoRemove            = 0x0000
	pmRemove              = 0x0001
	wmQuit                = 0x0012
	wmWindowAsked         = 0x8001 // WM_APP+1, to the keeping's thread: NameWindow was called

	// shell hook notifications (RegisterShellHookWindow), in the low 15 bits of wParam
	hshellWindowCreated   = 1
	hshellWindowDestroyed = 2
	hshellRedraw          = 6 // a taskbar button is drawn again: its window's title or icon changed
	wsPopup               = 0x80000000

	qsAllInput  = 0x04FF
	waitTimeout = 0x102
	waitFailed  = 0xFFFFFFFF
	infinite    = 0xFFFFFFFF
)

// startKeeper makes k the keeping now, ending the one before; false (and nothing changed) when StopWindowIcon was
// called since gen was read.
func startKeeper(k *iconKeeper, gen int64) bool {
	keeperMu.Lock()
	if iconGen.Load() != gen {
		keeperMu.Unlock()
		return false
	}
	old := iconKeeperNow
	iconKeeperNow = k
	keeperMu.Unlock()
	if old != nil {
		old.stop()
	}
	return true
}

// endKeeper forgets k, if it is still the keeping now.
func endKeeper(k *iconKeeper) {
	keeperMu.Lock()
	if iconKeeperNow == k {
		iconKeeperNow = nil
	}
	keeperMu.Unlock()
}

// StopWindowIcon ends the keeping of the settings window's identity and icon (the program quits).
func StopWindowIcon() {
	keeperMu.Lock()
	iconGen.Add(1)
	old := iconKeeperNow
	iconKeeperNow = nil
	keeperMu.Unlock()
	if old != nil {
		old.stop()
	}
}

// currentKeeper is the keeping now (nil: none).
func currentKeeper() *iconKeeper {
	keeperMu.Lock()
	defer keeperMu.Unlock()
	return iconKeeperNow
}

// ensureKeeper returns the keeping for profileDir, started now if none runs; nil when it could not start.
func ensureKeeper(profileDir, exe string, log func(level slog.Level, msg string)) *iconKeeper {
	ensureMu.Lock()
	defer ensureMu.Unlock()
	if k := currentKeeper(); k != nil && k.profile == profileDir {
		return k
	}
	ready := make(chan *iconKeeper, 1)
	go keepWindowIcons(profileDir, exe, log, iconGen.Load(), ready)
	return <-ready
}

// onWinEvent is the WinEvent callback (WINEVENTPROC); it runs on the hook thread.
func onWinEvent(_, event, hwnd, idObject, idChild, _, _ uintptr) uintptr {
	if k := currentKeeper(); k != nil {
		k.event(uint32(event), hwnd, int32(idObject), int32(idChild))
	}
	return 0
}

// shellWindowProc is the hidden window's procedure: it passes the shell hook's notifications on.
func shellWindowProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	if m := shellHookMessage(); m != 0 && uintptr(message) == m {
		if k := currentKeeper(); k != nil {
			k.shell(wParam, lParam)
		}
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(message), wParam, lParam)
	return r
}

// hookProcess follows the WinEvents of the process pid (out of context: nothing goes into the browser).
func hookProcess(pid uint32) []uintptr {
	var hooks []uintptr
	for _, r := range [][2]uintptr{{eventObjectDestroy, eventObjectShow}, {eventObjectNameChange, eventObjectNameChange}} {
		if hk, _, _ := pSetWinEventHook.Call(r[0], r[1], 0, winEventCallback(), uintptr(pid), 0, winEventOutOfContext|winEventSkipOwn); hk != 0 {
			hooks = append(hooks, hk)
		}
	}
	return hooks
}

func unhookProcess(hooks []uintptr) {
	for _, hk := range hooks {
		pUnhookWinEvent.Call(hk)
	}
}

// keepWindowIcons is the keeping's thread, for the program's life from the first settings window on. It listens to
// the shell hook (a hidden window of its own: every program's taskbar windows as they appear, are redrawn and go) and
// to the WinEvents of the browser processes it took a window of, both through a message loop on this goroutine's own
// thread, and looks at all windows now and then while a window is awaited or was just taken on (keepWait). It sends
// itself to ready once it runs (nil: it does not), and ends with StopWindowIcon.
func keepWindowIcons(profileDir, exe string, log func(level slog.Level, msg string), gen int64, ready chan<- *iconKeeper) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var m msg
	pPeekMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, pmNoRemove) // makes the thread's message queue
	tid, _, _ := pGetCurrentThread.Call()
	k := newIconKeeper(profileDir, exe, log, tid)
	defer close(k.done)
	if cls := shellWindowClass(); cls != nil && shellHookMessage() != 0 {
		inst, _, _ := pGetModuleHandle.Call(0)
		k.hidden, _, _ = pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(cls)), 0, wsPopup, 0, 0, 0, 0, 0, 0, inst, 0)
	}
	if k.hidden != 0 {
		defer pDestroyWindow.Call(k.hidden)
	}
	if !startKeeper(k, gen) {
		ready <- nil
		return
	}
	defer endKeeper(k)
	defer k.setListening(false)
	ready <- k
	k.run(&m)
}

// newIconKeeper makes the keeping for the window profile profileDir with Windows' own functions, for the thread tid
// (its end posts wmQuit there). Its shell hook goes to its hidden window, which the thread makes.
func newIconKeeper(profileDir, exe string, log func(level slog.Level, msg string), tid uintptr) *iconKeeper {
	// the identity is made for each window it names: the program may have renamed its file meanwhile (SetProgramFile)
	identity := func() []windowString {
		if p, err := executable(); err == nil {
			exe = p
		}
		id, name, command, icon := windowIdentity(exe, os.Getenv("MPRP_HOME"))
		return []windowString{{propAppID, id}, {propRelaunchCommand, command}, {propRelaunchDisplayName, name}, {propRelaunchIcon, icon}}
	}
	k := &iconKeeper{profile: profileDir, tid: tid, self: uint32(os.Getpid()), log: log,
		visible: func(h uintptr) bool { v, _, _ := pIsWindowVisible.Call(h); return v != 0 },
		inspect: describeWindow,
		ours:    func(pid uint32) bool { return processUsesProfile(pid, profileDir) },
		name: func(h uintptr) bool {
			loadWindowIcons(exe) // icons that could not be had before are tried again
			return nameWindow(h, identity())
		},
		check:       checkWindowIcons,
		iconsLoaded: haveWindowIcons,
		hook:        hookProcess,
		unhook:      unhookProcess,
		wait:        waitForMessages,
		end:         func() { pPostThreadMessage.Call(tid, wmQuit, 0, 0) },
		done:        make(chan struct{})}
	k.listen = func() bool {
		r, _, _ := pRegisterShellHook.Call(k.hidden)
		return k.hidden != 0 && r != 0
	}
	k.unlisten = func() { pDeregisterShellHook.Call(k.hidden) }
	return k
}

// waitForMessages waits up to ms milliseconds (infinite: for good) for a message to this thread's queue, and returns
// what MsgWaitForMultipleObjects does (waitTimeout, waitFailed, or that one came).
func waitForMessages(ms uintptr) uintptr {
	r, _, _ := pMsgWaitForObjects.Call(0, 0, 0, ms, qsAllInput)
	return r
}

// run is the keeping's message loop, on the thread whose queue m is read from: it waits for the next message, or
// until all windows are to be looked at again (keepWait), stops listening when there is nothing to listen for
// (keepIdle), and returns when waiting fails or StopWindowIcon posts wmQuit.
func (k *iconKeeper) run(m *msg) {
	for {
		now := time.Now()
		if k.armed.Load() {
			if idle, _ := keepIdle(now, len(k.named), k.asked, k.gone); idle {
				k.setListening(false) // no settings window, none coming: the program rests
			}
		}
		wait, overdue := keepWait(now, k.asked, k.settleEnd, k.late)
		if overdue {
			k.overdue()
			continue
		}
		if k.armed.Load() {
			if _, until := keepIdle(now, len(k.named), k.asked, k.gone); until >= 0 && (wait < 0 || until < wait) {
				wait = until
			}
		}
		ms := uintptr(infinite)
		if wait >= 0 {
			ms = uintptr(wait / time.Millisecond)
		}
		switch k.wait(ms) {
		case waitFailed:
			k.log(slog.LevelInfo, "The settings window's icon is no longer looked after: waiting for events failed.")
			return
		case waitTimeout:
			if k.armed.Load() {
				k.sweep(topWindowHandles())
			}
			continue
		}
		for {
			if got, _, _ := pPeekMessage.Call(uintptr(unsafe.Pointer(m)), 0, 0, 0, pmRemove); got == 0 {
				break
			}
			switch {
			case m.message == wmQuit: // StopWindowIcon
				k.log(slog.LevelInfo, "The settings window's icon is no longer looked after: the program quits.")
				return
			case m.hwnd == 0 && m.message == wmWindowAsked:
				k.windowAsked(time.Now())
				k.sweep(topWindowHandles())
			default:
				pTranslateMessage.Call(uintptr(unsafe.Pointer(m)))
				pDispatchMessage.Call(uintptr(unsafe.Pointer(m)))
			}
		}
	}
}
