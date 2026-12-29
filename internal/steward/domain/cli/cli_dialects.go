// Package cli is the CLI provider adapter of the Steward: per-dialect command
// lines and NDJSON stream parsing, process-group handling and the warm
// resident-session manager.
package cli

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/steward/domain/provider"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const emptyMCPConfigJSON = `{"mcpServers":{}}`

// SupportsResidentDialect reports whether cfg uses a CLI dialect with a
// verified long-lived stdio protocol (ADR 0023).
func SupportsResidentDialect(cfg provider.Config) bool {
	if !strings.EqualFold(strings.TrimSpace(cfg.Kind), api.ProviderKindCLI) {
		return false
	}

	switch resolveProviderDialect(cfg) {
	case provider.DialectClaude, provider.DialectAgy, provider.DialectPi:
		return true
	default:
		return false
	}
}

func resolveProviderDialect(cfg provider.Config) string {
	d := strings.ToLower(strings.TrimSpace(cfg.CLIDialect))
	if d != "" {
		return d
	}

	return inferDialect(cfg.Binary)
}

func (p *Provider) resolveDialect() string {
	return resolveProviderDialect(p.cfg)
}

func (p *Provider) buildArgs(req provider.ChatRequest, prompt string) []string {
	model := firstNonEmpty(req.Model, p.cfg.Model)
	effort := firstNonEmpty(req.Effort, p.cfg.Effort)

	switch p.resolveDialect() {
	case provider.DialectClaude:
		return p.buildClaudeArgs(model, effort, prompt)
	case provider.DialectAgy:
		return p.buildAgyArgs(model, effort, prompt)
	case provider.DialectPi:
		return p.buildPiArgs(model, effort, prompt)
	case provider.DialectCodex:
		base := []string{"exec", "--json"}
		if eff := normalizeCodexEffort(effort); eff != "" {
			base = append(base, "-c", "model_reasoning_effort="+eff)
		}

		return p.buildSimpleCLIArgs(base, model, prompt)
	default:
		return append(append([]string(nil), p.cfg.ExtraArgs...), prompt)
	}
}

// takesStdin reports whether the prompt goes in on stdin.
func (p *Provider) takesStdin() bool {
	d := p.resolveDialect()

	return p.onStdin && (d == provider.DialectClaude || d == provider.DialectPi)
}

// buildStdinArgs are the arguments of a call whose prompt goes in on stdin.
func (p *Provider) buildStdinArgs(req provider.ChatRequest) []string {
	model, effort := firstNonEmpty(req.Model, p.cfg.Model), firstNonEmpty(req.Effort, p.cfg.Effort)

	if p.resolveDialect() == provider.DialectPi {
		return p.buildPiBaseArgs(false, model, effort)
	}

	return p.buildClaudeBaseArgs(false, model, effort)
}

func (p *Provider) buildClaudeArgs(model, effort, prompt string) []string {
	args := p.buildClaudeBaseArgs(false, model, effort)

	return append(args, prompt)
}

func (p *Provider) buildClaudeBaseArgs(resident bool, model, effort string) []string {
	args := []string{"-p"}
	if resident {
		args = append(args, "--input-format", "stream-json")
	}

	args = append(args,
		"--output-format", "stream-json",
		"--verbose",
		"--include-partial-messages",
		"--no-session-persistence",
		"--disable-slash-commands",
		"--tools", "",
	)

	if !hasExtraArgFlag(p.cfg.ExtraArgs, "--mcp-config") {
		args = append(args, "--strict-mcp-config", "--mcp-config", emptyMCPConfigJSON)
	}

	args = appendOptionalFlag(args, "--model", model)
	if eff := strings.TrimSpace(effort); eff != "" && !strings.EqualFold(eff, provider.EffortNone) {
		args = appendOptionalFlag(args, "--effort", eff)
	}

	args = appendOptionalFlag(args, "--settings", expandHomeDir(p.cfg.SettingsFile))

	return append(args, p.cfg.ExtraArgs...)
}

func hasExtraArgFlag(extraArgs []string, flag string) bool {
	prefix := flag + "="

	for _, a := range extraArgs {
		trimmed := strings.TrimSpace(a)
		if trimmed == flag || strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}

	return false
}

func (p *Provider) buildAgyArgs(model, effort, prompt string) []string {
	args := p.buildAgyBaseArgs(false, model, effort)

	return append(args, "--print="+prompt)
}

func (p *Provider) buildAgyBaseArgs(resident bool, model, effort string) []string {
	args := make([]string, 0, 12)
	if resident {
		args = append(args, "--input-format", "stream-json")
	}

	args = append(args, "--output-format", "stream-json", "--disable-slash-commands")

	args = appendOptionalFlag(args, "--model", model)
	if eff := strings.TrimSpace(effort); eff != "" && !strings.EqualFold(eff, provider.EffortNone) {
		args = appendOptionalFlag(args, "--effort", eff)
	}

	args = appendOptionalFlag(args, "--settings", expandHomeDir(p.cfg.SettingsFile))

	return append(args, p.cfg.ExtraArgs...)
}

