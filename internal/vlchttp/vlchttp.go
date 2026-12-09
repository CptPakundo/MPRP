// Package vlchttp reads what VLC is playing through its web interface (the Lua HTTP interface, "extraintf=http").
// Only the read-only pages are asked for: /requests/status.json, and /requests/playlist.json for the full path of
// the item playing (status.json only has the file name). No command is ever sent.
package vlchttp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/remote"
)

// maxReply is the most that is read of one page from the web interface.
const maxReply = 4 << 20

// drivePathLen is the length of a Windows drive path start ("/C:" in a file URL).
const drivePathLen = 3

var (
	// ErrPassword means VLC answered but refused the password (401).
	ErrPassword = errors.New("VLC refused the password")
	// ErrNoPassword means VLC's web interface has no password of its own, so VLC keeps it closed (403).
	ErrNoPassword = errors.New("VLC's web interface has no password set, so VLC keeps it closed")
	// ErrNotVLC means something answered on the port, but not VLC.
	ErrNotVLC = errors.New("the port answers, but not as VLC")
)

// Reader asks one VLC. It remembers the path of the item playing, so the playlist is only read when the item changes.
type Reader struct {
	Client *http.Client // nil = http.DefaultClient

	mu       sync.Mutex
	lastKey  string
	lastPath string // the item's URI ("" when not found)
}

type status struct {
	State       string   `json:"state"`
	Time        *float64 `json:"time"`
	Length      float64  `json:"length"`
	Position    float64  `json:"position"`
	Rate        float64  `json:"rate"`
	CurrentPLID *int     `json:"currentplid"`
	APIVersion  *int     `json:"apiversion"`
	Information *struct {
		Category map[string]json.RawMessage `json:"category"`
	} `json:"information"`
}

func (r *Reader) get(ctx context.Context, port int, password, page string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:"+strconv.Itoa(port)+"/requests/"+page, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth("", password) // VLC has no user name, only a password
	c := r.Client
	if c == nil {
		c = http.DefaultClient
	}
	res, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return nil, ErrPassword
	case res.StatusCode == http.StatusForbidden:
		return nil, ErrNoPassword
	case !remote.OK(res.StatusCode):
		return nil, ErrNotVLC
	}
	return io.ReadAll(io.LimitReader(res.Body, maxReply))
}

// Query asks VLC on port what it is playing. A reachable VLC with nothing playing gives an Info with State 0.
func (r *Reader) Query(ctx context.Context, port int, password string) (*core.Info, error) {
	body, err := r.get(ctx, port, password, "status.json")
	if err != nil {
		return nil, err
	}
	var s status
	if json.Unmarshal(body, &s) != nil || s.APIVersion == nil || s.State == "" {
		return nil, ErrNotVLC
	}
	state := playbackState(s.State)
	meta := map[string]any{}
	if s.Information != nil {
		_ = json.Unmarshal(s.Information.Category["meta"], &meta)
	}
	metaStr := func(k string) string { v, _ := meta[k].(string); return strings.TrimSpace(v) }
	name := metaStr("filename")
	if state == core.StateStopped || (name == "" && metaStr("title") == "" && metaStr("now_playing") == "") {
		return core.NewInfo("", "", "", state, 0, 0, 1), nil
	}

	// the full path is only in the playlist; it is read again only when the item changes
	key := name
	if s.CurrentPLID != nil {
		key = strconv.Itoa(*s.CurrentPLID) + "|" + name
	}
	uri, err := r.itemURI(ctx, port, password, key, s.CurrentPLID)
	if err != nil {
		return nil, err
	}
	file, filePath, dir := itemNames(uri, name, metaStr)
	pos, dur := playbackSeconds(s)
	rate := s.Rate
	if !(rate > 0) {
		rate = 1
	}
	return core.NewInfo(file, filePath, dir, state, int(pos*core.MsPerSecond), int(dur*core.MsPerSecond), rate), nil
}

// playbackState maps VLC's state word onto the players' common states; anything but "playing" and "paused" is stopped.
func playbackState(word string) int {
	switch word {
	case "playing":
		return core.StatePlaying
	case "paused":
		return core.StatePaused
	}
	return core.StateStopped
}

// itemURI gives the URI of the item playing: the remembered one while the item is unchanged, else the playlist's. It
// fails only when ctx ended; a playlist that did not answer gives "".
func (r *Reader) itemURI(ctx context.Context, port int, password, key string, plid *int) (string, error) {
	r.mu.Lock()
	uri, known := r.lastPath, r.lastKey == key
	r.mu.Unlock()
	if !known {
		uri = ""
		if pl, err := r.get(ctx, port, password, "playlist.json"); err == nil {
			uri = currentURI(pl, plid)
			r.mu.Lock()
			r.lastKey, r.lastPath = key, uri // remembered only when the playlist answered; a failure is asked again
			r.mu.Unlock()
		} else if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	return uri, nil
}

// itemNames gives the file name, full path and folder to show for the item at uri; name is the file name VLC reports.
func itemNames(uri, name string, metaStr func(string) string) (file, filePath, dir string) {
	file = name
	if p, ok := LocalPath(uri); ok {
		filePath = p
		if i := strings.LastIndexAny(p, `\/`); i >= 0 {
			dir = p[:i]
			if file == "" {
				file = p[i+1:]
			}
		}
	} else if uri != "" || name == "" {
		// a stream (or a disc): the title is the best name there is, and there is no folder
		titled := false
		for _, k := range []string{"title", "now_playing"} {
			if t := metaStr(k); t != "" {
				file, titled = t, true
				break
			}
		}
		if !titled {
			file = core.StreamName(name) // the address's last part may carry a signed query
		}
	}
	return file, filePath, dir
}

// playbackSeconds gives the position and the length in seconds.
func playbackSeconds(s status) (pos, dur float64) {
	dur = s.Length
	if s.Time != nil {
		pos = *s.Time
	}
	if dur > 0 && s.Position > 0 && s.Position <= 1 {
		pos = s.Position * dur // VLC 3 rounds "time" down to whole seconds; the fraction is finer
	}
	return pos, dur
}

// currentURI finds the URI of the item playing in playlist.json: a tree of nodes in VLC 3, a flat list in VLC 4.
func currentURI(body []byte, plid *int) string {
	var root any
	if json.Unmarshal(body, &root) != nil {
		return ""
	}
	want := ""
	if plid != nil {
		want = strconv.Itoa(*plid)
	}
	var found, byID string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			uri, _ := x["uri"].(string)
			if c, _ := x["current"].(string); c == "current" && found == "" {
				found = uri
			}
			if id, _ := x["id"].(string); want != "" && id == want && byID == "" {
				byID = uri
			}
			for _, k := range []string{"children", "_array"} {
				if c, ok := x[k]; ok {
					walk(c)
				}
			}
		}
	}
	walk(root)
	if found != "" {
		return found
	}
	return byID
}

// LocalPath turns a file:// URI into a path (C:\..., \\server\share\... or /...); ok is false for anything else.
func LocalPath(uri string) (string, bool) {
	if !strings.HasPrefix(strings.ToLower(uri), "file://") {
		return "", false
	}
	u, err := url.Parse(uri)
	if err != nil || u.Path == "" {
		return "", false
	}
	p := u.Path
	switch {
	case u.Host != "" && u.Host != "localhost":
		return `\\` + u.Host + strings.ReplaceAll(p, "/", `\`), true
	case len(p) >= drivePathLen && p[0] == '/' && p[2] == ':':
		return strings.ReplaceAll(p[1:], "/", `\`), true
	}
	return p, true
}
