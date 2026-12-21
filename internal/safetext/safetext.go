// Package safetext neutralises text written by others before it reaches a
// terminal: forum members choose titles, names, messages and file names, and
// those must not be able to move the cursor, change colors or disguise text.
package safetext

import (
	"strings"
	"unicode"
)

const (
	esc = 0x1b
	bel = 0x07
	st  = 0x9c // string terminator, the 8-bit form of ESC \
)

// Line removes escape sequences, control characters and the characters that
// reorder text, and turns line breaks and tabs into spaces.
func Line(s string) string { return clean(s, false) }

// Block is like Line but keeps line breaks, for messages of several lines.
func Block(s string) string { return clean(s, true) }

func clean(s string, keepBreaks bool) string {
	runes := []rune(s) // invalid bytes become U+FFFD
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '\n' && keepBreaks:
			b.WriteRune(r)
		case r == '\n' || r == '\t' || r == 0x2028 || r == 0x2029:
			b.WriteRune(' ')
		case r == esc || r >= 0x80 && r <= 0x9f:
			i = sequenceEnd(runes, i) - 1
		case unicode.IsControl(r) || Reorders(r):
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Reorders reports whether r overrides the direction of the text around it,
// which can make a file name or a link read as something else.
func Reorders(r rune) bool {
	return r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
}

// sequenceEnd returns the index after the escape sequence starting at i, which
// holds ESC or a C1 control. An unfinished sequence loses only its
// introducer, so that nothing can hide the rest of a text.
func sequenceEnd(r []rune, i int) int {
	kind, next := r[i]-0x40, i+1 // a C1 control is ESC plus this character
	if r[i] == esc {
		if next == len(r) {
			return next
		}
		kind, next = r[next], next+1
	}
	switch kind {
	case '[': // control sequence: parameters, intermediates, one final character
		j := skip(r, next, 0x30, 0x3f)
		j = skip(r, j, 0x20, 0x2f)
		if j < len(r) && r[j] >= 0x40 && r[j] <= 0x7e {
			return j + 1
		}
		return next
	case ']', 'P', 'X', '^', '_': // strings, ended by BEL or a terminator
		for j := next; j < len(r); j++ {
			switch {
			case r[j] == bel || r[j] == st:
				return j + 1
			case r[j] == esc && j+1 < len(r) && r[j+1] == '\\':
				return j + 2
			case r[j] == esc || r[j] == '\n':
				return next
			}
		}
		return next
	}
	if r[i] != esc {
		return i + 1
	}
	// ESC, intermediates, final character.
	j := skip(r, i+1, 0x20, 0x2f)
	if j < len(r) && r[j] >= 0x30 && r[j] <= 0x7e {
		return j + 1
	}
	return i + 1
}

func skip(r []rune, i int, from, to rune) int {
	for i < len(r) && r[i] >= from && r[i] <= to {
		i++
	}
	return i
}
