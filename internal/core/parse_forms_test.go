package core

import (
	"strings"
	"testing"
)

// File-name forms the recorded parse data does not cover: an episode code in square brackets, an unpadded S2E5, an
// episode range written E05-E06, and "Ep. 5" with a dot.
func TestParseEpisodeForms(t *testing.T) {
	cfg := DefaultConfig()
	for _, c := range []struct {
		file, title string
		season, ep  int
		display     string
	}{
		{"Sample Show [S01E02].mkv", "Sample Show", 1, 2, "Sample Show - S01E02"},
		{"Sample Show [1x02] [1080p].mkv", "Sample Show", 1, 2, "Sample Show - S01E02"},
		{"Sample Show S2E5.mkv", "Sample Show", 2, 5, "Sample Show - S02E05"},
		{"Sample.Show.s01e05-e06.mkv", "Sample Show", 1, 5, "Sample Show - S01E05E06"},
		{"Sample Show E05-E06.mkv", "Sample Show", NA, 5, "Sample Show - E05E06"},
		{"Sample Show Ep. 5.mkv", "Sample Show", NA, 5, "Sample Show - E05"},
		{"Sample Show S01E123.mkv", "Sample Show", 1, 123, "Sample Show - S01E123"},
		{"Sample Show - S01E05 - S01E06.mkv", "Sample Show", 1, 5, "Sample Show - S01E05E06"},
		{"Sample Show - S01E05 - S01E06 - Two Parts.mkv", "Sample Show", 1, 5, "Sample Show - S01E05E06 - Two Parts"},
		{"Sample Show - S01E05 - S02E01.mkv", "Sample Show", 1, 5, "Sample Show - S01E05 - S02E01"}, // not one double episode
		{"Sample Show - S01E05 - S01E05.mkv", "Sample Show", 1, 5, "Sample Show - S01E05 - S01E05"}, // the same episode again
		// A release revision glued to the episode ("06v2") is not part of it, in every form.
		{"[Group] Sample Show S2 - 06v2 (1080p) [ABCD1234].mkv", "Sample Show", 2, 6, "Sample Show - S02E06"},
		{"Sample Show S02 E05v2.mkv", "Sample Show", 2, 5, "Sample Show - S02E05"},
		{"Sample Show 1x05v2.mkv", "Sample Show", 1, 5, "Sample Show - S01E05"},
		{"Sample Show Episode 5v2.mkv", "Sample Show", NA, 5, "Sample Show - E05"},
		{"Sample Show Ep 05v3.mkv", "Sample Show", NA, 5, "Sample Show - E05"},
		{"Sample Show Season 2 Episode 6v2.mkv", "Sample Show", 2, 6, "Sample Show - S02E06"},
		{"Sample Show S14 - AB001v2.mkv", "Sample Show", 14, 1, "Sample Show - S14 - AB001"},
		{"Sample Show - AB001v2.mkv", "Sample Show", NA, 1, "Sample Show - AB001"},
		{"Sample Show 第5話v2.mkv", "Sample Show", NA, 5, "Sample Show - E05"},
	} {
		m := ParseMedia(c.file, &cfg, nil)
		if !m.IsEpisode || m.Title != c.title || m.Season != c.season || m.Episode != c.ep || m.Display != c.display {
			t.Errorf("%s: title %q, season %d, episode %d, display %q", c.file, m.Title, m.Season, m.Episode, m.Display)
		}
	}
	// A file named only by its episode and a revision takes the show from its folder, like one without the revision.
	for _, f := range []string{"06v2.mkv", "06v2 - Name.mkv", "Ep06v2.mkv", "Episode 6v2.mkv"} {
		if m := ParseMedia(f, &cfg, []string{"Season 2", "Sample Show"}); m.Title != "Sample Show" || m.Season != 2 || m.Episode != 6 {
			t.Errorf("%s in Sample Show/Season 2: title %q, season %d, episode %d", f, m.Title, m.Season, m.Episode)
		}
	}
	// A special's words after a year in brackets stay in the title (for the lookup's NamedSpecial); an edition note
	// does not.
	if m := ParseMedia("Sample Show (2010) - Special 01.mkv", &cfg, nil); m.Title != "Sample Show - Special 01" || m.Year != 2010 || NamedSpecial(m) == nil {
		t.Errorf("special after a year: title %q, year %d", m.Title, m.Year)
	}
	if m := ParseMedia("Sample Movie (1982) Final Cut.mkv", &cfg, nil); m.Title != "Sample Movie" || m.Year != 1982 {
		t.Errorf("edition after a year: title %q, year %d", m.Title, m.Year)
	}
	// What only looks like a date, an acronym's last dot, an extension or an episode stays in the title.
	for file, title := range map[string]string{
		"Sample.Show.2024.05.011.mkv": "Sample Show 2024 05 011",
		"S.A.M (2020).mkv":            "S.A.M",
		"Sample Movie.2020":           "Sample Movie 2020",
		"S01E02x.mkv":                 "S01E02x",
	} {
		if m := ParseMedia(file, &cfg, []string{"Sample Show"}); m.Title != title {
			t.Errorf("%s: title %q", file, m.Title)
		}
	}
	// Square brackets that are not an episode stay tags.
	if m := ParseMedia("[Group] Sample Movie (2020) [1080p].mkv", &cfg, nil); m.IsEpisode || m.Title != "Sample Movie" {
		t.Errorf("tags: %+v", m)
	}
}

