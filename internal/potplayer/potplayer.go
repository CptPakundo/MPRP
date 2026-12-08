// Package potplayer reads PotPlayer (Windows) through the window messages its control header documents
// (InternalSimpleCmd.h): play state, position, length, speed, and the playing file's path. Read-only: nothing is sent
// that changes the player. Elsewhere Query finds nothing.
package potplayer

import (
	"strings"

	"github.com/CptPakundo/MPRP/internal/core"
)

// What PotPlayer answers to its play-status question.
const (
	statusStopped = 0
	statusPaused  = 1
	statusPlaying = 2
)

// The playback speeds PotPlayer reports, in thousandths of normal speed (0.2x..12x); 0 comes from versions without it.
const (
	minSpeed  = 200
	maxSpeed  = 12000
	speedUnit = 1000
)

// The messages PotPlayer is asked with are in potplayer_windows.go; info below only needs their answers.

// info builds the Info of one PotPlayer window from its answers. path is the file (or address) PotPlayer plays, title
// the window title ("<file> - PotPlayer"), used when the path did not come.
func info(status, pos, dur, speed int, path, title string) *core.Info {
	state := core.StateNone
	switch status {
	case statusStopped:
		state = core.StateStopped
	case statusPaused:
		state = core.StatePaused
	case statusPlaying:
		state = core.StatePlaying
	}
	rate := 1.0
	if speed >= minSpeed && speed <= maxSpeed {
		rate = float64(speed) / speedUnit
	}
	if dur < 0 {
		dur = 0
	}
	if pos < 0 {
		pos = 0
	}
	path = strings.TrimSpace(path)
	if path == "" {
		name := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(title), "- PotPlayer"))
		if name == "" || name == "PotPlayer" {
			return core.NewInfo("", "", "", state, pos, dur, rate)
		}
		return core.NewInfo(name, "", "", state, pos, dur, rate)
	}
	if strings.Contains(path, "://") { // a stream: named by the last part of its address, no folder
		u := strings.SplitN(path, "?", 2)[0]
		return core.NewInfo(u[strings.LastIndex(u, "/")+1:], "", "", state, pos, dur, rate)
	}
	file := path
	if i := strings.LastIndexAny(path, `\/`); i >= 0 {
		file = path[i+1:]
	}
	return core.NewInfo(file, path, "", state, pos, dur, rate)
}
