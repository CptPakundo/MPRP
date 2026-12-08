package jsre

import (
	"strings"
)

// ---- matching API ---------------------------------------------------------------------------------------

// Match is one successful match. Indexes count runes of the input.
type Match struct {
	In   []rune
	Caps []int // 2 per group (group 0 = whole match); -1 when the group did not take part
}

// Index and End of the whole match.
func (m *Match) Index() int { return m.Caps[0] }
func (m *Match) End() int   { return m.Caps[1] }

// Group returns group n's text ("" and false when it did not take part).
func (m *Match) Group(n int) (string, bool) {
	if n*2+1 >= len(m.Caps) || m.Caps[2*n] < 0 {
		return "", false
	}
	return string(m.In[m.Caps[2*n]:m.Caps[2*n+1]]), true
}

// Str is Group without the flag ("" for an absent group, like String(undefined)-less code that checks truthiness).
func (m *Match) Str(n int) string { s, _ := m.Group(n); return s }

// Has reports whether group n took part in the match.
func (m *Match) Has(n int) bool { _, ok := m.Group(n); return ok }

// NumGroups is the number of capture groups (excluding group 0).
func (re *Regexp) NumGroups() int { return re.ncap }

func (re *Regexp) execAt(in []rune, from int) *Match {
	s := &state{in: in, caps: make([]int, 2*(re.ncap+1))}
	last := len(in)
	if re.sticky {
		last = from
	}
	for st := from; st <= last; st++ {
		s.scan(1)
		for x := range s.caps {
			s.caps[x] = -1
		}
		end := -1
		if re.root(s, st, func(e int) bool { end = e; return true }) {
			s.caps[0], s.caps[1] = st, end
			return &Match{In: in, Caps: s.caps}
		}
	}
	return nil
}

// ExecAt runs the search from a rune index (like setting lastIndex). A pattern that backtracks without bound
// reports no match instead of hanging.
func (re *Regexp) ExecAt(in []rune, from int) (m *Match) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(complexErr); ok {
				m = nil
				return
			}
			panic(r)
		}
	}()
	return re.execAt(in, from)
}

// Exec searches s from the start.
func (re *Regexp) Exec(s string) *Match { return re.ExecAt([]rune(s), 0) }

// Test reports whether s contains a match.
func (re *Regexp) Test(s string) bool { return re.Exec(s) != nil }

// FindAll returns every match for a global pattern, or just the first one otherwise.
func (re *Regexp) FindAll(s string) []*Match {
	in := []rune(s)
	var out []*Match
	pos := 0
	for pos <= len(in) {
		m := re.ExecAt(in, pos)
		if m == nil {
			break
		}
		out = append(out, m)
		if !re.Global {
			break
		}
		if m.End() == m.Index() {
			pos = m.End() + 1
		} else {
			pos = m.End()
		}
	}
	return out
}

// expandTemplate implements the $-patterns of String.prototype.replace.
func expandTemplate(tpl string, m *Match, nGroups int) string {
	if !strings.Contains(tpl, "$") {
		return tpl
	}
	var b strings.Builder
	rs := []rune(tpl)
	for i := 0; i < len(rs); i++ {
		if rs[i] != '$' || i+1 >= len(rs) {
			b.WriteRune(rs[i])
			continue
		}
		c := rs[i+1]
		switch {
		case c == '$':
			b.WriteRune('$')
			i++
		case c == '&':
			b.WriteString(string(m.In[m.Index():m.End()]))
			i++
		case c == '`':
			b.WriteString(string(m.In[:m.Index()]))
			i++
		case c == '\'':
			b.WriteString(string(m.In[m.End():]))
			i++
		case c >= '0' && c <= '9':
			n := int(c - '0')
			consumed := 1
			if i+2 < len(rs) && rs[i+2] >= '0' && rs[i+2] <= '9' {
				if two := n*10 + int(rs[i+2]-'0'); two >= 1 && two <= nGroups {
					n, consumed = two, 2
				}
			}
			if n >= 1 && n <= nGroups {
				b.WriteString(m.Str(n))
				i += consumed
			} else {
				b.WriteRune('$')
			}
		default:
			b.WriteRune('$')
		}
	}
	return b.String()
}

// Replace is s.replace(re, fn): every match for a global pattern, else the first.
func (re *Regexp) Replace(s string, fn func(m *Match) string) string {
	in := []rune(s)
	var b strings.Builder
	pos, last := 0, 0
	for pos <= len(in) {
		m := re.ExecAt(in, pos)
		if m == nil {
			break
		}
		b.WriteString(string(in[last:m.Index()]))
		b.WriteString(fn(m))
		last = m.End()
		if !re.Global {
			break
		}
		if m.End() == m.Index() {
			pos = m.End() + 1
		} else {
			pos = m.End()
		}
	}
	b.WriteString(string(in[last:]))
	return b.String()
}

// ReplaceStr is s.replace(re, "template") with $1, $&, $$ ... expansion.
func (re *Regexp) ReplaceStr(s, tpl string) string {
	return re.Replace(s, func(m *Match) string { return expandTemplate(tpl, m, re.ncap) })
}

// Split is s.split(re) with JavaScript semantics (captured groups are included in the result).
func (re *Regexp) Split(s string) []string {
	in := []rune(s)
	if len(in) == 0 {
		if re.ExecAt(in, 0) != nil {
			return []string{}
		}
		return []string{""}
	}
	sticky := *re
	sticky.sticky = true
	var out []string
	p, q := 0, 0
	for q < len(in) {
		m := sticky.ExecAt(in, q)
		if m == nil || m.End() == p || m.End() > len(in) {
			q++
			continue
		}
		e := m.End()
		out = append(out, string(in[p:q]))
		for g := 1; g <= re.ncap; g++ {
			out = append(out, m.Str(g)) // undefined groups become "" (callers never rely on undefined)
		}
		p = e
		q = p
	}
	out = append(out, string(in[p:]))
	return out
}
