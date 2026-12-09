package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/jsonx"
)

// DefaultUpdateRepo is where releases of this program are published.
const DefaultUpdateRepo = "CptPakundo/MPRP"

// Store reads and writes config.json.
type Store struct {
	Dir  string
	File string

	mu     sync.Mutex // guards config.json: reads and changes are serialised (the window and a sign-in can save at the same moment)
	broken []byte     // the unreadable config.json last kept as a .broken copy (it is kept once, not at every read)
	last   []byte     // the text of config.json as last read or written successfully (nil: none, or no file)
	held   bool       // changes to config.json fail with ErrWritesHeld (HoldWrites)

	readFile  func(string) ([]byte, error) // os.ReadFile; tests replace it to make reading fail
	retryWait time.Duration                // the pause between tries to read a file that fails

	// Log, when set, writes a line to the program's log (a sign-in that cannot be decrypted, see secrets.go).
	Log func(level slog.Level, msg string)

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
				s.logf(slog.LevelWarn, "Could not keep a copy of the unreadable config.json as "+filepath.Base(name)+" ("+reason.Error()+").")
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

// ErrWritesHeld is a change to config.json made while the start holds them (HoldWrites).
var ErrWritesHeld = errors.New("config.json is not written until this copy has shown that it runs")

// HoldWrites makes every change to config.json fail with ErrWritesHeld until ReleaseWrites. After an update the
// start holds them: if this copy does not show in time that it runs, the version before is put back and starts on
// the same file, and may not read what this one would write (every write encrypts the sign-ins).
func (s *Store) HoldWrites() {
	s.mu.Lock()
	s.held = true
	s.mu.Unlock()
}

// ReleaseWrites lets changes to config.json be written again (HoldWrites).
func (s *Store) ReleaseWrites() {
	s.mu.Lock()
	s.held = false
	s.mu.Unlock()
}

// write saves config.json, with the sign-ins' secrets encrypted where the system can (sealSecrets). The caller holds
// s.mu. While writes are held (HoldWrites) it writes nothing and returns ErrWritesHeld.
func (s *Store) write(o *jsonx.Obj) error {
	if s.held {
		return ErrWritesHeld
	}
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
	cur, _ := old.M["app"].(*jsonx.Obj)
	if keep := keptApp(cur); keep != nil {
		fresh.Set("app", keep)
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

// Values are the settings as the window shows them (maps as "name = value" text).
func (s *Store) Values() map[string]any {
	raw := s.SettingsObj()
	cfg := core.LoadConfig([]byte(jsonx.Stringify(raw, 0)))
	out := map[string]any{}
	asMap := core.ConfigAsMap(&cfg)
	for _, f := range AllFields() {
		if f.Type == KindHeading {
			continue
		}
		if f.Type == KindFixes {
			fixes := cfg.Fixes() // the legacy lines too, while they are not written as fixes yet
			if fixes == nil {
				fixes = []core.MatchFix{}
			}
			out[f.Key] = fixes
			continue
		}
		if f.Type == KindMap {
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
		ca, _ := cur.M["app"].(*jsonx.Obj)
		app, err := cleanApp(pa, ca)
		if err != nil {
			return err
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
