package rex

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
)

var allowedMissionKeys = map[string]string{
	"1":               "1",
	"2":               "2",
	"3":               "3",
	"4":               "4",
	"5":               "5",
	"6":               "6",
	"7":               "7",
	"8":               "8",
	"9":               "9",
	"y":               "y",
	"n":               "n",
	"enter":           "enter",
	"esc":             runtime.KeyEscape,
	runtime.KeyEscape: runtime.KeyEscape,
	"up":              "up",
	"down":            "down",
	"left":            "left",
	"right":           "right",
	"tab":             "tab",
	"space":           "space",
}

// rexChordRE matches one safe modified key chord for `rex send-key`.
var rexChordRE = regexp.MustCompile(`^((ctrl|alt|shift)\+)+([a-z0-9]|enter|escape|tab|space|up|down|left|right)$`)

// isTerminalSignalChord reports whether k combines ctrl (with any other
// modifiers or duplicates) with a POSIX terminal interrupt/EOF/suspend/quit key
// (c, d, z, or \).
func isTerminalSignalChord(k string) bool {
	parts := strings.Split(k, "+")
	if len(parts) < 2 {
		return false
	}

	mods := parts[:len(parts)-1]
	base := parts[len(parts)-1]

	if !slices.Contains(mods, "ctrl") {
		return false
	}

	switch base {
	case "c", "d", "z", `\`:
		return true
	default:
		return false
	}
}

func hasDuplicateModifier(k string) bool {
	parts := strings.Split(k, "+")
	if len(parts) < 3 {
		return false
	}

	seen := map[string]struct{}{}
	for _, mod := range parts[:len(parts)-1] {
		if _, dup := seen[mod]; dup {
			return true
		}

		seen[mod] = struct{}{}
	}

	return false
}

// NormalizeMissionKey validates and canonicalizes a single interactive TUI key
// name against the base safe allowlist for `rex send-key`.
func NormalizeMissionKey(key string) (string, error) {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		return "", runtime.ErrEmptyPrompt
	}

	canon, ok := allowedMissionKeys[k]
	if !ok {
		return "", fmt.Errorf("%w: unsupported key %q", runtime.ErrForbiddenFlag, key)
	}

	return canon, nil
}

// ValidateRexKey validates a key for `rex send-key`: it accepts every base
// allowlisted key plus safe profile-declared modified chords (e.g. agy's
// ctrl+k and alt+j for subagent approvals) while forbidding terminal signal
// chords across all modifier permutations and duplicate modifiers.
func ValidateRexKey(key string) (string, error) {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		return "", runtime.ErrEmptyPrompt
	}

	if canon, ok := allowedMissionKeys[k]; ok {
		return canon, nil
	}

	if !isTerminalSignalChord(k) && !hasDuplicateModifier(k) && rexChordRE.MatchString(k) {
		return k, nil
	}

	return "", fmt.Errorf("%w: unsupported key %q", runtime.ErrForbiddenFlag, key)
}

// NormalizeMissionInput normalizes line endings and validates a chat message
// sent to an active interactive mission.
func NormalizeMissionInput(text string) (string, error) {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")

	if strings.TrimSpace(normalized) == "" {
		return "", runtime.ErrEmptyPrompt
	}

	if len(normalized) > profiles.MaxPromptBytes {
		return "", fmt.Errorf("%w: got %d bytes", runtime.ErrPromptTooLarge, len(normalized))
	}

	if strings.ContainsRune(normalized, '\x00') {
		return "", fmt.Errorf("%w: NUL byte in mission input", runtime.ErrForbiddenFlag)
	}

	return normalized, nil
}

func buildShellLayout(label, cwd string, command []string, env map[string]string) map[string]any {
	opts := map[string]any{
		"command": command,
		"cwd":     cwd,
		"exit": map[string]any{
			"on_completion": false,
		},
	}
	if len(env) > 0 {
		opts["env"] = env
	}

	return map[string]any{
		"block": map[string]any{
			"flavor":  "com.superlogical.terminal.shell",
			"label":   label,
			"options": opts,
		},
	}
}

// resolveLaunchCommandAndEnv resolves a bare agent binary name (e.g. "agy" or
// "claude") to an absolute path and ensures PATH includes standard user/Homebrew
// locations so GUI-launched Rex Server.app does not fail with exit status 127.
func resolveLaunchCommandAndEnv(command []string, env map[string]string) ([]string, map[string]string) {
	cmd := append([]string(nil), command...)
	if len(cmd) > 0 && !strings.ContainsRune(cmd[0], os.PathSeparator) {
		if resolved := resolveAgentBinary(cmd[0]); resolved != "" {
			cmd[0] = resolved
		}
	}

	outEnv := make(map[string]string, len(env)+1)
	for k, v := range env {
		outEnv[k] = v
	}

	if strings.TrimSpace(outEnv["PATH"]) == "" {
		var extraDir string
		if len(cmd) > 0 && filepath.IsAbs(cmd[0]) {
			extraDir = filepath.Dir(cmd[0])
		}

		if p := buildLaunchPATH(extraDir); p != "" {
			outEnv["PATH"] = p
		}
	}

	return cmd, outEnv
}

func resolveAgentBinary(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}

	var candidates []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".pi", "agent", "bin", name),
			filepath.Join(home, ".local", "bin", name),
			filepath.Join(home, ".claude", "local", name),
		)
	}

	candidates = append(candidates,
		filepath.Join("/opt/homebrew/bin", name),
		filepath.Join("/usr/local/bin", name),
	)

	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return c
		}
	}

	return ""
}

func buildLaunchPATH(extraDir string) string {
	seen := map[string]struct{}{}
	parts := make([]string, 0, 12)
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			return
		}

		if _, ok := seen[dir]; ok {
			return
		}

		seen[dir] = struct{}{}
		parts = append(parts, dir)
	}

	add(extraDir)

	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		add(p)
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		add(filepath.Join(home, ".pi", "agent", "bin"))
		add(filepath.Join(home, ".local", "bin"))
		add(filepath.Join(home, ".claude", "local"))
	}

	add("/opt/homebrew/bin")
	add("/usr/local/bin")
	add("/usr/bin")
	add("/bin")
	add("/usr/sbin")
	add("/sbin")

	return strings.Join(parts, string(os.PathListSeparator))
}

func verifyLaunchDir(cwd string) error {
	if strings.TrimSpace(cwd) == "" {
		return runtime.ErrInvalidCwd
	}

	st, err := os.Stat(cwd)
	if err != nil || !st.IsDir() {
		return fmt.Errorf("%w: %q", runtime.ErrInvalidCwd, cwd)
	}

	return nil
}
