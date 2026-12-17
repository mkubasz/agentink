package domain

import (
	"maps"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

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
