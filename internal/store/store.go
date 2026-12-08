package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/jsonx"
	"github.com/CptPakundo/MPRP/internal/jsre"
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

// DefaultUpdateRepo is where releases of this program are published.
const DefaultUpdateRepo = "CptPakundo/MPRP"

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

// Store reads and writes config.json.
type Store struct {
	Dir  string
	File string

	mu     sync.Mutex // guards config.json: reads and changes are serialised (the window and a sign-in can save at the same moment)
	broken []byte     // the unreadable config.json last kept as a .broken copy (it is kept once, not at every read)
	last   []byte     // the text of config.json as last read or written successfully (nil: none, or no file)

	readFile  func(string) ([]byte, error) // os.ReadFile; tests replace it to make reading fail
	retryWait time.Duration                // the pause between tries to read a file that fails

	// Log, when set, writes a line to the program's log (a sign-in that cannot be decrypted, see secrets.go).
	Log func(level, msg string)

	sealer     sealer            // encrypts the sign-ins' secrets (nil: they stay plain text)
	plainOf    map[string]string // encrypted text -> plain, for the values read or written so far
	sealedOf   map[string]string // plain -> encrypted text
	unreadable map[string]bool   // encrypted values already logged as undecryptable
	unopened   map[string]string // secret key -> its encrypted text in config.json as last read, which cannot be decrypted
	sealFailed bool              // a failed encryption was logged
}

// New opens (and creates) the data folder.
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Store{Dir: dir, File: filepath.Join(dir, "config.json"), readFile: os.ReadFile, retryWait: fileRetryPause, sealer: systemSealer()}, nil
}

func (s *Store) CachePath() string { return filepath.Join(s.Dir, "artwork-cache.json") }
func (s *Store) LogPath() string   { return filepath.Join(s.Dir, logName) }
func (s *Store) IPCPath() string   { return filepath.Join(s.Dir, "ipc.json") }
func (s *Store) StatsPath() string { return filepath.Join(s.Dir, "stats.json") }

// FirstRun is true when config.json does not exist yet.
func (s *Store) FirstRun() bool {
	_, err := os.Stat(s.File)
	return err != nil
}

// load reads config.json. A file that fails for any other reason than not existing (on Windows a scanner or indexer
// can hold it for a moment) is tried a few times.
func (s *Store) load() ([]byte, error) {
	read := s.readFile
	if read == nil {
		read = os.ReadFile
	}
	var b []byte
	var err error
	for i := 0; i < fileTries; i++ {
		if b, err = read(s.File); err == nil || errors.Is(err, fs.ErrNotExist) {
			return b, err
		}
		if i < fileTries-1 {
			time.Sleep(s.retryWait)
		}
	}
	return nil, err
}

// readOrLast is read for callers that only look: when the file cannot be read it gives the last configuration that
// was read or written (the defaults before any), never a made-up empty one. The caller holds s.mu.
func (s *Store) readOrLast() *jsonx.Obj {
	if o, err := s.read(); err == nil {
		return o
	}
	if v, err := jsonx.Parse(strings.TrimPrefix(string(s.last), "\ufeff")); err == nil {
		if o, ok := v.(*jsonx.Obj); ok {
			s.openSecrets(o)
			return o
		}
	}
	return jsonx.NewObj()
}

// read parses config.json. A missing file is an empty configuration; a file that cannot be read is an error, so a
// caller that is about to write never replaces a real file with "empty plus one change". The caller holds s.mu.
func (s *Store) read() (*jsonx.Obj, error) {
	b, err := s.load()
	if errors.Is(err, fs.ErrNotExist) {
		s.last = nil
		return jsonx.NewObj(), nil
	}
	if err != nil {
		return nil, err
	}
	s.last = b
	o := s.parse(b)
	s.openSecrets(o)
	return o, nil
}

