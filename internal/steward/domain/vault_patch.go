package domain

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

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
