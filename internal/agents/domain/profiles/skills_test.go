package profiles_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
)

func TestSkills_MatchesContainmentWarningsAndCap16(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	skillRoot := t.TempDir()
	outside := t.TempDir()

	writeTestFile(t, filepath.Join(repo, "CLAUDE.md"), "# rules")
	writeTestFile(t, filepath.Join(skillRoot, "go-test/SKILL.md"), "# skill")
	writeTestFile(t, filepath.Join(outside, "secret.md"), "nope")

	if err := os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(repo, "escape.md")); err != nil {
		t.Fatal(err)
	}

	// Dangling symlink escaping repo root exercises checkLstatEscape.
	if err := os.Symlink(filepath.Join(outside, "nonexistent-target.md"), filepath.Join(repo, "dangling-escape.md")); err != nil {
		t.Fatal(err)
	}

	skillsJSON := `{
	  "rules": [
	    {
	      "id": "go-rule",
	      "match": {"project_types": ["go"], "project_tags": ["cli"], "workflows": ["spec-flow"], "tags": ["security"]},
	      "items": [
	        {"kind": "doc", "path": "CLAUDE.md", "label": "Repo rules"},
	        {"kind": "doc", "path": "missing.md", "label": "Missing doc"},
	        {"kind": "doc", "path": "escape.md", "label": "Escaping symlink"},
	        {"kind": "doc", "path": "dangling-escape.md", "label": "Dangling escape"},
	        {"kind": "skill", "path": "go-test/SKILL.md", "label": "Go testing"},
	        {"kind": "skill", "path": "` + filepath.Join(outside, "secret.md") + `", "label": "Outside abs"}
	      ]
	    },
	    {
	      "id": "python-only",
	      "match": {"project_types": ["python"]},
	      "items": [{"kind": "doc", "path": "CLAUDE.md"}]
	    }
	  ]
	}`

	cat, err := profiles.ParseSkillsJSON([]byte(skillsJSON), []string{skillRoot})
	if err != nil {
		t.Fatalf("ParseSkillsJSON: %v", err)
	}

	items, warnings, preamble := cat.Resolve(profiles.SkillMatchContext{
		ProjectPath: repo,
		ProjectType: "go",
		ProjectTags: []string{"cli", "hub"},
		Workflow:    "spec-flow",
		Tags:        []string{"security"},
	})

	if len(items) != 2 {
		t.Fatalf("items = %+v, want 2 (CLAUDE.md + go-test/SKILL.md)", items)
	}

	if len(warnings) != 4 {
		t.Fatalf("warnings = %v, want 4 (missing, escape, dangling-escape, outside abs)", warnings)
	}

	if !strings.Contains(strings.Join(warnings, "\n"), "dangling symlink escapes") {
		t.Fatalf("expected dangling symlink escape warning, got %v", warnings)
	}

	if !strings.Contains(preamble, "CLAUDE.md") || strings.Contains(preamble, "escape.md") || strings.Contains(preamble, "missing.md") {
		t.Fatalf("unexpected preamble:\n%s", preamble)
	}

	assertSkillCap16(t)
}

func assertSkillCap16(t *testing.T) {
	t.Helper()

	// Verify <= 16 cap across multiple rules.
	capRepo := t.TempDir()

	var ruleParts []string

	for i := range 20 {
		rel := fmt.Sprintf("doc-%02d.md", i)
		writeTestFile(t, filepath.Join(capRepo, rel), "x")
		ruleParts = append(ruleParts, fmt.Sprintf(`{"id":"r%02d","items":[{"kind":"doc","path":%q}]}`, i, rel))
	}

	capCat, err := profiles.ParseSkillsJSON([]byte(`{"rules":[`+strings.Join(ruleParts, ",")+`]}`), nil)
	if err != nil {
		t.Fatalf("cap ParseSkillsJSON: %v", err)
	}

	capItems, capWarns, _ := capCat.Resolve(profiles.SkillMatchContext{ProjectPath: capRepo})
	if len(capItems) != profiles.MaxSkillItems {
		t.Fatalf("capItems len = %d, want %d", len(capItems), profiles.MaxSkillItems)
	}

	if len(capWarns) == 0 || !strings.Contains(capWarns[0], "capped") {
		t.Fatalf("expected cap warning, got %v", capWarns)
	}
}

func writeTestFile(t *testing.T, p, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