// A name far longer than a file name (a stream's signed address) is read only up to maxNameLen characters.
func TestParseMediaCutsVeryLongName(t *testing.T) {
	cfg := DefaultConfig()
	m := ParseMedia(strings.Repeat("a", maxNameLen+500), &cfg, nil)
	if got := len([]rune(m.Title)); got != maxNameLen {
		t.Errorf("title of %d characters, want %d", got, maxNameLen)
	}
}

// A nameless file takes its show from the folder. Its marker is found on the name with runs of dots and underscores
// collapsed, so what follows the marker must be cut from the name at the right place, runs included.
func TestFolderNameWithDoubledSeparators(t *testing.T) {
	cfg := DefaultConfig()
	dirs := []string{"Season 2", "Sample Show"}
	want := ParseMedia("Ep_05 - Sample Title.mkv", &cfg, dirs)
	got := ParseMedia("Ep__05 - Sample Title.mkv", &cfg, dirs)
	if want.Season != 2 || want.Episode != 5 {
		t.Fatalf("the plain form: %+v", want)
	}
	if got.Display != want.Display || got.Season != want.Season || got.Episode != want.Episode || got.EpTitle != want.EpTitle {
		t.Errorf("doubled separators: %q S%dE%d %q, want %q S%dE%d %q", got.Display, got.Season, got.Episode, got.EpTitle, want.Display, want.Season, want.Episode, want.EpTitle)
	}
}

// A name far longer than a file name can be is cut, not parsed at the square of its length.
func TestVeryLongNameIsCut(t *testing.T) {
	cfg := DefaultConfig()
	long := "Sample Movie (2020) " + strings.Repeat("a-b c.d ", 20000)
	m := ParseMedia(long, &cfg, nil)
	if m == nil || !strings.HasPrefix(m.Title, "Sample Movie") {
		t.Errorf("got %+v", m)
	}
}

// MPC-BE's /variables.html lists the same variables as MPC-HC's (state 0/1/2, times in milliseconds).
func TestParseVariablesMpcBe(t *testing.T) {
	page := `<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 4.01 Transitional//EN" "http://www.w3.org/TR/html4/loose.dtd">
<html><head><title>MPC-BE WebServer - Variables</title></head><body>
<p id="file">Example.Show.S01E02.1080p.mkv</p>
<p id="filepatharg">D%3A%5CVideos%5CExample.Show.S01E02.1080p.mkv</p>
<p id="filepath">D:\Videos\Example Show\Example.Show.S01E02.1080p.mkv</p>
<p id="filedirarg">D%3A%5CVideos%5CExample%20Show</p>
<p id="filedir">D:\Videos\Example Show</p>
<p id="state">2</p>
<p id="statestring">Playing</p>
<p id="position">65000</p>
<p id="positionstring">00:01:05</p>
<p id="duration">1500000</p>
<p id="durationstring">00:25:00</p>
<p id="volumelevel">100</p>
<p id="muted">0</p>
<p id="playbackrate">1</p>
<p id="size">1 MB</p>
<p id="reloadtime">0</p>
<p id="hdr">n/a</p>
<p id="version">1.7.0</p>
</body></html>`
	in := ParseVariables(page)
	if in == nil {
		t.Fatal("not recognised")
	}
	if in.File != "Example.Show.S01E02.1080p.mkv" || in.State != 2 || in.Position != 65000 || in.Duration != 1500000 || in.Rate != 1 {
		t.Errorf("%+v", in)
	}
	if in.FullDir != `D:\Videos\Example Show` {
		t.Errorf("dir %q", in.FullDir)
	}
}

