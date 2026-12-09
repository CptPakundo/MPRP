//go:build windows

package winsys

import "syscall"

// Every Win32 function the package calls, and the few numbers and structures more than one file hands to Windows. A
// number or structure that only one feature uses stays beside that feature (the tray icon's in tray_windows.go, the
// taskbar button's in taskbar_windows.go and windowicons_windows.go).

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")
	ntdll    = syscall.NewLazyDLL("ntdll.dll")
)

// user32: windows, messages, menus, timers, icons.
var (
	pRegisterClassEx          = user32.NewProc("RegisterClassExW")
	pCreateWindowEx           = user32.NewProc("CreateWindowExW")
	pDefWindowProc            = user32.NewProc("DefWindowProcW")
	pDestroyWindow            = user32.NewProc("DestroyWindow")
	pGetMessage               = user32.NewProc("GetMessageW")
	pTranslateMessage         = user32.NewProc("TranslateMessage")
	pDispatchMessage          = user32.NewProc("DispatchMessageW")
	pPostMessage              = user32.NewProc("PostMessageW")
	pPostQuitMessage          = user32.NewProc("PostQuitMessage")
	pRegisterWindowMessage    = user32.NewProc("RegisterWindowMessageW")
	pCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	pAppendMenu               = user32.NewProc("AppendMenuW")
	pDestroyMenu              = user32.NewProc("DestroyMenu")
	pSetMenuDefaultItem       = user32.NewProc("SetMenuDefaultItem")
	pTrackPopupMenu           = user32.NewProc("TrackPopupMenu")
	pGetCursorPos             = user32.NewProc("GetCursorPos")
	pSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	pLoadImage                = user32.NewProc("LoadImageW")
	pDestroyIcon              = user32.NewProc("DestroyIcon")
	pGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	pSetTimer                 = user32.NewProc("SetTimer")
	pKillTimer                = user32.NewProc("KillTimer")
	pEnumWindows              = user32.NewProc("EnumWindows")
	pGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	pIsWindowVisible          = user32.NewProc("IsWindowVisible")
	pGetWindowTextLengthW     = user32.NewProc("GetWindowTextLengthW")
	pIsIconic                 = user32.NewProc("IsIconic")
	pShowWindow               = user32.NewProc("ShowWindow")
	pAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
	pGetWindow                = user32.NewProc("GetWindow")
	pGetWindowLongPtr         = user32.NewProc("GetWindowLongPtrW")
	pIsWindow                 = user32.NewProc("IsWindow")
	pSetWinEventHook          = user32.NewProc("SetWinEventHook")
	pUnhookWinEvent           = user32.NewProc("UnhookWinEvent")
	pPeekMessage              = user32.NewProc("PeekMessageW")
	pPostThreadMessage        = user32.NewProc("PostThreadMessageW")
	pMsgWaitForObjects        = user32.NewProc("MsgWaitForMultipleObjects")
	pRegisterShellHook        = user32.NewProc("RegisterShellHookWindow")
	pDeregisterShellHook      = user32.NewProc("DeregisterShellHookWindow")
	pSendMessageTimeout       = user32.NewProc("SendMessageTimeoutW")
	pPrivateExtractIcons      = user32.NewProc("PrivateExtractIconsW")
	pCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
)

// shell32, ole32, ntdll.
var (
	pShellNotifyIcon             = shell32.NewProc("Shell_NotifyIconW")
	pSHGetPropertyStoreForWindow = shell32.NewProc("SHGetPropertyStoreForWindow")
	pCoInitializeEx              = ole32.NewProc("CoInitializeEx")
	pCoUninitialize              = ole32.NewProc("CoUninitialize")
	pNtQueryInformationProcess   = ntdll.NewProc("NtQueryInformationProcess")
)

// kernel32.
var (
	pGetModuleHandle          = kernel32.NewProc("GetModuleHandleW")
	pGetCurrentThread         = kernel32.NewProc("GetCurrentThreadId")
	pSetProcessWorkingSetSize = kernel32.NewProc("SetProcessWorkingSetSize")
	pCreateMutex              = kernel32.NewProc("CreateMutexW")
)

// Numbers more than one file uses.
const (
	wmClose                        = 0x0010
	processQueryLimitedInformation = 0x1000
)

// WNDCLASSEXW, which the tray's window and the taskbar's hidden window both register.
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

// MSG, which both message loops read into.
type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
	_       uint32
}
