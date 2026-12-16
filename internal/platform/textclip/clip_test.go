package textclip

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestClipKeepsHeadAndTailOnRuneBoundaries(t *testing.T) {
	t.Parallel()

	if got, clipped := Clip("short", 10); got != "short" || clipped {
		t.Fatalf("fits: %q %v", got, clipped)
	}

	s := "HEAD" + strings.Repeat("żółć", 1000) + "TAIL"

	for _, budget := range []int{3, 7, 64, 65, 1001} {
		got, clipped := Clip(s, budget)
		if !clipped || len(got) > budget || !utf8.ValidString(got) {
			t.Fatalf("budget %d: len=%d clipped=%v valid=%v", budget, len(got), clipped, utf8.ValidString(got))
		}

		if budget >= 64 && (!strings.HasPrefix(got, "HEAD") || !strings.HasSuffix(got, "TAIL") || !strings.Contains(got, Marker)) {
			t.Fatalf("budget %d: %q", budget, got)
		}
	}

	if Head("ż", 1) != "" || Tail("ż", 1) != "" {
		t.Fatal("split a rune")
	}
}

func TestClipWithDropsWhatTheCutSplit(t *testing.T) {
	t.Parallel()

	mask := func(s string) string { return strings.ReplaceAll(s, "SECRET", "#") }
	s := strings.Repeat("aSECRETb", 1000)

	for _, budget := range []int{40, 41, 100, 333, 4000} {
		got, clipped := ClipWith(s, budget, 8, mask)
		if !clipped || len(got) > budget || strings.Contains(got, "SEC") || strings.Contains(got, "CRET") || strings.Contains(got, "ET") {
			t.Fatalf("budget %d: %q", budget, got)
		}
	}

	if got, clipped := ClipWith("aSECRETb", 100, 8, mask); got != "a#b" || clipped {
		t.Fatalf("fits: %q", got)
	}
}

// A text longer than the budget but within one margin of it is masked whole
// and then cut: no piece's margin is dropped from a text that was not cut
// (a 600-byte tool input at a 512-byte budget kept nothing).
func TestClipWithShortTextKeepsHeadAndTail(t *testing.T) {
	t.Parallel()

	s := strings.Repeat("a", 300) + strings.Repeat("b", 300)

	out, clipped := ClipWith(s, 512, 16<<10, func(x string) string { return x })
	if !clipped || !strings.HasPrefix(out, "aaaa") || !strings.HasSuffix(out, "bbbb") || len(out) > 512 {
		t.Fatalf("clipped=%v len=%d %q", clipped, len(out), out)
	}
}
