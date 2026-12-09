package core

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/CptPakundo/MPRP/internal/jsre"
)

// NA marks "no value" for the optional numbers (season, episode, year, ...), like null/undefined in JavaScript.
const NA = math.MinInt32

func has(n int) bool { return n != NA }

func re(pattern, flags string) *jsre.Regexp { return jsre.MustCompile(pattern, flags) }

func pad2n(n int) string { return pad2s(strconv.Itoa(n)) }
func pad2s(s string) string {
	if len(s) < 2 {
		return strings.Repeat("0", 2-len(s)) + s
	}
	return s
}

// atoi is +"12" for strings that are all digits (or have leading digits).
func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}

var firstDigits = re(`\d+`, "")

// digitsOf is +t.match(/\d+/)[0].
func digitsOf(t string) int {
	m := firstDigits.Exec(t)
	if m == nil {
		return 0
	}
	return atoi(m.Str(0))
}

// u16len / u16slice give JavaScript's string length and slice (UTF-16 code units).
func u16len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func u16slice(s string, from, to int) string {
	u := utf16.Encode([]rune(s))
	if to > len(u) {
		to = len(u)
	}
	if from >= to {
		return ""
	}
	return string(utf16.Decode(u[from:to]))
}

// Lower / Upper follow JavaScript's toLowerCase / toUpperCase for the cases that differ from Go's simple mapping.
func Lower(s string) string { return jsre.ToLower(s) }

func upperRune(r rune) string {
	if r == 'ß' {
		return "SS"
	}
	return string(unicode.ToUpper(r))
}

func firstRuneUpper(w string) string {
	if w == "" {
		return w
	}
	rs := []rune(w)
	return upperRune(rs[0]) + string(rs[1:])
}

// splitFilter is s.split(sep).filter(Boolean).
func splitFilter(s, sep string) []string {
	var out []string
	for _, p := range strings.Split(s, sep) {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// isJSSpace reports whether r is JavaScript whitespace.
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// fields is s.split(/\s+/).filter(Boolean) using JavaScript's whitespace set.
func fields(s string) []string { return strings.FieldsFunc(s, isJSSpace) }

// trim is String.prototype.trim (JavaScript whitespace).
func trim(s string) string { return strings.TrimFunc(s, isJSSpace) }

var nonAlnum = re(`[^\p{L}\p{N}]+`, "gu")

// normKey is the comparison key used all over: accents stripped, lower-cased, letters and digits only.
func normKey(s string) string { return nonAlnum.ReplaceStr(Lower(jsre.StripAccents(s)), "") }

// normText is the same without accent stripping.
func normText(s string) string { return nonAlnum.ReplaceStr(Lower(s), "") }

func itoa(n int) string { return strconv.Itoa(n) }

// digitsCap is where parseIntJS stops adding digits, so that a long run of digits cannot overflow.
const digitsCap = 1 << 40

// parseIntJS mimics parseInt(s, 10): leading whitespace, optional sign, digits; ok=false when NaN.
func parseIntJS(s string) (int, bool) {
	s = strings.TrimLeft(s, " \t\r\n")
	neg := false
	if s != "" && (s[0] == '-' || s[0] == '+') {
		neg = s[0] == '-'
		s = s[1:]
	}
	n, any := 0, false
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		any = true
		if n < digitsCap {
			n = n*10 + int(c-'0')
		}
	}
	if !any {
		return 0, false
	}
	if neg {
		n = -n
	}
	return n, true
}

// parseFloat mimics parseFloat(s); NaN becomes 0 (callers test > 0).
func parseFloat(s string) float64 {
	s = strings.TrimSpace(s)
	end, i := 0, 0
	seenDot, seenDigit := false, false
loop:
	for ; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			seenDigit = true
			end = i + 1
		case c == '.' && !seenDot:
			seenDot = true
		case (c == '-' || c == '+') && i == 0:
		default:
			break loop
		}
	}
	if !seenDigit {
		return 0
	}
	f, err := strconv.ParseFloat(strings.TrimSuffix(s[:end], "."), 64)
	if err != nil {
		return 0
	}
	return f
}

// Small helpers the lookup packages share (JavaScript string semantics).

func U16Len(s string) int                { return u16len(s) }
func U16Slice(s string, a, b int) string { return u16slice(s, a, b) }
func Trim(s string) string               { return trim(s) }

// ParseIntPrefix is parseInt(s, 10): ok=false for NaN.
func ParseIntPrefix(s string) (int, bool) { return parseIntJS(s) }

// ParseFloatPrefix is parseFloat(s) with NaN as 0.
func ParseFloatPrefix(s string) float64 { return parseFloat(s) }
func NewMedia() *Media                  { return newMedia() }

// ConfigAsMap returns every setting keyed by its config.json name (as JSON values).
func ConfigAsMap(c *Config) map[string]any {
	b, _ := json.Marshal(c)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func CleanTitle(s string) string {
	s = strings.NewReplacer("/", "-", `\`, "-", "\r", " ", "\n", " ").Replace(s)
	return strings.TrimSpace(s)
}

// EpisodeName writes an episode the way a well-named file would be called ("Sample Show - S01E02 - Title"). The show
// and the episode title are already cleaned; the title may be empty, and so may either number.
func EpisodeName(show, title string, season, episode *int) string {
	code := ""
	if season != nil && episode != nil {
		code = fmt.Sprintf("S%02dE%02d", *season, *episode)
	} else if episode != nil {
		code = fmt.Sprintf("E%02d", *episode)
	}
	parts := []string{show}
	for _, p := range []string{code, title} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " - ")
}

// MovieName writes a movie the way a well-named file would be called ("Sample Movie (2020)"): the year is added
// unless the title has it or it is unknown.
func MovieName(title string, year int) string {
	if year > 0 && title != "" && !strings.Contains(title, fmt.Sprintf("(%d)", year)) {
		return fmt.Sprintf("%s (%d)", title, year)
	}
	return title
}
