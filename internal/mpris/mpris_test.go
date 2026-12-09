package mpris

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/dbus"
	"github.com/CptPakundo/MPRP/internal/dbus/dbustest"
)

func TestPlayerName(t *testing.T) {
	cases := map[string]string{
		"org.mpris.MediaPlayer2.vlc":                                  "VLC",
		"org.mpris.MediaPlayer2.vlc.instance4242":                     "VLC",
		"org.mpris.MediaPlayer2.mpv":                                  "mpv",
		"org.mpris.MediaPlayer2.mpv.instance77":                       "mpv",
		"org.mpris.MediaPlayer2.io.github.celluloid_player.Celluloid": "Celluloid",
		"org.mpris.MediaPlayer2.haruna":                               "Haruna",
		"org.mpris.MediaPlayer2.smplayer.instance12":                  "SMPlayer",
		"org.mpris.MediaPlayer2.com.github.rafostar.Clapper":          "Clapper",
		"org.mpris.MediaPlayer2.org.gnome.Showtime":                   "Showtime",
		// not video players, or not MPRIS at all
		"org.mpris.MediaPlayer2.spotify":                    "",
		"org.mpris.MediaPlayer2.firefox.instance_1_23":      "",
		"org.mpris.MediaPlayer2.chromium.instance5":         "",
		"org.mpris.MediaPlayer2.rhythmbox":                  "",
		"org.mpris.MediaPlayer2.vlcfan":                     "", // a part must match exactly
		"org.freedesktop.DBus":                              "",
		"org.example.vlc":                                   "",
		"org.mpris.MediaPlayer2.Player":                     "",
		"org.mpris.MediaPlayer2.instance1":                  "",
		"org.mpris.MediaPlayer2.org.kde.dragonplayer":       "Dragon Player",
		"org.mpris.MediaPlayer2.io.github.mpc_qt.mpc-qt":    "MPC-QT",
		"org.mpris.MediaPlayer2.Totem":                      "GNOME Videos",
		"org.mpris.MediaPlayer2.kodi":                       "Kodi",
		"org.mpris.MediaPlayer2.org.kde.haruna.instance123": "Haruna",
	}
	for in, want := range cases {
		if got := PlayerName(in); got != want {
			t.Errorf("PlayerName(%q) = %q, want %q", in, got, want)
		}
	}
}

