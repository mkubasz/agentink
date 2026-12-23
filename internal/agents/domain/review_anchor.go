package domain

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// PlaceReviewComment says where a comment stands in content, whose hash is
// sha256: on its own lines while the file is the one it was written on, on the
// only lines that read like its quote after a change, or else where it was,
// outdated.
func PlaceReviewComment(c api.ReviewComment, sha256, content string) api.ReviewCommentPlace {
	if c.SHA256 == sha256 {
		return api.ReviewCommentPlace{StartLine: c.StartLine, EndLine: c.EndLine}
	}

	lines := reviewLines(content)
	more := c.EndLine - c.StartLine

	if at, once := findQuote(lines, c.Quote); once {
		return api.ReviewCommentPlace{StartLine: at, EndLine: min(at+more, len(lines))}
	}

	start := max(1, min(c.StartLine, len(lines)))

	return api.ReviewCommentPlace{StartLine: start, EndLine: max(start, min(c.EndLine, len(lines))), Outdated: true}
}

// reviewLines are the lines of a file, or of a quote, without their ends.
func reviewLines(content string) []string {
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(content, "\r\n", "\n"), "\n"), "\n")
}

// findQuote is the first line of the only place that reads like the quote. One
// without a letter in it says nothing about where it was.
func findQuote(lines []string, quote string) (at int, once bool) {
	if strings.TrimSpace(quote) == "" {
		return 0, false
	}

	want := reviewLines(quote)
	last := len(want) - 1
	cut := utf8.RuneCountInString(quote) >= MaxReviewQuoteChars // its last line may go on

	for i := range len(lines) - last {
		if !slices.Equal(lines[i:i+last], want[:last]) {
			continue
		}

		if got := lines[i+last]; got != want[last] && (!cut || !strings.HasPrefix(got, want[last])) {
			continue
		}

		if once {
			return 0, false
		}

		at, once = i+1, true
	}

	return at, once
}
