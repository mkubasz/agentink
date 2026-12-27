package designtokens_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/designtokens"
)

const css = `:root {
  --primary-l: #3d5c2b;
  --primary-fg-l: #fbf7ea;
  --wood-tint-l: rgba(68, 42, 18, 0.24);
  --shadow-soft-l: 0 10px 26px rgba(44, 34, 18, 0.14);
  --radius: 8px;
  --primary-d: #A9D066;
  --veil-d: #11223344;
}
:root[data-theme="dark"] { --primary-l: #000000; }`

func TestParse_KeepsOnlyHexColoursPerTheme(t *testing.T) {
	t.Parallel()

	got := designtokens.Parse(css)

	want := []designtokens.Token{
		{Name: "primary", Light: 0xFF3D5C2B, Dark: 0xFFA9D066, HasLight: true, HasDark: true},
		{Name: "primary-fg", Light: 0xFFFBF7EA, HasLight: true},
		{Name: "veil", Dark: 0x44112233, HasDark: true},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d tokens %+v, want %d", len(got), got, len(want))
	}

	for i := range want {
		if got[i] != want[i] {
			t.Errorf("token %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestRender_NamesAndValues(t *testing.T) {
	t.Parallel()

	toks := designtokens.Parse(css)

	kt := designtokens.Kotlin(toks)
	for _, want := range []string{"GENERATED", "object AgentInkTokens", "const val PrimaryFg = 0xFFFBF7EAL", "object Dark", "const val Primary = 0xFFA9D066L"} {
		if !strings.Contains(kt, want) {
			t.Errorf("kotlin missing %q:\n%s", want, kt)
		}
	}

	sw := designtokens.Swift(toks)
	for _, want := range []string{"GENERATED", "public enum AgentInkTokens", "public static let primaryFg: UInt32 = 0xFFFBF7EA", "public enum Dark"} {
		if !strings.Contains(sw, want) {
			t.Errorf("swift missing %q:\n%s", want, sw)
		}
	}
}

// TestGeneratedFilesAreFresh fails when 00-tokens.css changed and `just tokens` was not run.
func TestGeneratedFilesAreFresh(t *testing.T) {
	t.Parallel()

	root := filepath.Join("..", "..", "..")

	raw, err := os.ReadFile( //nolint:gosec // fixed path in the repository
		filepath.Join(root, "desktop", "ui", "assets", "styles", "00-tokens.css"))
	if err != nil {
		t.Fatal(err)
	}

	toks := designtokens.Parse(string(raw))
	if len(toks) < 20 {
		t.Fatalf("only %d tokens parsed from the real CSS", len(toks))
	}

	for _, c := range []struct{ file, want string }{
		{"contracts/tokens/AgentInkTokens.kt", designtokens.Kotlin(toks)},
		{"contracts/tokens/AgentInkTokens.swift", designtokens.Swift(toks)},
		{"mobile/android/ui/components/src/main/kotlin/dev/agentink/mobile/ui/components/AgentInkTokens.kt", designtokens.Kotlin(toks)},
		{"mobile/ios/Packages/AgentInk/Sources/UIComponents/AgentInkTokens.swift", designtokens.Swift(toks)},
	} {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(c.file))) //nolint:gosec // fixed paths in the repository
		if os.IsNotExist(err) && strings.HasPrefix(c.file, "mobile/") {
			continue // the mobile tree is merged separately
		}

		if err != nil {
			t.Fatal(err)
		}

		if string(got) != c.want {
			t.Errorf("%s is stale: run `just tokens`", c.file)
		}
	}
}
