package agentink_test

import (
	"io/fs"
	"testing"

	"github.com/mkubasz/agentink"
)

func TestEmbeddedSkillsFS(t *testing.T) {
	t.Parallel()

	sub, err := agentink.EmbeddedSkillsFS()
	if err != nil {
		t.Fatalf("EmbeddedSkillsFS: %v", err)
	}

	required := []string{
		"go-performance/SKILL.md",
		"go-quality/SKILL.md",
		"ink/SKILL.md",
		"spec/SKILL.md",
		"spec-flow/SKILL.md",
		"spec-flow/scripts/flow.sh",
		"spec-flow/commands/spec.md",
		"spec-new/SKILL.md",
	}

	for _, name := range required {
		b, readErr := fs.ReadFile(sub, name)
		if readErr != nil {
			t.Errorf("missing embedded file %q: %v", name, readErr)

			continue
		}

		if len(b) == 0 {
			t.Errorf("embedded file %q is empty", name)
		}
	}
}
