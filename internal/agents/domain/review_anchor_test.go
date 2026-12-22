package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func hashOf(content string) string {
	sum := sha256.Sum256([]byte(content))

	return hex.EncodeToString(sum[:])
}

const anchorBefore = "package a\n\nfunc one() int {\n\treturn 1\n}\n\nfunc two() int {\n\treturn 2\n}\n"

func TestReviewAnchor_FollowsTheLines(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("ż", MaxReviewQuoteChars-10) + "\nand the rest of the lines"

	tests := map[string]struct {
		written, now string
		start, end   int
		quote        string
		want         api.ReviewCommentPlace
	}{
		"the same content": {
			written: anchorBefore, now: anchorBefore, start: 3, end: 4, quote: "func one() int {\n\treturn 1",
			want: api.ReviewCommentPlace{StartLine: 3, EndLine: 4},
		},
		"the same content, a quote that occurs twice": {
			written: "}\n}\n", now: "}\n}\n", start: 2, end: 2, quote: "}",
			want: api.ReviewCommentPlace{StartLine: 2, EndLine: 2},
		},
		"lines added above": {
			written: anchorBefore, now: "// Package a counts.\n" + anchorBefore, start: 4, end: 4, quote: "\treturn 1",
			want: api.ReviewCommentPlace{StartLine: 5, EndLine: 5},
		},
		"lines removed above": {
			written: anchorBefore, now: "func two() int {\n\treturn 2\n}\n", start: 7, end: 9, quote: "func two() int {\n\treturn 2\n}",
			want: api.ReviewCommentPlace{StartLine: 1, EndLine: 3},
		},
		"the line itself changed": {
			written: anchorBefore, now: strings.Replace(anchorBefore, "return 1", "return 11", 1), start: 4, end: 4, quote: "\treturn 1",
			want: api.ReviewCommentPlace{StartLine: 4, EndLine: 4, Outdated: true},
		},
		"the lines are there twice": {
			written: anchorBefore, now: anchorBefore + "\nfunc three() int {\n\treturn 1\n}\n", start: 4, end: 4, quote: "\treturn 1",
			want: api.ReviewCommentPlace{StartLine: 4, EndLine: 4, Outdated: true},
		},
		"an empty line has nothing to go by": {
			written: anchorBefore, now: "x\n" + anchorBefore, start: 2, end: 2, quote: "",
			want: api.ReviewCommentPlace{StartLine: 2, EndLine: 2, Outdated: true},
		},
		"a blank line is the same everywhere": {
			written: anchorBefore, now: "x\n \t\ny\n", start: 1, end: 1, quote: " \t",
			want: api.ReviewCommentPlace{StartLine: 1, EndLine: 1, Outdated: true},
		},
		"more lines than the quote holds": {
			written: anchorBefore, now: "x\nfunc two() int {\n", start: 7, end: 9, quote: "func two() int {",
			want: api.ReviewCommentPlace{StartLine: 2, EndLine: 2},
		},
		"a file that got shorter keeps the comment within it": {
			written: anchorBefore, now: "package a\n", start: 7, end: 8, quote: "func two() int {\n\treturn 2",
			want: api.ReviewCommentPlace{StartLine: 1, EndLine: 1, Outdated: true},
		},
		"an empty file": {
			written: anchorBefore, now: "", start: 7, end: 8, quote: "func two() int {\n\treturn 2",
			want: api.ReviewCommentPlace{StartLine: 1, EndLine: 1, Outdated: true},
		},
		"line ends of another system": {
			written: anchorBefore, now: "// x\r\n" + strings.ReplaceAll(anchorBefore, "\n", "\r\n"), start: 3, end: 4, quote: "func one() int {\n\treturn 1",
			want: api.ReviewCommentPlace{StartLine: 4, EndLine: 5},
		},
		"the last line without its end": {
			written: "a\nb", now: "x\na\nb", start: 2, end: 2, quote: "b",
			want: api.ReviewCommentPlace{StartLine: 3, EndLine: 3},
		},
		"a quote cut at its limit goes by its beginning": {
			written: "x\n" + long + "\n", now: "x\ny\n" + long + "\n", start: 2, end: 3,
			quote: string([]rune(long)[:MaxReviewQuoteChars]),
			want:  api.ReviewCommentPlace{StartLine: 3, EndLine: 4},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c := api.ReviewComment{StartLine: tt.start, EndLine: tt.end, SHA256: hashOf(tt.written), Quote: tt.quote}
			if got := PlaceReviewComment(c, hashOf(tt.now), tt.now); got != tt.want {
				t.Fatalf("PlaceReviewComment() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// A quote is whole lines: the same characters in the middle of a longer line are
// another line.
func TestReviewAnchor_MatchesWholeLines(t *testing.T) {
	t.Parallel()

	c := api.ReviewComment{StartLine: 1, EndLine: 1, SHA256: hashOf("return x\n"), Quote: "return x"}

	const now = "return xy\n\treturn x\nreturn x\n"

	want := api.ReviewCommentPlace{StartLine: 3, EndLine: 3}
	if got := PlaceReviewComment(c, hashOf(now), now); got != want {
		t.Fatalf("PlaceReviewComment() = %+v, want %+v", got, want)
	}
}
