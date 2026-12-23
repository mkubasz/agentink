// Package plaintext makes text that an agent, a repository or a machine wrote fit
// to be shown: a terminal obeys nothing in it, and what the eye would miss is
// written out. Files and logs keep the bytes they had.
package plaintext

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	esc    = '\x1b'
	bel    = '\a'
	joiner = '\u200d'
	// The two styles that a symbol can have: of text and of an emoji.
	styleText  = '\ufe0e'
	styleEmoji = '\ufe0f'
)

// The controls of eight bits that begin a sequence, and the end of a string.
const (
	c1DCS = '\u0090'
	c1SOS = '\u0098'
	c1CSI = '\u009b'
	c1ST  = '\u009c'
	c1OSC = '\u009d'
	c1PM  = '\u009e'
	c1APC = '\u009f'
)

// Clean is s without terminal sequences and control characters, a newline and a
// tab excepted. A character that has no shape of its own, or that turns the text
// around, is written as ‹U+202E›; the joiner and the style inside an emoji stay.
func Clean(s string) string {
	if !strings.ContainsFunc(s, special) {
		return s
	}

	return mark(strip(s))
}

// Line is Clean on one line: white space that holds a newline or a tab is a space.
func Line(s string) string {
	s = Clean(s)
	if !strings.ContainsAny(s, "\n\t") {
		return s
	}

	var b strings.Builder

	for s != "" {
		end := strings.IndexAny(s, "\n\t")
		if end < 0 {
			b.WriteString(s)

			break
		}

		b.WriteString(strings.TrimRight(s[:end], " "))

		s = strings.TrimLeft(s[end:], " \n\t")
		if b.Len() > 0 && s != "" {
			b.WriteByte(' ')
		}
	}

	return b.String()
}

func special(r rune) bool {
	return r == utf8.RuneError || control(r) || invisible(r)
}

func control(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }

// invisible has no shape of its own. The panel's rule is the same:
// internal/web/assets/core/plain-text.js.
func invisible(r rune) bool {
	return r > unicode.MaxASCII &&
		unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// strip drops sequences and controls. It is one pass: every ESC goes, so what is
// left cannot form a new sequence.
func strip(s string) string {
	var b strings.Builder

	b.Grow(len(s))

	for s != "" {
		r, size := utf8.DecodeRuneInString(s)

		switch {
		case r == esc:
			size += escape(s[size:])
		case r == c1CSI:
			size += csi(s[size:])
		case startsString(r):
			size += stringBody(s[size:])
		case !control(r):
			b.WriteRune(r) // a byte that is no character is U+FFFD
		}

		s = s[size:]
	}

	return b.String()
}

func startsString(r rune) bool {
	return r == c1DCS || r == c1SOS || r == c1OSC || r == c1PM || r == c1APC
}

// escape is how many bytes after an ESC belong to its sequence.
func escape(s string) int {
	if s == "" {
		return 0
	}

	switch s[0] {
	case '[':
		return 1 + csi(s[1:])
	case ']', 'P', 'X', '^', '_':
		return 1 + stringBody(s[1:])
	}

	n := span(s, ' ', '/')
	if n < len(s) && s[n] >= '0' && s[n] <= '~' {
		return n + 1
	}

	return 0
}

// csi is the length of a control sequence after its introducer. One that breaks
// off gives up its parameters only.
func csi(s string) int {
	n := span(s, '0', '?')
	n += span(s[n:], ' ', '/')

	if n < len(s) && s[n] >= '@' && s[n] <= '~' {
		n++
	}

	return n
}

// stringBody is the length of a title, a link or another string for the terminal,
// with its end. One that does not end on its line hides nothing: it stays as text.
func stringBody(s string) int {
	for i, r := range s {
		switch {
		case r == bel || r == c1ST:
			return i + utf8.RuneLen(r)
		case r == esc && strings.HasPrefix(s[i+1:], `\`):
			return i + len("\x1b\\")
		case r == esc || r == '\n' || r == c1CSI || startsString(r):
			return 0 // the next sequence, too: looking past it would take the square of the length
		}
	}

	return 0
}

func span(s string, from, to byte) int {
	n := 0
	for n < len(s) && s[n] >= from && s[n] <= to {
		n++
	}

	return n
}

// mark writes out what the eye would miss in a text without controls.
func mark(s string) string {
	var (
		b      strings.Builder
		before rune // what a joiner or a style belongs to
		styled bool // it has its one style
	)

	b.Grow(len(s))

	for i, r := range s {
		switch {
		case !invisible(r):
			before, styled = r, false
		case (r == styleEmoji || r == styleText) && !styled && takesStyle(before):
			styled = true
		case r == joiner && emoji(before) && emoji(next(s[i+utf8.RuneLen(r):])):
			before = 0
		default:
			before = 0

			fmt.Fprintf(&b, "‹U+%04X›", r)

			continue
		}

		b.WriteRune(r)
	}

	return b.String()
}

// next is the first character of s, 0 when there is none.
func next(s string) rune {
	for _, r := range s {
		return r
	}

	return 0
}

func takesStyle(r rune) bool {
	return emoji(r) || r == '#' || r == '*' || r >= '0' && r <= '9'
}

// emoji is wide on purpose: the tables of this Go may be older than an emoji.
func emoji(r rune) bool {
	switch r {
	case '‼', '⁉', 'ℹ', '↔', '⤴', '⤵', '〰', '〽', '◻', '◼', '◽', '◾':
		return true
	}

	return r >= 0x1F000 && r <= 0x1FAFF || unicode.Is(unicode.So, r)
}
