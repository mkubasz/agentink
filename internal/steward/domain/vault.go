package domain

import (
	"encoding/json"
	"errors"
	"fmt"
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
	Version             int               `json:"version"`
	Enabled             bool              `json:"enabled"`
	Name                string            `json:"name"`
	Language            string            `json:"language,omitempty"`
	ActiveProvider      string            `json:"active_provider"`
	PermissionMode      string            `json:"permission_mode"`
	MaxIterations       int               `json:"max_iterations"`
	MaxActiveMissions   int               `json:"max_active_missions,omitempty"`
	KnowledgeAutoEnrich bool              `json:"knowledge_auto_enrich,omitempty"`
	ProfileWorkflows    map[string]string `json:"profile_workflows,omitempty"`
	Temperature         float64           `json:"temperature"`
	SystemPrompt        string            `json:"system_prompt,omitempty"`
	Providers           []ProviderConfig  `json:"providers"`
	UpdatedAt           *time.Time        `json:"updated_at,omitempty"`
}

// Vault manages the Steward profile and agnostic AI provider configs in a
// dedicated 0600 JSON file outside events.jsonl so secrets never hit logs.
type Vault struct {
	path                string
	lookPath            func(string) (string, error)
	mu                  sync.RWMutex
	enabled             bool
	name                string
	language            string
	activeProvider      string
	permissionMode      string
	maxIterations       int
	maxActiveMissions   int
	knowledgeAutoEnrich bool
	profileWorkflows    map[string]string
	temperature         float64
	systemPrompt        string
	updatedAt           *time.Time
	order               []string
	providers           map[string]ProviderConfig
}

// OpenVault loads an existing 0600 Steward vault from path or initializes
// defaults in memory until the first save.
func OpenVault(path string, lookPath func(string) (string, error)) (*Vault, error) {
	if lookPath == nil {
		lookPath = defaultLookPath
	}

	v := &Vault{
		path:             path,
		lookPath:         lookPath,
		enabled:          true,
		name:             defaultStewardName,
		language:         LanguageEnglish,
		permissionMode:   PermissionAsk,
		maxIterations:    defaultMaxIterations,
		profileWorkflows: make(map[string]string),
		temperature:      defaultTemperature,
		providers:        make(map[string]ProviderConfig),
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

	if doc.MaxActiveMissions >= MinMaxActiveMissions && doc.MaxActiveMissions <= MaxMaxActiveMissions {
		v.maxActiveMissions = doc.MaxActiveMissions
	}

	v.knowledgeAutoEnrich = doc.KnowledgeAutoEnrich

	if len(doc.ProfileWorkflows) > 0 {
		v.profileWorkflows = normalizeProfileWorkflows(doc.ProfileWorkflows)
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
			// A stored builtin that is no longer in the catalog was retired.
			if saved.Builtin {
				continue
			}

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
	for _, id := range []string{"claude-cli", "agy-cli", "pi-cli", "codex-cli"} {
		if p, ok := v.providers[id]; ok && p.Binary != "" {
			if _, err := v.lookPath(p.Binary); err == nil {
				return id
			}
		}
	}

	return "openrouter"
}

func defaultLookPath(bin string) (string, error) {
	if resolved, err := exec.LookPath(bin); err == nil {
		return resolved, nil
	}

	if strings.ContainsRune(bin, os.PathSeparator) {
		return "", exec.ErrNotFound
	}

	var candidates []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".pi", "agent", "bin", bin),
			filepath.Join(home, ".local", "bin", bin),
			filepath.Join(home, ".claude", "local", bin),
		)
	}

	candidates = append(candidates,
		filepath.Join("/opt/homebrew/bin", bin),
		filepath.Join("/usr/local/bin", bin),
	)

	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return c, nil
		}
	}

	return "", exec.ErrNotFound
}

