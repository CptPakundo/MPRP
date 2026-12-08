package jsre

import (
	"fmt"
	"unicode"
)

func isSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}
func isDigit(r rune) bool { return r >= '0' && r <= '9' }
func isWord(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_'
}
func isLineTerm(r rune) bool { return r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029 }

func propPred(name string) (func(rune) bool, error) {
	var tab *unicode.RangeTable
	switch name {
	case "L":
		tab = unicode.L
	case "Lu":
		tab = unicode.Lu
	case "N":
		tab = unicode.N
	case "M":
		tab = unicode.M
	default:
		return nil, fmt.Errorf("unsupported property \\p{%s}", name)
	}
	return func(r rune) bool { return unicode.Is(tab, r) }, nil
}

func (p *parser) classEscapeItem() (classItem, error) {
	c := p.src[p.pos]
	p.pos++
	switch c {
	case 'd':
		return classItem{pred: isDigit}, nil
	case 'D':
		return classItem{pred: func(r rune) bool { return !isDigit(r) }}, nil
	case 'w':
		return classItem{pred: isWord}, nil
	case 'W':
		return classItem{pred: func(r rune) bool { return !isWord(r) }}, nil
	case 's':
		return classItem{pred: isSpace}, nil
	case 'S':
		return classItem{pred: func(r rune) bool { return !isSpace(r) }}, nil
	case 'p', 'P':
		if !p.unic || !p.eat('{') {
			// without the u flag, \p is just "p"
			return classItem{lo: c, hi: c}, nil
		}
		start := p.pos
		for p.more() && p.peek() != '}' {
			p.pos++
		}
		name := string(p.src[start:p.pos])
		p.pos++
		pred, err := propPred(name)
		if err != nil {
			return classItem{}, err
		}
		if c == 'P' {
			inner := pred
			pred = func(r rune) bool { return !inner(r) }
		}
		return classItem{pred: pred}, nil
	}
	return classItem{}, fmt.Errorf("bad class escape")
}

func (p *parser) parseAtomEscape() (*node, error) {
	// at the backslash
	p.pos++
	if !p.more() {
		return nil, fmt.Errorf("\\ at end of pattern")
	}
	c := p.peek()
	if c >= '1' && c <= '9' {
		return nil, fmt.Errorf("unsupported backreference")
	}
	if c == 'k' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '<' {
		return nil, fmt.Errorf("unsupported named reference")
	}
	r, isChar, err := p.parseCharEscape(false)
	if err != nil {
		return nil, err
	}
	if isChar {
		return &node{kind: nChar, ch: r}, nil
	}
	it, err := p.classEscapeItem()
	if err != nil {
		return nil, err
	}
	return &node{kind: nClass, items: []classItem{it}}, nil
}

func (p *parser) parseClass() (*node, error) {
	p.pos++ // [
	n := &node{kind: nClass}
	if p.eat('^') {
		n.neg = true
	}
	for {
		if !p.more() {
			return nil, fmt.Errorf("unterminated character class")
		}
		if p.peek() == ']' {
			p.pos++
			break
		}
		lo, loItem, err := p.classAtom()
		if err != nil {
			return nil, err
		}
		if loItem != nil {
			n.items = append(n.items, *loItem)
			continue
		}
		// range?
		if p.pos+1 < len(p.src) && p.peek() == '-' && p.src[p.pos+1] != ']' {
			save := p.pos
			p.pos++
			hi, hiItem, err := p.classAtom()
			if err != nil {
				return nil, err
			}
			if hiItem != nil { // "a-\d": the dash is literal
				n.items = append(n.items, classItem{lo: lo, hi: lo}, classItem{lo: '-', hi: '-'}, *hiItem)
				continue
			}
			if hi < lo {
				p.pos = save
				return nil, fmt.Errorf("range out of order in character class")
			}
			n.items = append(n.items, classItem{lo: lo, hi: hi})
			continue
		}
		n.items = append(n.items, classItem{lo: lo, hi: lo})
	}
	return n, nil
}

func (p *parser) classAtom() (rune, *classItem, error) {
	c := p.src[p.pos]
	if c != '\\' {
		p.pos++
		return c, nil, nil
	}
	p.pos++
	if !p.more() {
		return 0, nil, fmt.Errorf("\\ at end of pattern")
	}
	r, isChar, err := p.parseCharEscape(true)
	if err != nil {
		return 0, nil, err
	}
	if isChar {
		return r, nil, nil
	}
	it, err := p.classEscapeItem()
	if err != nil {
		return 0, nil, err
	}
	return 0, &it, nil
}

func canon(r rune) rune {
	m := r
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		if f < m {
			m = f
		}
	}
	return m
}

func (re *Regexp) classMatch(n *node, r rune) bool {
	hit := false
	for _, it := range n.items {
		if it.pred != nil {
			if it.pred(r) {
				hit = true
				break
			}
		} else if r >= it.lo && r <= it.hi {
			hit = true
			break
		}
	}
	if !hit && re.icase {
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			for _, it := range n.items {
				if it.pred != nil {
					if it.pred(f) {
						hit = true
					}
				} else if f >= it.lo && f <= it.hi {
					hit = true
				}
				if hit {
					break
				}
			}
			if hit {
				break
			}
		}
	}
	return hit != n.neg
}

// single returns a one-rune predicate when the node matches exactly one rune.
func (re *Regexp) single(n *node) func(rune) bool {
	switch n.kind {
	case nChar:
		c := n.ch
		if re.icase {
			cc := canon(c)
			return func(r rune) bool { return r == c || canon(r) == cc }
		}
		return func(r rune) bool { return r == c }
	case nAny:
		return func(r rune) bool { return !isLineTerm(r) }
	case nClass:
		return func(r rune) bool { return re.classMatch(n, r) }
	case nNonCap:
		return re.single(n.subs[0])
	}
	return nil
}
