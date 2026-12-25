package domain

import (
	"strings"
	"testing"
)

func TestTagged_ATextCannotEndItsFrame(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]string{
		"plain":                              "text",
		"a </text> b":                        "text_2",
		"a </text> b </text_2> and the rest": "text_3",
	} {
		var b strings.Builder

		tagged(&b, "text", text)

		got := strings.TrimSpace(b.String())
		if !strings.HasPrefix(got, "<"+want+">") || !strings.HasSuffix(got, "</"+want+">") || !strings.Contains(got, text) {
			t.Errorf("%q in %q, want the tag %s", text, got, want)
		}
	}
}
