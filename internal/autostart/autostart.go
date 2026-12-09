// Package autostart starts the program at login: the registry's Run value on Windows (with the switch Windows keeps
// for it under StartupApproved\Run, Task Manager > Startup apps), a LaunchAgent on macOS and an XDG autostart entry on
// Linux. A copy with a data folder of its own (MPRP_HOME) gets an entry of its own, so it never switches the installed
// program's on or off. It also carries an entry of the program's former name over (Migrate) and follows the program
// file's rename (FollowRename). It is the only code that writes the Run key and the login items.
package autostart

import (
	"encoding/hex"
	"errors"
	"os"
	"runtime"
	"strings"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/proc"
)

// isWindows is true on Windows.
const isWindows = runtime.GOOS == "windows"

// runNameBase is the name of the registry value that starts the program at login.
const runNameBase = core.Name

// runName is the registry value for run-at-login. A copy that uses a data folder of its own (MPRP_HOME: a portable
// setup, a test, a development build) gets a value of its own, derived from that folder, so it can never switch the
// installed program's run-at-login on or off.
func runName() string { return runNameFor(os.Getenv("MPRP_HOME")) }

// runCommand is the registry value's command line. A copy with its own data folder passes it on with --home, so the
// copy started at login uses that folder too (the registry cannot set MPRP_HOME the way a LaunchAgent can).
func runCommand(exe, home string) string {
	cmd := `"` + exe + `" --background`
	if home = strings.TrimRight(strings.TrimSpace(home), `\/`); home != "" {
		cmd += ` --home "` + home + `"` // no trailing backslash: it would escape the closing quote
	}
	return cmd
}

func runNameFor(home string) string { return nameFor(runNameBase, home) }

// formerRunName is the run-at-login value (and login item) of this copy under the program's former name.
func formerRunName() string { return nameFor(core.FormerName, os.Getenv("MPRP_HOME")) }

// nameFor is the name base, for the copy with the data folder home ("": the default one).
func nameFor(base, home string) string { return core.CopyName(base, home) }

// runKey is the registry key whose values start programs at login.
const runKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

// Get reports whether the registry's Run entry (macOS: the LaunchAgent; Linux: the autostart entry) is there
// and names a program file with the same name as this one (it does not compare the full path).
func Get(exe string) bool {
	if !isWindows {
		return getLoginItem(exe)
	}
	data, ok := registryRunValue(runName())
	return ok && runEntryNames(data, exe) && !startupDisabled(approvedData(runName()))
}

// approvedData is Windows' own startup switch for a Run value (nil when there is none).
func approvedData(name string) []byte {
	d, _ := registryStartupApproved(name)
	return d
}

// startupDisabled reads the value Windows keeps under StartupApproved\Run when the user switches an entry off in Task
// Manager > Startup apps: the first byte is even (0x02, 0x06) when the entry is enabled and odd (0x03, 0x07) when it
// is disabled. No value, or an empty one, means enabled.
func startupDisabled(data []byte) bool {
	return len(data) > 0 && data[0]&1 == 1
}

