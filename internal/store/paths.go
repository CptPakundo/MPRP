package store

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/CptPakundo/MPRP/internal/core"
)

// DataDir is where everything lives:
//
//	Windows: %LOCALAPPDATA%\MPRP      (override with MPRP_HOME)
//	macOS:   ~/Library/Application Support/MPRP
//	Linux:   $XDG_DATA_HOME/MPRP, else ~/.local/share/MPRP
//	config.json  settings    mprp.log  log    artwork-cache.json  cover cache
//	stats.json   local counts    ipc.json  the running copy's port and token    instance.lock  single instance (macOS, Linux)
func DataDir() string {
	if v := os.Getenv("MPRP_HOME"); v != "" {
		return v
	}
	return dataDirNamed(core.Name)
}

// FormerDataDir is the data folder the program used under its former name (core.FormerName), which MoveFormerData
// carries over; "" for a copy with a data folder of its own (MPRP_HOME), which never moves anything.
func FormerDataDir() string {
	if os.Getenv("MPRP_HOME") != "" {
		return ""
	}
	return dataDirNamed(core.FormerName)
}

// dataDirNamed is the system's place for the data folder of a program called name.
func dataDirNamed(name string) string {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			base = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(base, name)
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", name)
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, name)
}
