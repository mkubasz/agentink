// Package domain holds the provider-agnostic AI provider abstraction, local
// 0600 Steward profile/provider vault, and OpenAI-compatible + CLI streaming
// adapters for AgentInk's Estate Steward.
package domain

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Domain sentinel errors for Steward configuration and provider execution.
var (
	ErrBadProviderID            = errors.New("steward: invalid provider id (use lowercase letters, digits, hyphens)")
	ErrProviderUnknown          = errors.New("steward: provider not found")
	ErrProviderDisabled         = errors.New("steward: provider is disabled")
	ErrStewardDisabled          = errors.New("steward: steward is disabled in profile")
	ErrBuiltinProtected         = errors.New("steward: built-in provider cannot be deleted")
	ErrInvalidKind              = errors.New("steward: provider kind must be cli or openai")
	ErrInvalidPermMode          = errors.New("steward: permission_mode must be ask or autonomous")
	ErrInvalidLanguage          = errors.New("steward: language must be en or pl")
	ErrInvalidMaxActiveMissions = errors.New("steward: max_active_missions must be between 1 and 500")
	ErrBadBaseURL               = errors.New("steward: invalid provider base_url (want http:// or https://)")
	ErrMissingAPIKey            = errors.New("steward: provider requires an API key")
	ErrMissingBinary            = errors.New("steward: CLI provider binary is not configured or not found on PATH")
	ErrBadArg                   = errors.New("steward: invalid control character or forbidden flag in provider argument")
	ErrEmptyMessages            = errors.New("steward: messages must not be empty")
	ErrUpstreamFailed           = errors.New("steward: upstream inference request failed")
	ErrUnsupportedKind          = errors.New("steward: unsupported provider kind")
	ErrBadConfigDocument        = errors.New("steward: invalid vault document")
	ErrBadSessionID             = errors.New("steward: invalid session_id (use 8-128 letters, digits, hyphens, or underscores)")
	ErrSessionBusy              = errors.New("steward: session is already streaming a turn")
	ErrSessionLimitReached      = errors.New("steward: maximum concurrent warm sessions reached")
	ErrSessionManagerClosed     = errors.New("steward: session manager is closed")
)

const (
	// PermissionAsk requires owner confirmation before running mutating tools.
	PermissionAsk = "ask"
	// PermissionAutonomous runs mutating tools without inline approval.
	PermissionAutonomous = "autonomous"

	// MinMaxActiveMissions is the lowest allowed profile active mission cap.
	MinMaxActiveMissions = 1
	// MaxMaxActiveMissions is the highest allowed profile active mission cap.
	MaxMaxActiveMissions = 500

	// LanguageEnglish configures English UI and preferred Steward replies.
	LanguageEnglish = "en"
	// LanguagePolish configures Polish UI and preferred Steward replies.
	LanguagePolish = "pl"

	// DialectClaude targets Claude Code CLI.
	DialectClaude = "claude"
	// DialectAgy targets Antigravity CLI.
	DialectAgy = "agy"
	// DialectPi targets Pi Coding Agent CLI.
	DialectPi = "pi"
	// DialectCodex targets OpenAI Codex CLI.
	DialectCodex = "codex"
	// DialectGeneric targets any custom CLI binary.
	DialectGeneric = "generic"

	// SessionModeWarm indicates a turn served by a resident warm CLI process.
	SessionModeWarm = "warm"
	// SessionModeOneshot indicates a turn served by a stateless one-shot call.
	SessionModeOneshot = "oneshot"

	roleUser        = "user"
	roleAssistant   = "assistant"
	roleTool        = "tool"
	jsonKeyType     = "type"
	jsonKeyMessage  = "message"
	chunkTextDelta  = "text_delta"
	chunkThinkDelta = "thinking_delta"
	chunkToolStart  = "tool_use_start"
	chunkToolEnd    = "tool_use_end"
	chunkDone       = "done"

	defaultRequestTimeout = 2 * time.Minute
	defaultTestTimeout    = 20 * time.Second
)

// ProviderConfig is the full stored configuration for one agnostic AI provider,
// including sensitive fields that never leave the server unmasked.
type ProviderConfig struct {
	ID           string            `json:"id"`
	Label        string            `json:"label"`
	Kind         string            `json:"kind"`
	CLIDialect   string            `json:"cli_dialect,omitempty"`
	Description  string            `json:"description,omitempty"`
	Binary       string            `json:"binary,omitempty"`
	ConfigDir    string            `json:"config_dir,omitempty"`
	SettingsFile string            `json:"settings_file,omitempty"`
	ExtraArgs    []string          `json:"extra_args,omitempty"`
	BaseURL      string            `json:"base_url,omitempty"`
	AccountID    string            `json:"account_id,omitempty"`
	APIKey       string            `json:"api_key,omitempty"`
	Model        string            `json:"model"`
	Effort       string            `json:"effort,omitempty"`
	Models       []string          `json:"models,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	Enabled      bool              `json:"enabled"`
	Builtin      bool              `json:"builtin"`
	UpdatedAt    *time.Time        `json:"updated_at,omitempty"`
}

// ChatRequest is the provider-agnostic inference turn passed to an AIProvider.
type ChatRequest struct {
	Model         string
	Effort        string
	SystemPrompt  string
	Temperature   *float64
	Messages      []api.StewardMessage
	DeltaMessages []api.StewardMessage
	Tools         []api.StewardToolSchema
	// Closing is the last line of the prompt that a one-shot CLI gets; empty means
	// the Steward's own.
	Closing string
}

// TestResult reports the outcome of testing a provider configuration.
type TestResult struct {
	OK        bool
	Model     string
	LatencyMS int64
	Message   string
}

// AIProvider is the provider-agnostic streaming inference contract implemented
// by both local CLI adapters (claude, agy, pi, codex) and OpenAI-compatible
// HTTP providers (OpenRouter, Cloudflare Workers AI, Gemini API, OpenAI, LM Studio).
type AIProvider interface {
	ID() string
	Kind() string
	StreamChat(ctx context.Context, req ChatRequest, emit func(api.StewardStreamChunk) error) error
	TestConnection(ctx context.Context, model string, ping bool) TestResult
}

// ProviderFactoryOptions injects HTTP client and CLI lookup overrides for tests.
type ProviderFactoryOptions struct {
	HTTPClient *http.Client
	LookPath   func(file string) (string, error)
	WorkDir    string
	// Timeout ends one answer of a CLI; zero means two minutes.
	Timeout time.Duration
	// PromptOnStdin gives the prompt to claude and pi on their stdin, not among the
	// arguments: there Linux ends one at 128 KB, and every process can read them.
	PromptOnStdin bool
}

// BuildProvider instantiates the matching AIProvider for cfg.
func BuildProvider(cfg ProviderConfig, opts ProviderFactoryOptions) (AIProvider, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.Kind)) {
	case api.ProviderKindCLI:
		return NewCLIProvider(cfg, opts), nil
	case api.ProviderKindOpenAI:
		return NewOpenAICompatProvider(cfg, opts.HTTPClient), nil
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedKind, cfg.Kind)
	}
}
