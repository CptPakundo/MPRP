// Package winsys is the program's own place in the operating system: run-at-login, the settings window, the tray icon,
// this process (one copy at a time, handing memory back) and the system details for diagnostics. Windows is the main
// system; macOS and Linux have their own versions of each part where there is one (a LaunchAgent or an autostart
// entry, the default browser) and do without the rest (no registry; no tray icon on Linux). Setting up the players is
// internal/playersetup.
//
// Where the code splits by system: something every system does has one untagged entry point that picks the system once
// at its top, so every CI system builds, vets and tests it; a build constraint is only for code that cannot compile
// elsewhere or a feature one system alone has, and every file with one carries its //go:build line. The other systems
// get stand-ins for the exported entry points only, one file per constraint and topic, named *_other.go (never
// *_unix.go: that is not a constraint). A package's Win32 procs live in one place, win32_windows.go.
package winsys

import (
	"runtime"
	"sync/atomic"
)

// IsWindows is true on Windows.
const IsWindows = runtime.GOOS == "windows"

// programFile is the program file's path once the program has renamed it (SetProgramFile; nil: os.Executable).
var programFile atomic.Pointer[string]

// SetProgramFile tells this package the program file's new path after the program renamed its own file: on Windows
// os.Executable goes on naming the file the program was started from, and a pinned settings window must start the
// file that is there.
func SetProgramFile(path string) { programFile.Store(&path) }
