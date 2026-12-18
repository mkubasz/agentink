package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// HookInstallResult summarizes one hook installation or update action.
type HookInstallResult struct {
	Agent   string `json:"agent"`
	Path    string `json:"path"`
	Status  string `json:"status"`
	Changed bool   `json:"changed"`
}

// IsHubManagedAgyHooksFile reports whether content is a JSON object containing
// solely the hub's "agentink" hook group (allowing safe upgrades across ink
// command formats while leaving any foreign hook groups untouched).
func IsHubManagedAgyHooksFile(content []byte) bool {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(content, &doc); err != nil || len(doc) != 1 {
		return false
	}

	_, ok := doc[AgyHookGroup]

	return ok
}

// InstallClaudeGlobalHooks safely merges AgentInk's Claude Code lifecycle hooks
// into <homeDir>/.claude/settings.json without clobbering unrelated settings or
// other user hooks.
func InstallClaudeGlobalHooks(homeDir, inkBin string, dryRun bool) (HookInstallResult, error) {
	if strings.TrimSpace(homeDir) == "" {
		return HookInstallResult{}, errors.New("agents: home directory is required")
	}

	target := filepath.Join(filepath.Clean(homeDir), ".claude", "settings.json")
	res := HookInstallResult{Agent: AgentClaude, Path: target}

	raw, err := os.ReadFile(target) //nolint:gosec // operator-approved user Claude settings file
	existed := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return res, fmt.Errorf("agents: read %s: %w", target, err)
	}

	doc := map[string]any{}
	if existed && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &doc); err != nil {
			return res, fmt.Errorf("agents: parse %s: %w", target, err)
		}
	}

	hooksMap, ok := doc["hooks"].(map[string]any)
	if !ok || hooksMap == nil {
		hooksMap = map[string]any{}
	}

	cmd := HookCommandWithFallback(AgentClaude, inkBin)
	changed := false

	for _, ev := range claudeHookEvents {
		existingGroups, _ := hooksMap[ev].([]any)
		cleaned, hadExact := stripAgentInkClaudeGroups(existingGroups, cmd)

		if hadExact && len(cleaned)+1 == len(existingGroups) {
			continue
		}

		changed = true
		entry := map[string]any{
			"hooks": []any{
				map[string]any{
					"type":    "command",
					"command": cmd,
					"timeout": 2,
					"async":   true,
				},
			},
		}
		if claudeToolEvents[ev] {
			entry["matcher"] = "*"
		}

		hooksMap[ev] = append(cleaned, entry)
	}

	if !changed {
		res.Status = "unchanged"

		return res, nil
	}

	doc["hooks"] = hooksMap

	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return res, fmt.Errorf("agents: marshal %s: %w", target, err)
	}

	encoded = append(encoded, '\n')
	res.Changed = true

	if dryRun {
		if existed {
			res.Status = "would_update"
		} else {
			res.Status = "would_install"
		}

		return res, nil
	}

	if err := writeAtomicFile(target, encoded, 0o700, 0o600); err != nil {
		return res, err
	}

	if existed {
		res.Status = "updated"
	} else {
		res.Status = "installed"
	}

	return res, nil
}

