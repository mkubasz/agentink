package plaintext_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/plaintext"
)

func TestJSON(t *testing.T) {
	t.Parallel()

	const (
		coloured = `do\u001b[31mne`
		turned   = "\u202ecod.exe"
	)

	for _, c := range []struct{ name, in, want string }{
		{"a value", `{"title":"` + coloured + `"}`, `{"title":"done"}`},
		{"raw bytes of a value", `{"title":"` + turned + `"}`, `{"title":"‹U+202E›cod.exe"}`},
		{"a control that JSON leaves as it is", "[\"a\x7fb\"]", `["ab"]`},
		{"values in lists and in objects", `[{"a":["` + turned + `",{"b":"` + coloured + `"}]},"` + coloured + `"]`, `[{"a":["‹U+202E›cod.exe",{"b":"done"}]},"done"]`},
		{"names stay", `{"` + turned + `" : 1,"` + coloured + `":"x"}`, `{"` + turned + `" : 1,"` + coloured + `":"x"}`},
		{"numbers and order stay", `{"b":12345678901234567890,"a":1.50,"t":"` + coloured + `","n":null}`, `{"b":12345678901234567890,"a":1.50,"t":"done","n":null}`},
		{"escapes of plain text stay", `{"t":"a\n\t\"b\" \\u001b \u003ci\u003e ł"}`, `{"t":"a\n\t\"b\" \\u001b \u003ci\u003e ł"}`},
		{"a quote after a sequence stays a quote", `{"t":"\u001b[1m\"}, \\"}`, `{"t":"\"}, \\"}`},
		{"half a pair is no character", `{"t":"\ud83d"}`, `{"t":"\ud83d"}`},
		{"no document", ``, ``},
		{"a value that breaks off", `{"t":"` + coloured, `{"t":"` + coloured},
	} {
		if got := string(plaintext.JSON([]byte(c.in))); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// What a reader decodes is what Clean gives, whichever bytes the text had.
func FuzzJSON(f *testing.F) {
	f.Add("do\x1b[31mne", "\u202e")
	f.Add("\"}\\", "\x7f\u009b")
	f.Fuzz(func(t *testing.T, a, b string) {
		a, b = strings.ToValidUTF8(a, "?"), strings.ToValidUTF8(b, "?")

		doc, err := json.Marshal(map[string]any{"a": a, "b": []string{b, a}})
		if err != nil {
			t.Fatal(err)
		}

		var got struct {
			A string
			B []string
		}

		cleaned := plaintext.JSON(doc)
		if err := json.Unmarshal(cleaned, &got); err != nil {
			t.Fatalf("%q: %v", cleaned, err)
		}

		if got.A != plaintext.Clean(a) || got.B[0] != plaintext.Clean(b) || got.B[1] != got.A {
			t.Fatalf("%q became %q", doc, cleaned)
		}

		if again := plaintext.JSON(cleaned); string(again) != string(cleaned) {
			t.Fatalf("not the same twice: %q, %q", cleaned, again)
		}
	})
}
