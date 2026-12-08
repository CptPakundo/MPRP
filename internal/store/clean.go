package store

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/jsonx"
	"github.com/CptPakundo/MPRP/internal/jsre"
)

// ValidationError is a problem with what the user typed (shown in the window).
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// IsValidation lets the HTTP layer answer 400.
func (e *ValidationError) IsValidation() bool { return true }

// limits for the settings of one entry per line, also used by the custom text lines and Fix a match
const (
	maxLines   = 100 // entries in a list setting
	maxLineLen = 300 // characters in an entry, a custom text line, or a fix's title, other name or label
)

var (
	reClientID = jsre.MustCompile(`^\d{15,22}$`, "")
	reNewline  = jsre.MustCompile(`\r?\n`, "")
)

// Clean validates one value from the window and returns what is stored (bool, int, string, a list or an ordered map).
// A heading or a kind it does not know is refused as "bad field".
func Clean(f Field, v any) (any, error) {
	switch f.Type {
	case KindBool:
		return cleanBool(v), nil
	case KindInt:
		return cleanInt(f, v)
	case KindChoice:
		return cleanChoice(f, v)
	case KindText, KindSecret:
		return cleanText(f, v)
	case KindLines:
		return cleanLines(f, v)
	case KindSources:
		return cleanSources(f, v)
	case KindFixes:
		return cleanFixes(f, v)
	case KindTextLines:
		return cleanTextLines(f, v)
	case KindMap:
		return cleanMap(f, v)
	}
	return nil, &ValidationError{"bad field"}
}

// cleanBool is a switch: true, the text "true" or the number 1 is on, anything else off.
func cleanBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x == "true"
	case float64:
		return x == 1
	}
	return false
}

// cleanInt is a whole number (rounded as Math.round does) within the field's Min and Max.
func cleanInt(f Field, v any) (any, error) {
	// an emptied box is not 0 (for pauseClearMinutes that would quietly mean "never clear")
	n := jsRound(jsNumber(v))
	if isBlank(v) || math.IsNaN(n) || math.IsInf(n, 0) || n < float64(*f.Min) || n > float64(*f.Max) {
		return nil, &ValidationError{fmt.Sprintf("%s: enter a number from %d to %d", f.Label, *f.Min, *f.Max)}
	}
	return int(n), nil
}

// cleanChoice is one of the field's options, by its value.
func cleanChoice(f Field, v any) (any, error) {
	if s, ok := v.(string); ok {
		for _, o := range f.Options {
			if o[0] == s {
				return s, nil
			}
		}
	}
	return nil, &ValidationError{f.Label + ": unknown choice"}
}

// cleanText is a line of text, trimmed. The Discord application ID must be a long number; its rule is a key
// comparison rather than a check in Field, which would need a field the window never receives for one setting.
func cleanText(f Field, v any) (any, error) {
	s := core.Trim(jsString(v))
	if f.Key == "clientId" && !reClientID.Test(s) {
		return nil, &ValidationError{"Discord application ID must be a long number"}
	}
	if hasControl(s) {
		return nil, &ValidationError{f.Label + ": must not contain line breaks or other control characters"}
	}
	return s, nil
}

// cleanLines is one entry per line, from the window (a string or an array of strings): trimmed, without blanks or
// duplicates.
func cleanLines(f Field, v any) (any, error) {
	items, err := lineItems(f, v)
	if err != nil {
		return nil, err
	}
	out := []any{}
	seen := map[string]bool{}
	for _, s := range items {
		s = core.Trim(s)
		if s == "" || seen[s] {
			continue
		}
		if hasControl(s) {
			return nil, &ValidationError{f.Label + ": entries must not contain control characters"}
		}
		if len([]rune(s)) > maxLineLen {
			return nil, &ValidationError{fmt.Sprintf("%s: an entry is longer than %d characters", f.Label, maxLineLen)}
		}
		seen[s] = true
		out = append(out, s)
	}
	if len(out) > maxLines {
		return nil, &ValidationError{fmt.Sprintf("%s: at most %d entries", f.Label, maxLines)}
	}
	return out, nil
}