// InstallAgyProjectHooks safely merges AgentInk's "agentink" hook group into
// <projectDir>/.agents/hooks.json while preserving any other hook groups.
func InstallAgyProjectHooks(projectDir, inkBin string, dryRun bool) (HookInstallResult, error) {
	if strings.TrimSpace(projectDir) == "" {
		return HookInstallResult{}, errors.New("agents: project directory is required")
	}

	target := filepath.Join(filepath.Clean(projectDir), ".agents", "hooks.json")
	res := HookInstallResult{Agent: AgentAgy, Path: target}

	raw, err := os.ReadFile(target) //nolint:gosec // project workspace hooks file
	existed := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return res, fmt.Errorf("agents: read %s: %w", target, err)
	}

	wantDocBytes := AgyHookFileWithFallback(inkBin)

	var wantDoc map[string]any
	if err := json.Unmarshal(wantDocBytes, &wantDoc); err != nil {
		return res, fmt.Errorf("agents: decode generated agy hooks: %w", err)
	}

	doc := map[string]any{}
	if existed && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &doc); err != nil {
			return res, fmt.Errorf("agents: parse %s: %w", target, err)
		}
	}

	if curGroup, ok := doc[AgyHookGroup]; ok {
		curBytes, _ := json.Marshal(curGroup)
		wantBytes, _ := json.Marshal(wantDoc[AgyHookGroup])
		if bytes.Equal(curBytes, wantBytes) {
			res.Status = "unchanged"

			return res, nil
		}
	}

	doc[AgyHookGroup] = wantDoc[AgyHookGroup]

	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return res, fmt.Errorf("agents: marshal %s: %w", target, err)
	}

	encoded = append(encoded, '\n')
	res.Changed = true

	if dryRun {
		if existed {
			res.Status = "would_update"
		} else {
			res.Status = "would_install"
		}

		return res, nil
	}

	if err := writeAtomicFile(target, encoded, 0o755, 0o644); err != nil {
		return res, err
	}

	if existed {
		res.Status = "updated"
	} else {
		res.Status = "installed"
	}

	return res, nil
}

// InstallPiGlobalHooks installs or updates AgentInk's Pi Coding Agent hook
// extension at <homeDir>/.pi/agent/extensions/agentink-hook.js.
func InstallPiGlobalHooks(homeDir, inkBin string, dryRun bool) (HookInstallResult, error) {
	if strings.TrimSpace(homeDir) == "" {
		return HookInstallResult{}, errors.New("agents: home directory is required")
	}

	target := filepath.Join(filepath.Clean(homeDir), ".pi", "agent", "extensions", "agentink-hook.js")
	res := HookInstallResult{Agent: AgentPi, Path: target}

	raw, err := os.ReadFile(target)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return res, fmt.Errorf("agents: read %s: %w", target, err)
	}

	existed := err == nil

	want := PiHookExtensionWithFallback(inkBin)
	if existed && bytes.Equal(raw, want) {
		res.Status = "unchanged"

		return res, nil
	}

	res.Changed = true

	if dryRun {
		if existed {
			res.Status = "would_update"
		} else {
			res.Status = "would_install"
		}

		return res, nil
	}

	if err := writeAtomicFile(target, want, 0o700, 0o600); err != nil {
		return res, err
	}

	if existed {
		res.Status = "updated"
	} else {
		res.Status = "installed"
	}

	return res, nil
}

func stripAgentInkClaudeGroups(groups []any, exactCmd string) ([]any, bool) {
	cleaned := make([]any, 0, len(groups))
	hadExact := false

	for _, rawGroup := range groups {
		gm, ok := rawGroup.(map[string]any)
		if !ok {
			cleaned = append(cleaned, rawGroup)

			continue
		}

		hooksList, ok := gm["hooks"].([]any)
		if !ok {
			cleaned = append(cleaned, rawGroup)

			continue
		}

		kept := make([]any, 0, len(hooksList))
		removedAny := false

		for _, rawHook := range hooksList {
			hm, ok := rawHook.(map[string]any)
			if !ok {
				kept = append(kept, rawHook)

				continue
			}

			cmd, _ := hm["command"].(string)
			if IsAgentInkHookCommand(cmd, AgentClaude) {
				removedAny = true
				if cmd == exactCmd {
					hadExact = true
				}

				continue
			}

			kept = append(kept, rawHook)
		}

		if !removedAny {
			cleaned = append(cleaned, rawGroup)

			continue
		}

		if len(kept) > 0 {
			copied := make(map[string]any, len(gm))
			for k, v := range gm {
				copied[k] = v
			}

			copied["hooks"] = kept
			cleaned = append(cleaned, copied)
		}
	}

	return cleaned, hadExact
}

func writeAtomicFile(path string, content []byte, dirMode, fileMode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil { //nolint:gosec // controlled config path
		return fmt.Errorf("agents: mkdir %s: %w", filepath.Dir(path), err)
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, content, fileMode); err != nil { //nolint:gosec // controlled config path
		return fmt.Errorf("agents: write %s: %w", tmp, err)
	}

	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)

		return fmt.Errorf("agents: rename %s: %w", path, err)
	}

	return nil
}
