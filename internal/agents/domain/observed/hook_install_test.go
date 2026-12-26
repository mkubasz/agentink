package observed

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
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

	res, err := InstallClaudeGlobalHooks(home, "/opt/agentink/bin/agentink-cli", false)
	if err != nil {
		t.Fatalf("InstallClaudeGlobalHooks: %v", err)
	}

	if !res.Changed || res.Status != "updated" {
		t.Fatalf("first install = %+v, want changed/updated", res)
	}

	assertClaudeSettingsMerged(t, settingsPath)

	// Second call is idempotent.
	res2, err := InstallClaudeGlobalHooks(home, "/opt/agentink/bin/agentink-cli", false)
	if err != nil {
		t.Fatalf("second InstallClaudeGlobalHooks: %v", err)
	}

	if res2.Changed || res2.Status != "unchanged" {
		t.Fatalf("second install = %+v, want unchanged", res2)
	}
}

// assertClaudeSettingsMerged checks that the installed settings keep the user's
// own model and hook next to the AgentInk hook.
func assertClaudeSettingsMerged(t *testing.T, settingsPath string) {
	t.Helper()

	raw, err := os.ReadFile(settingsPath) //nolint:gosec // test temp dir path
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

	if !strings.Contains(string(raw), "/usr/local/bin/my-other-hook") || !strings.Contains(string(raw), "/opt/agentink/bin/agentink-cli") {
		t.Fatalf("missing user or agentink hook in %s", string(raw))
	}
}

func TestInstallAgyProjectHooks_MergesForeignGroupSafely(t *testing.T) {
	t.Parallel()

	proj := t.TempDir()

	hooksDir := filepath.Join(proj, ".agents")
	if err := os.MkdirAll(hooksDir, 0o750); err != nil {
		t.Fatal(err)
	}

	hooksPath := filepath.Join(hooksDir, "hooks.json")
	if err := os.WriteFile(hooksPath, []byte(`{"custom":{"Stop":[{"type":"command","command":"echo custom"}]}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := InstallAgyProjectHooks(proj, "/opt/agentink/bin/agentink-cli", false)
	if err != nil {
		t.Fatalf("InstallAgyProjectHooks: %v", err)
	}

	if !res.Changed || res.Status != "updated" {
		t.Fatalf("first install = %+v, want changed/updated", res)
	}

	raw, err := os.ReadFile(hooksPath) //nolint:gosec // test temp dir path
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(raw), `"custom"`) || !strings.Contains(string(raw), `"agentink"`) || !strings.Contains(string(raw), "/opt/agentink/bin/agentink-cli") {
		t.Fatalf("merged hooks.json missing expected content: %s", string(raw))
	}

	res2, err := InstallAgyProjectHooks(proj, "/opt/agentink/bin/agentink-cli", false)
	if err != nil || res2.Changed || res2.Status != "unchanged" {
		t.Fatalf("second install = (%+v, %v), want unchanged", res2, err)
	}
}

func TestInstallPiGlobalHooks_InstallsUpdatesAndIsIdempotent(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	assertHookInstall := func(dry bool, bin, wantStatus string, wantChanged bool) HookInstallResult {
		t.Helper()

		res, err := InstallPiGlobalHooks(home, bin, dry)
		if err != nil || res.Changed != wantChanged || res.Status != wantStatus || res.Agent != activity.AgentPi {
			t.Fatalf("InstallPiGlobalHooks(dry=%v, bin=%q) = (%+v, %v), want (%s, changed=%v)", dry, bin, res, err, wantStatus, wantChanged)
		}

		return res
	}

	dry := assertHookInstall(true, "/opt/agentink/bin/agentink-cli", "would_install", true)
	if _, err := os.Stat(dry.Path); !os.IsNotExist(err) {
		t.Fatalf("dry-run wrote file: %v", err)
	}

	res := assertHookInstall(false, "/opt/agentink/bin/agentink-cli", "installed", true)

	wantPath := filepath.Join(home, ".pi", "agent", "extensions", "agentink-hook.js")
	if res.Path != wantPath {
		t.Fatalf("path = %q, want %q", res.Path, wantPath)
	}

	raw, err := os.ReadFile(wantPath) //nolint:gosec // test temp dir path
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(raw), "/opt/agentink/bin/agentink-cli") || !strings.Contains(string(raw), "agentink-managed-pi-hook") {
		t.Fatalf("installed pi hook missing expected content: %s", string(raw))
	}

	assertHookInstall(false, "/opt/agentink/bin/agentink-cli", "unchanged", false)
	assertHookInstall(false, "/usr/local/bin/agentink-cli", "updated", true)
}

func TestInstallHooks_NullJSONSettingsTreatedAsEmptyObject(t *testing.T) {
	t.Parallel()

	const wantStatus = "updated"

	// Claude settings.json containing JSON `null`.
	home := t.TempDir()
	claudeDir := filepath.Join(home, ".claude")

	if err := os.MkdirAll(claudeDir, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(claudeDir, "settings.json"), []byte("null\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	claudeRes, err := InstallClaudeGlobalHooks(home, "/opt/agentink/bin/agentink-cli", false)
	if err != nil || !claudeRes.Changed || claudeRes.Status != wantStatus {
		t.Fatalf("InstallClaudeGlobalHooks on null settings = (%+v, %v)", claudeRes, err)
	}

	// Agy .agents/hooks.json containing JSON `null`.
	proj := t.TempDir()
	agyDir := filepath.Join(proj, ".agents")

	if err := os.MkdirAll(agyDir, 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(agyDir, "hooks.json"), []byte("null\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	agyRes, err := InstallAgyProjectHooks(proj, "/opt/agentink/bin/agentink-cli", false)
	if err != nil || !agyRes.Changed || agyRes.Status != wantStatus {
		t.Fatalf("InstallAgyProjectHooks on null hooks = (%+v, %v)", agyRes, err)
	}
}
