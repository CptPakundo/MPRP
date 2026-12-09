package main

import (
	"bytes"
	"image/png"
	"log/slog"
	"runtime"

	"github.com/CptPakundo/MPRP/internal/assets"
	"github.com/CptPakundo/MPRP/internal/capture"
	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/logo"
	"github.com/CptPakundo/MPRP/internal/notify"
	"github.com/CptPakundo/MPRP/internal/store"
	"github.com/CptPakundo/MPRP/internal/winsys"
)

// startTray puts up the tray icon (Windows) or the menu bar icon (macOS); elsewhere there is none.
func (a *app) startTray() *winsys.Tray { return winsys.StartTray(a.trayOptions()) }

// trayOptions are the tray icon's or the menu bar icon's texts and actions. Each action runs through engine.Safe: a
// crash in one is logged and ends only that action.
func (a *app) trayOptions() winsys.TrayOptions {
	return winsys.TrayOptions{
		Icon: assets.Icon, Badged: assets.IconUpdate, Dir: a.st.Dir, Log: a.log,
		Badge:   func() bool { return a.upd.newer() != nil }, // the dot: an update waits
		Tooltip: func() string { return trayTooltip(a.eng.Status()) },
		Running: func() bool { return a.eng.Status().Running },
		OnOpen:  a.safely("Opening the window from the tray", a.openWindow),
		OnToggle: a.safely("The tray's Start/Stop", func() {
			if a.eng.Status().Running {
				a.eng.Stop()
			} else {
				a.eng.Start()
			}
		}),
		Hidden: func() bool { return a.eng.Config().HideTitle },
		OnHide: a.safely("The tray's Hide what I'm watching", func() {
			setHideTitle(a.st, a.eng, a.log, !a.eng.Config().HideTitle)
		}),
		Streams: func() bool { return streamTitleOn(a.eng.Config().StreamTitle) },
		OnStream: a.safely("The tray's Show the title on my streams", func() {
			setStreamTitle(a.st, a.eng, a.log, !streamTitleOn(a.eng.Config().StreamTitle))
		}),
		OnQuit: a.safely("The tray's Quit", a.quit),
	}
}

// safely is fn run through engine.Safe, named by what: a crash in it is logged and ends only fn.
func (a *app) safely(what string, fn func()) func() {
	return func() { engine.Safe(a.log, what, fn) }
}

// trayTooltipMax is the longest tooltip in characters (Windows cuts tooltips at 63).
const trayTooltipMax = 62

// trayTooltip is the icon's tooltip and the menu's status line (Windows cuts tooltips at 63 characters).
func trayTooltip(s engine.Status) string {
	t := "MPRP - "
	switch {
	case !s.Running:
		t += "Not showing on Discord"
	case s.NowPlaying != nil:
		t += *s.NowPlaying
	case s.Hidden:
		t += "On your Never show list"
	case s.Discord == "connected" || s.Discord == "standby":
		if s.PlayerAnswers {
			t += "Nothing playing"
		} else {
			t += "No player found"
		}
	default:
		t += "Waiting for Discord"
	}
	if r := []rune(t); len(r) > trayTooltipMax {
		t = string(r[:trayTooltipMax])
	}
	return t
}

// notifyOverBus: with no tray icon, notifications go to the desktop's notification service over D-Bus (Linux).
var notifyOverBus = runtime.GOOS == "linux"

// notify shows a notification; a click on it opens the settings window. Windows shows it next to the tray icon, macOS
// through the menu bar app, Linux through the desktop's notification service. It reports whether it was shown.
func (a *app) notify(title, text string) bool {
	if t := a.getTray(); t != nil {
		return t.Balloon(title, text)
	}
	if !notifyOverBus {
		return false
	}
	a.mu.Lock()
	if a.notifier == nil {
		a.notifier = &notify.Notifier{AppName: "MPRP", Log: a.log,
			OnClick: a.safely("Opening the window from a notification", a.openWindow)}
	}
	n := a.notifier
	a.mu.Unlock()
	return n.Show(title, text)
}

func (a *app) getNotifier() *notify.Notifier {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.notifier
}

// streamTitleOn says whether the setting does anything on this system: "auto" only where the program can tell when
// Discord shares the screen.
func streamTitleOn(mode core.StreamMode) bool {
	return mode == core.StreamAlways || (mode == core.StreamAuto && capture.Supported())
}

// setStreamTitle switches "Show the title on my streams" from the menu, between the two values this system's window
// offers: by itself while Discord shares the screen and never, where that can be told; all the time and never (which
// "auto" is there) elsewhere.
func setStreamTitle(st *store.Store, eng *engine.Engine, log func(level slog.Level, msg string), on bool) {
	supported := capture.Supported()
	mode := core.StreamAuto // by itself where the program can tell; never where it cannot
	switch {
	case on && !supported:
		mode = core.StreamAlways
	case !on && supported:
		mode = core.StreamOff
	}
	if err := st.SetSettings(map[string]any{"streamTitle": string(mode)}); err != nil {
		log(slog.LevelError, "Could not save Show the title on my streams: "+err.Error())
		return
	}
	applySettings(st, eng)
	if on {
		log(slog.LevelInfo, "Show the title on my streams turned on from the menu.")
	} else {
		log(slog.LevelInfo, "Show the title on my streams turned off from the menu.")
	}
}

// setHideTitle switches "Hide what I'm watching" from the tray or the menu bar, saved like a switch in the window.
func setHideTitle(st *store.Store, eng *engine.Engine, log func(level slog.Level, msg string), on bool) {
	if err := st.SetSettings(map[string]any{"hideTitle": on}); err != nil {
		log(slog.LevelError, "Could not save Hide what I'm watching: "+err.Error())
		return
	}
	applySettings(st, eng)
	if on {
		log(slog.LevelInfo, "Hide what I'm watching turned on from the menu.")
	} else {
		log(slog.LevelInfo, "Hide what I'm watching turned off from the menu.")
	}
}

// settingsIconSize is the settings page icon's size in pixels.
const settingsIconSize = 256

// logoPNG is the logo as a 256 px PNG for the settings page's icon (/icon.png). The browser shows the page's icon on
// the window's taskbar button, and the .ico it would otherwise take holds only small sizes, which look blurry there.
func logoPNG() []byte {
	var b bytes.Buffer
	if png.Encode(&b, logo.Image(settingsIconSize, false)) != nil {
		return nil
	}
	return b.Bytes()
}