func TestDiscTitle(t *testing.T) {
	cfg := DefaultConfig()
	for _, c := range []struct{ path, file, title string }{
		{`D:\Movies\Sample Movie (2020)\BDMV\STREAM\00062.m2ts`, "00062.m2ts", "Sample Movie"},
		{`D:\Movies\Sample Movie (2020)\Disc 1\BDMV\STREAM\00062.m2ts`, "00062.m2ts", "Sample Movie"},
		{`D:\Rips\Sample.Movie.2020.1080p.BluRay\BDMV\PLAYLIST\00800.mpls`, "00800.mpls", "Sample Movie"},
		{`/Volumes/SAMPLE_MOVIE_D1/BDMV/STREAM/00001.m2ts`, "00001.m2ts", "SAMPLE MOVIE"},
		{`D:\DVD\Sample Movie (1999)\VIDEO_TS\VTS_01_1.VOB`, "VTS_01_1.VOB", "Sample Movie"},
		{`/media/user/SAMPLE_FILM/VIDEO_TS/VTS_02_3.VOB`, "VTS_02_3.VOB", "SAMPLE FILM"},
	} {
		in := NewInfo(c.file, c.path, "", 2, 0, 0, 1)
		m := ParseMedia(in.File, &cfg, in.Dir)
		if m.Title != c.title || m.Junk || !m.FromFolder {
			t.Errorf("%s: title %q junk=%v fromFolder=%v, want %q", c.path, m.Title, m.Junk, m.FromFolder, c.title)
		}
	}
	if m := ParseMedia("00062.m2ts", &cfg, NewInfo("00062.m2ts", `D:\Movies\Sample Movie (2020)\BDMV\STREAM\00062.m2ts`, "", 2, 0, 0, 1).Dir); !has(m.Year) || m.Year != 2020 {
		t.Errorf("the folder's year should be read: %+v", m)
	}

	// No title to be had: the number stays, and stays junk (not looked up unless Fix a match names it).
	for _, p := range []string{
		`E:\BDMV\STREAM\00062.m2ts`,                       // a disc's root: the engine reads its name from the disc
		`E:\PRIVATE\AVCHD\BDMV\STREAM\00000.MTS`,          // a camcorder
		`/media/user/BDROM/BDMV/STREAM/00062.m2ts`,        // a generic label
		`D:\Movies\Disc 2\BDMV\STREAM\00062.m2ts`,         // nothing above "Disc 2"
		`D:\Movies\Sample Movie (2020)\STREAM\00062.m2ts`, // STREAM alone is no disc
	} {
		in := NewInfo("x", p, "", 2, 0, 0, 1)
		if title, ok := DiscTitle(in.Dir); ok {
			t.Errorf("%s: no disc title expected, got %q", p, title)
		}
	}

	// useFolderName off: folders are not read, the disc's too.
	off := DefaultConfig()
	off.UseFolderName = false
	if m := ParseMedia("00062.m2ts", &off, []string{"STREAM", "BDMV", "Sample Movie (2020)"}); m.Title != "00062" || !m.Junk {
		t.Errorf("useFolderName off: %+v", m)
	}
}

