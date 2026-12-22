package plaintext_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mkubasz/agentink/internal/platform/plaintext"
)

type textCase struct{ Name, In, Clean, Line string }

// The panel cleans by the same table: internal/web/tests/plain-text.test.mjs.
func textCases(tb testing.TB) []textCase {
	tb.Helper()

	raw, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		tb.Fatal(err)
	}

	var cases []textCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		tb.Fatal(err)
	}

	return cases
}

func TestClean(t *testing.T) {
	t.Parallel()

	for _, c := range textCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()

			if got := plaintext.Clean(c.In); got != c.Clean {
				t.Errorf("Clean(%q) = %q, want %q", c.In, got, c.Clean)
			}

			if got := plaintext.Line(c.In); got != c.Line {
				t.Errorf("Line(%q) = %q, want %q", c.In, got, c.Line)
			}
		})
	}
}

// A byte that is no character may be the C1 control of a terminal of eight bits.
func TestClean_BytesThatAreNoText(t *testing.T) {
	t.Parallel()

	if got, want := plaintext.Clean("a\x9b31mb\xffc"), "a\uFFFD31mb\uFFFDc"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// An agent chooses the text: nothing in it may make the hub read it over and over.
func TestClean_TakesTimeByLengthOnly(t *testing.T) {
	t.Parallel()

	const n = 200_000

	for _, piece := range []string{"\u009d", "\x1b]", "\u0090a", "\x1b[1;", "\u200d", "👩\u200d", "\n", " \t"} {
		start := time.Now()

		plaintext.Line(strings.Repeat(piece, n))

		if took := time.Since(start); took > 2*time.Second {
			t.Errorf("%q: %v for %d of them", piece, took, n)
		}
	}
}

func FuzzClean(f *testing.F) {
	for _, c := range textCases(f) {
		f.Add(c.In)
	}

	f.Add("a\x9b31m\xff")

	f.Fuzz(func(t *testing.T, s string) {
		got := plaintext.Clean(s)
		if again := plaintext.Clean(got); again != got {
			t.Fatalf("not the same the second time: %q, then %q", got, again)
		}

		if !utf8.ValidString(got) || strings.ContainsFunc(got, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
			t.Fatalf("a control is left in %q", got)
		}

		line := plaintext.Line(s)
		if again := plaintext.Line(line); again != line || strings.ContainsAny(line, "\n\t") {
			t.Fatalf("not one line: %q, then %q", line, again)
		}
	})
}
