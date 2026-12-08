package store

import (
	"strings"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/jsonx"
	"github.com/CptPakundo/MPRP/internal/jsre"
)

// App holds the settings that belong to the program itself rather than the presence.
type App struct {
	AutoStart      bool   `json:"autoStart"`      // run at login (the registry value, login item or autostart entry is the source of truth; this mirrors it)
	StartPresence  bool   `json:"startPresence"`  // begin sending presence as soon as the app opens
	CheckUpdates   bool   `json:"checkUpdates"`   // look for a newer release at start, then every six hours
	AutoUpdate     bool   `json:"autoUpdate"`     // install a found update by itself at a quiet moment (needs checkUpdates; Windows and Linux)
	UpdateRepo     string `json:"updateRepo"`     // "owner/repo" on GitHub that publishes releases with MPRP.exe
	WelcomeSeen    bool   `json:"welcomeSeen"`    // the first-run welcome card was dismissed (existing installs count as having seen it)
	OpenWindow     bool   `json:"openWindow"`     // show the window when the program is started by hand (it always starts in the tray at login)
	MinimizeToTray bool   `json:"minimizeToTray"` // a minimised settings window goes to the tray instead of the taskbar (Windows)
	SeenVersion    string `json:"seenVersion"`    // the version whose changelog was last shown ("" = none yet: a new install, or one from before changelogs)
}

// formerUpdateRepo is the default update source under the program's former name. config.json holds the default once
// any program setting was saved, so an install from before the rename has it; it reads as DefaultUpdateRepo.
const formerUpdateRepo = "CptPakundo/" + core.FormerName

// updateRepo is the update source as saved, with the former default read as the current one.
func updateRepo(saved string) string {
	if strings.EqualFold(saved, formerUpdateRepo) {
		return DefaultUpdateRepo
	}
	return saved
}

var appKeys = []string{"autoStart", "startPresence", "checkUpdates", "autoUpdate", "updateRepo", "openWindow", "minimizeToTray", "welcomeSeen", "seenVersion"}

// defaultApp is the program's own settings before anything is saved.
var defaultApp = App{StartPresence: true, CheckUpdates: true, AutoUpdate: true, UpdateRepo: DefaultUpdateRepo, OpenWindow: true, MinimizeToTray: true}

// appDefaults is defaultApp as a config.json block (seenVersion is left out: it is written only once a changelog was
// shown).
func appDefaults() *jsonx.Obj {
	o := jsonx.NewObj()
	o.Set("autoStart", defaultApp.AutoStart)
	o.Set("startPresence", defaultApp.StartPresence)
	o.Set("checkUpdates", defaultApp.CheckUpdates)
	o.Set("autoUpdate", defaultApp.AutoUpdate)
	o.Set("updateRepo", defaultApp.UpdateRepo)
	o.Set("openWindow", defaultApp.OpenWindow)
	o.Set("minimizeToTray", defaultApp.MinimizeToTray)
	o.Set("welcomeSeen", defaultApp.WelcomeSeen)
	return o
}

// boolOr reads a boolean setting from the app block, or def when it is missing or not a boolean.
func boolOr(o *jsonx.Obj, key string, def bool) bool {
	if o != nil {
		if b, ok := o.M[key].(bool); ok {
			return b
		}
	}
	return def
}

// strOr reads a text setting from the app block, or def when it is missing or not text.
func strOr(o *jsonx.Obj, key, def string) string {
	if o != nil {
		if s, ok := o.M[key].(string); ok {
			return s
		}
	}
	return def
}

// App returns the program's own settings.
func (s *Store) App() App {
	s.mu.Lock()
	o := s.readOrLast()
	s.mu.Unlock()
	cur, _ := o.M["app"].(*jsonx.Obj)
	d := defaultApp
	return App{
		AutoStart:      boolOr(cur, "autoStart", d.AutoStart),
		StartPresence:  boolOr(cur, "startPresence", d.StartPresence),
		CheckUpdates:   boolOr(cur, "checkUpdates", d.CheckUpdates),
		AutoUpdate:     boolOr(cur, "autoUpdate", d.AutoUpdate),
		UpdateRepo:     updateRepo(strOr(cur, "updateRepo", d.UpdateRepo)),
		WelcomeSeen:    boolOr(cur, "welcomeSeen", d.WelcomeSeen),
		OpenWindow:     boolOr(cur, "openWindow", d.OpenWindow),
		MinimizeToTray: boolOr(cur, "minimizeToTray", d.MinimizeToTray),
		SeenVersion:    strOr(cur, "seenVersion", d.SeenVersion),
	}
}

var reRepo = jsre.MustCompile(`^[\w.-]+\/[\w.-]+$`, "")

func orEmpty(v any) any {
	switch x := v.(type) {
	case nil:
		return ""
	case bool:
		if !x {
			return ""
		}
	case float64:
		if x == 0 {
			return ""
		}
	}
	return v
}
