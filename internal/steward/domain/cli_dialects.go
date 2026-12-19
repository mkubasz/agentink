package domain

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func (p *CLIProvider) resolveDialect() string {
	d := strings.ToLower(strings.TrimSpace(p.cfg.CLIDialect))
	if d != "" {
		return d
	}

	return inferDialect(p.cfg.Binary)
}

func (p *CLIProvider) buildArgs(req ChatRequest, prompt string) []string {
	model := firstNonEmpty(req.Model, p.cfg.Model)
	effort := firstNonEmpty(req.Effort, p.cfg.Effort)

	switch p.resolveDialect() {
	case DialectClaude:
		return p.buildClaudeArgs(model, effort, prompt)
	case DialectAgy:
		return p.buildAgyArgs(model, effort, prompt)
	case DialectPi:
		return p.buildPiArgs(model, effort, prompt)
	case DialectCodex:
		base := []string{"exec", "--json"}
		if eff := normalizeCodexEffort(effort); eff != "" {
			base = append(base, "-c", "model_reasoning_effort="+eff)
		}

		return p.buildSimpleCLIArgs(base, model, prompt)
	default:
		return append(append([]string(nil), p.cfg.ExtraArgs...), prompt)
	}
}

func (p *CLIProvider) buildClaudeArgs(model, effort, prompt string) []string {
	args := []string{
		"-p",
		"--output-format", "stream-json",
		"--verbose",
		"--include-partial-messages",
		"--no-session-persistence",
		"--disable-slash-commands",
		"--tools", "",
	}

	args = appendOptionalFlag(args, "--model", model)
	if eff := strings.TrimSpace(effort); eff != "" && !strings.EqualFold(eff, effortNone) {
		args = appendOptionalFlag(args, "--effort", eff)
	}

	args = appendOptionalFlag(args, "--settings", expandHomeDir(p.cfg.SettingsFile))
	args = append(args, p.cfg.ExtraArgs...)

	return append(args, prompt)
}

func (p *CLIProvider) buildAgyArgs(model, effort, prompt string) []string {
	args := []string{"--output-format", "stream-json", "--disable-slash-commands"}

	args = appendOptionalFlag(args, "--model", model)
	if eff := strings.TrimSpace(effort); eff != "" && !strings.EqualFold(eff, effortNone) {
		args = appendOptionalFlag(args, "--effort", eff)
	}

	args = appendOptionalFlag(args, "--settings", expandHomeDir(p.cfg.SettingsFile))
	args = append(args, p.cfg.ExtraArgs...)

	return append(args, "--print="+prompt)
}

func (p *CLIProvider) buildPiArgs(model, effort, prompt string) []string {
	args := []string{
		"-p",
		"--mode", "json",
		"--no-session",
		"--no-tools",
		"--no-extensions",
		"--no-mcp",
		"--no-skills",
		"--no-prompt-templates",
		"--no-context-files",
	}
	args = appendOptionalFlag(args, "--model", model)

	if eff := normalizePiThinking(effort); eff != "" {
		args = appendOptionalFlag(args, "--thinking", eff)
	}

	args = append(args, p.cfg.ExtraArgs...)

	return append(args, "--", prompt)
}

func (p *CLIProvider) buildSimpleCLIArgs(base []string, model, prompt string) []string {
	args := append([]string(nil), base...)
	args = appendOptionalFlag(args, "--model", model)
	args = append(args, p.cfg.ExtraArgs...)

	return append(args, prompt)
}

func (p *CLIProvider) buildEnv() []string {
	env := os.Environ()

	if dir := expandHomeDir(p.cfg.ConfigDir); dir != "" {
		switch p.resolveDialect() {
		case DialectClaude:
			env = setClaudeConfigDir(env, dir)
		case DialectCodex:
			env = setEnvVar(env, "CODEX_HOME", dir)
		case DialectAgy:
			env = setEnvVar(env, "ANTIGRAVITY_CONFIG_DIR", dir)
		case DialectPi:
			env = setEnvVar(env, "PI_CODING_AGENT_DIR", dir)
		}
	}

	for k, val := range p.cfg.Env {
		if k != "" {
			env = setEnvVar(env, k, val)
		}
	}

	return env
}

// setClaudeConfigDir points Claude Code at a non-default config folder. The
// default ~/.claude must stay unset: Claude Code keys its login (macOS
// Keychain entry, .claude.json) by the variable's presence, so setting it even
// to the default yields "Not logged in · Please run /login".
func setClaudeConfigDir(env []string, dir string) []string {
	if home, err := os.UserHomeDir(); err == nil && dir == filepath.Join(home, ".claude") {
		return slices.DeleteFunc(env, func(entry string) bool {
			return strings.HasPrefix(entry, "CLAUDE_CONFIG_DIR=")
		})
	}

	return setEnvVar(env, "CLAUDE_CONFIG_DIR", dir)
}

