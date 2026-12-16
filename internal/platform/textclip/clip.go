// Package textclip cuts long text to a byte budget, keeping its head and its
// tail on UTF-8 boundaries (ADR 0016: what a tool printed first and last is
// what the owner reads).
package textclip

import "unicode/utf8"

// Marker joins the kept head and tail.
const Marker = "\n…\n"

// Clip returns s when it fits budget bytes; otherwise its head and tail
// joined by Marker, at most budget bytes in all, and clipped is true.
func Clip(s string, budget int) (out string, clipped bool) {
	if len(s) <= budget {
		return s, false
	}

	keep := budget - len(Marker)
	if keep <= 0 {
		return Head(s, budget), true
	}

	head := Head(s, keep-keep/2)

	return head + Marker + Tail(s, keep/2), true
}

// Head returns the longest prefix of s of at most n bytes that ends on a
// rune boundary.
func Head(s string, n int) string {
	if len(s) <= n {
		return s
	}

	if n <= 0 {
		return ""
	}

	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}

	return s[:n]
}

// Tail returns the longest suffix of s of at most n bytes that starts on a
// rune boundary.
func Tail(s string, n int) string {
	if len(s) <= n {
		return s
	}

	if n <= 0 {
		return ""
	}

	at := len(s) - n
	for at < len(s) && !utf8.RuneStart(s[at]) {
		at++
	}

	return s[at:]
}

// ClipWith is Clip for text that f rewrites (masks): f runs on the head and
// the tail, each read margin bytes past the cut, and the margins are dropped
// after f, so f sees whole any span shorter than margin that the cut would
// split, and nothing f left unmatched at a cut survives. Text that fits, or
// is within one margin of fitting, is passed to f whole (and then cut).
func ClipWith(s string, budget, margin int, f func(string) string) (out string, clipped bool) {
	if len(s) <= budget {
		return f(s), false
	}

	// Within one margin of the budget the whole text is masked, then cut:
	// a piece's margin is dropped only from a piece that was cut.
	if len(s) <= budget+margin {
		return Clip(f(s), budget)
	}

	keep := budget - len(Marker)
	if keep <= 0 {
		return Head(f(Head(s, budget+margin)), budget), true
	}

	headN, tailN := keep-keep/2, keep/2

	head := f(Head(s, headN+margin))
	head = Head(Head(head, max(0, len(head)-margin)), headN)

	tail := f(Tail(s, tailN+margin))
	tail = Tail(Tail(tail, max(0, len(tail)-margin)), tailN)

	return head + Marker + tail, true
}
