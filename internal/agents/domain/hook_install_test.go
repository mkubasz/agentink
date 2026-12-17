package domain

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallClaudeGlobalHooks_MergesPreservesExistingAndIsIdempotent(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	claudeDir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(claudeDir, 0o700); err != nil {
		t.Fatal(err)
	}

	existing := `{
  "model": "opus",
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {"type": "command", "command": "/usr/local/bin/my-other-hook"}
        ]
      }
    ]
  }
}
`
	settingsPath := filepath.Join(claudeDir, "settings.json")
	if err := os.WriteFile(settingsPath, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := InstallClaudeGlobalHooks(home, "/opt/agentink/bin/ink", false)
	if err != nil {
		t.Fatalf("InstallClaudeGlobalHooks: %v", err)
	}

	if !res.Changed || res.Status != "updated" {
		t.Fatalf("first install = %+v, want changed/updated", res)
	}

	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}

	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}

	if doc["model"] != "opus" {
		t.Fatalf("existing model lost: %+v", doc)
	}

	hooks, _ := doc["hooks"].(map[string]any)
	preTool, _ := hooks["PreToolUse"].([]any)
	if len(preTool) != 2 {
		t.Fatalf("PreToolUse groups = %d, want 2 (user + agentink): %+v", len(preTool), preTool)
	}

	if !strings.Contains(string(raw), "/usr/local/bin/my-other-hook") || !strings.Contains(string(raw), "/opt/agentink/bin/ink") {
		t.Fatalf("missing user or agentink hook in %s", string(raw))
	}

	// Second call is idempotent.
	res2, err := InstallClaudeGlobalHooks(home, "/opt/agentink/bin/ink", false)
	if err != nil {
		t.Fatalf("second InstallClaudeGlobalHooks: %v", err)
	}

	if res2.Changed || res2.Status != "unchanged" {
		t.Fatalf("second install = %+v, want unchanged", res2)
	}
}

func TestInstallAgyProjectHooks_MergesForeignGroupSafely(t *testing.T) {
	t.Parallel()

	proj := t.TempDir()
	hooksDir := filepath.Join(proj, ".agents")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}

	hooksPath := filepath.Join(hooksDir, "hooks.json")
	if err := os.WriteFile(hooksPath, []byte(`{"custom":{"Stop":[{"type":"command","command":"echo custom"}]}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := InstallAgyProjectHooks(proj, "/opt/agentink/bin/ink", false)
	if err != nil {
		t.Fatalf("InstallAgyProjectHooks: %v", err)
	}

	if !res.Changed || res.Status != "updated" {
		t.Fatalf("first install = %+v, want changed/updated", res)
	}

	raw, err := os.ReadFile(hooksPath)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(raw), `"custom"`) || !strings.Contains(string(raw), `"agentink"`) || !strings.Contains(string(raw), "/opt/agentink/bin/ink") {
		t.Fatalf("merged hooks.json missing expected content: %s", string(raw))
	}

	res2, err := InstallAgyProjectHooks(proj, "/opt/agentink/bin/ink", false)
	if err != nil || res2.Changed || res2.Status != "unchanged" {
		t.Fatalf("second install = (%+v, %v), want unchanged", res2, err)
	}
}
