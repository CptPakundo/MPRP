//go:build windows

package winsys

import (
	"encoding/binary"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/CptPakundo/MPRP/internal/assets"
	"github.com/CptPakundo/MPRP/internal/core"
)

// The settings window is a browser window, so Windows takes its taskbar button for the browser's: the button's menu
// names the browser, and "Pin to taskbar" would pin the browser. A window can carry an identity of its own (the
// System.AppUserModel properties: a name, an icon and the command that starts it again), and Windows accepts them
// from another process, so the program gives its window its own.
var (
	iidPropertyStore = syscall.GUID{Data1: 0x886D8EEB, Data2: 0x8CF2, Data3: 0x4446, Data4: [8]byte{0x8D, 0x02, 0xCD, 0xBA, 0x1D, 0xBD, 0xCF, 0x99}}
	appUserModel     = syscall.GUID{Data1: 0x9F4C2855, Data2: 0x9F79, Data3: 0x4B39, Data4: [8]byte{0xA8, 0xD0, 0xE1, 0xD4, 0x2D, 0xE1, 0xD5, 0xF3}}
)

// The System.AppUserModel properties of a window, by their number in appUserModel.
const (
	propRelaunchCommand     = 2
	propRelaunchIcon        = 3
	propRelaunchDisplayName = 4
	propAppID               = 5
)

const (
	vtLPWSTR                = 31  // a PROPVARIANT that holds a UTF-16 string
	coinitApartmentThreaded = 0x2 // COINIT_APARTMENTTHREADED: COM set up for this thread (single-threaded apartment)

	// the methods of IPropertyStore, by their place in its table
	storeRelease  = 2
	storeSetValue = 6
	storeCommit   = 7
)

// propertyKey is Windows' PROPERTYKEY, propVariant its PROPVARIANT for a string, propertyStore an IPropertyStore.
type (
	propertyKey struct {
		fmtid syscall.GUID
		pid   uint32
	}
	propVariant struct {
		vt  uint16
		_   [6]byte
		str *uint16
		_   uintptr
	}
	propertyStore struct{ methods *[8]uintptr }
)

// windowIdentity is what the settings window's taskbar button is given: the ID its buttons are grouped by (one per
// data folder, as for run-at-login), the name its menu shows, and the command and icon of a pinned button. A copy with
// a data folder of its own is started again with that folder.
func windowIdentity(exe, home string) (id, name, command, icon string) {
	command = `"` + exe + `"`
	if home = strings.TrimRight(strings.TrimSpace(home), `\/`); home != "" {
		command += ` --home "` + home + `"` // no trailing backslash: it would escape the closing quote
	}
	return core.CopyName(core.Name, home), core.Name, command, exe + ",0"
}

// nameWindow gives one window the program's identity and icons; false when the identity was not taken.
func nameWindow(hwnd uintptr, strs []windowString) bool {
	applyWindowIcons(hwnd)
	named := setWindowStrings(hwnd, strs) // the ID first: the other three belong to it
	applyWindowIcons(hwnd)                // the new ID can give the window a button of its own, drawn with its icon now
	return named
}

// iconState is what checkWindowIcons found.
type iconState int

const (
	iconsUnknown iconState = iota // they could not be read (or the program's are not loaded)
	iconsOurs                     // the window has the program's icons
	iconsSet                      // it had others: the program's were set again
)

// windowString is one System.AppUserModel property and its value.
type windowString struct {
	prop  uint32
	value string
}

// setWindowStrings writes the properties to the window's property store, in the order given; false when the store
// cannot be had or a value is refused.
func setWindowStrings(hwnd uintptr, values []windowString) bool {
	runtime.LockOSThread() // COM is set up per thread
	defer runtime.UnlockOSThread()
	if hr, _, _ := pCoInitializeEx.Call(0, coinitApartmentThreaded); int32(hr) >= 0 { // S_FALSE: already set up
		defer pCoUninitialize.Call()
	}
	var store *propertyStore
	hr, _, _ := pSHGetPropertyStoreForWindow.Call(hwnd, uintptr(unsafe.Pointer(&iidPropertyStore)), uintptr(unsafe.Pointer(&store)))
	if int32(hr) < 0 || store == nil {
		return false
	}
	self := uintptr(unsafe.Pointer(store))
	defer syscall.SyscallN(store.methods[storeRelease], self)
	ok := true
	for _, v := range values {
		s, err := syscall.UTF16PtrFromString(v.value)
		if err != nil {
			return false
		}
		key := propertyKey{fmtid: appUserModel, pid: v.prop}
		val := propVariant{vt: vtLPWSTR, str: s} // the store copies the string
		if hr, _, _ := syscall.SyscallN(store.methods[storeSetValue], self, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&val))); int32(hr) < 0 {
			ok = false
		}
	}
	if hr, _, _ := syscall.SyscallN(store.methods[storeCommit], self); int32(hr) < 0 {
		ok = false
	}
	return ok
}

