package core

import (
	"slices"
	"strings"
)

// PlayerIconBase is where the player logos in docs/players are served from. Discord fetches the small icon of a
// status by its address (through its own image proxy), so nothing is uploaded and nothing about the user is sent.
const PlayerIconBase = "https://raw.githubusercontent.com/CptPakundo/MPRP/master/docs/players/"

// A PlayerID names one row of the player table. The zero ID is no player. Info.Player and the texts carry the row's
// Name, never the ID.
type PlayerID uint8

// The players, in the order of the table.
const (
	MPCHC PlayerID = iota + 1
	MPCBE
	MPCQT
	Mpv
	VLC
	PotPlayer
	IINA
	Celluloid
	Haruna
	SMPlayer
	GNOMEVideos
	Showtime
	Clapper
	DragonPlayer
	Kodi
	Parole
	Xplayer
	QMPlay2
	Plex
	Stremio
	Jellyfin
	Emby
)

// Systems is a set of operating systems.
type Systems uint8

const (
	OnWindows Systems = 1 << iota
	OnMacOS
	OnLinux // and the other systems with D-Bus
	OnUnix  = OnMacOS | OnLinux
	OnAll   = OnWindows | OnUnix
)

// Has reports whether the set holds the system goos (runtime.GOOS).
func (s Systems) Has(goos string) bool {
	switch goos {
	case "windows":
		return s&OnWindows != 0
	case "darwin":
		return s&OnMacOS != 0
	}
	return s&OnLinux != 0
}

// A Player is one row of the player table: what the status shows for it, where the program reads it and which of its
// programs are looked for.
//   - Name is what the status, the window and the log call it (Info.Player).
//   - Icon is its logo file in docs/players (without ".png"; "" for none), Site its own site (opened when the logo is
//     clicked; "" for none) and AppName its Discord application name. The default Discord application describes
//     Media Player Classic and has no mpc-hc image (its assets are default, pause_small, play_small, stop_small and
//     mpcbe_logo), so the MPC family has a logo file too and KeepDefault leaves their application name alone. Any
//     other player is called AppName, or its own name when that is empty.
//   - Systems are the systems the program reads it on.
//   - Procs are its programs' names (without .exe) that diagnostics looks for on the systems ProcsOn (setup closes
//     the MPC family's and VLC's while their settings change).
//   - MPRIS are the parts of its MPRIS bus name that internal/mpris's allowlist knows it by (TestAllowlistIsTheTable).
//     MPRISOnly: it is read only that way, on Linux; no reader of its own asks it and no text names it one by one.
//
// The rows are in the order the exe description and diagnostics name them. A new player is one more row.
type Player struct {
	ID                        PlayerID
	Name, Icon, Site, AppName string
	KeepDefault               bool
	Systems                   Systems
	Procs                     []string
	ProcsOn                   Systems
	MPRIS                     []string
	MPRISOnly                 bool
}

