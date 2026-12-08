//go:build windows

package winsys

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// The tray icon is a plain Win32 notification-area icon driven by a hidden window, with no helper process and no
// libraries beyond the system's own DLLs.

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	pRegisterClassEx       = user32.NewProc("RegisterClassExW")
	pCreateWindowEx        = user32.NewProc("CreateWindowExW")
	pDefWindowProc         = user32.NewProc("DefWindowProcW")
	pDestroyWindow         = user32.NewProc("DestroyWindow")
	pGetMessage            = user32.NewProc("GetMessageW")
	pTranslateMessage      = user32.NewProc("TranslateMessage")
	pDispatchMessage       = user32.NewProc("DispatchMessageW")
	pPostMessage           = user32.NewProc("PostMessageW")
	pPostQuitMessage       = user32.NewProc("PostQuitMessage")
	pRegisterWindowMessage = user32.NewProc("RegisterWindowMessageW")
	pCreatePopupMenu       = user32.NewProc("CreatePopupMenu")
	pAppendMenu            = user32.NewProc("AppendMenuW")
	pDestroyMenu           = user32.NewProc("DestroyMenu")
	pSetMenuDefaultItem    = user32.NewProc("SetMenuDefaultItem")
	pTrackPopupMenu        = user32.NewProc("TrackPopupMenu")
	pGetCursorPos          = user32.NewProc("GetCursorPos")
	pSetForegroundWindow   = user32.NewProc("SetForegroundWindow")
	pLoadImage             = user32.NewProc("LoadImageW")
	pDestroyIcon           = user32.NewProc("DestroyIcon")
	pGetSystemMetrics      = user32.NewProc("GetSystemMetrics")
	pSetTimer              = user32.NewProc("SetTimer")
	pKillTimer             = user32.NewProc("KillTimer")
	pShellNotifyIcon       = shell32.NewProc("Shell_NotifyIconW")
	pGetModuleHandle       = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmDestroy           = 0x0002
	wmClose             = 0x0010
	wmCommand           = 0x0111
	wmTimer             = 0x0113
	wmLButtonDbl        = 0x0203
	wmRButtonUp         = 0x0205
	wmApp               = 0x8000
	wmTrayCB            = wmApp + 1
	nimAdd              = 0
	nimModify           = 1
	nimDelete           = 2
	nifMessage          = 0x1
	nifIcon             = 0x2
	nifTip              = 0x4
	nifInfo             = 0x10
	niifInfo            = 0x1
	ninBalloonUserClick = 0x405
	mfString            = 0x0
	mfSeparator         = 0x800
	mfChecked           = 0x8
	mfGrayed            = 0x1
	mfDisabled          = 0x2
	tpmRightBtn         = 0x2
	imageIcon           = 1
	lrLoadFile          = 0x10
	smCxSmIcon          = 49
	cmdOpen             = 1
	cmdToggle           = 2
	cmdQuit             = 3
	cmdHide             = 4
	cmdStream           = 5
	timerID             = 1
	className           = "MPRP.Tray"
	wmNull              = 0x0000 // posted after a popup menu closes, as the documentation of TrackPopupMenu asks

	// The tray window's timer fires every trayTimerMs; the icon is modified again after trayProbeTicks timer ticks
	// without a change (about once a minute), which finds out that Explorer restarted and the icon is gone.
	trayTimerMs    = 3000
	trayProbeTicks = 20
	// Close waits this long for the tray thread to finish before it gives up.
	trayCloseWait = 1500 * time.Millisecond
)

type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type point struct{ x, y int32 }

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
	_       uint32
}

type notifyIconData struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

// Tray is the notification-area icon.
type Tray struct {
	o       TrayOptions
	hwnd    uintptr
	icon    uintptr
	badged  uintptr // the icon with the update dot (0 when there is none)
	badge   bool    // the dot is shown (only touched on the tray's own thread)
	created uint32  // the "TaskbarCreated" broadcast: Explorer restarted, add the icon again
	tip     string
	added   bool // the icon is on the taskbar (only touched on the tray's own thread)
	ticks   int  // timer ticks since the icon was last probed (only touched on the tray's own thread)
	ready   chan struct{}
	done    chan struct{}
	once    sync.Once
}

var current *Tray // the window procedure is a plain callback, so it finds its tray here

