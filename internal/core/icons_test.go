package core

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every logo the program names is in docs/players (served from there once on master), and is a square PNG.
func TestPlayerIconsExist(t *testing.T) {
	for player, name := range playerIcons {
		u := PlayerIcon(player)
		if !strings.HasPrefix(u, "https://") || !strings.HasSuffix(u, "/"+name+".png") {
			t.Errorf("%s: %q", player, u)
		}
		f, err := os.Open(filepath.Join("..", "..", "docs", "players", name+".png"))
		if err != nil {
			t.Errorf("%s: %v", player, err)
			continue
		}
		cfg, err := png.DecodeConfig(f)
		f.Close()
		if err != nil || cfg.Width != cfg.Height || cfg.Width < 64 {
			t.Errorf("%s: %dx%d %v", player, cfg.Width, cfg.Height, err)
		}
	}
	if PlayerIcon("MPC-HC") == "" || PlayerIcon("Some Player") != "" {
		t.Error("the MPC family has its logo, and only the listed players have one")
	}
}

// What the status shows for every player name, as it was before the player table (a row without a logo must not get
// an address, and a player the table names must keep its Discord application name).
func TestPlayerAnswersPinned(t *testing.T) {
	type answer struct {
		icon, site, app string
		keep            bool
	}
	logo := func(name, site, app string, keep bool) answer {
		return answer{PlayerIconBase + name + ".png", site, app, keep}
	}
	want := map[string]answer{
		"MPC-HC":        logo("mpc-hc", "https://github.com/clsid2/mpc-hc", "", true),
		"MPC-BE":        logo("mpc-be", "https://github.com/Aleksoid1978/MPC-BE", "", true),
		"MPC-QT":        logo("mpc-qt", "https://github.com/mpc-qt/mpc-qt", "", true),
		"mpv":           logo("mpv", "https://mpv.io", "mpv", false),
		"VLC":           logo("vlc", "https://www.videolan.org/vlc/", "VLC media player", false),
		"IINA":          logo("iina", "https://iina.io", "IINA", false),
		"PotPlayer":     logo("potplayer", "", "PotPlayer", false),
		"Kodi":          logo("kodi", "https://kodi.tv", "Kodi", false),
		"SMPlayer":      logo("smplayer", "https://www.smplayer.info", "SMPlayer", false),
		"Plex":          logo("plex", "https://www.plex.tv", "Plex", false),
		"Stremio":       logo("stremio", "https://www.stremio.com", "Stremio", false),
		"Jellyfin":      logo("jellyfin", "https://jellyfin.org", "Jellyfin", false),
		"Emby":          logo("emby", "https://emby.media", "Emby", false),
		"Celluloid":     {app: "Celluloid"},
		"Haruna":        {app: "Haruna"},
		"GNOME Videos":  {app: "GNOME Videos"},
		"Showtime":      {app: "Showtime"},
		"Clapper":       {app: "Clapper"},
		"Dragon Player": {app: "Dragon Player"},
		"Parole":        {app: "Parole"},
		"Xplayer":       {app: "Xplayer"},
		"QMPlay2":       {app: "QMPlay2"},
		"Some Player":   {app: "Some Player"},
		"":              {keep: true},
	}
	for name, w := range want {
		icon := PlayerIcon(name)
		app, keep := PlayerAppName(name)
		if got := (answer{icon, PlayerSite(icon), app, keep}); got != w {
			t.Errorf("%q: %+v, want %+v", name, got, w)
		}
	}
}
