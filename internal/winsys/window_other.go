//go:build !windows

package winsys

import (
	"log/slog"
	"os"
	"strconv"
	"strings"
	"syscall"

	"github.com/CptPakundo/MPRP/internal/proc"
)

// FocusWindow reports false: only Windows can find the browser window of the settings by its profile. The caller
// then opens a window as usual (on macOS the native window is simply shown again).
func FocusWindow(profileDir string) bool { return false }

// AllowForeground does nothing here: only Windows restricts which process may take the foreground.
func AllowForeground(pid int) {}

// SettingsWindow finds nothing here: only Windows can find the settings window by its browser profile.
func SettingsWindow(profileDir string) uintptr { return 0 }

// WindowState reports no window here (see SettingsWindow).
func WindowState(h uintptr) (exists, minimised bool) { return false, false }

// CloseWindow does nothing here (see SettingsWindow).
func CloseWindow(h uintptr) bool { return false }

// NameWindow does nothing here: only Windows takes the settings window's taskbar button for the browser's. (macOS
// shows the settings in a window of the program's own.)
func NameWindow(profileDir string, log func(level slog.Level, msg string)) bool { return false }

// StopWindowIcon does nothing here (see NameWindow).
func StopWindowIcon() {}

// CloseWindowBrowser ends the browser that shows the settings window, including its helper processes. It only
// touches processes started with this program's own window profile (--user-data-dir=profileDir), never the user's
// regular browser, and returns how many it ended. When the window was opened in the default browser instead, there
// is nothing to end.
func CloseWindowBrowser(profileDir string) int {
	closeNativeWindow() // the macOS app's own window, if it has one
	if profileDir == "" {
		return 0
	}
	n := 0
	for _, pid := range profilePids(proc.Run("ps", "-axww", "-o", "pid=,args=").Stdout, profileDir, os.Getpid()) {
		if syscall.Kill(pid, syscall.SIGTERM) == nil {
			n++
		}
	}
	return n
}

// profilePids picks the processes of a "pid args" list that run with the window profile.
func profilePids(psOut, profileDir string, self int) []int {
	var out []int
	for _, l := range strings.Split(psOut, "\n") {
		pidText, args, ok := strings.Cut(strings.TrimSpace(l), " ")
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(pidText)
		if err != nil || pid == self || pid <= 1 {
			continue
		}
		if usesProfile(strings.TrimSpace(args), profileDir) {
			out = append(out, pid)
		}
	}
	return out
}
