// Package agentink exposes canonical assets embedded from the repository root.
package agentink

import (
	"embed"
	"fmt"
	"io/fs"
)

//go:embed .agents/skills
var rawSkillsFS embed.FS

// EmbeddedSkillsFS returns a read-only filesystem rooted at .agents/skills.
func EmbeddedSkillsFS() (fs.FS, error) {
	sub, err := fs.Sub(rawSkillsFS, ".agents/skills")
	if err != nil {
		return nil, fmt.Errorf("agentink: embedded skills missing: %w", err)
	}

	return sub, nil
}
