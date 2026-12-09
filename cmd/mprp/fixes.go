package main

import (
	"strconv"
	"strings"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/jsonx"
	"github.com/CptPakundo/MPRP/internal/server"
)

// The window's Fix this match dialog: its search as you type, the other catalogs' covers, and the text of "Tell the
// project about this". Each answer carries the request number n the window sent, so the window can drop an answer
// to an older keystroke.

// The bodies of the dialog's search and covers requests. n is the request number, sent back as it came.
type (
	matchSearchRequest struct {
		Q string `json:"q"`
		N any    `json:"n"`
	}
	matchCoversRequest struct {
		Name    string         `json:"name"`
		Year    float64        `json:"year"` // float64: a year sent with a fraction still reads, cut to the whole year
		Kind    core.MediaKind `json:"kind"`
		Catalog string         `json:"catalog"` // the catalog whose cover is shown already, left out
		N       any            `json:"n"`
	}
)

func (a *app) matchHandlers(h map[string]server.Handler) {
	h["match-search"] = server.Handler{Fn: func(body *jsonx.Obj) (any, error) {
		req := decodeBody[matchSearchRequest](body)
		list, catalogs, err := a.eng.MatchSearch(req.Q)
		out := map[string]any{"n": req.N, "results": list, "catalogs": catalogs}
		if list == nil {
			out["results"] = []any{}
		}
		if catalogs == nil {
			out["catalogs"] = []string{}
		}
		if err != nil {
			out["error"] = "A catalog did not answer (" + err.Error() + ")."
		}
		return out, nil
	}}
	h["match-covers"] = server.Handler{Fn: func(body *jsonx.Obj) (any, error) {
		req := decodeBody[matchCoversRequest](body)
		covers := a.eng.MatchCovers(req.Name, int(req.Year), req.Kind, req.Catalog)
		out := map[string]any{"n": req.N, "covers": covers}
		if covers == nil {
			out["covers"] = []any{}
		}
		return out, nil
	}}
	h["match-report"] = server.Handler{Fn: func(body *jsonx.Obj) (any, error) {
		return map[string]any{"text": fixReport(body, a.eng.Config(), version)}, nil
	}}
}

// fixReport is the text of "Tell the project about this": the file's name (never its folder), what it was read as,
// what it matched by itself, the fix, the catalogs that are on and the version. The window shows it to be looked over
// and posted by the user; the program sends nothing.
func fixReport(body *jsonx.Obj, cfg core.Config, version string) string {
	fx, _ := body.M["fix"].(*jsonx.Obj)
	lines := readAs(body, fx)
	lines = append(lines, fixWhat(fx))
	lines = append(lines, catalogsOn(cfg))
	lines = append(lines, "Version: "+version)
	return strings.Join(lines, "\n")
}

// reportText is a text the window sent, with its control characters made into spaces.
func reportText(o *jsonx.Obj, k string) string {
	if o == nil {
		return ""
	}
	s, _ := o.M[k].(string)
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }), " ")
}

// readAs builds the report's File name, Read as and Matched by itself lines.
func readAs(body, fx *jsonx.Obj) []string {
	num := func(k string) int {
		f, _ := body.M[k].(float64)
		return int(f)
	}
	var lines []string
	file := reportText(body, "file")
	if i := strings.LastIndexAny(file, `/\`); i >= 0 {
		file = file[i+1:] // a name only, never a folder
	}
	if file == "" {
		file = "(none: the fix was made for a title that was not playing)"
	}
	lines = append(lines, "File name: "+file)
	read := reportText(body, "title")
	if read == "" {
		read = reportText(fx, "match")
	}
	if s := num("season"); s > 0 {
		read += ", season " + strconv.Itoa(s)
	}
	if e := num("episode"); e > 0 {
		read += ", episode " + strconv.Itoa(e)
	}
	lines = append(lines, "Read as: "+read)
	before := reportText(body, "before")
	if before == "" {
		before = "nothing"
	}
	lines = append(lines, "Matched by itself: "+before)
	return lines
}

// fixWhat builds the report's The fix line.
func fixWhat(fx *jsonx.Obj) string {
	var what []string
	switch {
	case reportText(fx, "entry") != "":
		what = append(what, strings.TrimSpace(reportText(fx, "label")+" ("+reportText(fx, "entry")+")"))
	case reportText(fx, "search") != "":
		what = append(what, `searched as "`+reportText(fx, "search")+`"`)
	}
	if reportText(fx, "cover") != "" {
		what = append(what, "their own cover image")
	}
	so, eo := 0, 0
	if fx != nil {
		f1, _ := fx.M["seasonOffset"].(float64)
		f2, _ := fx.M["episodeOffset"].(float64)
		so, eo = int(f1), int(f2)
	}
	if o := core.OffsetText(so, eo); o != "" {
		what = append(what, o)
	}
	if onlyFile := fx != nil && fx.M["file"] == true; onlyFile {
		what = append(what, "for this file only")
	} else {
		what = append(what, `for every file read as "`+reportText(fx, "match")+`"`)
	}
	return "The fix: " + strings.Join(what, "; ")
}

// catalogsOn builds the report's Catalogs on line.
func catalogsOn(cfg core.Config) string {
	var on []string
	if cfg.ShowArtwork {
		for _, s := range core.Sources {
			if !cfg.SourceOn(s.ID) || s.ID == core.SrcJikan || s.ID == core.SrcBulbapedia {
				continue
			}
			l := s.Label
			if !core.SourceUsable(s.ID, &cfg) { // TMDB without a key
				l += " (no key)"
			}
			on = append(on, l)
		}
	}
	if len(on) == 0 {
		on = []string{"none"}
	}
	return "Catalogs on: " + strings.Join(on, ", ")
}
