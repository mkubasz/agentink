package knowledgebridge

import (
	"context"
	"errors"
	"fmt"
	"strings"

	ordersdomain "github.com/mkubasz/agentink/internal/orders/domain"
	stewardprovider "github.com/mkubasz/agentink/internal/steward/domain/provider"
	stewardvault "github.com/mkubasz/agentink/internal/steward/domain/vault"
)

// OrdersCompleter bridges internal/orders/domain.Completer to
// internal/steward/domain.AIProvider inside the composition root (ADR 0001, ADR 0020).
type OrdersCompleter struct {
	Vault   *stewardvault.Vault
	WorkDir string
}

// Complete runs the prompt through the Steward and classifies a provider error for Orders.
func (s OrdersCompleter) Complete(
	ctx context.Context,
	providerID, model, systemPrompt, userPrompt string,
) (output, usedProvider, usedModel string, err error) {
	if s.Vault == nil {
		return "", "", "", fmt.Errorf("%w: steward provider vault unavailable", ordersdomain.ErrProviderUnconfigured)
	}

	adapter := StewardCompleter(s)

	output, usedProvider, usedModel, err = adapter.Complete(ctx, providerID, model, systemPrompt, userPrompt)
	if err != nil {
		return "", usedProvider, usedModel, classifyOrdersProviderError(providerID, err)
	}

	return output, usedProvider, usedModel, nil
}

func classifyOrdersProviderError(providerID string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return err
	}

	explicit := strings.TrimSpace(providerID) != ""

	if isStewardUnconfiguredError(err) {
		if explicit {
			return fmt.Errorf("%w: %w", ordersdomain.ErrProviderConfig, err)
		}

		return fmt.Errorf("%w: %w", ordersdomain.ErrProviderUnconfigured, err)
	}

	if isStewardConfigError(err) {
		return fmt.Errorf("%w: %w", ordersdomain.ErrProviderConfig, err)
	}

	return err
}

func isStewardUnconfiguredError(err error) bool {
	return errors.Is(err, stewardprovider.ErrMissingAPIKey) ||
		errors.Is(err, stewardprovider.ErrMissingBinary) ||
		strings.Contains(err.Error(), "is disabled")
}

func isStewardConfigError(err error) bool {
	if errors.Is(err, stewardprovider.ErrProviderUnknown) ||
		errors.Is(err, stewardprovider.ErrProviderDisabled) ||
		errors.Is(err, stewardprovider.ErrBadBaseURL) ||
		errors.Is(err, stewardprovider.ErrUnsupportedKind) ||
		errors.Is(err, stewardprovider.ErrBadArg) {
		return true
	}

	msg := err.Error()

	return strings.Contains(msg, "HTTP 401") || strings.Contains(msg, "HTTP 403")
}
