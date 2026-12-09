package jsre

import (
	"fmt"
	"strconv"
)

// ---- AST -----------------------------------------------------------------------------------------

type nodeKind int

const (
	nChar nodeKind = iota
	nAny
	nClass
	nStart
	nEnd
	nWordB
	nNotWordB
	nGroup  // capturing
	nNonCap // (?:...)
	nSeq
	nAlt
	nLook // lookahead/lookbehind
	nQuant
	nEmpty
)

type classItem struct {
	lo, hi rune
	pred   func(rune) bool // when set, the item is a predicate (\d, \w, \p{L}, negated forms)
}

type node struct {
	kind     nodeKind
	ch       rune
	items    []classItem
	neg      bool // class negation / negative lookaround
	subs     []*node
	idx      int // capture index
	behind   bool
	min, max int // max < 0: unbounded
	greedy   bool
	capLo    int // captures [capLo, capHi) live inside a quantified node (reset per iteration)
	capHi    int
}

// ---- parser --------------------------------------------------------------------------------------

type parser struct {
	src  []rune
	pos  int
	ncap int
	unic bool
}

func (p *parser) more() bool { return p.pos < len(p.src) }
func (p *parser) peek() rune { return p.src[p.pos] }
func (p *parser) eat(r rune) bool {
	if p.more() && p.src[p.pos] == r {
		p.pos++
		return true
	}
	return false
}
func (p *parser) lookingAt(s string) bool {
	rs := []rune(s)
	if p.pos+len(rs) > len(p.src) {
		return false
	}
	for i, r := range rs {
		if p.src[p.pos+i] != r {
			return false
		}
	}
	return true
}

func (p *parser) parseDisjunction() (*node, error) {
	var alts []*node
	for {
		alt, err := p.parseAlternative()
		if err != nil {
			return nil, err
		}
		alts = append(alts, alt)
		if !p.eat('|') {
			break
		}
	}
	if len(alts) == 1 {
		return alts[0], nil
	}
	return &node{kind: nAlt, subs: alts}, nil
}

func (p *parser) parseAlternative() (*node, error) {
	var seq []*node
	for p.more() && p.peek() != '|' && p.peek() != ')' {
		t, err := p.parseTerm()
		if err != nil {
			return nil, err
		}
		seq = append(seq, t)
	}
	if len(seq) == 0 {
		return &node{kind: nEmpty}, nil
	}
	if len(seq) == 1 {
		return seq[0], nil
	}
	return &node{kind: nSeq, subs: seq}, nil
}

func (p *parser) parseTerm() (*node, error) {
	capBefore := p.ncap
	c := p.peek()
	var atom *node
	switch c {
	case '^':
		p.pos++
		return &node{kind: nStart}, nil
	case '$':
		p.pos++
		return &node{kind: nEnd}, nil
	case '\\':
		if p.pos+1 < len(p.src) && (p.src[p.pos+1] == 'b' || p.src[p.pos+1] == 'B') {
			k := nWordB
			if p.src[p.pos+1] == 'B' {
				k = nNotWordB
			}
			p.pos += 2
			return &node{kind: k}, nil
		}
	case '(':
		if p.lookingAt("(?=") || p.lookingAt("(?!") || p.lookingAt("(?<=") || p.lookingAt("(?<!") {
			return p.parseLookaround()
		}
		if p.lookingAt("(?<") {
			return nil, fmt.Errorf("unsupported named group")
		}
		a, err := p.parseGroup()
		if err != nil {
			return nil, err
		}
		atom = a
	case '.':
		p.pos++
		atom = &node{kind: nAny}
	case '[':
		cl, err := p.parseClass()
		if err != nil {
			return nil, err
		}
		atom = cl
	case '*', '+', '?':
		return nil, fmt.Errorf("nothing to repeat")
	}
	if atom == nil {
		if c == '\\' {
			a, err := p.parseAtomEscape()
			if err != nil {
				return nil, err
			}
			atom = a
		} else {
			p.pos++
			atom = &node{kind: nChar, ch: c}
		}
	}
	return p.parseQuantifier(atom, capBefore)
}

// parseLookaround parses a lookahead or lookbehind group, positive or negative; p is at its "(?".
func (p *parser) parseLookaround() (*node, error) {
	behind := p.lookingAt("(?<")
	neg := false
	if behind {
		neg = p.src[p.pos+3] == '!'
		p.pos += 4
	} else {
		neg = p.src[p.pos+2] == '!'
		p.pos += 3
	}
	sub, err := p.parseDisjunction()
	if err != nil {
		return nil, err
	}
	if !p.eat(')') {
		return nil, fmt.Errorf("unterminated group")
	}
	return &node{kind: nLook, subs: []*node{sub}, neg: neg, behind: behind}, nil
}