func utf16Ptr(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

// StartTray creates the icon on its own thread and returns at once; failures are only logged, the program keeps
// working and can still be reached by starting it again.
func StartTray(o TrayOptions) *Tray {
	if o.Log == nil {
		o.Log = func(string, string) {}
	}
	t := &Tray{o: o, ready: make(chan struct{}), done: make(chan struct{})}
	go t.loop()
	<-t.ready
	return t
}

func (t *Tray) loop() {
	runtime.LockOSThread()
	defer close(t.done)
	signalled := false
	signal := func() {
		if !signalled {
			signalled = true
			close(t.ready)
		}
	}
	defer signal()

	current = t
	hinst, _, _ := pGetModuleHandle.Call(0)
	cls := utf16Ptr(className)
	wc := wndClassEx{lpfnWndProc: syscall.NewCallback(wndProc), hInstance: hinst, lpszClassName: cls}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	if r, _, err := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		t.o.Log("WARN", "Tray icon could not start (RegisterClass: "+err.Error()+"). Open the app again to reach the settings.")
		return
	}
	hwnd, _, err := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(utf16Ptr("MPRP"))), 0, 0, 0, 0, 0, 0, 0, hinst, 0)
	if hwnd == 0 {
		t.o.Log("WARN", "Tray icon could not start (CreateWindow: "+err.Error()+"). Open the app again to reach the settings.")
		return
	}
	t.hwnd = hwnd
	m, _, _ := pRegisterWindowMessage.Call(uintptr(unsafe.Pointer(utf16Ptr("TaskbarCreated"))))
	t.created = uint32(m)
	t.icon = t.loadIcon(t.o.Icon, "tray.ico")
	t.badged = t.loadIcon(t.o.Badged, "tray-update.ico")
	t.badge = t.o.Badge != nil && t.o.Badge()
	t.tip = t.tooltip()
	if t.added = t.notify(nimAdd); !t.added {
		t.o.Log("WARN", "Tray icon could not be added yet (is the taskbar running?). It will be added when the taskbar appears.")
	} else {
		t.o.Log("INFO", "Tray icon ready.")
	}
	pSetTimer.Call(hwnd, timerID, trayTimerMs, 0)
	signal()

	var mm msg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&mm)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&mm)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&mm)))
	}
	for _, h := range []uintptr{t.icon, t.badged} {
		if h != 0 {
			pDestroyIcon.Call(h)
		}
	}
}

// loadIcon writes an .ico to the data folder under name and loads it at the tray's size (0 when it can't).
func (t *Tray) loadIcon(ico []byte, name string) uintptr {
	if len(ico) == 0 || t.o.Dir == "" {
		return 0
	}
	path := filepath.Join(t.o.Dir, name)
	if err := os.WriteFile(path, ico, 0o644); err != nil {
		return 0
	}
	sz, _, _ := pGetSystemMetrics.Call(smCxSmIcon)
	h, _, _ := pLoadImage.Call(0, uintptr(unsafe.Pointer(utf16Ptr(path))), imageIcon, sz, sz, lrLoadFile)
	return h
}

// shown is the icon to show: with the dot while an update waits.
func (t *Tray) shown() uintptr {
	if t.badge && t.badged != 0 {
		return t.badged
	}
	return t.icon
}

func (t *Tray) tooltip() string {
	if t.o.Tooltip != nil {
		return t.o.Tooltip()
	}
	return "MPRP"
}

func (t *Tray) notify(action uintptr) bool {
	var nid notifyIconData
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = t.hwnd
	nid.uID = 1
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayCB
	nid.hIcon = t.shown()
	fillUTF16(nid.szTip[:], t.tip)
	r, _, _ := pShellNotifyIcon.Call(action, uintptr(unsafe.Pointer(&nid)))
	return r != 0
}

// Balloon shows a notification next to the tray icon (a toast on current Windows); clicking it opens the window.
// It returns false when Windows did not accept it.
func (t *Tray) Balloon(title, text string) bool {
	if t == nil {
		return false
	}
	var nid notifyIconData
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = t.hwnd
	nid.uID = 1
	nid.uFlags = nifInfo
	fillUTF16(nid.szInfoTitle[:], title)
	fillUTF16(nid.szInfo[:], text)
	nid.dwInfoFlags = niifInfo
	r, _, _ := pShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	return r != 0
}

// fillUTF16 copies s into a fixed buffer, cutting it short if needed and always ending with a zero.
func fillUTF16(dst []uint16, s string) {
	u, err := syscall.UTF16FromString(s)
	if err != nil { // a NUL inside the text: nothing sensible can be shown
		u = []uint16{0}
	}
	if len(u) > len(dst) {
		u = append(u[:len(dst)-1], 0)
	}
	copy(dst, u)
}