// parse reads config.json's text; text that is not a JSON object is kept as a .broken copy and counts as empty.
func (s *Store) parse(b []byte) *jsonx.Obj {
	txt := strings.TrimPrefix(string(b), "\ufeff")
	v, perr := jsonx.Parse(txt)
	o, ok := v.(*jsonx.Obj)
	if perr != nil {
		if !bytes.Equal(b, s.broken) {
			name := s.brokenName()
			if err := os.WriteFile(name, b, 0o600); err != nil {
				// Logged once per distinct text (s.broken is set either way), and without the folder: only the reason.
				reason := err
				var pe *fs.PathError
				if errors.As(err, &pe) {
					reason = pe.Err
				}
				s.logf("WARN", "Could not keep a copy of the unreadable config.json as "+filepath.Base(name)+" ("+reason.Error()+").")
			}
			s.broken = b
		}
		return jsonx.NewObj()
	}
	if !ok {
		return jsonx.NewObj()
	}
	return o
}

// Limits of the config file handling.
const (
	// fileTries is how many times a file that fails to read or rename (a scanner can hold it for a moment) is tried.
	fileTries = 5
	// fileRetryPause is the pause between two such tries.
	fileRetryPause = 50 * time.Millisecond
	// maxBrokenCopies is the highest number brokenName counts to when it looks for a free name.
	maxBrokenCopies = 1000
	// configIndent is how many spaces config.json is indented by.
	configIndent = 2
)

// brokenName is where an unreadable config.json is kept: config.json.broken, or a numbered name when one exists.
func (s *Store) brokenName() string {
	name := s.File + ".broken"
	for i := 2; i < maxBrokenCopies; i++ {
		if _, err := os.Stat(name); err != nil {
			break
		}
		name = s.File + ".broken" + strconv.Itoa(i)
	}
	return name
}

// write saves config.json, with the sign-ins' secrets encrypted where the system can (sealSecrets). The caller holds
// s.mu.
func (s *Store) write(o *jsonx.Obj) error {
	tmp := s.File + ".tmp"
	text := []byte(jsonx.Stringify(s.sealSecrets(o), configIndent))
	// Flushed before the rename: after a power loss the rename can survive while unflushed data does not, which
	// would leave an empty config.json.
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(text); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	// Atomic: a crash never leaves half a file. On Windows a scanner or a reader can hold the file for a moment
	// ("access denied"), so the rename is tried a few times.
	for i := 0; i < fileTries; i++ {
		if err = os.Rename(tmp, s.File); err == nil {
			s.last = text
			return nil
		}
		if runtime.GOOS != "windows" {
			break
		}
		time.Sleep(fileRetryPause)
	}
	_ = os.Remove(tmp)
	return err
}

// deviceIDs are this install's identifiers towards Plex and Jellyfin / Emby. They are not settings: signing out keeps
// them, and so does Reset, so a sign-in afterwards is the same device again and not one more in the account's list.
var deviceIDs = []string{"plexClient", "jellyfinDevice"}

// Reset puts every setting, including the program's own, back to its default (the welcome card shows again). Which
// version's news was last shown is kept: it is not a setting, and the same news must not pop up again. So are the
// device identifiers (deviceIDs).
func (s *Store) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	fresh := jsonx.NewObj()
	old, err := s.read()
	if err != nil {
		return err
	}
	s.unopened = nil // the sign-ins go with the settings
	if cur, ok := old.M["app"].(*jsonx.Obj); ok {
		keep := jsonx.NewObj()
		for _, k := range []string{"seenVersion"} {
			if v, ok := cur.M[k]; ok {
				keep.Set(k, v)
			}
		}
		if len(keep.M) > 0 {
			fresh.Set("app", keep)
		}
	}
	for _, k := range deviceIDs {
		if v, ok := old.M[k]; ok {
			fresh.Set(k, v)
		}
	}
	return s.write(fresh)
}

// SettingsObj is the file without the app block.
func (s *Store) SettingsObj() *jsonx.Obj {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settingsObj()
}

func (s *Store) settingsObj() *jsonx.Obj {
	o := s.readOrLast()
	out := jsonx.NewObj()
	for _, k := range o.Keys {
		if k != "app" {
			out.Set(k, o.M[k])
		}
	}
	// The former default Discord application, saved by an install from before the project had its own, reads as the
	// current default (an application the user made stays as it is).
	if id, _ := out.M["clientId"].(string); id == core.FormerClientID {
		out.Set("clientId", core.DefaultClientID)
	}
	return out
}

