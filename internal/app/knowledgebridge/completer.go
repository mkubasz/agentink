package knowledgebridge

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	stewardfactory "github.com/mkubasz/agentink/internal/steward/domain/factory"
	stewardprovider "github.com/mkubasz/agentink/internal/steward/domain/provider"
	stewardvault "github.com/mkubasz/agentink/internal/steward/domain/vault"
)

// StewardCompleter bridges internal/knowledge/domain.Completer to
// internal/steward/domain.AIProvider inside the composition root (ADR 0001).
type StewardCompleter struct {
	Vault   *stewardvault.Vault // Steward's provider vault; nil makes Complete fail
	WorkDir string
}

// Complete runs one prompt on the chosen or cheapest ready provider.
func (s StewardCompleter) Complete(
	ctx context.Context,
	providerID, model, systemPrompt, userPrompt string,
) (output, usedProvider, usedModel string, err error) {
	if s.Vault == nil {
		return "", "", "", errors.New("steward provider vault unavailable")
	}

	cfg, err := s.resolveCheapestProvider(providerID)
	if err != nil {
		return "", "", "", err
	}

	if !cfg.Enabled {
		return "", "", "", fmt.Errorf("provider %q is disabled", cfg.ID)
	}

	chosenModel := strings.TrimSpace(model)
	if chosenModel == "" {
		chosenModel = cheapestModelForProvider(cfg)
	}

	effort := cfg.Effort
	if strings.TrimSpace(model) == "" && cfg.Kind == api.ProviderKindCLI {
		effort = "low"
	}

	provider, err := stewardfactory.BuildProvider(cfg, stewardprovider.FactoryOptions{
		WorkDir: s.WorkDir,
	})
	if err != nil {
		return "", "", "", err
	}

	temp := 0.1

	var sb strings.Builder

	err = provider.StreamChat(ctx, stewardprovider.ChatRequest{
		Model:        chosenModel,
		Effort:       effort,
		SystemPrompt: systemPrompt,
		Temperature:  &temp,
		Messages: []api.StewardMessage{
			{Role: "user", Content: userPrompt},
		},
	}, func(chunk api.StewardStreamChunk) error {
		if chunk.Type == "text_delta" {
			sb.WriteString(chunk.Text)
		}

		return nil
	})
	if err != nil {
		return "", cfg.ID, chosenModel, err
	}

	return sb.String(), cfg.ID, chosenModel, nil
}

// resolveCheapestProvider picks the explicit providerID when requested, or
// automatically selects the cheapest ready provider from Steward's vault
// (preferring cheap configured HTTP APIs or cheap local CLIs over unavailable ones).
func (s StewardCompleter) resolveCheapestProvider(providerID string) (stewardprovider.Config, error) {
	if strings.TrimSpace(providerID) != "" {
		cfg, _, err := s.Vault.ResolveProvider(providerID)

		return cfg, err
	}

	pub := s.Vault.Public()

	avail := make(map[string]api.StewardProviderPublic, len(pub.Providers))
	for _, p := range pub.Providers {
		if p.Enabled && p.Available {
			avail[p.ID] = p
		}
	}

	// Prefer cheapest ready providers in cost-first order; fall back to active_provider.
	cheapestOrder := []string{
		"gemini-api",
		"openrouter",
		"cloudflare",
		"openai",
		"pi-cli",
		"agy-cli",
		"claude-cli",
		"codex-cli",
	}

	// If the owner explicitly configured an API-key HTTP provider or active cheap CLI, pick the cheapest ready one.
	for _, id := range cheapestOrder {
		p, ok := avail[id]
		if !ok {
			continue
		}

		// Only pick HTTP API providers automatically when they have an API key configured.
		if p.Kind == api.ProviderKindOpenAI && !p.HasAPIKey {
			continue
		}

		cfg, _, err := s.Vault.ResolveProvider(id)
		if err == nil {
			return cfg, nil
		}
	}

	// Fall back to the active provider (including local LM Studio if active).
	cfg, _, err := s.Vault.ResolveProvider("")

	return cfg, err
}

func cheapestModelForProvider(cfg stewardprovider.Config) string {
	switch strings.ToLower(strings.TrimSpace(cfg.ID)) {
	case "claude-cli":
		return "haiku"
	case "agy-cli":
		return "gemini-4-carbon-low"
	case "pi-cli":
		if strings.TrimSpace(cfg.Model) != "" {
			return cfg.Model
		}

		return "gemini-3.5-flash-lite"
	case "codex-cli":
		if strings.TrimSpace(cfg.Model) != "" {
			return cfg.Model
		}

		return "gpt-4.1-mini"
	default:
		if strings.TrimSpace(cfg.Model) != "" {
			return cfg.Model
		}

		if len(cfg.Models) > 0 {
			return cfg.Models[0]
		}

		return ""
	}
}
