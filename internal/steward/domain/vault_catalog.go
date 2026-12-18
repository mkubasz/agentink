package domain

import (
	"maps"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// DefaultProviders returns the built-in agnostic provider catalog covering both
// cheap local CLI providers (Claude Haiku, Antigravity Carbon Low, Codex, Gemini
// CLI) and lightweight HTTP API providers (OpenRouter, Cloudflare Workers AI,
// Gemini OpenAI-compat, OpenAI Nano, local Ollama).
func DefaultProviders() []ProviderConfig {
	return append(defaultCLIProviders(), defaultOpenAIProviders()...)
}

func defaultCLIProviders() []ProviderConfig {
	return []ProviderConfig{
		{
			ID:          "claude-cli",
			Label:       "Claude Code CLI (Haiku)",
			Kind:        api.ProviderKindCLI,
			CLIDialect:  DialectClaude,
			Description: "Local Claude CLI with cheap Haiku model and isolated ~/.claude settings folder.",
			Binary:      "claude",
			ConfigDir:   "~/.claude",
			Model:       "haiku",
			Effort:      "low",
			Models:      []string{"haiku", "sonnet", "opus"},
			Enabled:     true,
			Builtin:     true,
		},
		{
			ID:          "agy-cli",
			Label:       "Antigravity / Google CLI",
			Kind:        api.ProviderKindCLI,
			CLIDialect:  DialectAgy,
			Description: "Local Antigravity CLI with cheapest Google Gemini model and isolated settings.",
			Binary:      "agy",
			ConfigDir:   "~/.gemini/antigravity-cli",
			Model:       "gemini-4-carbon-low",
			Effort:      "low",
			Models: []string{
				"gemini-4-carbon-low",
				"gemini-4-hydrogen-low",
				"gemini-4-neon-low",
				"gemini-4-carbon-medium",
				"claude-sonnet-5-5-low",
			},
			Enabled: true,
			Builtin: true,
		},
		{
			ID:          "pi-cli",
			Label:       "Pi Coding Agent CLI",
			Kind:        api.ProviderKindCLI,
			CLIDialect:  DialectPi,
			Description: "Local Pi CLI as an alternative Gemini/multi-provider runner with ~/.pi/agent config folder.",
			Binary:      "pi",
			ConfigDir:   "~/.pi/agent",
			Model:       "gemini-3.5-flash-lite",
			Effort:      "low",
			Models: []string{
				"gemini-3.5-flash-lite",
				"gemini-4-carbon",
				"gemini-4-hydrogen",
				"gemini-4-neon",
			},
			Enabled: true,
			Builtin: true,
		},
		{
			ID:          "codex-cli",
			Label:       "Codex CLI",
			Kind:        api.ProviderKindCLI,
			CLIDialect:  DialectCodex,
			Description: "Local OpenAI Codex CLI with its own ~/.codex config folder.",
			Binary:      "codex",
			ConfigDir:   "~/.codex",
			Model:       "gpt-4.1-mini",
			Models:      []string{"gpt-4.1-mini", "gpt-4.1-nano", "o4-mini"},
			Enabled:     true,
			Builtin:     true,
		},
		{
			ID:          "gemini-cli",
			Label:       "Gemini CLI",
			Kind:        api.ProviderKindCLI,
			CLIDialect:  DialectGemini,
			Description: "Local Google Gemini CLI with Flash-Lite and ~/.gemini config folder.",
			Binary:      "gemini",
			ConfigDir:   "~/.gemini",
			Model:       modelGeminiFlashLite,
			Models:      []string{modelGeminiFlashLite, "gemini-2.5-flash"},
			Enabled:     true,
			Builtin:     true,
		},
	}
}

func defaultOpenAIProviders() []ProviderConfig {
	return []ProviderConfig{
		{
			ID:          "openrouter",
			Label:       "OpenRouter (Ultra-Cheap API)",
			Kind:        api.ProviderKindOpenAI,
			Description: "OpenRouter OpenAI-compatible gateway for pennies-per-million models.",
			BaseURL:     "https://openrouter.ai/api/v1",
			Model:       "google/" + modelGeminiFlashLite,
			Models: []string{
				"google/" + modelGeminiFlashLite,
				"openai/gpt-4.1-nano",
				"anthropic/claude-3.5-haiku",
				"deepseek/deepseek-chat",
				"qwen/qwen3-30b-a3b",
			},
			Enabled: true,
			Builtin: true,
		},
		{
			ID:          "cloudflare",
			Label:       "Cloudflare Workers AI",
			Kind:        api.ProviderKindOpenAI,
			Description: "Cloudflare Workers AI (Account ID + API Token, or custom Worker URL like OTee).",
			BaseURL:     "https://api.cloudflare.com/client/v4/accounts/{account_id}/ai/v1",
			Model:       "@cf/google/gemma-4-26b-a4b-it",
			Models: []string{
				"@cf/google/gemma-4-26b-a4b-it",
				"@cf/openai/gpt-oss-20b",
				"@cf/zai-org/glm-4.7-flash",
				"@cf/qwen/qwen3-30b-a3b-fp8",
				"@cf/ibm-granite/granite-4.0-h-micro",
			},
			Enabled: true,
			Builtin: true,
		},
		{
			ID:          "gemini-api",
			Label:       "Google Gemini API",
			Kind:        api.ProviderKindOpenAI,
			Description: "Direct Google Gemini OpenAI-compatible API with Flash-Lite.",
			BaseURL:     "https://generativelanguage.googleapis.com/v1beta/openai",
			Model:       modelGeminiFlashLite,
			Models:      []string{modelGeminiFlashLite, "gemini-2.5-flash"},
			Enabled:     true,
			Builtin:     true,
		},
		{
			ID:          "openai",
			Label:       "OpenAI API",
			Kind:        api.ProviderKindOpenAI,
			Description: "Direct OpenAI API with ultra-light nano/mini models.",
			BaseURL:     "https://api.openai.com/v1",
			Model:       "gpt-4.1-nano",
			Models:      []string{"gpt-4.1-nano", "gpt-4.1-mini", "gpt-4o-mini"},
			Enabled:     true,
			Builtin:     true,
		},
		{
			ID:          "ollama",
			Label:       "Ollama (Local)",
			Kind:        api.ProviderKindOpenAI,
			Description: "Zero-cost local OpenAI-compatible endpoint (Ollama / LM Studio).",
			BaseURL:     "http://127.0.0.1:11434/v1",
			Model:       "qwen3:8b",
			Models:      []string{"qwen3:8b", "gemma3:4b", "llama3.2:3b"},
			Enabled:     true,
			Builtin:     true,
		},
	}
}

func mergeBuiltinProvider(def, saved ProviderConfig) ProviderConfig {
	out := cloneProvider(def)

	if lbl := strings.TrimSpace(saved.Label); lbl != "" {
		out.Label = lbl
	}

	if desc := strings.TrimSpace(saved.Description); desc != "" {
		out.Description = desc
	}

	if bin := strings.TrimSpace(saved.Binary); bin != "" {
		out.Binary = bin
	}

	if saved.ConfigDir != "" {
		out.ConfigDir = strings.TrimSpace(saved.ConfigDir)
	}

	if saved.SettingsFile != "" {
		out.SettingsFile = strings.TrimSpace(saved.SettingsFile)
	}

	if len(saved.ExtraArgs) > 0 {
		out.ExtraArgs = append([]string(nil), saved.ExtraArgs...)
	}

	if bu := strings.TrimSpace(saved.BaseURL); bu != "" {
		out.BaseURL = bu
	}

	out.AccountID = strings.TrimSpace(saved.AccountID)
	out.APIKey = strings.TrimSpace(saved.APIKey)

	if m := strings.TrimSpace(saved.Model); m != "" {
		out.Model = m
	}

	if eff := strings.TrimSpace(saved.Effort); eff != "" {
		out.Effort = eff
	}

	if len(saved.Models) > 0 {
		out.Models = append([]string(nil), saved.Models...)
	}

	if len(saved.Env) > 0 {
		out.Env = make(map[string]string, len(saved.Env))
		maps.Copy(out.Env, saved.Env)
	}

	out.Enabled = saved.Enabled
	out.UpdatedAt = cloneTime(saved.UpdatedAt)

	return out
}

func cloneProvider(in ProviderConfig) ProviderConfig {
	out := in
	if len(in.ExtraArgs) > 0 {
		out.ExtraArgs = append([]string(nil), in.ExtraArgs...)
	}

	if len(in.Models) > 0 {
		out.Models = append([]string(nil), in.Models...)
	}

	if len(in.Env) > 0 {
		out.Env = make(map[string]string, len(in.Env))
		maps.Copy(out.Env, in.Env)
	}

	out.UpdatedAt = cloneTime(in.UpdatedAt)

	return out
}

func cloneTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}

	c := *t

	return &c
}