func (p *Provider) buildPiArgs(model, effort, prompt string) []string {
	args := p.buildPiBaseArgs(false, model, effort)

	return append(args, "--", prompt)
}

func (p *Provider) buildPiBaseArgs(resident bool, model, effort string) []string {
	var args []string
	if resident {
		args = []string{"--mode", "rpc"}
	} else {
		args = []string{"-p", "--mode", "json"}
	}

	args = append(args,
		"--no-session",
		"--no-tools",
		"--no-extensions",
		"--no-mcp",
		"--no-skills",
		"--no-prompt-templates",
		"--no-context-files",
	)
	args = appendOptionalFlag(args, "--model", model)

	if eff := normalizePiThinking(effort); eff != "" {
		args = appendOptionalFlag(args, "--thinking", eff)
	}

	return append(args, p.cfg.ExtraArgs...)
}

func (p *Provider) buildResidentArgs(model, effort string) []string {
	switch p.resolveDialect() {
	case provider.DialectClaude:
		return p.buildClaudeBaseArgs(true, model, effort)
	case provider.DialectAgy:
		return p.buildAgyBaseArgs(true, model, effort)
	case provider.DialectPi:
		return p.buildPiBaseArgs(true, model, effort)
	default:
		return nil
	}
}

func (p *Provider) buildSimpleCLIArgs(base []string, model, prompt string) []string {
	args := append([]string(nil), base...)
	args = appendOptionalFlag(args, "--model", model)
	args = append(args, p.cfg.ExtraArgs...)

	return append(args, prompt)
}

func (p *Provider) buildEnv() []string {
	env := stripStewardChildEnv(os.Environ())

	if dir := expandHomeDir(p.cfg.ConfigDir); dir != "" {
		switch p.resolveDialect() {
		case provider.DialectClaude:
			env = setClaudeConfigDir(env, dir)
		case provider.DialectCodex:
			env = setEnvVar(env, "CODEX_HOME", dir)
		case provider.DialectAgy:
			env = setEnvVar(env, "ANTIGRAVITY_CONFIG_DIR", dir)
		case provider.DialectPi:
			env = setEnvVar(env, "PI_CODING_AGENT_DIR", dir)
		}
	}

	for k, val := range p.cfg.Env {
		if k != "" {
			env = setEnvVar(env, k, val)
		}
	}

	// Ensure Steward CLI subprocesses never auto-register phantom external
	// missions through global agent hooks (ADR 0023).
	env = setEnvVar(env, "AGENTINK_HOOK_DISABLE", "1")

	return env
}

func stripStewardChildEnv(in []string) []string {
	out := make([]string, 0, len(in))
	for _, entry := range in {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}

		switch key {
		case "AGENTINK_MISSION_ID", "REX_SESSION", "REX_WINDOW", "REX_BLOCK", "REX_SERVER":
			continue
		}

		out = append(out, entry)
	}

	return out
}

// BuildCLIDeltaPrompt formats only the new messages since the previous warm
// turn (without repeating system instructions, tool protocol, or prior history).
func BuildCLIDeltaPrompt(delta, full []api.StewardMessage) string {
	msgs := delta
	if len(msgs) == 0 {
		msgs = trailingTurnMessages(full)
	}

	var b strings.Builder

	for _, m := range msgs {
		switch m.Role {
		case provider.RoleAssistant:
			writeAssistantTurn(&b, m)
		case provider.RoleTool:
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

	b.WriteString("Respond as the Estate Steward now.")

	return b.String()
}

func trailingTurnMessages(messages []api.StewardMessage) []api.StewardMessage {
	if len(messages) == 0 {
		return nil
	}

	cut := 0

	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == provider.RoleAssistant {
			cut = i + 1

			break
		}
	}

	if cut >= len(messages) {
		return messages[len(messages)-1:]
	}

	return messages[cut:]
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
func BuildCLIPromptEnvelope(req provider.ChatRequest) string {
	var b strings.Builder

	if sp := strings.TrimSpace(req.SystemPrompt); sp != "" {
		b.WriteString("<system_instructions>\n")
		b.WriteString(sp)
		b.WriteString("\n</system_instructions>\n\n")
	}

	writeCLIToolProtocol(&b, req.Tools)
	writeCLIConversation(&b, req.Messages)

	b.WriteString(cmp.Or(req.Closing, "Respond as the Estate Steward now."))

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
		case provider.RoleAssistant:
			writeAssistantTurn(b, m)
		case provider.RoleTool:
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
		return provider.DialectClaude
	case strings.Contains(base, "agy"):
		return provider.DialectAgy
	case base == "pi" || base == "pi.exe":
		return provider.DialectPi
	case strings.Contains(base, "codex"):
		return provider.DialectCodex
	default:
		return provider.DialectGeneric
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
	case "", provider.EffortNone:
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
	case provider.EffortNone:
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