// parseGroup parses a capturing or "(?:" group; p is at its "(".
func (p *parser) parseGroup() (*node, error) {
	kind, idx := nGroup, 0
	if p.lookingAt("(?:") {
		p.pos += 3
		kind = nNonCap
	} else {
		p.pos++
		p.ncap++
		idx = p.ncap
	}
	sub, err := p.parseDisjunction()
	if err != nil {
		return nil, err
	}
	if !p.eat(')') {
		return nil, fmt.Errorf("unterminated group")
	}
	return &node{kind: kind, idx: idx, subs: []*node{sub}}, nil
}

func (p *parser) parseQuantifier(atom *node, capBefore int) (*node, error) {
	if !p.more() {
		return atom, nil
	}
	min, max := -1, -1
	switch p.peek() {
	case '*':
		p.pos++
		min, max = 0, -1
	case '+':
		p.pos++
		min, max = 1, -1
	case '?':
		p.pos++
		min, max = 0, 1
	case '{':
		save := p.pos
		p.pos++
		a, okA := p.parseInt()
		if !okA {
			p.pos = save
			return atom, nil // literal "{"
		}
		b := a
		if p.eat(',') {
			if v, ok := p.parseInt(); ok {
				b = v
			} else {
				b = -1
			}
		}
		if !p.eat('}') {
			p.pos = save
			return atom, nil
		}
		min, max = a, b
	default:
		return atom, nil
	}
	greedy := true
	if p.eat('?') {
		greedy = false
	}
	return &node{kind: nQuant, subs: []*node{atom}, min: min, max: max, greedy: greedy, capLo: capBefore + 1, capHi: p.ncap + 1}, nil
}

func (p *parser) parseInt() (int, bool) {
	start := p.pos
	for p.more() && p.peek() >= '0' && p.peek() <= '9' {
		p.pos++
	}
	if start == p.pos {
		return 0, false
	}
	v, _ := strconv.Atoi(string(p.src[start:p.pos]))
	return v, true
}

func hexVal(r rune) int {
	switch {
	case r >= '0' && r <= '9':
		return int(r - '0')
	case r >= 'a' && r <= 'f':
		return int(r-'a') + 10
	case r >= 'A' && r <= 'F':
		return int(r-'A') + 10
	}
	return -1
}

func (p *parser) hexDigits(n int) (rune, bool) {
	if p.pos+n > len(p.src) {
		return 0, false
	}
	v := 0
	for i := 0; i < n; i++ {
		h := hexVal(p.src[p.pos+i])
		if h < 0 {
			return 0, false
		}
		v = v*16 + h
	}
	p.pos += n
	return rune(v), true
}

// parseCharEscape handles the escapes that denote a single character; ok=false when it is a class escape.
func (p *parser) parseCharEscape(inClass bool) (rune, bool, error) {
	// p.pos is at the char after the backslash
	if !p.more() {
		return 0, false, fmt.Errorf("\\ at end of pattern")
	}
	c := p.src[p.pos]
	p.pos++
	switch c {
	case 't':
		return '\t', true, nil
	case 'n':
		return '\n', true, nil
	case 'r':
		return '\r', true, nil
	case 'f':
		return '\f', true, nil
	case 'v':
		return '\v', true, nil
	case '0':
		if !p.more() || p.peek() < '0' || p.peek() > '9' {
			return 0, true, nil
		}
		return '0', true, nil
	case 'b':
		if inClass {
			return '\b', true, nil
		}
	case 'c':
		return 0, false, fmt.Errorf("unsupported control escape \\c")
	case 'x':
		if v, ok := p.hexDigits(2); ok {
			return v, true, nil
		}
		return 'x', true, nil
	case 'u':
		if p.unic && p.more() && p.peek() == '{' {
			return 0, false, fmt.Errorf("unsupported escape \\u{...}")
		}
		if v, ok := p.hexDigits(4); ok {
			if v >= 0xD800 && v <= 0xDFFF {
				return 0, false, fmt.Errorf("unsupported surrogate escape")
			}
			return v, true, nil
		}
		return 'u', true, nil
	case 'd', 'D', 'w', 'W', 's', 'S', 'p', 'P':
		p.pos--
		return 0, false, nil
	}
	return c, true, nil
}