func (t *Tray) showMenu() {
	menu, _, _ := pCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer pDestroyMenu.Call(menu)
	toggle := "Show on Discord"
	if t.o.Running != nil && t.o.Running() {
		toggle = "Stop showing on Discord"
	}
	// the first line says what the program is doing (the icon's tooltip, without the program's name)
	status := strings.TrimPrefix(t.tooltip(), "MPRP - ")
	pAppendMenu.Call(menu, mfString|mfDisabled|mfGrayed, 0, uintptr(unsafe.Pointer(utf16Ptr(status))))
	pAppendMenu.Call(menu, mfSeparator, 0, 0)
	pAppendMenu.Call(menu, mfString, cmdOpen, uintptr(unsafe.Pointer(utf16Ptr("Open settings"))))
	pAppendMenu.Call(menu, mfString, cmdToggle, uintptr(unsafe.Pointer(utf16Ptr(toggle))))
	if t.o.OnHide != nil {
		flags := uintptr(mfString)
		if t.o.Hidden != nil && t.o.Hidden() {
			flags |= mfChecked
		}
		pAppendMenu.Call(menu, flags, cmdHide, uintptr(unsafe.Pointer(utf16Ptr("Hide what I'm watching"))))
	}
	if t.o.OnStream != nil {
		flags := uintptr(mfString)
		if t.o.Streams != nil && t.o.Streams() {
			flags |= mfChecked
		}
		pAppendMenu.Call(menu, flags, cmdStream, uintptr(unsafe.Pointer(utf16Ptr("Show the title on my streams"))))
	}
	pAppendMenu.Call(menu, mfSeparator, 0, 0)
	pAppendMenu.Call(menu, mfString, cmdQuit, uintptr(unsafe.Pointer(utf16Ptr("Quit"))))
	pSetMenuDefaultItem.Call(menu, cmdOpen, 0)
	var pt point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForegroundWindow.Call(t.hwnd) // otherwise the menu does not close when the user clicks elsewhere
	pTrackPopupMenu.Call(menu, tpmRightBtn, uintptr(pt.x), uintptr(pt.y), 0, t.hwnd, 0)
	pPostMessage.Call(t.hwnd, wmNull, 0, 0)
}

func (t *Tray) command(id uintptr) {
	var f func()
	switch id {
	case cmdOpen:
		f = t.o.OnOpen
	case cmdToggle:
		f = t.o.OnToggle
	case cmdQuit:
		f = t.o.OnQuit
	case cmdHide:
		f = t.o.OnHide
	case cmdStream:
		f = t.o.OnStream
	}
	if f != nil {
		go f() // never block the message loop on the app's work
	}
}

func wndProc(hwnd, m, wParam, lParam uintptr) uintptr {
	t := current
	if t != nil && hwnd == t.hwnd {
		switch uint32(m) {
		case wmTrayCB:
			switch uint32(lParam) & 0xffff {
			case wmLButtonDbl, ninBalloonUserClick:
				t.command(cmdOpen)
			case wmRButtonUp:
				t.showMenu()
			}
			return 0
		case wmCommand:
			t.command(wParam & 0xffff)
			return 0
		case wmTimer:
			if !t.added {
				// the first try failed (at login the taskbar may come up later, without a TaskbarCreated broadcast)
				t.tip = t.tooltip()
				// A failed add may mean the icon exists already (a modify then works), so that counts as added.
				if t.notify(nimAdd) || t.notify(nimModify) {
					t.added = true
					t.ticks = 0
					t.o.Log("INFO", "Tray icon ready.")
				}
			} else {
				tip := t.tooltip()
				badge := t.o.Badge != nil && t.o.Badge()
				t.ticks++
				// The timer fires every 3 s. If Explorer restarted and we missed its TaskbarCreated broadcast, the icon
				// is gone while added is still true; a modify of an icon that is not there fails, so a probe about once
				// a minute (and every change) finds that out and the next tick adds the icon again.
				if tip != t.tip || badge != t.badge || t.ticks >= trayProbeTicks {
					t.tip, t.badge = tip, badge
					t.ticks = 0
					if !t.notify(nimModify) {
						t.added = false
					}
				}
			}
			return 0
		case wmClose:
			pDestroyWindow.Call(hwnd)
			return 0
		case wmDestroy:
			pKillTimer.Call(hwnd, timerID)
			t.notify(nimDelete)
			pPostQuitMessage.Call(0)
			return 0
		}
		if t.created != 0 && uint32(m) == t.created {
			t.added = t.notify(nimAdd)
			return 0
		}
	}
	r, _, _ := pDefWindowProc.Call(hwnd, m, wParam, lParam)
	return r
}

// Close removes the icon and ends the tray thread.
func (t *Tray) Close() {
	if t == nil || t.hwnd == 0 {
		return
	}
	t.once.Do(func() {
		pPostMessage.Call(t.hwnd, wmClose, 0, 0)
		select {
		case <-t.done:
		case <-time.After(trayCloseWait): // the process is about to exit anyway
		}
	})
}