// An edition word in front of a year or an episode does not end the name; advertising around a name is taken off, but a
// name that is only a web address or a channel stays.
func TestParseEditionsAndAdvertising(t *testing.T) {
	cfg := DefaultConfig()
	for file, display := range map[string]string{
		"Sample.Movie.EXTENDED.2020.1080p.BluRay.mkv":      "Sample Movie (2020)",
		"Sample Movie Extended (2020) 1080p.mkv":           "Sample Movie (2020)",
		"Sample Movie Unrated (2020).mkv":                  "Sample Movie (2020)",
		"Sample.Show.UNCUT.S01E02.1080p.mkv":               "Sample Show - S01E02",
		"Sample.Show.REMASTERED.S01E02.mkv":                "Sample Show - S01E02",
		"Sample Show Dubbed - 05 [1080p].mkv":              "Sample Show - E05",
		"Sample.Show.UNCUT.2020.S01E02.1080p.mkv":          "Sample Show (2020) - S01E02",
		"Sample.Show.2010.Uncut.S01E02.720p.mkv":           "Sample Show (2010) - S01E02",
		"Sample.Show.2010.Extended.Cut.Uncut.S01E02.mkv":   "Sample Show (2010) - S01E02",
		"Sample.Movie.2020.IMAX.1080p.BluRay.mkv":          "Sample Movie (2020)",
		"(Example.net) Sample Movie 2020 1080p.mkv":        "Sample Movie (2020)",
		"Example.com - Sample Movie 2020 1080p.mkv":        "Sample Movie (2020)",
		"Example.com - Sample Show S01E02 720p.mkv":        "Sample Show - S01E02",
		"Sample Movie - Example.com.mkv":                   "Sample Movie",
		"@SampleChannel - Sample Movie 2020 1080p.mkv":     "Sample Movie (2020)",
		"@SampleChannel Sample.Show.S01E02.720p.mkv":       "@SampleChannel Sample Show - S01E02",
		"Sample Movie Full Movie Download.mp4":             "Sample Movie",
		"Sample Movie full movie online free.mp4":          "Sample Movie",
		"Sample Movie Full Movie HD.mp4":                   "Sample Movie",
		"Sample Movie VOSTFR.mkv":                          "Sample Movie",
		"Sample.Movie.2019.1080p.BluRay.x264.CZ-GRP.mkv":   "Sample Movie (2019)",
		"Sample.Show.S01E02.1080p.WEB.RU-GRP.mkv":          "Sample Show - S01E02",
		"Sample.Movie.2019.CZ-EN.1080p.mkv":                "Sample Movie (2019)",
		"Sample.Movie.2021.WEB.H264.INFO-GRP.mkv":          "Sample Movie (2021)",
		"Show Name - S01E02.720p.HDTV.RU.mkv":              "Show Name - S01E02",
		"Show Name - 05.1080p.WEB.RU.mkv":                  "Show Name - E05",
		"The.Movie.1979.Remastered.2003.1080p.BluRay.mkv":  "The Movie (1979)",
		"The Movie (1982) Extended Cut (2007) 1080p.mkv":   "The Movie (1982)",
		"Show - 05 - Uncensored - 06.mkv":                  "Show - E05",
		"Sample Show Uncut - S01E02 - Pilot.mkv":           "Sample Show - S01E02 - Pilot",
		"Sample Show Uncut - 1x02 - Pilot.mkv":             "Sample Show - S01E02 - Pilot",
		"Sample.com - 2024-05-01 Guest.mkv":                "Sample com - 2024-05-01 - Guest",
		"Sample.com - S02 - 05.mkv":                        "Sample com - S02E05",
		"Sample.com - S14 - AB001.mkv":                     "Sample com - S14 - AB001",
		"Sample.com - Part 1.mkv":                          "Sample com - Part 1",
		"Sample.com - Special 03.mkv":                      "Sample com - Special 03",
		"Sample.com - OVA 2.mkv":                           "Sample com - OVA 2",
		"Sample.com - 第5話.mkv":                             "Sample com - E05",
		"@midnight with Sample Host S01E02.mkv":            "@midnight with Sample Host - S01E02",
		"@Chan | Sample.Movie.2020.1080p.mkv":              "Sample Movie (2020)",
		"Sample.Show.VOSTFR.S01E02.1080p.mkv":              "Sample Show - S01E02",
		"Sample.Movie.IMAX.REMASTERED.2020.1080p.mkv":      "Sample Movie (2020)",
		"Sample.Movie.UNRATED.EXTENDED.CUT.2020.1080p.mkv": "Sample Movie (2020)",
		"Sample Movie Extended 2020.mkv":                   "Sample Movie (2020)",
		"Sample.Movie.Extended.Cut.2020.mkv":               "Sample Movie (2020)",
		"Sample Movie 2020.mkv":                            "Sample Movie 2020",
		"The Full Movie.mkv":                               "The Full Movie",
		"Sample.Show.S01E02.VOSTFR.1080p.mkv":              "Sample Show - S01E02",
		"www.Example.com - Sample Movie 2020 1080p.mkv":    "Sample Movie (2020)",
		"[Example.com] - Sample Movie 2020 1080p.mkv":      "Sample Movie (2020)",
		"Sample.com (2001).mkv":                            "Sample com (2001)",
		"Sample.com.2001.1080p.mkv":                        "Sample com (2001)",
		"@sample S01E02.mkv":                               "@sample - S01E02",
		"@sample - S01E02.mkv":                             "@sample - S01E02",
		"Sample.com - S01E02.mkv":                          "Sample com - S01E02",
	} {
		if m := ParseMedia(file, &cfg, nil); m.Display != display {
			t.Errorf("%s: %q, want %q", file, m.Display, display)
		}
	}
}