// startupApprovedKey is the key where Windows keeps that switch, one value per Run value.
const startupApprovedKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`

// runEntryNames says whether the Run entry's command line names a program file with the same name as exe (case does
// not matter; the folder is not compared).
func runEntryNames(command, exe string) bool {
	// the file's name after the last separator of either kind: a Windows path is compared on every system (tests)
	name := exe[strings.LastIndexAny(exe, `\/`)+1:]
	return name != "" && strings.Contains(strings.ToLower(command), strings.ToLower(name))
}

// writeRunValue makes the Run value name start exe. A value that is already right is left alone: no helper process
// at every start of the program.
func writeRunValue(name, exe string) error {
	want := runCommand(exe, os.Getenv("MPRP_HOME"))
	if cur, found := registryRunValue(name); found && cur == want {
		return nil
	}
	return proc.Run("reg", "add", runKey, "/v", name, "/t", "REG_SZ", "/d", want, "/f").Err
}

// Refresh keeps the run-at-login entry pointing at this copy of the program, which may have been moved: the
// program calls it at every start while the setting is on. Unlike Set(true, ...) it leaves Windows' own
// switch alone: a user who turned the entry off in Task Manager meant it, and only turning the setting on in the
// window turns it back on.
func Refresh(exe string) bool {
	if !isWindows {
		return setLoginItem(true, exe) == nil
	}
	return writeRunValue(runName(), exe) == nil
}

// Set adds or removes the registry entry (or the login item); the error says why the system refused (nil: done).
func Set(enabled bool, exe string) error {
	if !isWindows {
		return setLoginItem(enabled, exe)
	}
	name := runName()
	if enabled {
		err := writeRunValue(name, exe)
		// switched off in Task Manager: whoever turns the setting on here wants it on
		if startupDisabled(approvedData(name)) {
			proc.Run("reg", "delete", startupApprovedKey, "/v", name, "/f")
		}
		return err
	}
	proc.Run("reg", "delete", runKey, "/v", name, "/f")
	if _, found := registryStartupApproved(name); found {
		proc.Run("reg", "delete", startupApprovedKey, "/v", name, "/f") // nothing of ours is left behind
	}
	if _, still := registryRunValue(name); still { // a delete that failed leaves the entry: the program would still start
		return errors.New("the registry entry could not be removed")
	}
	return nil
}

// runRegistry is what the run-at-login migration needs of the registry: the Run values and Windows' own startup
// switch for each (StartupApproved\Run). systemRegistry is the real one; the tests pass a map.
type runRegistry struct {
	run            func(name string) (string, bool)
	approved       func(name string) ([]byte, bool)
	setRun         func(name, command string) bool
	setApproved    func(name string, data []byte) bool
	deleteRun      func(name string) bool
	deleteApproved func(name string) bool
}

var systemRegistry = runRegistry{
	run:      registryRunValue,
	approved: registryStartupApproved,
	setRun: func(name, command string) bool {
		return proc.Run("reg", "add", runKey, "/v", name, "/t", "REG_SZ", "/d", command, "/f").OK
	},
	setApproved: func(name string, data []byte) bool {
		return proc.Run("reg", "add", startupApprovedKey, "/v", name, "/t", "REG_BINARY", "/d", hex.EncodeToString(data), "/f").OK
	},
	deleteRun:      func(name string) bool { return proc.Run("reg", "delete", runKey, "/v", name, "/f").OK },
	deleteApproved: func(name string) bool { return proc.Run("reg", "delete", startupApprovedKey, "/v", name, "/f").OK },
}

// Migrate carries run-at-login over from the program's former name: the Run value (Windows), the
// LaunchAgent (macOS) or the autostart entry (Linux) of that name is replaced by one of the current name that starts
// this program file. On Windows a start switched off in Task Manager stays switched off. The program calls it at every
// start; it does nothing when there is no entry of the former name. It gives a sentence for the log ("" when there was
// nothing to do).
func Migrate(exe string) string {
	home := os.Getenv("MPRP_HOME")
	if !isWindows {
		h, _ := os.UserHomeDir()
		return migrateLoginItem(runtime.GOOS, h, os.Getenv("XDG_CONFIG_HOME"), exe, home)
	}
	return migrateRunValue(systemRegistry, formerRunName(), runName(), runCommand(exe, home))
}

// migrateRunValue moves the Run value from (and its startup switch) to the name to, with command as its command line.
// A value of that name that is there already is kept. When the new entry cannot be written, the former one is left as
// it is: a start at login that still works beats none.
func migrateRunValue(r runRegistry, from, to, command string) string {
	_, hasRun := r.run(from)
	approved, hasApproved := r.approved(from)
	if !hasRun && !hasApproved {
		return ""
	}
	if !hasRun { // a switch left without its value: Windows' leftover
		r.deleteApproved(from)
		return "Removed the leftover Task Manager entry " + from + " of the program's former name."
	}
	// the switch first: a start the user switched off must never come back on, even for a moment
	wroteApproved := false
	if _, has := r.approved(to); hasApproved && len(approved) > 0 && !has {
		if !r.setApproved(to, approved) {
			return "Could not carry the run-at-login entry " + from + " over to " + to + "; it is left as it was."
		}
		wroteApproved = true
	}
	if _, has := r.run(to); !has && !r.setRun(to, command) {
		if wroteApproved {
			r.deleteApproved(to)
		}
		return "Could not carry the run-at-login entry " + from + " over to " + to + "; it is left as it was."
	}
	r.deleteRun(from)
	if hasApproved {
		r.deleteApproved(from)
	}
	note := "Moved the run-at-login entry " + from + " to " + to + " (the program's new name)"
	if startupDisabled(approved) {
		note += "; it stays switched off in Task Manager"
	}
	return note + "."
}

// FollowRename points the run-at-login entry (Windows: the Run value; macOS, Linux: the login item) of this copy at
// newExe after the program renamed its own file from oldExe (see the program's renameProgramFile). Only an entry that
// names oldExe is rewritten, so one switched off stays off and one of another copy is left alone; on Windows the
// Task Manager switch is not touched. It gives a sentence for the log ("" when no entry named oldExe).
func FollowRename(oldExe, newExe string) string {
	home := os.Getenv("MPRP_HOME")
	if !isWindows {
		return followLoginItem(runtime.GOOS, userLoginItem(), oldExe, newExe, home)
	}
	return followRunValue(systemRegistry, runName(), oldExe, newExe, home)
}

// followRunValue rewrites the Run value name to start newExe when its command line names oldExe (case does not
// matter: Windows paths).
func followRunValue(r runRegistry, name, oldExe, newExe, home string) string {
	cur, ok := r.run(name)
	if !ok || oldExe == "" || !strings.Contains(strings.ToLower(cur), strings.ToLower(oldExe)) {
		return ""
	}
	if !r.setRun(name, runCommand(newExe, home)) {
		return "Could not point the run-at-login entry " + name + " at " + newExe + "; it still names " + oldExe + "."
	}
	return "The run-at-login entry " + name + " now starts " + newExe + "."
}
