package store

import (
	"reflect"
	"strings"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/jsonx"
	"github.com/CptPakundo/MPRP/internal/jsre"
)

// App holds the settings that belong to the program itself rather than the presence: the "app" block of config.json,
// in the order the file writes it (welcomeSeen after minimizeToTray, where it has always been). Every field is a
// setting with its default in defaultApp, except one tagged app:"kept" (not written with the defaults, and kept by
// Restore defaults). One tagged app:"repo" must look like owner/repo. A field is a bool or a string (appFields checks
// it at start).
type App struct {
	AutoStart      bool   `json:"autoStart"`              // run at login (the registry value, login item or autostart entry is the source of truth; this mirrors it)
	StartPresence  bool   `json:"startPresence"`          // begin sending presence as soon as the app opens
	CheckUpdates   bool   `json:"checkUpdates"`           // look for a newer release at start, then every six hours
	AutoUpdate     bool   `json:"autoUpdate"`             // install a found update by itself at a quiet moment (needs checkUpdates; Windows and Linux)
	UpdateRepo     string `json:"updateRepo" app:"repo"`  // "owner/repo" on GitHub that publishes releases with MPRP.exe
	OpenWindow     bool   `json:"openWindow"`             // show the window when the program is started by hand (it always starts in the tray at login)
	MinimizeToTray bool   `json:"minimizeToTray"`         // a minimised settings window goes to the tray instead of the taskbar (Windows)
	WelcomeSeen    bool   `json:"welcomeSeen"`            // the first-run welcome card was dismissed (existing installs count as having seen it)
	SeenVersion    string `json:"seenVersion" app:"kept"` // the version whose changelog was last shown ("" = none yet: a new install, or one from before changelogs)
}

// The values of App's app tag.
const (
	appKept = "kept" // not a setting: left out of the defaults, kept by Restore defaults
	appRepo = "repo" // an update source: owner/repo, or empty
)

// appField is one field of App as config.json and the window see it.
type appField struct {
	key        string // the field's name in the app block
	index      int    // the field's place in App
	text       bool   // a string field (else a bool)
	repo, kept bool   // tagged app:"repo", app:"kept"
}

// appFields are App's fields in order. A field of another kind than bool or string, an unknown app tag, or app:"repo"
// on a field that is not text stops the program at start: each would otherwise be read, saved or reset wrongly
// without a sound.
var appFields = func() []appField {
	var fields []appField
	t := reflect.TypeOf(App{})
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		f := appField{key: strings.Split(sf.Tag.Get("json"), ",")[0], index: i}
		switch sf.Type.Kind() {
		case reflect.Bool:
		case reflect.String:
			f.text = true
		default:
			panic("store: App." + sf.Name + " has the kind " + sf.Type.Kind().String() + "; an app setting is a bool or a string")
		}
		switch tag := sf.Tag.Get("app"); tag {
		case "":
		case appKept:
			f.kept = true
		case appRepo:
			f.repo = true
		default:
			panic("store: App." + sf.Name + " has the unknown tag app:\"" + tag + "\"")
		}
		if f.repo && !f.text {
			panic("store: App." + sf.Name + " is tagged app:\"" + appRepo + "\" but is not a string")
		}
		fields = append(fields, f)
	}
	return fields
}()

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

// defaultApp is the program's own settings before anything is saved.
var defaultApp = App{StartPresence: true, CheckUpdates: true, AutoUpdate: true, UpdateRepo: DefaultUpdateRepo, OpenWindow: true, MinimizeToTray: true}

// appDefaults is defaultApp as a config.json block: every field but the kept one, in App's order.
func appDefaults() *jsonx.Obj {
	o := jsonx.NewObj()
	d := reflect.ValueOf(defaultApp)
	for _, f := range appFields {
		if !f.kept {
			o.Set(f.key, d.Field(f.index).Interface())
		}
	}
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
	return readApp(cur)
}

// readApp is the app block cur (nil: none) as App: each value of the wrong kind or missing is its default, and the
// update source reads the former default as the current one.
func readApp(cur *jsonx.Obj) App {
	a := defaultApp
	v := reflect.ValueOf(&a).Elem()
	for _, f := range appFields {
		field := v.Field(f.index)
		if !f.text {
			field.SetBool(boolOr(cur, f.key, field.Bool()))
			continue
		}
		s := strOr(cur, f.key, field.String())
		if f.repo {
			s = updateRepo(s)
		}
		field.SetString(s)
	}
	return a
}

// cleanApp is the app block to save: the saved block cur (nil: none) over the defaults, with the window's patch on
// top. A switch is on for true and "true" only, so a number 1 is off (unlike Clean's rule for the presence settings);
// text is trimmed, and an update source that is not owner/repo is refused.
func cleanApp(patch, cur *jsonx.Obj) (*jsonx.Obj, error) {
	app := appDefaults()
	if cur != nil {
		for _, k := range cur.Keys {
			app.Set(k, cur.M[k])
		}
	}
	for _, f := range appFields {
		v, present := patch.M[f.key]
		if !present {
			continue
		}
		if !f.text {
			b, _ := v.(bool)
			if str, ok := v.(string); ok {
				b = str == "true"
			}
			app.Set(f.key, b)
			continue
		}
		s := core.Trim(jsString(orEmpty(v)))
		if f.repo && s != "" && !reRepo.Test(s) {
			return nil, &ValidationError{"Update source must look like owner/repo"}
		}
		app.Set(f.key, s)
	}
	return app, nil
}

// putApp makes the app block of the file o the saved block with patch on top (cleanApp), in the saved block's place.
func putApp(o, patch *jsonx.Obj) error {
	saved, _ := o.M["app"].(*jsonx.Obj)
	app, err := cleanApp(patch, saved)
	if err != nil {
		return err
	}
	o.Set("app", app)
	return nil
}

// ChangeApp changes the program's own settings: change gets them as they are saved, and the fields it changes are
// saved as the window's save saves them (Update with {"app": {...}}), so config.json keeps its key order, the keys the
// program does not know and the form of its numbers. Like Update it writes the file even when nothing changed.
func (s *Store) ChangeApp(change func(*App)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.read()
	if err != nil {
		return err
	}
	saved, _ := cur.M["app"].(*jsonx.Obj)
	was := readApp(saved)
	now := was
	change(&now)
	patch := jsonx.NewObj()
	wv, nv := reflect.ValueOf(was), reflect.ValueOf(now)
	for _, f := range appFields {
		if v := nv.Field(f.index).Interface(); v != wv.Field(f.index).Interface() {
			patch.Set(f.key, v)
		}
	}
	if err := putApp(cur, patch); err != nil {
		return err
	}
	return s.write(cur)
}

// keptApp is what Restore defaults keeps of the app block cur (nil: none): the kept field as saved, whatever its
// value. Nil when there is nothing to keep, so that no empty block is written.
func keptApp(cur *jsonx.Obj) *jsonx.Obj {
	if cur == nil {
		return nil
	}
	keep := jsonx.NewObj()
	for _, f := range appFields {
		if v, ok := cur.M[f.key]; ok && f.kept {
			keep.Set(f.key, v)
		}
	}
	if len(keep.M) == 0 {
		return nil
	}
	return keep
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
