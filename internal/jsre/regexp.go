// Package jsre holds the program's regular-expression helper and its Unicode normalisation (norm.go).
//
// Patterns run on Go's regexp. Compile only turns a pattern written in the usual JavaScript way into Go's syntax:
//   - flags: g (every match, not just the first), i (ignore case), u (accepted, no effect);
//   - \s and \S mean what they mean in JavaScript (they include the no-break space and the other Unicode spaces,
//     which Go's \s does not), "." leaves out \r and the two Unicode line separators as well as \n, and \uXXXX is a code
//     point;
//   - [\s\S] is any character, including a line break.
//
// Everything else is Go's: group numbers, the templates of ReplaceStr ($1, and ${1} when a letter or digit follows),
// and the way a search goes on after an empty match.
//
// Go's regexp has no lookahead or lookbehind, so Compile supports the two shapes the program needs:
//   - A lookbehind at the very start, (?<!X) or (?<=X), where X is one character (a class such as \d or \p{L}).
//     It holds for the whole pattern: a match counts only if the character before it is (or is not) one of X;
//     otherwise the search goes on one character later.
//   - A lookahead (?=X) at the end of the pattern or of one of its alternatives. It is matched as an ordinary group,
//     but it is not part of the match: Str(0) stops where it starts, and the next search begins there.
//     Write a negative lookahead as the positive one: (?!\d) is (?=\D|$).
//
// A lookahead takes a group number like any other group. Compile refuses one anywhere else, in a numbered group too.
package jsre

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Regexp is a compiled pattern.
type Regexp struct {
	re     *regexp.Regexp
	global bool
	behind *regexp.Regexp // the lookbehind's character class, or nil
	notBe  bool           // the lookbehind is (?<!X)
	tails  []int          // the groups that are lookaheads
}

// Match is one match.
type Match struct {
	s   string
	loc []int // byte offsets, two per group; -1 for a group that did not take part
}

// jsSpace is what JavaScript's \s covers (inside a class).
const jsSpace = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

// openGroup is a group of a pattern whose end translate has not seen yet.
type openGroup struct {
	numbered bool
	look     bool // it is a lookahead, or ends with one
}