// lineItems are a lines setting's entries as the window sent them: the lines of a string, or the strings of an array.
func lineItems(f Field, v any) ([]string, error) {
	var items []string
	switch x := v.(type) {
	case nil:
	case string:
		items = reNewline.Split(x)
	case []any:
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return nil, &ValidationError{f.Label + ": every entry must be text"}
			}
			items = append(items, s)
		}
	default:
		return nil, &ValidationError{f.Label + ": expected a list of lines"}
	}
	return items, nil
}

// cleanSources is the list of services that are OFF, from the window (an array of ids); unknown ids are refused.
func cleanSources(f Field, v any) (any, error) {
	out := []any{}
	seen := map[string]bool{}
	if arr, ok := v.([]any); ok {
		for _, x := range arr {
			id, _ := x.(string)
			if !core.IsSourceID(id) {
				return nil, &ValidationError{f.Label + ": unknown service " + jsString(x)}
			}
			seen[id] = true
		}
	} else if v != nil {
		return nil, &ValidationError{f.Label + ": expected a list"}
	}
	for _, s := range core.Sources { // keep the catalog's order, without duplicates
		if seen[s.ID] {
			out = append(out, s.ID)
		}
	}
	return out, nil
}

// cleanMap is "name = value" per line, stored as an object: names lower-cased, both sides trimmed, a line with an
// empty side left out. A line that is not blank needs an "=".
func cleanMap(f Field, v any) (any, error) {
	out := jsonx.NewObj()
	var lines []string
	if s, ok := v.(string); ok {
		lines = reNewline.Split(s)
	}
	for _, line := range lines {
		i := strings.Index(line, "=")
		if i < 0 {
			if core.Trim(line) != "" {
				return nil, &ValidationError{fmt.Sprintf(`%s: "%s" needs an "=" in the middle`, f.Label, core.Trim(line))}
			}
			continue
		}
		k := jsre.ToLower(core.Trim(line[:i]))
		val := core.Trim(line[i+1:])
		if k != "" && val != "" {
			out.Set(k, val)
		}
	}
	return out, nil
}

// MapToText shows a map setting one "name = value" per line.
func MapToText(o *jsonx.Obj) string {
	if o == nil {
		return ""
	}
	parts := make([]string, 0, len(o.Keys))
	for _, k := range o.Keys {
		parts = append(parts, k+" = "+jsString(o.M[k]))
	}
	return strings.Join(parts, "\n")
}

// The window's script sends what its boxes hold; these read a value as JavaScript would, so that the program stores
// what the window meant.

// jsNumber is Number(v).
func jsNumber(v any) float64 {
	switch x := v.(type) {
	case nil:
		return 0
	case bool:
		if x {
			return 1
		}
		return 0
	case float64:
		return x
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0
		}
		low := strings.ToLower(s)
		switch {
		case strings.HasPrefix(low, "0x"), strings.HasPrefix(low, "0b"), strings.HasPrefix(low, "0o"):
			n, err := strconv.ParseInt(low, 0, 64)
			if err != nil {
				return math.NaN()
			}
			return float64(n)
		case s == "Infinity" || s == "+Infinity":
			return math.Inf(1)
		case s == "-Infinity":
			return math.Inf(-1)
		}
		// Go's ParseFloat takes forms Number refuses (hexadecimal floats, digit separators, Inf, NaN)
		if strings.ContainsAny(low, "nxp_") || strings.HasPrefix(low, "inf") || strings.HasPrefix(low, "+inf") || strings.HasPrefix(low, "-inf") {
			return math.NaN()
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return math.NaN()
		}
		return f
	}
	return math.NaN()
}

// jsRound is Math.round: halves round up, towards +Infinity.
func jsRound(x float64) float64 {
	const half = 0.5
	return math.Floor(x + half)
}

// jsString is String(v).
func jsString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case float64:
		return jsonx.NumStr(x)
	}
	return fmt.Sprint(v)
}

// hasControl reports a character below U+0020 or U+007F. Some text settings (the VLC password, the mpv and IINA
// connection names) are written into players' config files, where a line break would add lines of its own.
func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// isBlank is an empty or all-space string, as an emptied number box sends.
func isBlank(v any) bool {
	s, ok := v.(string)
	return ok && core.Trim(s) == ""
}
