package winsys

import (
	"bytes"
	"image/png"
	"log/slog"

	"github.com/CptPakundo/MPRP/internal/logo"
)

// TrayOptions describes the tray icon (Windows) or menu bar icon (macOS).
type TrayOptions struct {
	Icon     []byte
	Badged   []byte      // the icon while Badge says so (Windows; macOS draws its own dot)
	Badge    func() bool // an update is waiting: the icon gets its dot
	Dir      string
	Tooltip  func() string // text shown on hover
	Running  func() bool   // decides "Stop showing on Discord" / "Show on Discord"
	OnOpen   func()
	OnToggle func()
	Hidden   func() bool // whether "Hide what I'm watching" is on (its menu item is ticked)
	OnHide   func()      // switches "Hide what I'm watching" over
	Streams  func() bool // whether "Show the title on my streams" is on (its menu item is ticked)
	OnStream func()      // switches "Show the title on my streams" over
	OnQuit   func()
	Log      func(level slog.Level, msg string)
}

// menuBarIcon draws the icon for the macOS menu bar at n x n pixels (18 points on a Retina screen): the program's logo
// in one colour (logo.Template), black on transparent, which macOS recolours for light and dark menu bars. With dot,
// a filled circle in the top right corner, set apart by a transparent gap, says an update waits. It lives outside
// macapp_darwin.go so it is built and tested on every system.
func menuBarIcon(n int, dot bool) []byte {
	var out bytes.Buffer
	_ = png.Encode(&out, logo.Template(n, n/18, dot))
	return out.Bytes()
}
