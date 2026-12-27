package domain

import (
	"context"
	"strings"
)

// Source and candidate kinds shared by the scope, enrich and report packages.
const (
	SourceKindQuestion    = "question"
	SourceKindSpecDoc     = "spec_doc"
	SourceKindMissionLog  = "mission_log"
	SourceKindScoutDoc    = "scout_doc"
	CandidateKindDecision = "decision"
	StatusConfirmed       = "confirmed"
)

// Completer abstracts cheap LLM text completion (wired from internal/steward in
// internal/app so internal/knowledge remains decoupled per ADR 0001).
type Completer interface {
	Complete(ctx context.Context, providerID, model, systemPrompt, userPrompt string) (output, usedProvider, usedModel string, err error)
}

// ClipStr collapses newlines and truncates s to maxLen bytes with an ellipsis.
func ClipStr(s string, maxLen int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if len(s) <= maxLen {
		return s
	}

	return strings.TrimSpace(s[:maxLen-1]) + "…"
}

// FirstNonEmpty returns the first value that is non-blank after trimming.
func FirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}

	return ""
}

// ShortScopeToken returns a normalised slug of id clipped to ten characters.
func ShortScopeToken(id string) string {
	s := NormalizeSlug(id)
	if len(s) > 10 {
		return s[:10]
	}

	return s
}
