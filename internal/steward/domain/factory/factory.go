// Package factory instantiates the AIProvider matching a provider config. It
// sits above both adapters (cli, provider's OpenAI-compatible client) so the
// adapters never import each other.
package factory

import (
	"fmt"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/steward/domain/cli"
	"github.com/mkubasz/agentink/internal/steward/domain/provider"
)

// BuildProvider instantiates the matching AIProvider for cfg.
func BuildProvider(cfg provider.Config, opts provider.FactoryOptions) (provider.AIProvider, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.Kind)) {
	case api.ProviderKindCLI:
		return cli.NewCLIProvider(cfg, opts), nil
	case api.ProviderKindOpenAI:
		return provider.NewOpenAICompatProvider(cfg, opts.HTTPClient), nil
	default:
		return nil, fmt.Errorf("%w: %q", provider.ErrUnsupportedKind, cfg.Kind)
	}
}
