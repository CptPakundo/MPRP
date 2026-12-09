// Package jsre is a small regular-expression engine with JavaScript semantics.
//
// Go's regexp (RE2) has no lookahead or lookbehind, which 16 of the program's patterns use (the filename parser in
// core, one episode rule in artwork). The other patterns would run on RE2 as they are, but all of them were recorded
// from the JavaScript original along with their results, so they all share this engine, which implements the
// JavaScript flavour they need: backtracking, greedy/lazy and counted quantifiers, lookahead and lookbehind,
// \p{L}-style properties (L, Lu, N, M), flags g i u. Anything else (backreferences, named groups, the m and s flags,
// ...) is rejected by Compile. Text is handled as []rune, so indexes are code points. The package also holds the
// Unicode normalisation tables (norm.go) that the standard library lacks.
//
// Use: the recorded patterns and their callers use this package; new code uses Go's regexp.
package jsre

import (
	"fmt"
)

// ---- compiled form -----------------------------------------------------------------------------------

// Regexp is a compiled JavaScript-style regular expression.
type Regexp struct {
	Source string
	Flags  string
	Global bool
	icase  bool
	sticky bool // set only on the copy Split searches with
	ncap   int
	root   matcher
}

type state struct {
	in    []rune
	caps  []int
	steps int
	scans int // see scanLimit
}

// scan counts n cheap steps of the search (see scanLimit).
func (s *state) scan(n int) {
	if s.scans += n; s.scans > scanLimit {
		panic(errComplex)
	}
}

type matcher func(s *state, i int, k func(int) bool) bool

// stepLimit caps the repetition steps of one search (ExecAt). A pattern that exceeds it stops and reports no match,
// rather than hanging on catastrophic backtracking.
const stepLimit = 5_000_000

// scanLimit caps the cheap steps of one search, which stepLimit does not see: the characters a one-character
// repetition runs over, the start positions tried, and the positions a lookbehind tries. Each costs little, but a
// lazy "anything" that finds no end is run again from every start, which is the square of the input: megabytes of
// that would keep a processor busy for minutes. The limit is several times what a search without a match needs on
// the longest page the program reads (16 MB of text: one step for every start), and about two seconds of work.
// A variable only so that its test need not spend those seconds; nothing else writes it.
var scanLimit = 100_000_000

// depthLimit caps how often one general repetition repeats in a single match. Every repetition nests a few calls
// (the matcher passes its continuation on), so a run of a million would need a stack of a gigabyte, which ends the
// whole program: that cannot be recovered from the way stepLimit's stop can.
const depthLimit = 100_000

// Compile parses a pattern with JavaScript flags ("g", "i", "u") and returns the compiled regexp. Other flags and
// pattern features the package does not implement give an "unsupported" error.
func Compile(pattern, flags string) (*Regexp, error) {
	re := &Regexp{Source: pattern, Flags: flags}
	unic := false
	for _, f := range flags {
		switch f {
		case 'g':
			re.Global = true
		case 'i':
			re.icase = true
		case 'u':
			unic = true
		default:
			return nil, fmt.Errorf("unsupported flag %q", f)
		}
	}
	p := &parser{src: []rune(pattern), unic: unic}
	root, err := p.parseDisjunction()
	if err != nil {
		return nil, fmt.Errorf("invalid regular expression /%s/: %v", pattern, err)
	}
	if p.more() {
		return nil, fmt.Errorf("invalid regular expression /%s/: unmatched )", pattern)
	}
	re.ncap = p.ncap
	re.root = re.compile(root)
	return re, nil
}

// MustCompile is Compile that panics on error (for package-level patterns).
func MustCompile(pattern, flags string) *Regexp {
	re, err := Compile(pattern, flags)
	if err != nil {
		panic(err)
	}
	return re
}

