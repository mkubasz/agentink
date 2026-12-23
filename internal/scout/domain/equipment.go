// Package domain holds the pure domain model, event-sourced projections,
// Scholar plan synthesis, and local 0600 equipment vault for Scout research
// expeditions.
package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Equipment domain sentinel errors.
var (
	ErrBadEquipmentID   = errors.New("scout: invalid equipment id (use lowercase letters, digits, hyphens)")
	ErrBadEnvVarName    = errors.New("scout: invalid env_var name (use uppercase ASCII letters, digits, underscore)")
	ErrEquipmentUnknown = errors.New("scout: equipment item not found")
	ErrBuiltinProtected = errors.New("scout: built-in equipment cannot be deleted (disable or clear token instead)")
)

const categorySearch = "search"

var (
	equipIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`)
	envVarRe  = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
	vaultPerm = os.FileMode(0o600)
	dirPerm   = os.FileMode(0o700)
)

type storedEquipment struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Category      string            `json:"category"`
	Description   string            `json:"description,omitempty"`
	EnvVar        string            `json:"env_var,omitempty"`
	RequiresToken bool              `json:"requires_token"`
	Enabled       bool              `json:"enabled"`
	Token         string            `json:"token,omitempty"`
	Options       map[string]string `json:"options,omitempty"`
	Builtin       bool              `json:"builtin"`
	UpdatedAt     *time.Time        `json:"updated_at,omitempty"`
}

type vaultDocument struct {
	Version int               `json:"version"`
	Items   []storedEquipment `json:"items"`
}

// EquipmentVault manages Scout tools and API tokens in a dedicated 0600 JSON
// file outside the event log so secrets never land in events.jsonl or logs.
type EquipmentVault struct {
	path  string
	mu    sync.RWMutex
	order []string
	items map[string]storedEquipment
}

// defaultEquipment returns the built-in Scout equipment slots covering local
// browser automation, free search, paid search APIs, and academic/code sources.
func defaultEquipment() []storedEquipment {
	return []storedEquipment{
		{
			ID:            "agent-browser",
			Name:          "agent-browser (Google / WWW)",
			Category:      "browser",
			Description:   "Headless browser CLI for searching Google/DuckDuckGo, reading docs, and capturing evidence.",
			EnvVar:        "AGENT_BROWSER_ENGINE",
			RequiresToken: false,
			Enabled:       true,
			Options: map[string]string{
				"search_engine": "google",
			},
			Builtin: true,
		},
		{
			ID:            "duckduckgo",
			Name:          "DuckDuckGo Search",
			Category:      categorySearch,
			Description:   "Privacy-first web search (works without token; optional API key for paid proxy/endpoint).",
			EnvVar:        "DUCKDUCKGO_API_KEY",
			RequiresToken: false,
			Enabled:       true,
			Options: map[string]string{
				"region": "wt-wt",
			},
			Builtin: true,
		},
		{
			ID:            "tavily",
			Name:          "Tavily AI Search",
			Category:      categorySearch,
			Description:   "High-signal deep research search API tailored for LLM agents.",
			EnvVar:        "TAVILY_API_KEY",
			RequiresToken: true,
			Enabled:       false,
			Builtin:       true,
		},
		{
			ID:            "brave",
			Name:          "Brave Search API",
			Category:      categorySearch,
			Description:   "Independent web & news index with clean JSON results.",
			EnvVar:        "BRAVE_API_KEY",
			RequiresToken: true,
			Enabled:       false,
			Builtin:       true,
		},
		{
			ID:            "serper",
			Name:          "Serper (Google SERP API)",
			Category:      categorySearch,
			Description:   "Fast programmatic Google search results, Scholar, and news.",
			EnvVar:        "SERPER_API_KEY",
			RequiresToken: true,
			Enabled:       false,
			Builtin:       true,
		},
		{
			ID:            "exa",
			Name:          "Exa Neural Search",
			Category:      categorySearch,
			Description:   "Semantic & neural discovery for technical essays, papers, and repos.",
			EnvVar:        "EXA_API_KEY",
			RequiresToken: true,
			Enabled:       false,
			Builtin:       true,
		},
		{
			ID:            "arxiv-github",
			Name:          "arXiv & GitHub Sources",
			Category:      "academic",
			Description:   "Papers, reference implementations, and issue discussions (optional GITHUB_TOKEN for higher rate limits).",
			EnvVar:        "GITHUB_TOKEN",
			RequiresToken: false,
			Enabled:       true,
			Builtin:       true,
		},
	}
}

// OpenEquipmentVault loads an existing 0600 vault from path or initializes one
// in memory with defaultEquipment() until the first write.
func OpenEquipmentVault(path string) (*EquipmentVault, error) {
	v := &EquipmentVault{
		path:  path,
		items: make(map[string]storedEquipment),
	}

	for _, def := range defaultEquipment() {
		v.order = append(v.order, def.ID)
		v.items[def.ID] = cloneStoredEquipment(def)
	}

	if strings.TrimSpace(path) == "" {
		return v, nil
	}

	raw, err := os.ReadFile(path) //nolint:gosec // operator-configured hub data dir path
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return v, nil
		}

		return nil, fmt.Errorf("scout: read equipment vault: %w", err)
	}

	var doc vaultDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("scout: parse equipment vault: %w", err)
	}

	for _, it := range doc.Items {
		if !equipIDRe.MatchString(it.ID) {
			continue
		}

		if existing, ok := v.items[it.ID]; ok {
			merged := mergeBuiltin(existing, it)
			v.items[it.ID] = merged
		} else {
			it.Builtin = false
			v.order = append(v.order, it.ID)
			v.items[it.ID] = cloneStoredEquipment(it)
		}
	}

	return v, nil
}

func mergeBuiltin(def, saved storedEquipment) storedEquipment {
	out := cloneStoredEquipment(def)
	if strings.TrimSpace(saved.Name) != "" {
		out.Name = saved.Name
	}

	if strings.TrimSpace(saved.Description) != "" {
		out.Description = saved.Description
	}

	if strings.TrimSpace(saved.EnvVar) != "" {
		out.EnvVar = saved.EnvVar
	}

	out.Enabled = saved.Enabled
	out.Token = saved.Token
	out.UpdatedAt = saved.UpdatedAt

	if len(saved.Options) > 0 {
		if out.Options == nil {
			out.Options = map[string]string{}
		}

		maps.Copy(out.Options, saved.Options)
	}

	return out
}

// List returns public equipment descriptors with secrets masked.
func (v *EquipmentVault) List() []api.ScoutEquipmentItem {
	v.mu.RLock()
	defer v.mu.RUnlock()

	out := make([]api.ScoutEquipmentItem, 0, len(v.order))
	for _, id := range v.order {
		if it, ok := v.items[id]; ok {
			out = append(out, toPublicEquipment(it))
		}
	}

	return out
}

// Upsert updates a built-in item or creates/updates a custom equipment item and
// writes the vault atomically with mode 0600.
func (v *EquipmentVault) Upsert(id string, req api.UpsertScoutEquipmentRequest, now time.Time) (api.ScoutEquipmentItem, error) {
	id = strings.TrimSpace(strings.ToLower(id))
	if !equipIDRe.MatchString(id) {
		return api.ScoutEquipmentItem{}, fmt.Errorf("%w: %q", ErrBadEquipmentID, id)
	}

	envVar := strings.TrimSpace(req.EnvVar)
	if envVar != "" && !envVarRe.MatchString(envVar) {
		return api.ScoutEquipmentItem{}, fmt.Errorf("%w: %q", ErrBadEnvVarName, envVar)
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	cur, exists := v.items[id]
	if !exists {
		cur = storedEquipment{
			ID:       id,
			Name:     id,
			Category: "custom",
			Enabled:  true,
			Builtin:  false,
		}
	}

	applyEquipmentPatch(&cur, req, envVar, now)

	if !exists {
		v.order = append(v.order, id)
	}

	v.items[id] = cur

	if err := v.persistLocked(); err != nil {
		return api.ScoutEquipmentItem{}, err
	}

	return toPublicEquipment(cur), nil
}

func applyEquipmentPatch(cur *storedEquipment, req api.UpsertScoutEquipmentRequest, envVar string, now time.Time) {
	if name := strings.TrimSpace(req.Name); name != "" {
		cur.Name = name
	}

	if cat := strings.TrimSpace(req.Category); cat != "" && !cur.Builtin {
		cur.Category = cat
	}

	if req.Description != "" {
		cur.Description = strings.TrimSpace(req.Description)
	}

	if envVar != "" {
		cur.EnvVar = envVar
	}

	if req.RequiresToken != nil && !cur.Builtin {
		cur.RequiresToken = *req.RequiresToken
	}

	if req.Enabled != nil {
		cur.Enabled = *req.Enabled
	}

	if req.Token != nil {
		cur.Token = strings.TrimSpace(*req.Token)
	}

	if req.Options != nil {
		cleanOpts := make(map[string]string, len(req.Options))
		for k, val := range req.Options {
			if ck := strings.TrimSpace(k); ck != "" {
				cleanOpts[ck] = strings.TrimSpace(val)
			}
		}

		cur.Options = cleanOpts
	}

	ts := now.UTC()
	cur.UpdatedAt = &ts
}

// Delete removes a custom equipment item. Built-in items cannot be deleted.
func (v *EquipmentVault) Delete(id string) error {
	id = strings.TrimSpace(strings.ToLower(id))

	v.mu.Lock()
	defer v.mu.Unlock()

	cur, ok := v.items[id]
	if !ok {
		return fmt.Errorf("%w: %q", ErrEquipmentUnknown, id)
	}

	if cur.Builtin {
		return fmt.Errorf("%w: %q", ErrBuiltinProtected, id)
	}

	delete(v.items, id)

	nextOrder := make([]string, 0, len(v.order))
	for _, oid := range v.order {
		if oid != id {
			nextOrder = append(nextOrder, oid)
		}
	}

	v.order = nextOrder

	return v.persistLocked()
}

// ResolveLoadout returns the selected public equipment items and the process
// environment variables (including stored tokens) to inject into a Scout launch.
// Secrets remain strictly inside the returned env map and are never placed in
// public items or prompt text.
func (v *EquipmentVault) ResolveLoadout(ids []string) ([]api.ScoutEquipmentItem, map[string]string, []string) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	selectedIDs := ids
	if len(selectedIDs) == 0 {
		for _, id := range v.order {
			if it := v.items[id]; it.Enabled {
				selectedIDs = append(selectedIDs, id)
			}
		}
	}

	seen := map[string]bool{}
	items := make([]api.ScoutEquipmentItem, 0, len(selectedIDs))
	env := map[string]string{}
	envNames := make([]string, 0, len(selectedIDs))

	for _, rawID := range selectedIDs {
		id := strings.TrimSpace(strings.ToLower(rawID))
		if seen[id] {
			continue
		}

		it, ok := v.items[id]
		if !ok {
			continue
		}

		seen[id] = true

		items = append(items, toPublicEquipment(it))

		if it.EnvVar != "" && it.Token != "" {
			env[it.EnvVar] = it.Token
			envNames = append(envNames, it.EnvVar)
		}

		if it.ID == "agent-browser" {
			if engine := strings.TrimSpace(it.Options["search_engine"]); engine != "" {
				env["AGENT_BROWSER_ENGINE"] = engine

				envNames = append(envNames, "AGENT_BROWSER_ENGINE")
			}
		}

		if it.ID == "duckduckgo" {
			if region := strings.TrimSpace(it.Options["region"]); region != "" {
				env["DUCKDUCKGO_REGION"] = region
			}
		}
	}

	sort.Strings(envNames)

	return items, env, envNames
}

func (v *EquipmentVault) persistLocked() error {
	if strings.TrimSpace(v.path) == "" {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(v.path), dirPerm); err != nil {
		return fmt.Errorf("scout: mkdir vault dir: %w", err)
	}

	doc := vaultDocument{
		Version: 1,
		Items:   make([]storedEquipment, 0, len(v.order)),
	}

	for _, id := range v.order {
		if it, ok := v.items[id]; ok {
			doc.Items = append(doc.Items, cloneStoredEquipment(it))
		}
	}

	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("scout: marshal equipment vault: %w", err)
	}

	tmp := v.path + ".tmp"
	if err := os.WriteFile(tmp, raw, vaultPerm); err != nil {
		return fmt.Errorf("scout: write equipment vault tmp: %w", err)
	}

	if err := os.Chmod(tmp, vaultPerm); err != nil {
		_ = os.Remove(tmp)

		return fmt.Errorf("scout: chmod equipment vault: %w", err)
	}

	if err := os.Rename(tmp, v.path); err != nil {
		_ = os.Remove(tmp)

		return fmt.Errorf("scout: rename equipment vault: %w", err)
	}

	return nil
}

func toPublicEquipment(it storedEquipment) api.ScoutEquipmentItem {
	var opts map[string]string
	if len(it.Options) > 0 {
		opts = make(map[string]string, len(it.Options))
		maps.Copy(opts, it.Options)
	}

	var ts *time.Time

	if it.UpdatedAt != nil {
		c := *it.UpdatedAt
		ts = &c
	}

	return api.ScoutEquipmentItem{
		ID:            it.ID,
		Name:          it.Name,
		Category:      it.Category,
		Description:   it.Description,
		EnvVar:        it.EnvVar,
		RequiresToken: it.RequiresToken,
		Enabled:       it.Enabled,
		HasToken:      it.Token != "",
		TokenHint:     MaskToken(it.Token),
		Options:       opts,
		Builtin:       it.Builtin,
		UpdatedAt:     ts,
	}
}

// MaskToken returns a non-reversible short hint for a stored secret.
func MaskToken(tok string) string {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return ""
	}

	if len(tok) <= 4 {
		return "••••"
	}

	return "••••" + tok[len(tok)-4:]
}

func cloneStoredEquipment(in storedEquipment) storedEquipment {
	out := in
	if len(in.Options) > 0 {
		out.Options = make(map[string]string, len(in.Options))
		maps.Copy(out.Options, in.Options)
	}

	if in.UpdatedAt != nil {
		c := *in.UpdatedAt
		out.UpdatedAt = &c
	}

	return out
}