// Config is the presence settings with defaults filled in.
func (s *Store) Config() core.Config {
	return core.LoadConfig([]byte(jsonx.Stringify(s.SettingsObj(), 0)))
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

// Values are the settings as the window shows them (maps as "name = value" text).
func (s *Store) Values() map[string]any {
	raw := s.SettingsObj()
	cfg := core.LoadConfig([]byte(jsonx.Stringify(raw, 0)))
	out := map[string]any{}
	asMap := core.ConfigAsMap(&cfg)
	for _, f := range AllFields() {
		if f.Type == "heading" {
			continue
		}
		if f.Type == "fixes" {
			fixes := cfg.Fixes() // the legacy lines too, while they are not written as fixes yet
			if fixes == nil {
				fixes = []core.MatchFix{}
			}
			out[f.Key] = fixes
			continue
		}
		if f.Type == "map" {
			if o, ok := raw.M[f.Key].(*jsonx.Obj); ok {
				out[f.Key] = MapToText(o)
			} else {
				out[f.Key] = ""
			}
			continue
		}
		out[f.Key] = asMap[f.Key]
	}
	return out
}

// Update validates and saves a partial update from the window: { settings: {...}, app: {...} }.
func (s *Store) Update(patch *jsonx.Obj) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.read()
	if err != nil {
		return err
	}
	next := jsonx.NewObj()
	for _, k := range cur.Keys {
		next.Set(k, cur.M[k])
	}
	var errs []string
	if ps, ok := patch.M["settings"].(*jsonx.Obj); ok {
		for _, k := range ps.Keys {
			f, known := ByKey(k)
			if !known {
				continue
			}
			v, err := Clean(f, ps.M[k])
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			next.Set(k, v)
		}
	}
	if len(errs) > 0 {
		return &ValidationError{strings.Join(errs, "\n")}
	}
	if pa, ok := patch.M["app"].(*jsonx.Obj); ok {
		app := appDefaults()
		if ca, ok := cur.M["app"].(*jsonx.Obj); ok {
			for _, k := range ca.Keys {
				app.Set(k, ca.M[k])
			}
		}
		for _, k := range appKeys {
			v, present := pa.M[k]
			if !present {
				continue
			}
			if k == "updateRepo" {
				repo := jsTrim(jsString(orEmpty(v)))
				if repo != "" && !reRepo.Test(repo) {
					return &ValidationError{"Update source must look like owner/repo"}
				}
				app.Set(k, repo)
			} else if k == "seenVersion" {
				app.Set(k, jsTrim(jsString(orEmpty(v)))) // not in appDefaults: written only once a changelog was shown
			} else {
				b, _ := v.(bool)
				if str, ok := v.(string); ok {
					b = str == "true"
				}
				app.Set(k, b)
			}
		}
		next.Set("app", app)
	}
	return s.write(next)
}

// SetSettings validates and saves a patch of window settings given as plain values (for example
// {"hideTitle": true}), through the same validation as Update. The values go through JSON first, so they arrive
// the way the window sends them (an int becomes a JSON number).
func (s *Store) SetSettings(values map[string]any) error {
	b, err := json.Marshal(map[string]any{"settings": values})
	if err != nil {
		return err
	}
	patch, err := jsonx.Parse(string(b))
	if err != nil {
		return err
	}
	obj, ok := patch.(*jsonx.Obj)
	if !ok {
		return errors.New("bad settings patch")
	}
	return s.Update(obj)
}

// SetHidden saves settings that are not typed in the window (the sign-ins), in the order given; a nil value
// removes the setting. Only keys of core.Config are taken.
func (s *Store) SetHidden(keys []string, values map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	known := core.ConfigAsMap(&core.Config{})
	cur, err := s.read()
	if err != nil {
		return err
	}
	for _, k := range keys {
		if _, ok := known[k]; !ok {
			continue
		}
		if v := values[k]; v == nil {
			cur.Delete(k)
			delete(s.unopened, k) // a sign-out removes a value that could not be decrypted too
		} else {
			cur.Set(k, v)
		}
	}
	return s.write(cur)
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
