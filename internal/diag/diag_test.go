package diag

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/store"
)

func TestRedact(t *testing.T) {
	for in, want := range map[string]string{
		// titles and file names stay: a wrong title can only be traced back to the name it came from
		`[2026-01-01T00:00:00.000Z] INFO Playing: Sample Show · S01E02 [artwork] (MPC-HC: "Sample.Show.S01E02.1080p.mkv")`: `[2026-01-01T00:00:00.000Z] INFO Playing: Sample Show · S01E02 [artwork] (MPC-HC: "Sample.Show.S01E02.1080p.mkv")`,
		`[2026-01-01T00:00:00.000Z] INFO Artwork for "Sample Show" S01E02: Sample Name (1999) via tvmaze.`:                 `[2026-01-01T00:00:00.000Z] INFO Artwork for "Sample Show" S01E02: Sample Name (1999) via tvmaze.`,
		// web addresses keep only their server, folder paths go
		`[2026-01-01T00:00:00.000Z] WARN Update check failed: Get "https://api.example.com/repos/x/y?q=Secret": timeout`: `[2026-01-01T00:00:00.000Z] WARN Update check failed: Get "https://api.example.com/…": timeout`,
		`[2026-01-01T00:00:00.000Z] ERROR Update failed: open C:\Users\Someone\AppData\x.exe: denied`:                    `[2026-01-01T00:00:00.000Z] ERROR Update failed: open <path>: denied`,
		`[2026-01-01T00:00:00.000Z] ERROR fetch https://host.example/a/b?q=Secret failed`:                                `[2026-01-01T00:00:00.000Z] ERROR fetch https://host.example/… failed`,
		`[2026-01-01T00:00:00.000Z] WARN fetch http://someone:secret@host.example:8096/x failed`:                         `[2026-01-01T00:00:00.000Z] WARN fetch http://host.example:8096/… failed`,
		`[2026-01-01T00:00:00.000Z] WARN Could not read /Volumes/Backup Disk/Videos: denied`:                             `[2026-01-01T00:00:00.000Z] WARN Could not read <path>: denied`,
		`[2026-01-01T00:00:00.000Z] INFO Connected to Discord.`:                                                          `[2026-01-01T00:00:00.000Z] INFO Connected to Discord.`,
		`[2026-01-01T00:00:00.000Z] INFO Settings available at http://127.0.0.1:47654/`:                                  `[2026-01-01T00:00:00.000Z] INFO Settings available at http://127.0.0.1:47654/…`,
		// a stream's name loses its query; a question mark in a title or a sentence stays
		`INFO Playing: Sample Show (mpv: "Sample.Show.S01E02.mkv?X-Token=SECRET123&sig=a/b")`: `INFO Playing: Sample Show (mpv: "Sample.Show.S01E02.mkv?…")`,
		`INFO Playing: Sample.mkv#token=SECRET123 and Sample.mkv%3Ftoken=SECRET123 (state 2)`: `INFO Playing: Sample.mkv?… and Sample.mkv?… (state 2)`,
		`INFO Playing: stream.m3u8?token=SECRET123 (state 2)`:                                 `INFO Playing: stream.m3u8?… (state 2)`,
		`INFO Playing: Who Is Sample.Show? (2020) · S01E02`:                                   `INFO Playing: Who Is Sample.Show? (2020) · S01E02`,
		`INFO Did Sample.mkv play? Yes. Rate=1.5 and a=b`:                                     `INFO Did Sample.mkv play? Yes. Rate=1.5 and a=b`,
		`INFO Playing: Sample Show? rate=1 (Sample.mkv)`:                                      `INFO Playing: Sample Show? rate=1 (Sample.mkv)`,
		// a path in quotes ends at the quote; the title next to it stays
		`[2026-01-01T00:00:00.000Z] WARN Could not read "C:\Users\Someone\mpv.conf" for "Sample Show"`:         `[2026-01-01T00:00:00.000Z] WARN Could not read "<path>" for "Sample Show"`,
		`[2026-01-01T00:00:00.000Z] WARN Could not read '/home/someone/.config/mpv/mpv.conf' (denied)`:         `[2026-01-01T00:00:00.000Z] WARN Could not read '<path>' (denied)`,
		`[2026-01-01T00:00:00.000Z] INFO Following the Plex server "Someone's PC".`:                            `[2026-01-01T00:00:00.000Z] INFO Following the Plex server "…".`,
		`[2026-01-01T00:00:00.000Z] INFO Looking for mpv under the name it is set up with: /tmp/x/mpv-socket.`: `[2026-01-01T00:00:00.000Z] INFO Looking for mpv under the name it is set up with: <path>`,
		// any Unix path of two or more parts, a home-folder path and a file: address go too
		`[2026-01-01T00:00:00.000Z] WARN Could not read /root/.config/mpv/mpv.conf: denied`:                `[2026-01-01T00:00:00.000Z] WARN Could not read <path>: denied`,
		`[2026-01-01T00:00:00.000Z] WARN Could not read ~/.config/mpv/mpv.conf: denied`:                    `[2026-01-01T00:00:00.000Z] WARN Could not read <path>: denied`,
		`[2026-01-01T00:00:00.000Z] WARN Could not read "/data/media/Sample Show/x.mkv" for "Sample Show"`: `[2026-01-01T00:00:00.000Z] WARN Could not read "<path>" for "Sample Show"`,
		`[2026-01-01T00:00:00.000Z] WARN fetch file:///home/someone/fake/x failed`:                         `[2026-01-01T00:00:00.000Z] WARN fetch file://<path> failed`,
		// an apostrophe in a folder name does not end the path
		`ERROR open C:\Users\O'Example\Videos\x.mkv: The system cannot find the file`: `ERROR open <path>: The system cannot find the file`,
		`ERROR open /home/o'example/Videos/x.mkv: no such file`:                       `ERROR open <path>: no such file`,
		`WARN Could not read 'C:\Users\O'Example\mpv.conf' (denied)`:                  `WARN Could not read '<path>' (denied)`,
		// a network path with forward slashes goes like the backslash form; a web address is not one
		`ERROR open //nas/share/Shows/x.mkv: access denied`: `ERROR open <path>: access denied`,
		`ERROR fetch https://host.example/a/b failed`:       `ERROR fetch https://host.example/… failed`,
		// host names in network errors and bracketed IPv6 addresses go; localhost and [::1] stay
		`WARN dial tcp: lookup nas-home: no such host`:                        `WARN dial tcp: lookup <host>: no such host`,
		`WARN dial tcp: lookup media.example on 192.168.1.1:53: no such host`: `WARN dial tcp: lookup <host> on <address>: no such host`,
		`WARN dial tcp: lookup localhost: no such host`:                       `WARN dial tcp: lookup localhost: no such host`,
		`WARN Jellyfin: dial tcp [fe80::1%eth0]:8096: connection refused`:     `WARN Jellyfin: dial tcp <address>: connection refused`,
		`WARN Plex: dial tcp [2001:db8::5]:32400: i/o timeout`:                `WARN Plex: dial tcp <address>: i/o timeout`,
		`WARN Kodi: dial tcp [::1]:8080: connection refused`:                  `WARN Kodi: dial tcp [::1]:8080: connection refused`,
		`[12:34:56] INFO Connected to Discord.`:                               `[12:34:56] INFO Connected to Discord.`,
		// a title with an apostrophe and a slash stays
		`Playing: Sample Show's Finale / Part 2 (MPC-HC: "Sample.Show.S01E02.mkv")`: `Playing: Sample Show's Finale / Part 2 (MPC-HC: "Sample.Show.S01E02.mkv")`,
		// a computer on the home network is replaced; a title with a slash and the loopback address stay
		`[2026-01-01T00:00:00.000Z] WARN Jellyfin: dial tcp 192.168.1.20:8096: connection refused`:         `[2026-01-01T00:00:00.000Z] WARN Jellyfin: dial tcp <address>: connection refused`,
		`[2026-01-01T00:00:00.000Z] INFO Playing: Sample Show 24/7 · S01E02 (mpv: "Sample.Show.24-7.mkv")`: `[2026-01-01T00:00:00.000Z] INFO Playing: Sample Show 24/7 · S01E02 (mpv: "Sample.Show.24-7.mkv")`,
		`[2026-01-01T00:00:00.000Z] INFO Kodi answered at 127.0.0.1:8080.`:                                 `[2026-01-01T00:00:00.000Z] INFO Kodi answered at 127.0.0.1:8080.`,
	} {
		if got := Redact(in); got != want {
			t.Errorf("Redact(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

// Every setting whose name says it holds a sign-in, a key, a password, an address or an account is summarised as
// "(set)", so a new one cannot leak by being forgotten in privateKeys.
func TestPrivateKeysCoverEverySignIn(t *testing.T) {
	// names that sound private but hold nothing personal: Discord image names, a switch, a product name, a folder rule
	public := map[string]bool{"largeImageKey": true, "smallImageKey": true, "plexJwt": true, "jellyfinProduct": true, "useFolderName": true}
	words := []string{"token", "key", "password", "address", "user", "account", "server", "secret", "device"}
	for _, f := range core.ConfigFields() {
		tag := strings.Split(f.Tag.Get("json"), ",")[0]
		lower := strings.ToLower(tag)
		private := false
		for _, w := range words {
			private = private || strings.Contains(lower, w)
		}
		if private && !public[tag] && !privateKeys[tag] {
			t.Errorf("%s sounds like a sign-in or a server but Copy diagnostics would show its value: add it to privateKeys (or to this test's public list)", tag)
		}
	}
	for k := range public {
		if privateKeys[k] {
			t.Errorf("%s is both public here and in privateKeys", k)
		}
	}
}

func TestReportHidesCustomPaths(t *testing.T) {
	cfg := core.DefaultConfig()
	cfg.MpvPipe = `C:\Users\Someone\pipes\mpv`
	cfg.IinaPipe = "~/sockets/iina"
	cfg.TvmazeBase = "file:///home/someone/fake"
	cfg.JikanBase = "http://127.0.0.1:9000/secret/path?q=Secret"
	got := Report(Input{Version: "9.9.9", System: "Test OS 1.0", Config: cfg})
	for _, leak := range []string{"Someone", "someone", "sockets", "Secret", "secret", `C:\`} {
		if strings.Contains(got, leak) {
			t.Errorf("report leaks %q:\n%s", leak, got)
		}
	}
	for _, want := range []string{"mpv connection: (custom path)", `iinaPipe = "(custom path)"`, `tvmazeBase = "(custom path)"`, `jikanBase = "http://127.0.0.1:9000/…"`} {
		if !strings.Contains(got, want) {
			t.Errorf("report is missing %q:\n%s", want, got)
		}
	}
	cfg = core.DefaultConfig()
	cfg.MpvPipe = "my-mpv-pipe"
	if got := Report(Input{Config: cfg}); !strings.Contains(got, "mpv connection: my-mpv-pipe") {
		t.Errorf("a bare name is kept:\n%s", got)
	}
}

func TestReportKeepsTitlesLeavesOutPrivateThings(t *testing.T) {
	cfg := core.DefaultConfig()
	cfg.TmdbAPIKey = "SECRETKEY123"
	cfg.ClientID = "999999999999"
	cfg.HideFiles = []string{"PrivateFolder"}
	cfg.ArtworkAliases = map[string]string{"sample show": "Sample Show (2020)"}
	cfg.ArtworkOverrides = map[string]string{"sample movie": "https://img.example/secret/poster.jpg"}
	cfg.PauseClearMinutes = 5
	np, le := "Sample Show · S01E02", `failed for "Sample Show" at C:\Users\Someone\x`
	in := Input{
		Version: "9.9.9", System: "Test OS 1.0", Players: []string{"MPC-BE"},
		Config: cfg, App: store.App{UpdateRepo: "someone/secret-fork"},
		Status: engine.Status{Running: true, Discord: "connected", PlayerAnswers: true, NowPlaying: &np, LastError: &le},
		Log: []string{
			`[2026-01-01T00:00:00.000Z] INFO Playing: Sample Show · S01E02 (MPC-BE: "Sample.Show.S01E02.mkv")`,
			`[2026-01-01T00:00:00.000Z] INFO Artwork for "Sample Show": found via imdb.`,
			`[2026-01-01T00:00:00.000Z] ERROR open C:\Users\Someone\Videos\Sample Show.mkv: denied`,
		},
	}
	got := Report(in)
	for _, leak := range []string{"SECRETKEY", "999999999999", "PrivateFolder", "Someone", "secret", `C:\`} {
		if strings.Contains(got, leak) {
			t.Errorf("report leaks %q:\n%s", leak, got)
		}
	}
	for _, want := range []string{"Version: 9.9.9", "Test OS 1.0", "MPC-BE", "tmdbApiKey = (set)", "clientId = (custom)", "hideFiles = (1 entries)",
		`artworkAliases = {"sample show":"Sample Show (2020)"}`, `artworkOverrides = {"sample movie":"https://img.example/…"}`, "pauseClearMinutes = 5",
		"update source: (custom)", "Discord: connected", "Now playing: Sample Show · S01E02", `(MPC-BE: "Sample.Show.S01E02.mkv")`,
		`Artwork for "Sample Show": found via imdb.`, `Last error: failed for "Sample Show" at <path>`} {
		if !strings.Contains(got, want) {
			t.Errorf("report is missing %q:\n%s", want, got)
		}
	}
}

func TestReportDefaultsAreQuiet(t *testing.T) {
	got := Report(Input{Version: "1", System: "x", Config: core.DefaultConfig(), App: store.App{UpdateRepo: store.DefaultUpdateRepo}})
	if !strings.Contains(got, "(none)") || strings.Contains(got, "update source") || !strings.Contains(got, "Players running: none found") {
		t.Errorf("unexpected report:\n%s", got)
	}
}

func TestReportLeaksNothingAboutSignIns(t *testing.T) {
	logLine := func(level slog.Level, msg string) string {
		return "[2026-01-01T00:00:00.000Z] " + level.String() + " " + msg
	}
	for _, c := range []struct {
		name   string
		set    func(*core.Config)
		log    []string
		leaks  []string // must not appear anywhere in the report
		wants  []string // must appear
		signed string   // the line a report without this sign-in has
	}{
		{
			name: "Plex",
			set: func(cfg *core.Config) {
				cfg.PlexToken, cfg.PlexAccount, cfg.PlexUser, cfg.PlexClient = "SECRETTOKEN", 987654321, "SecretUser", "secretclientid"
				cfg.PlexServer, cfg.PlexServerName, cfg.PlexAddress = "secretmachineid", "Secret Server", "http://192.168.1.20:32400"
			},
			log: []string{
				logLine(slog.LevelInfo, `Following the Plex server "Secret Server".`),
				logLine(slog.LevelWarn, `Could not reach the Plex server "Secret Server". Is it running, and can this computer reach it?`),
			},
			leaks:  []string{"SECRET", "Secret", "secret", "987654321", "192.168"},
			wants:  []string{"Plex: signed in, fixed server address", "plexToken = (set)", "plexAddress = (set)", "Following the Plex server"},
			signed: "Plex: off (not signed in)",
		},
		{
			name:   "Stremio",
			set:    func(cfg *core.Config) { cfg.StremioKey = "SECRETSTREMIOKEY" },
			leaks:  []string{"SECRETSTREMIOKEY"},
			wants:  []string{"Stremio: signed in", "stremioKey = (set)"},
			signed: "Stremio: off (not signed in)",
		},
		{
			name: "Jellyfin",
			set: func(cfg *core.Config) {
				cfg.JellyfinToken, cfg.JellyfinAddress, cfg.JellyfinUser, cfg.JellyfinUserName = "SECRETTOKEN", "http://media.example:8096", "USERID", "SAMPLEUSER"
				cfg.JellyfinServerName, cfg.JellyfinDevice, cfg.JellyfinProduct = "SAMPLESERVER", "DEVICEID", "Jellyfin"
			},
			leaks:  []string{"SECRETTOKEN", "media.example", "USERID", "SAMPLEUSER", "SAMPLESERVER", "DEVICEID"},
			wants:  []string{"Jellyfin / Emby: signed in to a Jellyfin server", "jellyfinToken = (set)"},
			signed: "Jellyfin / Emby: off (not signed in)",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg := core.DefaultConfig()
			c.set(&cfg)
			got := Report(Input{Version: "1", System: "x", Config: cfg, App: store.App{UpdateRepo: store.DefaultUpdateRepo}, Log: c.log})
			for _, leak := range c.leaks {
				if strings.Contains(got, leak) {
					t.Errorf("report leaks %q:\n%s", leak, got)
				}
			}
			for _, want := range c.wants {
				if !strings.Contains(got, want) {
					t.Errorf("report is missing %q:\n%s", want, got)
				}
			}
			if got := Report(Input{Version: "1", System: "x", Config: core.DefaultConfig()}); !strings.Contains(got, c.signed) {
				t.Errorf("report without the sign-in:\n%s", got)
			}
		})
	}
}

// "Why this title" is printed while something plays, redacted like the log.
func TestReportExplainsTheTitle(t *testing.T) {
	np := "Sample Show · S01E02"
	in := Input{Config: core.DefaultConfig(), Status: engine.Status{Running: true, NowPlaying: &np, Why: []string{
		`MPC-HC: "Sample.Show.S01E02.mkv"`, `Read as: title "Sample Show", season 1, episode 2.`,
		`Matched by TVmaze: "Sample Show" (a show).`, `failed at C:\Users\Someone\x: denied`,
	}}}
	got := Report(in)
	for _, want := range []string{"Why this title", `  MPC-HC: "Sample.Show.S01E02.mkv"`, `Matched by TVmaze: "Sample Show" (a show).`, "failed at <path>"} {
		if !strings.Contains(got, want) {
			t.Errorf("report is missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Someone") {
		t.Errorf("report leaks a path:\n%s", got)
	}
	in.Status.Why = nil
	if strings.Contains(Report(in), "Why this title") {
		t.Error("the section should be left out when there is nothing to explain")
	}
}

// TestReportVlcAndEmptyLog pins the VLC web interface line (off without a password, the port with one) and the empty log.
func TestReportVlcAndEmptyLog(t *testing.T) {
	cfg := core.DefaultConfig()
	cfg.VlcPassword = ""
	if got := Report(Input{Config: cfg}); !strings.Contains(got, "VLC web interface: off (no password)") || !strings.Contains(got, "  (empty)") {
		t.Errorf("no password and no log:\n%s", got)
	}
	cfg.VlcPassword = "sample"
	cfg.VlcPort = 8099
	got := Report(Input{Config: cfg, Log: []string{"Sample Show S01E02"}})
	if !strings.Contains(got, "VLC web interface: port 8099") || strings.Contains(got, "(empty)") || !strings.Contains(got, "  Sample Show S01E02") {
		t.Errorf("a password and a log line:\n%s", got)
	}
}
