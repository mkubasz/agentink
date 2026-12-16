package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	defaultStewardName   = "Estate Steward"
	legacyStewardName    = "Zarządca Włości"
	defaultMaxIterations = 15
	minMaxIterations     = 1
	maxMaxIterations     = 30
	defaultTemperature   = 0.2
	maxSystemPromptBytes = 12000
	modelGeminiFlashLite = "gemini-2.5-flash-lite"
	vaultPerm            = os.FileMode(0o600)
	dirPerm              = os.FileMode(0o700)
)

var (
	providerIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,47}$`)
	envNameRe    = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
)

type storedStewardConfig struct {
	Version        int              `json:"version"`
	Enabled        bool             `json:"enabled"`
	Name           string           `json:"name"`
	Language       string           `json:"language,omitempty"`
	ActiveProvider string           `json:"active_provider"`
	PermissionMode string           `json:"permission_mode"`
	MaxIterations  int              `json:"max_iterations"`
	Temperature    float64          `json:"temperature"`
	SystemPrompt   string           `json:"system_prompt,omitempty"`
	Providers      []ProviderConfig `json:"providers"`
	UpdatedAt      *time.Time       `json:"updated_at,omitempty"`
}

// Vault manages the Steward profile and agnostic AI provider configs in a
// dedicated 0600 JSON file outside events.jsonl so secrets never hit logs.
type Vault struct {
	path           string
	lookPath       func(string) (string, error)
	mu             sync.RWMutex
	enabled        bool
	name           string
	language       string
	activeProvider string
	permissionMode string
	maxIterations  int
	temperature    float64
	systemPrompt   string
	updatedAt      *time.Time
	order          []string
	providers      map[string]ProviderConfig
}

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

// OpenVault loads an existing 0600 Steward vault from path or initializes
// defaults in memory until the first save.
func OpenVault(path string, lookPath func(string) (string, error)) (*Vault, error) {
	if lookPath == nil {
		lookPath = exec.LookPath
	}

	v := &Vault{
		path:           path,
		lookPath:       lookPath,
		enabled:        true,
		name:           defaultStewardName,
		language:       LanguageEnglish,
		permissionMode: PermissionAsk,
		maxIterations:  defaultMaxIterations,
		temperature:    defaultTemperature,
		providers:      make(map[string]ProviderConfig),
	}

	for _, def := range DefaultProviders() {
		v.order = append(v.order, def.ID)
		v.providers[def.ID] = cloneProvider(def)
	}

	v.activeProvider = v.pickInitialProvider()

	if strings.TrimSpace(path) == "" {
		return v, nil
	}

	raw, err := os.ReadFile(path) //nolint:gosec // operator-configured hub data dir path
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return v, nil
		}

		return nil, fmt.Errorf("steward: read vault: %w", err)
	}

	var doc storedStewardConfig
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadConfigDocument, err)
	}

	v.applyStoredDocument(doc)

	return v, nil
}

func (v *Vault) applyStoredDocument(doc storedStewardConfig) {
	v.enabled = doc.Enabled
	v.applyStoredIdentity(doc)
	v.applyStoredTuning(doc)
	v.applyStoredProviders(doc.Providers, doc.ActiveProvider)
}

func (v *Vault) applyStoredIdentity(doc storedStewardConfig) {
	lang := strings.TrimSpace(strings.ToLower(doc.Language))
	if lang == LanguageEnglish || lang == LanguagePolish {
		v.language = lang
	}

	if name := strings.TrimSpace(doc.Name); name != "" {
		// Migrate legacy pre-i18n Polish default name to English default.
		if lang == "" && name == legacyStewardName {
			v.name = defaultStewardName
		} else {
			v.name = name
		}
	}
}

func (v *Vault) applyStoredTuning(doc storedStewardConfig) {
	if doc.PermissionMode == PermissionAsk || doc.PermissionMode == PermissionAutonomous {
		v.permissionMode = doc.PermissionMode
	}

	if doc.MaxIterations >= minMaxIterations && doc.MaxIterations <= maxMaxIterations {
		v.maxIterations = doc.MaxIterations
	}

	if doc.Temperature >= 0 && doc.Temperature <= 2 {
		v.temperature = doc.Temperature
	}

	v.systemPrompt = strings.TrimSpace(doc.SystemPrompt)
	v.updatedAt = cloneTime(doc.UpdatedAt)
}

func (v *Vault) applyStoredProviders(savedProviders []ProviderConfig, activeProvider string) {
	for _, saved := range savedProviders {
		id := strings.TrimSpace(strings.ToLower(saved.ID))
		if !providerIDRe.MatchString(id) {
			continue
		}

		saved.ID = id
		if existing, ok := v.providers[id]; ok {
			v.providers[id] = mergeBuiltinProvider(existing, saved)
		} else {
			saved.Builtin = false

			v.order = append(v.order, id)
			v.providers[id] = cloneProvider(saved)
		}
	}

	if active := strings.TrimSpace(strings.ToLower(activeProvider)); active != "" {
		if _, ok := v.providers[active]; ok {
			v.activeProvider = active
		}
	}
}

func (v *Vault) pickInitialProvider() string {
	for _, id := range []string{"claude-cli", "agy-cli", "codex-cli", "gemini-cli"} {
		if p, ok := v.providers[id]; ok && p.Binary != "" {
			if _, err := v.lookPath(p.Binary); err == nil {
				return id
			}
		}
	}

	return "openrouter"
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

// Public returns the masked public profile configuration and provider catalog.
func (v *Vault) Public() api.StewardConfigPublic {
	v.mu.RLock()
	defer v.mu.RUnlock()

	providers := make([]api.StewardProviderPublic, 0, len(v.order))
	for _, id := range v.order {
		if p, ok := v.providers[id]; ok {
			providers = append(providers, v.toPublicProvider(p))
		}
	}

	return api.StewardConfigPublic{
		Enabled:        v.enabled,
		Name:           v.name,
		Language:       v.language,
		ActiveProvider: v.activeProvider,
		PermissionMode: v.permissionMode,
		MaxIterations:  v.maxIterations,
		Temperature:    v.temperature,
		SystemPrompt:   v.systemPrompt,
		Providers:      providers,
		UpdatedAt:      cloneTime(v.updatedAt),
	}
}

// ResolveProvider returns the raw ProviderConfig (including secret APIKey) for
// inference execution. Empty id resolves the active provider.
func (v *Vault) ResolveProvider(id string) (ProviderConfig, bool, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	target := strings.TrimSpace(strings.ToLower(id))
	if target == "" {
		target = v.activeProvider
	}

	p, ok := v.providers[target]
	if !ok {
		return ProviderConfig{}, v.enabled, fmt.Errorf("%w: %q", ErrProviderUnknown, target)
	}

	return cloneProvider(p), v.enabled, nil
}

// SystemPrompt returns the configured owner persona instructions.
func (v *Vault) SystemPrompt() string {
	v.mu.RLock()
	defer v.mu.RUnlock()

	return v.systemPrompt
}

// Language returns the configured profile UI/Steward language ("en" or "pl").
func (v *Vault) Language() string {
	v.mu.RLock()
	defer v.mu.RUnlock()

	return v.language
}

// UpdateConfig updates top-level Steward profile settings and persists atomically.
func (v *Vault) UpdateConfig(req api.UpdateStewardConfigRequest, now time.Time) (api.StewardConfigPublic, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if err := v.applyConfigValidatedLocked(req); err != nil {
		return api.StewardConfigPublic{}, err
	}

	v.applyConfigOptionsLocked(req, now)

	if err := v.persistLocked(); err != nil {
		return api.StewardConfigPublic{}, err
	}

	return v.publicLocked(), nil
}

func (v *Vault) applyConfigValidatedLocked(req api.UpdateStewardConfigRequest) error {
	if req.PermissionMode != nil {
		mode := strings.TrimSpace(strings.ToLower(*req.PermissionMode))
		if mode != PermissionAsk && mode != PermissionAutonomous {
			return fmt.Errorf("%w: %q", ErrInvalidPermMode, mode)
		}

		v.permissionMode = mode
	}

	if req.Language != nil {
		lang := strings.TrimSpace(strings.ToLower(*req.Language))
		if lang != LanguageEnglish && lang != LanguagePolish {
			return fmt.Errorf("%w: %q", ErrInvalidLanguage, lang)
		}

		v.language = lang
	}

	if req.ActiveProvider != nil {
		id := strings.TrimSpace(strings.ToLower(*req.ActiveProvider))
		if _, ok := v.providers[id]; !ok {
			return fmt.Errorf("%w: %q", ErrProviderUnknown, id)
		}

		v.activeProvider = id
	}

	return nil
}

func (v *Vault) applyConfigOptionsLocked(req api.UpdateStewardConfigRequest, now time.Time) {
	if req.Enabled != nil {
		v.enabled = *req.Enabled
	}

	if req.Name != nil {
		if name := strings.TrimSpace(*req.Name); name != "" {
			v.name = name
		}
	}

	if req.MaxIterations != nil {
		v.maxIterations = max(minMaxIterations, min(maxMaxIterations, *req.MaxIterations))
	}

	if req.Temperature != nil {
		v.temperature = max(0.0, min(2.0, *req.Temperature))
	}

	if req.SystemPrompt != nil {
		sp := strings.TrimSpace(*req.SystemPrompt)
		if len(sp) > maxSystemPromptBytes {
			sp = sp[:maxSystemPromptBytes]
		}

		v.systemPrompt = sp
	}

	ts := now.UTC()
	v.updatedAt = &ts
}

// UpsertProvider updates a built-in provider or creates/updates a custom provider.
func (v *Vault) UpsertProvider(id string, req api.UpsertStewardProviderRequest, now time.Time) (api.StewardProviderPublic, error) {
	id = strings.TrimSpace(strings.ToLower(id))
	if !providerIDRe.MatchString(id) {
		return api.StewardProviderPublic{}, fmt.Errorf("%w: %q", ErrBadProviderID, id)
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	cur, exists := v.providers[id]
	if !exists {
		kind := strings.TrimSpace(strings.ToLower(req.Kind))
		if kind == "" {
			kind = api.ProviderKindOpenAI
		}

		if kind != api.ProviderKindCLI && kind != api.ProviderKindOpenAI {
			return api.StewardProviderPublic{}, fmt.Errorf("%w: %q", ErrInvalidKind, kind)
		}

		cur = ProviderConfig{
			ID:      id,
			Label:   id,
			Kind:    kind,
			Enabled: true,
			Builtin: false,
		}
	}

	if err := applyProviderPatch(&cur, req, now); err != nil {
		return api.StewardProviderPublic{}, err
	}

	if !exists {
		v.order = append(v.order, id)
	}

	v.providers[id] = cur

	if err := v.persistLocked(); err != nil {
		return api.StewardProviderPublic{}, err
	}

	return v.toPublicProvider(cur), nil
}

// DeleteProvider deletes a custom provider. Built-in providers are protected.
func (v *Vault) DeleteProvider(id string) error {
	id = strings.TrimSpace(strings.ToLower(id))

	v.mu.Lock()
	defer v.mu.Unlock()

	cur, ok := v.providers[id]
	if !ok {
		return fmt.Errorf("%w: %q", ErrProviderUnknown, id)
	}

	if cur.Builtin {
		return fmt.Errorf("%w: %q", ErrBuiltinProtected, id)
	}

	delete(v.providers, id)

	next := make([]string, 0, len(v.order))
	for _, oid := range v.order {
		if oid != id {
			next = append(next, oid)
		}
	}

	v.order = next

	if v.activeProvider == id {
		v.activeProvider = v.pickInitialProvider()
	}

	return v.persistLocked()
}

func applyProviderPatch(cur *ProviderConfig, req api.UpsertStewardProviderRequest, now time.Time) error {
	if err := patchProviderIdentity(cur, req); err != nil {
		return err
	}

	if err := patchProviderCLI(cur, req); err != nil {
		return err
	}

	if err := patchProviderHTTPAndModel(cur, req); err != nil {
		return err
	}

	patchProviderCollections(cur, req)

	if req.Enabled != nil {
		cur.Enabled = *req.Enabled
	}

	ts := now.UTC()
	cur.UpdatedAt = &ts

	return nil
}

func patchProviderIdentity(cur *ProviderConfig, req api.UpsertStewardProviderRequest) error {
	if lbl := strings.TrimSpace(req.Label); lbl != "" {
		cur.Label = lbl
	}

	if req.Description != "" {
		cur.Description = strings.TrimSpace(req.Description)
	}

	if !cur.Builtin && strings.TrimSpace(req.Kind) != "" {
		k := strings.TrimSpace(strings.ToLower(req.Kind))
		if k != api.ProviderKindCLI && k != api.ProviderKindOpenAI {
			return fmt.Errorf("%w: %q", ErrInvalidKind, k)
		}

		cur.Kind = k
	}

	if d := strings.TrimSpace(strings.ToLower(req.CLIDialect)); d != "" {
		cur.CLIDialect = d
	}

	return nil
}

func patchProviderCLI(cur *ProviderConfig, req api.UpsertStewardProviderRequest) error {
	if bin := strings.TrimSpace(req.Binary); bin != "" {
		if err := validateSafeArg(bin); err != nil {
			return err
		}

		cur.Binary = bin
	}

	if req.ConfigDir != nil {
		dir := strings.TrimSpace(*req.ConfigDir)
		if err := validateSafeArg(dir); err != nil {
			return err
		}

		cur.ConfigDir = dir
	}

	if req.SettingsFile != nil {
		sf := strings.TrimSpace(*req.SettingsFile)
		if err := validateSafeArg(sf); err != nil {
			return err
		}

		cur.SettingsFile = sf
	}

	if req.ExtraArgs != nil {
		clean := make([]string, 0, len(req.ExtraArgs))
		for _, a := range req.ExtraArgs {
			a = strings.TrimSpace(a)
			if a == "" {
				continue
			}

			if err := validateSafeArg(a); err != nil {
				return err
			}

			clean = append(clean, a)
		}

		cur.ExtraArgs = clean
	}

	return nil
}

func patchProviderHTTPAndModel(cur *ProviderConfig, req api.UpsertStewardProviderRequest) error {
	if req.BaseURL != nil {
		bu := strings.TrimSpace(*req.BaseURL)
		if bu != "" {
			if err := validateBaseURL(bu); err != nil {
				return err
			}
		}

		cur.BaseURL = bu
	}

	if req.AccountID != nil {
		cur.AccountID = strings.TrimSpace(*req.AccountID)
	}

	if req.APIKey != nil {
		cur.APIKey = strings.TrimSpace(*req.APIKey)
	}

	if req.Model != nil {
		m := strings.TrimSpace(*req.Model)
		if err := validateSafeArg(m); err != nil {
			return err
		}

		cur.Model = m
	}

	if req.Effort != nil {
		eff := strings.TrimSpace(*req.Effort)
		if err := validateSafeArg(eff); err != nil {
			return err
		}

		cur.Effort = eff
	}

	return nil
}

func patchProviderCollections(cur *ProviderConfig, req api.UpsertStewardProviderRequest) {
	if req.Models != nil {
		cleanModels := make([]string, 0, len(req.Models))
		for _, m := range req.Models {
			m = strings.TrimSpace(m)
			if m != "" {
				cleanModels = append(cleanModels, m)
			}
		}

		cur.Models = cleanModels
	}

	if req.Env != nil {
		cleanEnv := make(map[string]string, len(req.Env))
		for k, val := range req.Env {
			ck := strings.TrimSpace(k)
			if ck == "" || !envNameRe.MatchString(ck) {
				continue
			}

			cleanEnv[ck] = strings.TrimSpace(val)
		}

		cur.Env = cleanEnv
	}
}

func validateBaseURL(raw string) error {
	// Allow {account_id} placeholder for Cloudflare Workers AI template URLs.
	candidate := strings.ReplaceAll(raw, "{account_id}", "account-placeholder")

	u, err := url.Parse(candidate)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%w: %q", ErrBadBaseURL, raw)
	}

	return nil
}

func validateSafeArg(val string) error {
	for _, r := range val {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w: control character", ErrBadArg)
		}
	}

	if strings.Contains(strings.ToLower(val), "--dangerously-skip-permissions") {
		return fmt.Errorf("%w: --dangerously-skip-permissions not allowed for steward", ErrBadArg)
	}

	return nil
}

func (v *Vault) publicLocked() api.StewardConfigPublic {
	providers := make([]api.StewardProviderPublic, 0, len(v.order))
	for _, id := range v.order {
		if p, ok := v.providers[id]; ok {
			providers = append(providers, v.toPublicProvider(p))
		}
	}

	return api.StewardConfigPublic{
		Enabled:        v.enabled,
		Name:           v.name,
		Language:       v.language,
		ActiveProvider: v.activeProvider,
		PermissionMode: v.permissionMode,
		MaxIterations:  v.maxIterations,
		Temperature:    v.temperature,
		SystemPrompt:   v.systemPrompt,
		Providers:      providers,
		UpdatedAt:      cloneTime(v.updatedAt),
	}
}

func (v *Vault) toPublicProvider(p ProviderConfig) api.StewardProviderPublic {
	avail, hint := v.probeAvailability(p)

	var envCopy map[string]string
	if len(p.Env) > 0 {
		envCopy = make(map[string]string, len(p.Env))
		maps.Copy(envCopy, p.Env)
	}

	return api.StewardProviderPublic{
		ID:           p.ID,
		Label:        p.Label,
		Kind:         p.Kind,
		CLIDialect:   p.CLIDialect,
		Description:  p.Description,
		Binary:       p.Binary,
		ConfigDir:    p.ConfigDir,
		SettingsFile: p.SettingsFile,
		ExtraArgs:    append([]string(nil), p.ExtraArgs...),
		BaseURL:      p.BaseURL,
		AccountID:    p.AccountID,
		HasAPIKey:    p.APIKey != "",
		APIKeyHint:   MaskSecret(p.APIKey),
		Model:        p.Model,
		Effort:       p.Effort,
		Models:       append([]string(nil), p.Models...),
		Env:          envCopy,
		Enabled:      p.Enabled,
		Builtin:      p.Builtin,
		Available:    avail,
		StatusHint:   hint,
		UpdatedAt:    cloneTime(p.UpdatedAt),
	}
}

func (v *Vault) probeAvailability(p ProviderConfig) (bool, string) {
	if !p.Enabled {
		return false, "disabled"
	}

	if p.Kind == api.ProviderKindCLI {
		if strings.TrimSpace(p.Binary) == "" {
			return false, "no binary configured"
		}

		if resolved, err := v.lookPath(p.Binary); err == nil {
			return true, "CLI ready (" + filepath.Base(resolved) + ")"
		}

		return false, "CLI binary not found on PATH"
	}

	bu := strings.TrimSpace(p.BaseURL)
	if bu == "" {
		return false, "Base URL required"
	}

	if strings.Contains(bu, "{account_id}") && strings.TrimSpace(p.AccountID) == "" {
		return false, "Cloudflare Account ID required"
	}

	if isLocalEndpoint(bu) {
		return true, "Local endpoint ready"
	}

	if strings.TrimSpace(p.APIKey) == "" {
		return false, "API key required"
	}

	return true, "API key configured"
}

func isLocalEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}

	h := strings.ToLower(u.Hostname())

	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func (v *Vault) persistLocked() error {
	if strings.TrimSpace(v.path) == "" {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(v.path), dirPerm); err != nil {
		return fmt.Errorf("steward: mkdir vault dir: %w", err)
	}

	doc := storedStewardConfig{
		Version:        1,
		Enabled:        v.enabled,
		Name:           v.name,
		Language:       v.language,
		ActiveProvider: v.activeProvider,
		PermissionMode: v.permissionMode,
		MaxIterations:  v.maxIterations,
		Temperature:    v.temperature,
		SystemPrompt:   v.systemPrompt,
		Providers:      make([]ProviderConfig, 0, len(v.order)),
		UpdatedAt:      cloneTime(v.updatedAt),
	}

	for _, id := range v.order {
		if p, ok := v.providers[id]; ok {
			doc.Providers = append(doc.Providers, cloneProvider(p))
		}
	}

	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("steward: marshal vault: %w", err)
	}

	tmp := v.path + ".tmp"
	if err := os.WriteFile(tmp, raw, vaultPerm); err != nil {
		return fmt.Errorf("steward: write vault tmp: %w", err)
	}

	if err := os.Chmod(tmp, vaultPerm); err != nil {
		_ = os.Remove(tmp)

		return fmt.Errorf("steward: chmod vault: %w", err)
	}

	if err := os.Rename(tmp, v.path); err != nil {
		_ = os.Remove(tmp)

		return fmt.Errorf("steward: rename vault: %w", err)
	}

	return nil
}

// MaskSecret returns a non-reversible hint for a stored API key.
func MaskSecret(secret string) string {
	s := strings.TrimSpace(secret)
	if s == "" {
		return ""
	}

	if len(s) <= 4 {
		return "••••"
	}

	return "••••" + s[len(s)-4:]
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
