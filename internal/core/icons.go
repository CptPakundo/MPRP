package core

import "strings"

// PlayerIconBase is where the player logos in docs/players are served from. Discord fetches the small icon of a
// status by its address (through its own image proxy), so nothing is uploaded and nothing about the user is sent.
const PlayerIconBase = "https://raw.githubusercontent.com/CptPakundo/MPRP/master/docs/players/"

// A Player is what the status shows for one player: its logo file in docs/players (without ".png"), its own site
// (opened when the logo is clicked; "" for none) and its Discord application name. The default Discord application
// describes Media Player Classic and has no mpc-hc image (its assets are default, pause_small, play_small,
// stop_small and mpcbe_logo), so the MPC family has a logo file too and KeepDefault leaves their application name
// alone. Any other player is called AppName, or its own name when that is empty.
type Player struct {
	Name, Icon, Site, AppName string
	KeepDefault               bool
}

var players = []Player{
	{Name: "MPC-HC", Icon: "mpc-hc", Site: "https://github.com/clsid2/mpc-hc", KeepDefault: true},
	{Name: "MPC-BE", Icon: "mpc-be", Site: "https://github.com/Aleksoid1978/MPC-BE", KeepDefault: true},
	{Name: "MPC-QT", Icon: "mpc-qt", Site: "https://github.com/mpc-qt/mpc-qt", KeepDefault: true},
	{Name: "mpv", Icon: "mpv", Site: "https://mpv.io"},
	{Name: "VLC", Icon: "vlc", Site: "https://www.videolan.org/vlc/", AppName: "VLC media player"},
	{Name: "IINA", Icon: "iina", Site: "https://iina.io"},
	{Name: "PotPlayer", Icon: "potplayer"},
	{Name: "Kodi", Icon: "kodi", Site: "https://kodi.tv"},
	{Name: "SMPlayer", Icon: "smplayer", Site: "https://www.smplayer.info"},
	{Name: "Plex", Icon: "plex", Site: "https://www.plex.tv"},
	{Name: "Stremio", Icon: "stremio", Site: "https://www.stremio.com"},
	{Name: "Jellyfin", Icon: "jellyfin", Site: "https://jellyfin.org"},
	{Name: "Emby", Icon: "emby", Site: "https://emby.media"},
}

// Lookups built once from players: by player name, and by logo file name.
var (
	playerIcons  = map[string]string{} // player name -> logo file name
	playerSites  = map[string]string{} // logo file name -> the player's site
	playerByName = map[string]Player{}
)

func init() {
	for _, p := range players {
		playerIcons[p.Name] = p.Icon
		playerByName[p.Name] = p
		if p.Site != "" {
			playerSites[p.Icon] = p.Site
		}
	}
}

// PlayerIcon is the address of the player's logo for the small icon of a status ("" when there is none).
func PlayerIcon(player string) string {
	if n, ok := playerIcons[player]; ok {
		return PlayerIconBase + n + ".png"
	}
	return ""
}

// PlayerSite is the site of the player whose logo icon is ("" for any other image).
func PlayerSite(icon string) string {
	name, ok := strings.CutPrefix(icon, PlayerIconBase)
	if !ok {
		return ""
	}
	return playerSites[strings.TrimSuffix(name, ".png")]
}

// PlayerAppName is the Discord application name for the player. keepDefault is true when the default name stays
// (the MPC family, and no player at all). Players not in the table are called what they are.
func PlayerAppName(player string) (name string, keepDefault bool) {
	if player == "" {
		return "", true
	}
	p, ok := playerByName[player]
	switch {
	case ok && p.KeepDefault:
		return "", true
	case ok && p.AppName != "":
		return p.AppName, false
	}
	return player, false
}