// BuildCLIPromptEnvelope formats the system instructions, available AgentInk
// API tools, and conversation transcript into a single turn prompt for a local
// CLI model so it can call Steward tools without touching shell/filesystem.
func BuildCLIPromptEnvelope(req ChatRequest) string {
	var b strings.Builder

	if sp := strings.TrimSpace(req.SystemPrompt); sp != "" {
		b.WriteString("<system_instructions>\n")
		b.WriteString(sp)
		b.WriteString("\n</system_instructions>\n\n")
	}

	writeCLIToolProtocol(&b, req.Tools)
	writeCLIConversation(&b, req.Messages)

	b.WriteString("Respond as the Estate Steward now.")

	return b.String()
}

func writeCLIToolProtocol(b *strings.Builder, tools []api.StewardToolSchema) {
	if len(tools) == 0 {
		return
	}

	b.WriteString("<steward_tool_protocol>\n")
	b.WriteString("You are running inside AgentInk as an API Steward. Do NOT invoke any local shell, bash, or file-editing tools built into the CLI.\n")
	b.WriteString("Instead, to call AgentInk API tools, output a fenced block with language `steward-tool` containing ONLY JSON:\n")
	b.WriteString("```steward-tool\n")
	b.WriteString(`{"tool_calls":[{"id":"call_1","name":"tool_name","arguments":{}}]}`)
	b.WriteString("\n```\n")
	b.WriteString("When calling tools, keep prose brief or omit it and stop after the closing fence so the hub can run the tools and return results.\n")
	b.WriteString("When you already have enough information to answer the owner, reply directly in concise Markdown without a `steward-tool` block.\n\n")
	b.WriteString("Available AgentInk tools:\n")

	for _, t := range tools {
		b.WriteString("- ")
		b.WriteString(t.Name)

		if t.Description != "" {
			b.WriteString(": ")
			b.WriteString(t.Description)
		}

		if len(t.Parameters) > 0 {
			b.WriteString(" | schema: ")
			b.Write(t.Parameters)
		}

		b.WriteByte('\n')
	}

	b.WriteString("</steward_tool_protocol>\n\n")
}

func writeCLIConversation(b *strings.Builder, messages []api.StewardMessage) {
	b.WriteString("<conversation>\n")

	for _, m := range messages {
		switch m.Role {
		case roleAssistant:
			writeAssistantTurn(b, m)
		case "tool":
			b.WriteString("[Tool Result id=")
			b.WriteString(m.ToolCallID)
			b.WriteString("]\n")
			b.WriteString(m.Content)
			b.WriteByte('\n')
		default:
			b.WriteString("[Owner]\n")
			b.WriteString(m.Content)
			b.WriteByte('\n')
		}

		b.WriteByte('\n')
	}

	b.WriteString("</conversation>\n")
}

func writeAssistantTurn(b *strings.Builder, m api.StewardMessage) {
	b.WriteString("[Assistant]\n")

	if m.Content != "" {
		b.WriteString(m.Content)
		b.WriteByte('\n')
	}

	if len(m.ToolCalls) > 0 {
		raw, _ := json.Marshal(map[string]any{"tool_calls": m.ToolCalls})

		b.WriteString(stewardToolFenceStart)
		b.WriteByte('\n')
		b.Write(raw)
		b.WriteByte('\n')
		b.WriteString(stewardToolFenceEnd)
		b.WriteByte('\n')
	}
}

func inferDialect(binary string) string {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(binary)))
	switch {
	case strings.Contains(base, "claude"):
		return DialectClaude
	case strings.Contains(base, "agy"):
		return DialectAgy
	case base == "pi" || base == "pi.exe":
		return DialectPi
	case strings.Contains(base, "codex"):
		return DialectCodex
	default:
		return DialectGeneric
	}
}

func appendOptionalFlag(args []string, flag, val string) []string {
	if strings.TrimSpace(val) == "" {
		return args
	}

	return append(args, flag, val)
}

func normalizeCodexEffort(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", effortNone:
		return ""
	case "max":
		return "xhigh"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func normalizePiThinking(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return ""
	case effortNone:
		return "off"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func firstNonEmpty(a, b string) string {
	if s := strings.TrimSpace(a); s != "" {
		return s
	}

	return strings.TrimSpace(b)
}

func expandHomeDir(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}

	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				return home
			}

			return filepath.Join(home, p[2:])
		}
	}

	return filepath.Clean(p)
}

func setEnvVar(env []string, key, val string) []string {
	prefix := key + "="
	for i, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			env[i] = prefix + val

			return env
		}
	}

	return append(env, prefix+val)
}