func meta(kv ...any) map[string]any {
	m := map[string]any{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

func TestToInfo(t *testing.T) {
	// as VLC sends it: a file URL with escapes, the length in microseconds, the position likewise
	in := ToInfo(map[string]any{
		"PlaybackStatus": "Playing", "Rate": 1.0, "Position": int64(61_500_000),
		"Metadata": meta("xesam:url", "file:///home/someone/Videos/Sample%20Show/Sample%20Show%20S01E02.mkv",
			"xesam:title", "Sample Show S01E02.mkv", "mpris:length", int64(1_440_000_000)),
	})
	want := core.NewInfo("Sample Show S01E02.mkv", "/home/someone/Videos/Sample Show/Sample Show S01E02.mkv", "/home/someone/Videos/Sample Show", 2, 61500, 1440000, 1)
	if !same(in, want) {
		t.Errorf("VLC-style: %+v, want %+v", in, want)
	}
	if in.Dir[0] != "Sample Show" {
		t.Errorf("folder: %v", in.Dir)
	}

	// paused, with an unsigned length and a double speed
	in = ToInfo(map[string]any{
		"PlaybackStatus": "Paused", "Rate": 2.0, "Position": int64(1_000_000),
		"Metadata": meta("xesam:url", "file:///media/Sample%20Movie%20(2020).mp4", "mpris:length", uint64(6_000_000_000)),
	})
	if in.State != 1 || in.Duration != 6_000_000 || in.Rate != 2 || in.File != "Sample Movie (2020).mp4" || in.Position != 1000 {
		t.Errorf("paused: %+v", in)
	}

	// a stream: the title names it
	in = ToInfo(map[string]any{
		"PlaybackStatus": "Playing", "Metadata": meta("xesam:url", "https://example.com/live.m3u8?token=x", "xesam:title", "Sample Stream"),
	})
	if in.File != "Sample Stream" || in.FullDir != "" || in.State != 2 || in.Rate != 1 {
		t.Errorf("stream: %+v", in)
	}
	// a stream without a title
	in = ToInfo(map[string]any{"PlaybackStatus": "Playing", "Metadata": meta("xesam:url", "https://example.com/v.mp4")})
	if in.File != "v.mp4" {
		t.Errorf("untitled stream: %+v", in)
	}
	// a signed address without a title shows no token; a title keeps its question mark
	in = ToInfo(map[string]any{"PlaybackStatus": "Playing", "Metadata": meta("xesam:url", "https://example.com/v.mp4?token=abc123#t=5")})
	if in.File != "v.mp4" || len(in.Where) != 1 || in.Where[0] != "https://example.com/v.mp4?token=abc123#t=5" {
		t.Errorf("signed untitled stream: %+v", in)
	}
	in = ToInfo(map[string]any{"PlaybackStatus": "Playing", "Metadata": meta("xesam:url", "https://example.com/v.mp4?token=abc123", "xesam:title", "Sample Movie (2020)?")})
	if in.File != "Sample Movie (2020)?" {
		t.Errorf("titled stream: %+v", in)
	}
	// mpv's plugin gives the address's last part as the title when the stream has none
	in = ToInfo(map[string]any{"PlaybackStatus": "Playing", "Metadata": meta("xesam:url", "https://example.com/v.mp4?token=abc123", "xesam:title", "v.mp4?token=abc123")})
	if in.File != "v.mp4" {
		t.Errorf("a title that is the address's last part: %+v", in)
	}
	// a title without a URL (some players leave the URL out)
	in = ToInfo(map[string]any{"PlaybackStatus": "Playing", "Metadata": meta("xesam:title", "Sample Show S01E03")})
	if in.File != "Sample Show S01E03" || in.State != 2 {
		t.Errorf("title only: %+v", in)
	}

	// nothing loaded, stopped, or a nonsense speed
	for _, p := range []map[string]any{
		{"PlaybackStatus": "Stopped", "Metadata": meta("xesam:url", "file:///a.mkv")},
		{"PlaybackStatus": "Playing", "Metadata": map[string]any{}},
		{"PlaybackStatus": "Playing"},
		{},
	} {
		if in := ToInfo(p); in.State != -1 || in.File != "" {
			t.Errorf("%v: %+v, want nothing playing", p, in)
		}
	}
	if in := ToInfo(map[string]any{"PlaybackStatus": "Playing", "Rate": 0.0, "Metadata": meta("xesam:title", "x")}); in.Rate != 1 {
		t.Errorf("rate 0 should read as 1, got %v", in.Rate)
	}
}

func same(a, b *core.Info) bool {
	return a.File == b.File && a.FullDir == b.FullDir && a.State == b.State && a.Position == b.Position &&
		a.Duration == b.Duration && a.Rate == b.Rate && strings.Join(a.Dir, "|") == strings.Join(b.Dir, "|")
}

func playerReply(props map[string]any) dbustest.Handler {
	return func(m *dbus.Message) dbustest.Reply {
		if m.Interface != propsIface || m.Member != "GetAll" || m.Path != objectPath || len(m.Body) != 1 || m.Body[0] != playerIface {
			return dbustest.Reply{Error: "org.freedesktop.DBus.Error.UnknownMethod"}
		}
		out := map[string]any{}
		for k, v := range props {
			out[k] = v
		}
		return dbustest.Reply{Sig: "a{sv}", Body: []any{out}}
	}
}

func v(sig string, val any) dbus.Variant { return dbus.Variant{Sig: sig, Value: val} }

func TestQuery(t *testing.T) {
	bus := dbustest.New(t)
	vlc := map[string]any{
		"PlaybackStatus": v("s", "Playing"), "Rate": v("d", 1.0), "Position": v("x", int64(5_000_000)),
		"Metadata": v("a{sv}", map[string]any{
			"xesam:url":     v("s", "file:///videos/Sample%20Show%20S01E02.mkv"),
			"mpris:length":  v("x", int64(1_200_000_000)),
			"mpris:trackid": v("o", "/org/videolan/vlc/playlist/1"),
		}),
	}
	bus.Own("org.mpris.MediaPlayer2.vlc", playerReply(vlc))
	bus.Own("org.mpris.MediaPlayer2.spotify", playerReply(vlc))              // a music player: never asked
	bus.Own("org.mpris.MediaPlayer2.firefox.instance_1_9", playerReply(vlc)) // a browser: never asked
	bus.Own("org.mpris.MediaPlayer2.mpv.instance12", playerReply(map[string]any{"PlaybackStatus": v("s", "Stopped")}))
	bus.Own("org.mpris.MediaPlayer2.haruna", func(*dbus.Message) dbustest.Reply { // broken: left out
		return dbustest.Reply{Error: "org.freedesktop.DBus.Error.Failed"}
	})

	got := Query(bus.Address, time.Second)
	if len(got) != 2 {
		t.Fatalf("got %d players: %+v", len(got), got)
	}
	// bus-name order: mpv.instance12 before vlc
	if got[0].Player != "mpv" || got[0].State != -1 {
		t.Errorf("first: %+v", got[0])
	}
	if got[1].Player != "VLC" || got[1].File != "Sample Show S01E02.mkv" || got[1].State != 2 || got[1].Position != 5000 || got[1].Duration != 1_200_000 {
		t.Errorf("second: %+v", got[1])
	}
	for _, c := range bus.Calls() {
		if strings.Contains(c, "spotify") || strings.Contains(c, "firefox") {
			t.Errorf("a non-video player was asked: %s", c)
		}
	}
}

func TestQueryWithoutBus(t *testing.T) {
	if got := Query("", time.Second); got != nil {
		t.Errorf("no address: %v", got)
	}
	if got := Query("unix:path=/nonexistent/bus", 200*time.Millisecond); got != nil {
		t.Errorf("no bus: %v", got)
	}
}

// The allowlist is read here, and only here (music players and browsers must never show as "Watching"). It is tied
// both ways to the player table's MPRIS rows, so a player added to one and not the other fails, and its bus-name
// parts are pinned: a new part is a new player that is read.
func TestAllowlistIsTheTable(t *testing.T) {
	table := map[string]string{}
	for _, p := range core.Players() {
		for _, part := range p.MPRIS {
			if table[part] != "" {
				t.Errorf("%q is in the table twice", part)
			}
			table[part] = p.Name
		}
		if p.MPRISOnly && (len(p.MPRIS) == 0 || !p.Systems.Has("linux")) {
			t.Errorf("%s is read only through MPRIS, on Linux, but has no bus-name part or does not run there", p.Name)
		}
	}
	for part, name := range videoPlayers {
		if table[part] != name {
			t.Errorf("allowlist %q -> %q, the table says %q", part, name, table[part])
		}
	}
	for part, name := range table {
		if videoPlayers[part] != name {
			t.Errorf("table %q -> %q, the allowlist says %q", part, name, videoPlayers[part])
		}
	}
	parts := []string{"vlc", "mpv", "celluloid", "haruna", "smplayer", "totem", "showtime", "clapper", "dragonplayer",
		"mpc-qt", "mpcqt", "kodi", "parole", "xplayer", "qmplay2"}
	if len(videoPlayers) != len(parts) {
		t.Errorf("the allowlist has %d parts, want %d", len(videoPlayers), len(parts))
	}
	for _, p := range parts {
		if videoPlayers[p] == "" {
			t.Errorf("the allowlist lost %q", p)
		}
	}
}

// Watch reports a player that pauses, seeks or changes file, and nothing else, and returns when the bus goes away.
func TestWatch(t *testing.T) {
	bus := dbustest.New(t)
	var changes atomic.Int32
	done := make(chan error, 1)
	c, err := dbus.Dial(bus.Address, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	go func() { done <- Watch(c, time.Second, func() { changes.Add(1) }) }()
	deadline := time.Now().Add(3 * time.Second)
	for bus.Watchers() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("Watch did not ask for signals")
		}
		time.Sleep(10 * time.Millisecond)
	}
	props := func(iface string, changed map[string]any, invalid ...any) *dbus.Message {
		return &dbus.Message{Serial: 7, Path: objectPath, Interface: propsIface, Member: "PropertiesChanged", Sender: ":1.9",
			Signature: "sa{sv}as", Body: []any{iface, changed, invalid}}
	}
	for _, m := range []*dbus.Message{
		props(playerIface, map[string]any{"PlaybackStatus": v("s", "Paused")}),                                                               // 1
		props(playerIface, map[string]any{"Volume": v("d", 0.5)}),                                                                            // not news
		props("org.mpris.MediaPlayer2", map[string]any{"Identity": v("s", "Sample Player")}),                                                 // not the player
		props(playerIface, map[string]any{"Metadata": v("a{sv}", map[string]any{"xesam:title": v("s", "Sample Show")})}),                     // 2
		props(playerIface, map[string]any{}, "Rate"),                                                                                         // 3
		{Serial: 8, Path: objectPath, Interface: playerIface, Member: "Seeked", Sender: ":1.9", Signature: "x", Body: []any{int64(5000000)}}, // 4
	} {
		bus.Emit(m)
	}
	deadline = time.Now().Add(3 * time.Second)
	for changes.Load() < 4 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if n := changes.Load(); n != 4 {
		t.Fatalf("%d changes reported; want 4", n)
	}
	bus.Close()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Watch did not return when the bus went away")
	}
}