func (re *Regexp) compile(n *node) matcher {
	if pred := re.single(n); pred != nil && n.kind != nNonCap {
		return func(s *state, i int, k func(int) bool) bool {
			if i < len(s.in) && pred(s.in[i]) {
				return k(i + 1)
			}
			return false
		}
	}
	switch n.kind {
	case nEmpty:
		return func(s *state, i int, k func(int) bool) bool { return k(i) }
	case nStart:
		return func(s *state, i int, k func(int) bool) bool {
			if i == 0 {
				return k(i)
			}
			return false
		}
	case nEnd:
		return func(s *state, i int, k func(int) bool) bool {
			if i == len(s.in) {
				return k(i)
			}
			return false
		}
	case nWordB, nNotWordB:
		want := n.kind == nWordB
		return func(s *state, i int, k func(int) bool) bool {
			a := i > 0 && isWord(s.in[i-1])
			b := i < len(s.in) && isWord(s.in[i])
			if (a != b) == want {
				return k(i)
			}
			return false
		}
	case nNonCap:
		return re.compile(n.subs[0])
	case nGroup:
		inner := re.compile(n.subs[0])
		idx := n.idx
		return func(s *state, i int, k func(int) bool) bool {
			o0, o1 := s.caps[2*idx], s.caps[2*idx+1]
			ok := inner(s, i, func(j int) bool {
				p0, p1 := s.caps[2*idx], s.caps[2*idx+1]
				s.caps[2*idx], s.caps[2*idx+1] = i, j
				if k(j) {
					return true
				}
				s.caps[2*idx], s.caps[2*idx+1] = p0, p1
				return false
			})
			if !ok {
				s.caps[2*idx], s.caps[2*idx+1] = o0, o1
			}
			return ok
		}
	case nSeq:
		ms := make([]matcher, len(n.subs))
		for i, sub := range n.subs {
			ms[i] = re.compile(sub)
		}
		var build func(idx int) matcher
		build = func(idx int) matcher {
			if idx == len(ms) {
				return func(s *state, i int, k func(int) bool) bool { return k(i) }
			}
			head := ms[idx]
			rest := build(idx + 1)
			return func(s *state, i int, k func(int) bool) bool {
				return head(s, i, func(j int) bool { return rest(s, j, k) })
			}
		}
		return build(0)
	case nAlt:
		ms := make([]matcher, len(n.subs))
		for i, sub := range n.subs {
			ms[i] = re.compile(sub)
		}
		return func(s *state, i int, k func(int) bool) bool {
			for _, m := range ms {
				if m(s, i, k) {
					return true
				}
			}
			return false
		}
	case nLook:
		inner := re.compile(n.subs[0])
		neg, behind := n.neg, n.behind
		return func(s *state, i int, k func(int) bool) bool {
			saved := append([]int(nil), s.caps...)
			matched := false
			if !behind {
				matched = inner(s, i, func(int) bool { return true })
			} else {
				for j := i; j >= 0 && !matched; j-- {
					s.scan(1)
					matched = inner(s, j, func(e int) bool { return e == i })
				}
			}
			if neg {
				copy(s.caps, saved)
				if matched {
					return false
				}
				return k(i)
			}
			if !matched {
				copy(s.caps, saved)
				return false
			}
			if k(i) {
				return true
			}
			copy(s.caps, saved)
			return false
		}
	case nQuant:
		return re.compileQuant(n)
	}
	panic("jsre: unknown node")
}

func (re *Regexp) compileQuant(n *node) matcher {
	min, max, greedy := n.min, n.max, n.greedy
	sub := n.subs[0]
	if pred := re.single(sub); pred != nil {
		return quantOneRune(pred, min, max, greedy)
	}
	return re.quantGeneral(n)
}

// quantGeneral matches a repeated sub-pattern of any shape, by recursion, one iteration at a time.
func (re *Regexp) quantGeneral(n *node) matcher {
	min, max, greedy := n.min, n.max, n.greedy
	sub := n.subs[0]
	inner := re.compile(sub)
	capLo, capHi := n.capLo, n.capHi
	var rep func(s *state, i int, k func(int) bool, count int) bool
	rep = func(s *state, i int, k func(int) bool, count int) bool {
		s.steps++
		if s.steps > stepLimit || count > depthLimit {
			panic(errComplex)
		}
		tryMore := func() bool {
			if max >= 0 && count >= max {
				return false
			}
			var saved []int
			if capHi > capLo {
				saved = append(saved, s.caps[2*capLo:2*capHi]...)
				for x := 2 * capLo; x < 2*capHi; x++ {
					s.caps[x] = -1
				}
			}
			if inner(s, i, func(j int) bool {
				if j == i && count >= min {
					return false
				}
				return rep(s, j, k, count+1)
			}) {
				return true
			}
			if capHi > capLo {
				copy(s.caps[2*capLo:2*capHi], saved)
			}
			return false
		}
		if greedy {
			if tryMore() {
				return true
			}
			return count >= min && k(i)
		}
		if count >= min && k(i) {
			return true
		}
		return tryMore()
	}
	return func(s *state, i int, k func(int) bool) bool { return rep(s, i, k, 0) }
}

// quantOneRune matches a repeat of a one-rune pattern (pred) without recursion.
func quantOneRune(pred func(rune) bool, min, max int, greedy bool) matcher {
	// fast path: one rune per iteration
	return func(s *state, i int, k func(int) bool) bool {
		limit := len(s.in) - i
		if max >= 0 && max < limit {
			limit = max
		}
		if greedy {
			c := 0
			for c < limit && pred(s.in[i+c]) {
				c++
			}
			s.scan(c)
			for ; c >= min; c-- {
				if k(i + c) {
					return true
				}
			}
			return false
		}
		c := 0
		for ; c < min; c++ {
			if c >= limit || !pred(s.in[i+c]) {
				return false
			}
		}
		for {
			if k(i + c) {
				return true
			}
			if c >= limit || !pred(s.in[i+c]) {
				return false
			}
			c++
			s.scan(1)
		}
	}
}

type complexErr struct{}

var errComplex = complexErr{}
