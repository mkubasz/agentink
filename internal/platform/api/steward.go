package api

import (
	"encoding/json"
	"time"
)

// StewardProviderKind identifies how an AI provider executes inference.
const (
	ProviderKindCLI    = "cli"
	ProviderKindOpenAI = "openai"
)

// StewardProviderPublic describes an agnostic AI provider with secrets masked.
type StewardProviderPublic struct {
	ID           string            `json:"id"`
	Label        string            `json:"label"`
	Kind         string            `json:"kind"`                  // "cli" | "openai"
	CLIDialect   string            `json:"cli_dialect,omitempty"` // "claude" | "agy" | "pi" | "codex" | "generic"
	Description  string            `json:"description,omitempty"`
	Binary       string            `json:"binary,omitempty"`
	ConfigDir    string            `json:"config_dir,omitempty"`
	SettingsFile string            `json:"settings_file,omitempty"`
	ExtraArgs    []string          `json:"extra_args,omitempty"`
	BaseURL      string            `json:"base_url,omitempty"`
	AccountID    string            `json:"account_id,omitempty"`
	HasAPIKey    bool              `json:"has_api_key"`
	APIKeyHint   string            `json:"api_key_hint,omitempty"`
	Model        string            `json:"model"`
	Effort       string            `json:"effort,omitempty"`
	Models       []string          `json:"models,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	Enabled      bool              `json:"enabled"`
	Builtin      bool              `json:"builtin"`
	Available    bool              `json:"available"`
	StatusHint   string            `json:"status_hint,omitempty"`
	UpdatedAt    *time.Time        `json:"updated_at,omitempty"`
}

// StewardConfigPublic is GET /v1/steward/config (all secrets masked).
type StewardConfigPublic struct {
	Enabled             bool                    `json:"enabled"`
	Name                string                  `json:"name"`
	Language            string                  `json:"language"` // "en" | "pl"
	ActiveProvider      string                  `json:"active_provider"`
	PermissionMode      string                  `json:"permission_mode"` // "ask" | "autonomous"
	MaxIterations       int                     `json:"max_iterations"`
	MaxActiveMissions   int                     `json:"max_active_missions,omitempty"`
	KnowledgeAutoEnrich bool                    `json:"knowledge_auto_enrich"`
	ProfileWorkflows    map[string]string       `json:"profile_workflows,omitempty"`
	Temperature         float64                 `json:"temperature"`
	SystemPrompt        string                  `json:"system_prompt,omitempty"`
	Providers           []StewardProviderPublic `json:"providers"`
	UpdatedAt           *time.Time              `json:"updated_at,omitempty"`
}

// UpdateStewardConfigRequest is PUT /v1/steward/config.
type UpdateStewardConfigRequest struct {
	Enabled             *bool             `json:"enabled,omitempty"`
	Name                *string           `json:"name,omitempty"`
	Language            *string           `json:"language,omitempty"`
	ActiveProvider      *string           `json:"active_provider,omitempty"`
	PermissionMode      *string           `json:"permission_mode,omitempty"`
	MaxIterations       *int              `json:"max_iterations,omitempty"`
	MaxActiveMissions   *int              `json:"max_active_missions,omitempty"`
	KnowledgeAutoEnrich *bool             `json:"knowledge_auto_enrich,omitempty"`
	ProfileWorkflows    map[string]string `json:"profile_workflows,omitempty"`
	Temperature         *float64          `json:"temperature,omitempty"`
	SystemPrompt        *string           `json:"system_prompt,omitempty"`
}

// UpsertStewardProviderRequest is PUT /v1/steward/providers/{id}.
type UpsertStewardProviderRequest struct {
	Label        string            `json:"label,omitempty"`
	Kind         string            `json:"kind,omitempty"`
	CLIDialect   string            `json:"cli_dialect,omitempty"`
	Description  string            `json:"description,omitempty"`
	Binary       string            `json:"binary,omitempty"`
	ConfigDir    *string           `json:"config_dir,omitempty"`
	SettingsFile *string           `json:"settings_file,omitempty"`
	ExtraArgs    []string          `json:"extra_args,omitempty"`
	BaseURL      *string           `json:"base_url,omitempty"`
	AccountID    *string           `json:"account_id,omitempty"`
	APIKey       *string           `json:"api_key,omitempty"`
	Model        *string           `json:"model,omitempty"`
	Effort       *string           `json:"effort,omitempty"`
	Models       []string          `json:"models,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	Enabled      *bool             `json:"enabled,omitempty"`
}

// StewardTestRequest is POST /v1/steward/test.
type StewardTestRequest struct {
	ProviderID string `json:"provider_id,omitempty"`
	Model      string `json:"model,omitempty"`
	Ping       bool   `json:"ping,omitempty"`
}

// StewardTestResponse is returned by POST /v1/steward/test.
type StewardTestResponse struct {
	OK         bool   `json:"ok"`
	ProviderID string `json:"provider_id"`
	Kind       string `json:"kind"`
	Model      string `json:"model"`
	LatencyMS  int64  `json:"latency_ms"`
	Message    string `json:"message"`
}

// StewardToolCall represents one structured tool invocation.
type StewardToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// StewardMessage is one normalized conversation message for POST /v1/steward/chat.
type StewardMessage struct {
	Role       string            `json:"role"` // "user" | "assistant" | "tool"
	Content    string            `json:"content"`
	ToolCalls  []StewardToolCall `json:"tool_calls,omitempty"`
	ToolCallID string            `json:"tool_call_id,omitempty"`
}

// StewardToolSchema describes a JSON-Schema function tool passed to the model.
type StewardToolSchema struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// StewardChatRequest is POST /v1/steward/chat (SSE stream).
type StewardChatRequest struct {
	SessionID     string              `json:"session_id,omitempty"`
	ProviderID    string              `json:"provider_id,omitempty"`
	Model         string              `json:"model,omitempty"`
	Effort        string              `json:"effort,omitempty"`
	SystemPrompt  string              `json:"system_prompt,omitempty"`
	Temperature   *float64            `json:"temperature,omitempty"`
	Messages      []StewardMessage    `json:"messages"`
	DeltaMessages []StewardMessage    `json:"delta_messages,omitempty"`
	Tools         []StewardToolSchema `json:"tools,omitempty"`
}

// StewardStreamChunk is one normalized SSE event emitted by POST /v1/steward/chat.
type StewardStreamChunk struct {
	Type        string           `json:"type"` // "text_delta" | "thinking_delta" | "tool_use_start" | "tool_use_end" | "done" | "error"
	Text        string           `json:"text,omitempty"`
	ToolCall    *StewardToolCall `json:"tool_call,omitempty"`
	Error       string           `json:"error,omitempty"`
	SessionMode string           `json:"session_mode,omitempty"` // "warm" | "oneshot"
}

// StewardSessionCloseResponse is returned by POST /v1/steward/sessions/{id}/close.
type StewardSessionCloseResponse struct {
	Closed    bool   `json:"closed"`
	SessionID string `json:"session_id"`
}