var players = []Player{
	{ID: MPCHC, Name: "MPC-HC", Icon: "mpc-hc", Site: "https://github.com/clsid2/mpc-hc", KeepDefault: true,
		Systems: OnWindows, Procs: []string{"mpc-hc", "mpc-hc64"}, ProcsOn: OnAll},
	{ID: MPCBE, Name: "MPC-BE", Icon: "mpc-be", Site: "https://github.com/Aleksoid1978/MPC-BE", KeepDefault: true,
		Systems: OnWindows, Procs: []string{"mpc-be", "mpc-be64"}, ProcsOn: OnAll},
	{ID: MPCQT, Name: "MPC-QT", Icon: "mpc-qt", Site: "https://github.com/mpc-qt/mpc-qt", KeepDefault: true,
		Systems: OnAll, Procs: []string{"mpc-qt"}, ProcsOn: OnAll, MPRIS: []string{"mpc-qt", "mpcqt"}},
	{ID: Mpv, Name: "mpv", Icon: "mpv", Site: "https://mpv.io",
		Systems: OnAll, Procs: []string{"mpv"}, ProcsOn: OnAll, MPRIS: []string{"mpv"}},
	{ID: VLC, Name: "VLC", Icon: "vlc", Site: "https://www.videolan.org/vlc/", AppName: "VLC media player",
		Systems: OnAll, Procs: []string{"vlc"}, ProcsOn: OnAll, MPRIS: []string{"vlc"}},
	{ID: PotPlayer, Name: "PotPlayer", Icon: "potplayer",
		Systems: OnWindows, Procs: []string{"potplayermini64", "potplayermini", "potplayer64", "potplayer"}, ProcsOn: OnAll},
	{ID: IINA, Name: "IINA", Icon: "iina", Site: "https://iina.io",
		Systems: OnMacOS, Procs: []string{"iina"}, ProcsOn: OnUnix},
	mprisOnly(Celluloid, "Celluloid", "celluloid"),
	mprisOnly(Haruna, "Haruna", "haruna"),
	{ID: SMPlayer, Name: "SMPlayer", Icon: "smplayer", Site: "https://www.smplayer.info",
		Systems: OnLinux, Procs: []string{"smplayer"}, ProcsOn: OnUnix, MPRIS: []string{"smplayer"}, MPRISOnly: true},
	mprisOnly(GNOMEVideos, "GNOME Videos", "totem"),
	mprisOnly(Showtime, "Showtime", "showtime"),
	mprisOnly(Clapper, "Clapper", "clapper"),
	mprisOnly(DragonPlayer, "Dragon Player", "dragonplayer"),
	{ID: Kodi, Name: "Kodi", Icon: "kodi", Site: "https://kodi.tv",
		Systems: OnAll, Procs: []string{"kodi", "kodi.bin"}, ProcsOn: OnUnix, MPRIS: []string{"kodi"}},
	mprisOnly(Parole, "Parole", "parole"),
	mprisOnly(Xplayer, "Xplayer", "xplayer"),
	mprisOnly(QMPlay2, "QMPlay2", "qmplay2"),
	{ID: Plex, Name: "Plex", Icon: "plex", Site: "https://www.plex.tv", Systems: OnAll},
	{ID: Stremio, Name: "Stremio", Icon: "stremio", Site: "https://www.stremio.com", Systems: OnAll},
	{ID: Jellyfin, Name: "Jellyfin", Icon: "jellyfin", Site: "https://jellyfin.org", Systems: OnAll},
	{ID: Emby, Name: "Emby", Icon: "emby", Site: "https://emby.media", Systems: OnAll},
}

// mprisOnly is the row of a Linux player read only through MPRIS, without a logo, whose program and bus-name part
// share one name.
func mprisOnly(id PlayerID, name, part string) Player {
	return Player{ID: id, Name: name, Systems: OnLinux, Procs: []string{part}, ProcsOn: OnUnix, MPRIS: []string{part}, MPRISOnly: true}
}

// Lookups built once from players: by ID, by player name, and by logo file name.
var (
	playerIcons  = map[string]string{} // player name -> logo file name
	playerSites  = map[string]string{} // logo file name -> the player's site
	playerByName = map[string]Player{}
	playerByID   = map[PlayerID]Player{}
)

func init() {
	for _, p := range players {
		playerByID[p.ID] = p
		playerByName[p.Name] = p
		if p.Icon != "" {
			playerIcons[p.Name] = p.Icon
		}
		if p.Icon != "" && p.Site != "" {
			playerSites[p.Icon] = p.Site
		}
	}
}

// Players is the player table, in its order.
func Players() []Player { return slices.Clone(players) }

// Row is the player's row of the table (the zero Player for an ID it does not hold).
func (id PlayerID) Row() Player { return playerByID[id] }

// Name is what the status, the window and the log call the player.
func (id PlayerID) Name() string { return playerByID[id].Name }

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
