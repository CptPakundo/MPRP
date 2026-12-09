package winsys

import (
	"runtime"
	"strings"

	"github.com/CptPakundo/MPRP/internal/proc"
)

// runningExes lists the paths of the running programs of the given players.
func runningExes(list []player) []string {
	if !IsWindows {
		return unixRunningExes(list)
	}
	var names []string
	for _, p := range list {
		for _, n := range p.procs {
			names = append(names, "'"+n+"'")
		}
	}
	r := proc.Run("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		"Get-Process -Name "+strings.Join(names, ",")+" -ErrorAction SilentlyContinue | ForEach-Object { try { $_.Path } catch {} }")
	var out []string
	for _, l := range strings.Split(r.Stdout, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// runningPlayers lists MPC-HC and MPC-BE executables that are running (the ones closed while settings change).
func runningPlayers() []string { return runningExes(players) }

// RunningNames lists the supported players that are running right now ("MPC-HC", "MPC-QT", ...), for diagnostics.
func RunningNames() []string {
	all := append(append(append([]player{}, players...), otherPlayers...), readOnlyPlayers...)
	if !IsWindows {
		all = append(all, unixPlayers...)
	}
	exes := runningExes(all)
	var out []string
	for _, p := range all {
		for _, e := range exes {
			if p.belongs(e) {
				out = append(out, p.name)
				break
			}
		}
	}
	return out
}

// SystemInfo describes the operating system for diagnostics (no user or machine names).
func SystemInfo() string {
	if !IsWindows {
		return unixSystemInfo()
	}
	if v := strings.TrimSpace(proc.Run("cmd.exe", "/c", "ver").Stdout); v != "" {
		return v
	}
	return runtime.GOOS + "/" + runtime.GOARCH
}
