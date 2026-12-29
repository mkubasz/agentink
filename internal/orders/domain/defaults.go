package domain

import (
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// DefaultOrders returns the three canonical starter Orders seeded on first-run
// browser initialization when no localStorage migration payload exists. They have
// no score and no candidate: nothing has looked at them yet.
func DefaultOrders(now time.Time) []api.Order {
	ts := now.UTC().Format(time.RFC3339)

	return []api.Order{
		defaultSpecArchitectOrder(ts),
		defaultPRReviewerOrder(ts),
		defaultScoutSynthOrder(ts),
	}
}

func defaultSpecArchitectOrder(ts string) api.Order {
	return api.Order{
		ID:      "ord-spec-architect",
		Name:    "Spec Architect Brief",
		Role:    "Architect",
		Tags:    []string{"spec-flow", "adr", "decisions"},
		Version: "v1",
		Model:   "claude-sonnet-4",
		Prompt: "You are the Spec Architect for {{project}}.\n" +
			"Review {{spec_id}} and produce:\n" +
			"1. Concise ADR with trade-offs and explicit rejection reasons.\n" +
			"2. Concrete file-by-file implementation plan with verification gates.\n" +
			"3. Ask owner via `agentink-cli ask` ONLY for irreversible architectural decisions — never pre-assume defaults.",
		Rubric: []api.OrderRubricItem{
			{Name: "Cites exact existing files and symbols before proposing changes", Weight: 35},
			{Name: "Lists explicit rollback & verification commands", Weight: 35},
			{Name: "Avoids asking trivial questions; batches genuine decisions in one round", Weight: 30},
		},
		History:  []api.OrderHistoryEntry{{Ver: "v1", Note: "Starter order", At: ts}},
		Pipeline: api.OrderPipeline{Stage: 1, FeedbackLog: []api.OrderFeedbackEntry{}},
		GoldenTests: []api.OrderGoldenTest{
			{
				ID:       "gt-arch-1",
				Input:    "Draft ADR for offline-first SQLite sync in {{project}}",
				Expected: "Includes trade-off table + single batched `agentink-cli ask` round",
			},
			{
				ID:       "gt-arch-2",
				Input:    "Ambiguous requirement: \"make notifications faster\"",
				Expected: "Asks clarifying question in plain language without pre-selecting option A",
			},
		},
		CreatedAt: ts,
		UpdatedAt: ts,
	}
}

func defaultPRReviewerOrder(ts string) api.Order {
	return api.Order{
		ID:      "ord-pr-reviewer",
		Name:    "Strict CSP & Diff Reviewer",
		Role:    "Reviewer",
		Tags:    []string{"review", "security", "csp"},
		Version: "v1",
		Model:   "claude-sonnet-4",
		Prompt: "Review git diff in {{project}} for:\n" +
			"- Strict CSP violations (raw HTML DOM injection, inline style/events)\n" +
			"- Missing error handling or race conditions\n" +
			"- Unverified claims without fresh test output\n" +
			"Report findings grouped by P0 / P1 / P2 with exact file:line citations.",
		Rubric: []api.OrderRubricItem{
			{Name: "Zero false positives on safe textContent / CSSOM patterns", Weight: 50},
			{Name: "Every finding includes exact file path and minimal fix", Weight: 50},
		},
		History:  []api.OrderHistoryEntry{{Ver: "v1", Note: "Starter order", At: ts}},
		Pipeline: api.OrderPipeline{Stage: 1, FeedbackLog: []api.OrderFeedbackEntry{}},
		GoldenTests: []api.OrderGoldenTest{
			{
				ID:       "gt-rev-1",
				Input:    "Diff adds POST /answer handler without cache invalidation",
				Expected: "Flags stale UI state as P1 with exact invalidation hook",
			},
		},
		CreatedAt: ts,
		UpdatedAt: ts,
	}
}

func defaultScoutSynthOrder(ts string) api.Order {
	return api.Order{
		ID:      "ord-scout-synth",
		Name:    "Scout Research Synthesizer",
		Role:    "Scout",
		Tags:    []string{"scout", "research", "report"},
		Version: "v1",
		Model:   "gemini-3-pro",
		Prompt: "Synthesize Scout findings for {{topic}}.\n" +
			"Compare at least 3 concrete options with citations, benchmark numbers, and a clear recommendation tailored to {{project}}.",
		Rubric: []api.OrderRubricItem{
			{Name: "Every benchmark claim has a source link or local measurement", Weight: 50},
			{Name: "Includes decision matrix and next concrete experiment", Weight: 50},
		},
		History:  []api.OrderHistoryEntry{{Ver: "v1", Note: "Starter order", At: ts}},
		Pipeline: api.OrderPipeline{Stage: 1, FeedbackLog: []api.OrderFeedbackEntry{}},
		GoldenTests: []api.OrderGoldenTest{
			{
				ID:       "gt-scout-1",
				Input:    "Compare local vector stores for Go CLI",
				Expected: "3+ options in comparison table with memory/binary-size trade-offs",
			},
		},
		CreatedAt: ts,
		UpdatedAt: ts,
	}
}