// translate turns a JavaScript pattern into Go syntax and lists the groups that are lookaheads.
func translate(p string) (out string, tails []int, err error) {
	var b strings.Builder
	inClass := false
	groups := 0
	var open []openGroup
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch {
		case c == '\\' && i+1 < len(p):
			i++
			switch d := p[i]; {
			case d == 's' && inClass:
				b.WriteString(jsSpace)
			case d == 's':
				b.WriteString("[" + jsSpace + "]")
			case d == 'S' && !inClass:
				b.WriteString("[^" + jsSpace + "]")
			case d == 'S':
				return "", nil, fmt.Errorf(`\S inside a class is not supported`)
			case d == 'u' && i+4 < len(p):
				b.WriteString(`\x{` + p[i+1:i+5] + `}`)
				i += 4
			default:
				b.WriteByte('\\')
				b.WriteByte(d)
			}
		case inClass:
			inClass = c != ']'
			b.WriteByte(c)
		case strings.HasPrefix(p[i:], `[\s\S]`):
			b.WriteString(`(?s:.)`)
			i += 5
		case c == '[':
			inClass = true
			b.WriteByte(c)
		case c == '.':
			b.WriteString(`[^\n\r\x{2028}\x{2029}]`)
		case c == '(':
			look := strings.HasPrefix(p[i:], "(?=")
			numbered := !strings.HasPrefix(p[i:], "(?")
			if !look && !numbered && !strings.HasPrefix(p[i:], "(?:") {
				return "", nil, fmt.Errorf("a group of this kind is not supported: %s", p[i:])
			}
			open = append(open, openGroup{numbered, look})
			if look || numbered {
				groups++
			}
			if look {
				tails = append(tails, groups)
				i += 2
			}
			b.WriteByte('(')
		case c == ')' && len(open) > 0:
			g := open[len(open)-1]
			open = open[:len(open)-1]
			b.WriteByte(c)
			if g.look {
				if g.numbered || i+1 < len(p) && p[i+1] != '|' && p[i+1] != ')' {
					return "", nil, errors.New("a lookahead must end the pattern or one of its alternatives, outside numbered groups")
				}
				if len(open) > 0 {
					open[len(open)-1].look = true
				}
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), tails, nil
}

// Compile compiles a pattern with JavaScript flags ("g", "i", "u").
func Compile(pattern, flags string) (*Regexp, error) {
	r := &Regexp{}
	prefix := ""
	for _, f := range flags {
		switch f {
		case 'g':
			r.global = true
		case 'i':
			prefix = "(?i)"
		case 'u':
		default:
			return nil, fmt.Errorf("unsupported flag %q", f)
		}
	}
	if strings.HasPrefix(pattern, "(?<!") || strings.HasPrefix(pattern, "(?<=") {
		end := strings.IndexByte(pattern, ')')
		class, _, err := translate(pattern[4:end])
		if err != nil {
			return nil, err
		}
		if r.behind, err = regexp.Compile(prefix + "^(?:" + class + ")$"); err != nil {
			return nil, err
		}
		r.notBe = pattern[3] == '!'
		pattern = pattern[end+1:]
	}
	goPattern, tails, err := translate(pattern)
	if err != nil {
		return nil, err
	}
	r.tails = tails
	// find cuts off the text it has searched, and after a cut ^ and \b would match where they must not
	if cuts := r.behind != nil || r.global && len(tails) > 0; cuts && (strings.HasPrefix(pattern, "^") || strings.Contains(pattern, `\b`)) {
		return nil, errors.New(`^ and \b do not work with a lookbehind, or with a lookahead and the flag g`)
	}
	r.re, err = regexp.Compile(prefix + goPattern)
	return r, err
}

// MustCompile is Compile that panics on error (for package-level patterns).
func MustCompile(pattern, flags string) *Regexp {
	r, err := Compile(pattern, flags)
	if err != nil {
		panic(err)
	}
	return r
}

// clean makes every invalid byte of s a U+FFFD, as converting to runes does.
func clean(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return string([]rune(s))
}

// next is the position after the character at pos.
func next(s string, pos int) int {
	_, width := utf8.DecodeRuneInString(s[pos:])
	return pos + max(width, 1) // 1 at the end of s, so that find's loop ends
}

// find returns the first match of s, or every match for a global pattern.
func (r *Regexp) find(s string) []*Match {
	s = clean(s)
	if len(r.tails) == 0 && r.behind == nil {
		n := 1
		if r.global {
			n = -1
		}
		var out []*Match
		for _, loc := range r.re.FindAllStringSubmatchIndex(s, n) {
			out = append(out, &Match{s, loc})
		}
		return out
	}
	var out []*Match
	for pos := 0; pos <= len(s); {
		loc := r.re.FindStringSubmatchIndex(s[pos:])
		if loc == nil {
			break
		}
		for i := range loc {
			if loc[i] >= 0 {
				loc[i] += pos
			}
		}
		if r.behind != nil && !r.behindOK(s[:loc[0]]) { // not allowed to start here: try the next character
			pos = next(s, loc[0])
			continue
		}
		for _, g := range r.tails {
			if loc[2*g] >= 0 {
				loc[1] = loc[2*g]
				break
			}
		}
		out = append(out, &Match{s, loc})
		if !r.global {
			break
		}
		pos = loc[1]
		if loc[1] == loc[0] {
			pos = next(s, pos)
		}
	}
	return out
}

// behindOK applies the lookbehind to the text before a match.
func (r *Regexp) behindOK(before string) bool {
	if before == "" {
		return r.notBe
	}
	prev, _ := utf8.DecodeLastRuneInString(before)
	return r.behind.MatchString(string(prev)) != r.notBe
}

// Index is where the match starts: a byte offset, for slicing the text (valid UTF-8, as text from JSON is).
func (m *Match) Index() int { return m.loc[0] }

// Has reports whether group n took part in the match.
func (m *Match) Has(n int) bool { return m.loc[2*n] >= 0 }

// Str is group n's text ("" when it did not take part).
func (m *Match) Str(n int) string {
	if !m.Has(n) {
		return ""
	}
	return m.s[m.loc[2*n]:m.loc[2*n+1]]
}

// Exec returns the first match in s, or nil.
func (r *Regexp) Exec(s string) *Match {
	if all := r.find(s); len(all) > 0 {
		return all[0]
	}
	return nil
}

// Test reports whether s contains a match.
func (r *Regexp) Test(s string) bool { return r.Exec(s) != nil }

// FindAll returns every match for a global pattern, or just the first one otherwise.
func (r *Regexp) FindAll(s string) []*Match { return r.find(s) }

// Replace replaces every match for a global pattern, otherwise the first, by what fn returns.
func (r *Regexp) Replace(s string, fn func(m *Match) string) string {
	s = clean(s)
	var b strings.Builder
	last := 0
	for _, m := range r.find(s) {
		b.WriteString(s[last:m.loc[0]])
		b.WriteString(fn(m))
		last = m.loc[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// ReplaceStr is Replace with a template: $1 is group 1 (see regexp.Regexp.Expand).
func (r *Regexp) ReplaceStr(s, tpl string) string {
	return r.Replace(s, func(m *Match) string { return string(r.re.ExpandString(nil, tpl, m.s, m.loc)) })
}

// Split cuts s at every match. A pattern with a lookahead or lookbehind cannot be used to split.
func (r *Regexp) Split(s string) []string {
	if r.behind != nil || len(r.tails) > 0 {
		panic("jsre: Split on a pattern with a lookahead or lookbehind")
	}
	return r.re.Split(clean(s), -1)
}
