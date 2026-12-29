package domain

import "context"

// Completer abstracts LLM text completion for improvement runs. Wired from
// internal/steward in internal/app so internal/orders remains decoupled per
// ADR 0001.
type Completer interface {
	Complete(ctx context.Context, providerID, model, systemPrompt, userPrompt string) (output, usedProvider, usedModel string, err error)
}