var (
	// the program's icons for the window, read once (loadWindowIcons): a window only keeps their handles, so they are
	// kept for the program's life
	windowIconMu sync.Mutex
	windowIcons  [2]uintptr
)

const (
	wmSetIcon           = 0x0080
	iconResourceVersion = 0x00030000 // the version CreateIconFromResourceEx asks for
	smCxIcon            = 11         // the width of a large icon on this screen; smCxSmIcon (tray_windows.go) is the small one's
	wmGetIcon           = 0x007F
	wmGetIconTimeoutMs  = 200 // how long asking a window for its icon may take (SendMessageTimeout), in ms
	smtoAbortIfHung     = 0x0002
)

// icoImage finds in an .ico file the image for an icon of size px: the one of exactly that size, else the smallest
// larger one, else the largest (nil: none, or not an .ico file).
func icoImage(ico []byte, size int) []byte {
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[0:]) != 0 || binary.LittleEndian.Uint16(ico[2:]) != 1 {
		return nil
	}
	n := int(binary.LittleEndian.Uint16(ico[4:]))
	var best []byte
	bestW := 0
	for i := 0; i < n; i++ {
		e := 6 + 16*i
		if e+16 > len(ico) {
			return nil
		}
		w := int(ico[e])
		if w == 0 {
			w = 256
		}
		length, off := int(binary.LittleEndian.Uint32(ico[e+8:])), int(binary.LittleEndian.Uint32(ico[e+12:]))
		if length <= 0 || off < 0 || off+length > len(ico) {
			continue
		}
		better := best == nil ||
			(w >= size && (bestW < size || w < bestW)) || // a fitting one, smaller than the fitting one before
			(w < size && bestW < size && w > bestW) // none fits yet: the largest
		if better {
			best, bestW = ico[off:off+length], w
		}
	}
	return best
}

// loadWindowIcons makes the program's icon in the two sizes Windows asks a window for, each at exactly that size
// (the taskbar button and Alt+Tab use the large one, the title bar the small one), from the icon built into the
// program (so a program file that cannot be read yet, while a virus scanner looks at it, does not matter), else from
// the program file. A size that could be made is kept; one that could not is tried again next time. An icon handle is
// valid in every process of the session, so the browser's window can use one this program holds.
func loadWindowIcons(exe string) {
	windowIconMu.Lock()
	defer windowIconMu.Unlock()
	for i, metric := range []uintptr{smCxSmIcon, smCxIcon} {
		if windowIcons[i] != 0 {
			continue
		}
		size, _, _ := pGetSystemMetrics.Call(metric)
		var icon uintptr
		if img := icoImage(assets.Icon, int(size)); img != nil {
			b := append([]byte(nil), img...)
			icon, _, _ = pCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 1, iconResourceVersion, size, size, 0)
		}
		if icon == 0 && exe != "" {
			if path, err := syscall.UTF16PtrFromString(exe); err == nil {
				if n, _, _ := pPrivateExtractIcons.Call(uintptr(unsafe.Pointer(path)), 0, size, size, uintptr(unsafe.Pointer(&icon)), 0, 1, 0); int32(n) < 1 {
					icon = 0
				}
			}
		}
		windowIcons[i] = icon
	}
}

// haveWindowIcons says whether both of the program's icons could be made.
func haveWindowIcons() bool {
	windowIconMu.Lock()
	defer windowIconMu.Unlock()
	return windowIcons[0] != 0 && windowIcons[1] != 0
}

// checkWindowIcons gives the window the icons loadWindowIcons made again where it has others, and says what it found.
// (Setting them when it has them already would make the taskbar button redraw, which the shell hook reports: it would
// never end.)
func checkWindowIcons(hwnd uintptr) iconState {
	windowIconMu.Lock()
	want := windowIcons
	windowIconMu.Unlock()
	state := iconsOurs
	for i, icon := range want {
		var has uintptr
		r, _, _ := pSendMessageTimeout.Call(hwnd, wmGetIcon, uintptr(i), 0, smtoAbortIfHung, wmGetIconTimeoutMs, uintptr(unsafe.Pointer(&has)))
		if icon == 0 || r == 0 {
			state = iconsUnknown
			continue
		}
		if has != icon {
			applyWindowIcons(hwnd)
			return iconsSet
		}
	}
	return state
}

// applyWindowIcons gives the window the icons loadWindowIcons made.
func applyWindowIcons(hwnd uintptr) {
	windowIconMu.Lock()
	defer windowIconMu.Unlock()
	for i, icon := range windowIcons { // i is also WM_SETICON's ICON_SMALL (0) and ICON_BIG (1)
		if icon != 0 {
			pPostMessage.Call(hwnd, wmSetIcon, uintptr(i), icon)
		}
	}
}
