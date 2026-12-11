package quickadd

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
)

const (
	coresPrefix  = "cores:"
	memoryPrefix = "mem:"
)

var resourcePrefixes = []struct {
	prefix string
	kind   Kind
}{{coresPrefix, KindCores}, {memoryPrefix, KindMemory}}

// token is a token of the line as scanned: its sigil, the value after it
// and where it sits.
type token struct {
	sigil      rune
	kind       Kind
	prefix     string
	value      string
	start, end int
}

func (t token) text() string {
	if t.prefix != "" {
		return t.prefix + t.value
	}
	return string(t.sigil) + t.value
}

// scanned is a line split into its title words and its tokens.
type scanned struct {
	words  []string
	tokens []token
}

// scanner walks a line's runes, counting UTF-16 units.
type scanner struct {
	runes []rune
	i     int
	// unit is the UTF-16 offset of runes[i].
	unit int
	out  scanned
	// word is the title word being read.
	word strings.Builder
}

func scan(line string) scanned {
	s := &scanner{runes: []rune(line)}
	for s.i < len(s.runes) {
		switch r := s.runes[s.i]; {
		case unicode.IsSpace(r):
			s.endWord()
			s.next()
		case s.word.Len() == 0 && s.atWordStart():
			s.wordStart()
		default:
			s.word.WriteRune(r)
			s.next()
		}
	}
	s.endWord()
	return s.out
}

// next steps over the current rune.
func (s *scanner) next() {
	s.unit += utf16.RuneLen(s.runes[s.i])
	s.i++
}

// atWordStart reports the current rune first in the line or after a blank.
func (s *scanner) atWordStart() bool {
	return s.i == 0 || unicode.IsSpace(s.runes[s.i-1])
}

func (s *scanner) endWord() {
	if s.word.Len() > 0 {
		s.out.words = append(s.out.words, s.word.String())
		s.word.Reset()
	}
}

// peek is the rune n after the current one, 0 past the end.
func (s *scanner) peek(n int) rune {
	if s.i+n < len(s.runes) {
		return s.runes[s.i+n]
	}
	return 0
}

func isSigil(r rune) bool {
	_, ok := kinds[r]
	return ok
}

// wordStart reads what a word may start with: an escaped sigil, a quoted
// span, a token, or plain text.
func (s *scanner) wordStart() {
	r := s.runes[s.i]
	switch {
	case r == escape && (isSigil(s.peek(1)) || s.resourcePrefixAt(s.i+1)):
		s.next() // the backslash goes, the word stays text
		s.word.WriteRune(s.runes[s.i])
		s.next()
	case s.resourceToken():
	case r == quote && s.quoted():
	case isSigil(r) && startsValue(s.peek(1)):
		s.token()
	default:
		s.word.WriteRune(r)
		s.next()
	}
}

// resourcePrefixAt reports whether runes[i:] starts a resource token prefix.
func (s *scanner) resourcePrefixAt(i int) bool {
	for _, candidate := range resourcePrefixes {
		pr := []rune(candidate.prefix)
		if i+len(pr) <= len(s.runes) && string(s.runes[i:i+len(pr)]) == candidate.prefix {
			return true
		}
	}
	return false
}

// resourceToken reads a cores:<choice> or mem:<choice> token. It reports
// false for an ordinary word or an empty/non-word choice.
func (s *scanner) resourceToken() bool {
	for _, candidate := range resourcePrefixes {
		pr := []rune(candidate.prefix)
		if s.i+len(pr) >= len(s.runes) || string(s.runes[s.i:s.i+len(pr)]) != candidate.prefix ||
			!startsValue(s.runes[s.i+len(pr)]) {
			continue
		}
		t := token{kind: candidate.kind, prefix: candidate.prefix, start: s.unit}
		for range pr {
			s.next()
		}
		from := s.i
		for s.i < len(s.runes) && !unicode.IsSpace(s.runes[s.i]) {
			s.next()
		}
		t.value, t.end = string(s.runes[from:s.i]), s.unit
		s.out.tokens = append(s.out.tokens, t)
		return true
	}
	return false
}

// startsValue reports a rune a token's value may start with.
func startsValue(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// quoted reads a double-quoted span as text, false when the quote never
// closes. The quotes are dropped when the span opens on a sigil: they
// were only there to keep it out of the tokens.
func (s *scanner) quoted() bool {
	end := slices.Index(s.runes[s.i+1:], quote)
	if end < 0 {
		return false
	}
	inner := s.runes[s.i+1 : s.i+1+end]
	keep := len(inner) == 0 || !isSigil(inner[0])
	if keep {
		s.word.WriteRune(quote)
	}
	s.next()
	blank := false
	for range inner {
		r := s.runes[s.i]
		if unicode.IsSpace(r) {
			if !blank {
				s.word.WriteRune(' ')
			}
		} else {
			s.word.WriteRune(r)
		}
		blank = unicode.IsSpace(r)
		s.next()
	}
	if keep {
		s.word.WriteRune(quote)
	}
	s.next()
	return true
}

// token reads a token: its sigil and every rune up to the next blank.
func (s *scanner) token() {
	t := token{sigil: s.runes[s.i], start: s.unit}
	s.next()
	from := s.i
	for s.i < len(s.runes) && !unicode.IsSpace(s.runes[s.i]) {
		s.next()
	}
	t.value, t.end = string(s.runes[from:s.i]), s.unit
	s.out.tokens = append(s.out.tokens, t)
}