// Public returns the masked public profile configuration and provider catalog.
func (v *Vault) Public() api.StewardConfigPublic {
	v.mu.RLock()
	defer v.mu.RUnlock()

	return v.publicLocked()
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

// Temperature returns the configured default sampling temperature.
func (v *Vault) Temperature() float64 {
	v.mu.RLock()
	defer v.mu.RUnlock()

	return v.temperature
}

// Language returns the configured profile UI/Steward language ("en" or "pl").
func (v *Vault) Language() string {
	v.mu.RLock()
	defer v.mu.RUnlock()

	return v.language
}

// MaxActiveMissions returns the profile override for concurrent active missions
// (0 when unset, meaning the hub startup flag/env default applies).
func (v *Vault) MaxActiveMissions() int {
	v.mu.RLock()
	defer v.mu.RUnlock()

	return v.maxActiveMissions
}

// KnowledgeAutoEnrich reports whether background Knowledge Graph enrichment
// after finished missions and completed specs is enabled (default false).
func (v *Vault) KnowledgeAutoEnrich() bool {
	v.mu.RLock()
	defer v.mu.RUnlock()

	return v.knowledgeAutoEnrich
}

// ProfileWorkflows returns a copy of per-profile default workflow preset overrides.
func (v *Vault) ProfileWorkflows() map[string]string {
	v.mu.RLock()
	defer v.mu.RUnlock()

	return cloneStringMap(v.profileWorkflows)
}

// UpdateConfig updates top-level Steward profile settings and persists atomically.
func (v *Vault) UpdateConfig(req api.UpdateStewardConfigRequest, now time.Time) (api.StewardConfigPublic, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	snap := v.snapshotLocked()

	if err := v.applyConfigValidatedLocked(req); err != nil {
		v.restoreLocked(snap)

		return api.StewardConfigPublic{}, err
	}

	v.applyConfigOptionsLocked(req, now)

	if err := v.persistLocked(); err != nil {
		v.restoreLocked(snap)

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

	if req.MaxActiveMissions != nil {
		n := *req.MaxActiveMissions
		if n < MinMaxActiveMissions || n > MaxMaxActiveMissions {
			return fmt.Errorf("%w (got %d)", ErrInvalidMaxActiveMissions, n)
		}

		v.maxActiveMissions = n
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

	if req.KnowledgeAutoEnrich != nil {
		v.knowledgeAutoEnrich = *req.KnowledgeAutoEnrich
	}

	if req.ProfileWorkflows != nil {
		v.mergeProfileWorkflowsLocked(req.ProfileWorkflows)
	}

	ts := now.UTC()
	v.updatedAt = &ts
}

// mergeProfileWorkflowsLocked applies profile-to-workflow bindings: an empty
// workflow ID unbinds the profile and malformed IDs are ignored.
func (v *Vault) mergeProfileWorkflowsLocked(bindings map[string]string) {
	if v.profileWorkflows == nil {
		v.profileWorkflows = make(map[string]string)
	}

	for rawProf, rawWF := range bindings {
		prof := strings.TrimSpace(strings.ToLower(rawProf))
		if !providerIDRe.MatchString(prof) {
			continue
		}

		wfID := strings.TrimSpace(strings.ToLower(rawWF))
		if wfID == "" {
			delete(v.profileWorkflows, prof)

			continue
		}

		if providerIDRe.MatchString(wfID) {
			v.profileWorkflows[prof] = wfID
		}
	}
}

// UpsertProvider updates a built-in provider or creates/updates a custom provider.
func (v *Vault) UpsertProvider(id string, req api.UpsertStewardProviderRequest, now time.Time) (api.StewardProviderPublic, error) {
	id = strings.TrimSpace(strings.ToLower(id))
	if !providerIDRe.MatchString(id) {
		return api.StewardProviderPublic{}, fmt.Errorf("%w: %q", ErrBadProviderID, id)
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	snap := v.snapshotLocked()

	cur, exists := v.providers[id]
	if exists {
		cur = cloneProvider(cur)
	} else {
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
		v.restoreLocked(snap)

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

	snap := v.snapshotLocked()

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

	if err := v.persistLocked(); err != nil {
		v.restoreLocked(snap)

		return err
	}

	return nil
}

type vaultSnapshot struct {
	enabled             bool
	name                string
	language            string
	activeProvider      string
	permissionMode      string
	maxIterations       int
	maxActiveMissions   int
	knowledgeAutoEnrich bool
	profileWorkflows    map[string]string
	temperature         float64
	systemPrompt        string
	updatedAt           *time.Time
	order               []string
	providers           map[string]ProviderConfig
}

func (v *Vault) snapshotLocked() vaultSnapshot {
	providers := make(map[string]ProviderConfig, len(v.providers))
	for id, p := range v.providers {
		providers[id] = cloneProvider(p)
	}

	workflows := cloneStringMap(v.profileWorkflows)
	if workflows == nil {
		workflows = make(map[string]string)
	}

	return vaultSnapshot{
		enabled:             v.enabled,
		name:                v.name,
		language:            v.language,
		activeProvider:      v.activeProvider,
		permissionMode:      v.permissionMode,
		maxIterations:       v.maxIterations,
		maxActiveMissions:   v.maxActiveMissions,
		knowledgeAutoEnrich: v.knowledgeAutoEnrich,
		profileWorkflows:    workflows,
		temperature:         v.temperature,
		systemPrompt:        v.systemPrompt,
		updatedAt:           cloneTime(v.updatedAt),
		order:               append([]string(nil), v.order...),
		providers:           providers,
	}
}

func (v *Vault) restoreLocked(s vaultSnapshot) {
	v.enabled = s.enabled
	v.name = s.name
	v.language = s.language
	v.activeProvider = s.activeProvider
	v.permissionMode = s.permissionMode
	v.maxIterations = s.maxIterations
	v.maxActiveMissions = s.maxActiveMissions
	v.knowledgeAutoEnrich = s.knowledgeAutoEnrich
	v.profileWorkflows = s.profileWorkflows
	v.temperature = s.temperature
	v.systemPrompt = s.systemPrompt
	v.updatedAt = s.updatedAt
	v.order = s.order
	v.providers = s.providers
}

func (v *Vault) publicLocked() api.StewardConfigPublic {
	providers := make([]api.StewardProviderPublic, 0, len(v.order))
	for _, id := range v.order {
		if p, ok := v.providers[id]; ok {
			providers = append(providers, v.toPublicProvider(p))
		}
	}

	return api.StewardConfigPublic{
		Enabled:             v.enabled,
		Name:                v.name,
		Language:            v.language,
		ActiveProvider:      v.activeProvider,
		PermissionMode:      v.permissionMode,
		MaxIterations:       v.maxIterations,
		MaxActiveMissions:   v.maxActiveMissions,
		KnowledgeAutoEnrich: v.knowledgeAutoEnrich,
		ProfileWorkflows:    cloneStringMap(v.profileWorkflows),
		Temperature:         v.temperature,
		SystemPrompt:        v.systemPrompt,
		Providers:           providers,
		UpdatedAt:           cloneTime(v.updatedAt),
	}
}

func (v *Vault) persistLocked() error {
	if strings.TrimSpace(v.path) == "" {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(v.path), dirPerm); err != nil {
		return fmt.Errorf("steward: mkdir vault dir: %w", err)
	}

	doc := storedStewardConfig{
		Version:             1,
		Enabled:             v.enabled,
		Name:                v.name,
		Language:            v.language,
		ActiveProvider:      v.activeProvider,
		PermissionMode:      v.permissionMode,
		MaxIterations:       v.maxIterations,
		MaxActiveMissions:   v.maxActiveMissions,
		KnowledgeAutoEnrich: v.knowledgeAutoEnrich,
		ProfileWorkflows:    cloneStringMap(v.profileWorkflows),
		Temperature:         v.temperature,
		SystemPrompt:        v.systemPrompt,
		Providers:           make([]ProviderConfig, 0, len(v.order)),
		UpdatedAt:           cloneTime(v.updatedAt),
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

	return writeFileAtomic0600(v.path, raw)
}

func writeFileAtomic0600(path string, raw []byte) error {
	dir := filepath.Dir(path)

	f, err := os.CreateTemp(dir, ".steward-*.tmp")
	if err != nil {
		return fmt.Errorf("steward: create vault tmp: %w", err)
	}

	tmp := f.Name()
	cleanup := true

	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()

	if _, err := f.Write(raw); err != nil {
		_ = f.Close()

		return fmt.Errorf("steward: write vault tmp: %w", err)
	}

	if err := f.Sync(); err != nil {
		_ = f.Close()

		return fmt.Errorf("steward: sync vault tmp: %w", err)
	}

	if err := f.Close(); err != nil {
		return fmt.Errorf("steward: close vault tmp: %w", err)
	}

	if err := os.Chmod(tmp, vaultPerm); err != nil {
		return fmt.Errorf("steward: chmod vault: %w", err)
	}

	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("steward: rename vault: %w", err)
	}

	cleanup = false

	return nil
}

func normalizeProfileWorkflows(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))

	for k, val := range in {
		prof := strings.TrimSpace(strings.ToLower(k))
		wf := strings.TrimSpace(strings.ToLower(val))

		if providerIDRe.MatchString(prof) && providerIDRe.MatchString(wf) {
			out[prof] = wf
		}
	}

	return out
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}

	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}

	return out
}
