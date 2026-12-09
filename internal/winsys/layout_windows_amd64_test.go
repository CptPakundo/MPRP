//go:build windows && amd64

package winsys

import (
	"testing"
	"unsafe"
)

// The structures handed to Windows must have the layout Windows documents (64-bit): a field moved, resized or added
// would still compile and then break the call. The numbers are the documented offsets and sizes of WNDCLASSEXW,
// MSG, POINT, NOTIFYICONDATAW, PROPERTYKEY and PROPVARIANT.
func TestWin32Layouts(t *testing.T) {
	var (
		wc wndClassEx
		m  msg
		pt point
		n  notifyIconData
		k  propertyKey
		v  propVariant
	)
	for _, c := range []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"wndClassEx size", unsafe.Sizeof(wc), 80},
		{"wndClassEx.cbSize", unsafe.Offsetof(wc.cbSize), 0},
		{"wndClassEx.style", unsafe.Offsetof(wc.style), 4},
		{"wndClassEx.lpfnWndProc", unsafe.Offsetof(wc.lpfnWndProc), 8},
		{"wndClassEx.cbClsExtra", unsafe.Offsetof(wc.cbClsExtra), 16},
		{"wndClassEx.cbWndExtra", unsafe.Offsetof(wc.cbWndExtra), 20},
		{"wndClassEx.hInstance", unsafe.Offsetof(wc.hInstance), 24},
		{"wndClassEx.hIcon", unsafe.Offsetof(wc.hIcon), 32},
		{"wndClassEx.hCursor", unsafe.Offsetof(wc.hCursor), 40},
		{"wndClassEx.hbrBackground", unsafe.Offsetof(wc.hbrBackground), 48},
		{"wndClassEx.lpszMenuName", unsafe.Offsetof(wc.lpszMenuName), 56},
		{"wndClassEx.lpszClassName", unsafe.Offsetof(wc.lpszClassName), 64},
		{"wndClassEx.hIconSm", unsafe.Offsetof(wc.hIconSm), 72},

		{"point size", unsafe.Sizeof(pt), 8},
		{"point.x", unsafe.Offsetof(pt.x), 0},
		{"point.y", unsafe.Offsetof(pt.y), 4},

		{"msg size", unsafe.Sizeof(m), 48},
		{"msg.hwnd", unsafe.Offsetof(m.hwnd), 0},
		{"msg.message", unsafe.Offsetof(m.message), 8},
		{"msg.wParam", unsafe.Offsetof(m.wParam), 16},
		{"msg.lParam", unsafe.Offsetof(m.lParam), 24},
		{"msg.time", unsafe.Offsetof(m.time), 32},
		{"msg.pt", unsafe.Offsetof(m.pt), 36},

		{"notifyIconData size", unsafe.Sizeof(n), 976},
		{"notifyIconData.cbSize", unsafe.Offsetof(n.cbSize), 0},
		{"notifyIconData.hWnd", unsafe.Offsetof(n.hWnd), 8},
		{"notifyIconData.uID", unsafe.Offsetof(n.uID), 16},
		{"notifyIconData.uFlags", unsafe.Offsetof(n.uFlags), 20},
		{"notifyIconData.uCallbackMessage", unsafe.Offsetof(n.uCallbackMessage), 24},
		{"notifyIconData.hIcon", unsafe.Offsetof(n.hIcon), 32},
		{"notifyIconData.szTip", unsafe.Offsetof(n.szTip), 40},
		{"notifyIconData.dwState", unsafe.Offsetof(n.dwState), 296},
		{"notifyIconData.dwStateMask", unsafe.Offsetof(n.dwStateMask), 300},
		{"notifyIconData.szInfo", unsafe.Offsetof(n.szInfo), 304},
		{"notifyIconData.uVersion", unsafe.Offsetof(n.uVersion), 816},
		{"notifyIconData.szInfoTitle", unsafe.Offsetof(n.szInfoTitle), 820},
		{"notifyIconData.dwInfoFlags", unsafe.Offsetof(n.dwInfoFlags), 948},
		{"notifyIconData.guidItem", unsafe.Offsetof(n.guidItem), 952},
		{"notifyIconData.hBalloonIcon", unsafe.Offsetof(n.hBalloonIcon), 968},

		{"propertyKey size", unsafe.Sizeof(k), 20},
		{"propertyKey.fmtid", unsafe.Offsetof(k.fmtid), 0},
		{"propertyKey.pid", unsafe.Offsetof(k.pid), 16},

		{"propVariant size", unsafe.Sizeof(v), 24},
		{"propVariant.vt", unsafe.Offsetof(v.vt), 0},
		{"propVariant.str", unsafe.Offsetof(v.str), 8},
	} {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, c.got, c.want)
		}
	}
}
