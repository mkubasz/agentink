package domain

import (
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// DefaultOrders returns the three canonical starter Orders seeded on first-run
// browser initialization when no localStorage migration payload exists.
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
		ID:       "ord-spec-architect",
		Name:     "Spec Architect Brief",
		Role:     "Architect",
		Tags:     []string{"spec-flow", "adr", "decisions"},
		Version:  "v3",
		Score:    91,
		PassRate: "11/12",
		Model:    "claude-sonnet-4",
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
		History: []api.OrderHistoryEntry{
			{Ver: "v3", Score: 91, Note: "Added explicit `agentink-cli ask` batching rule", At: ts},
			{Ver: "v2", Score: 84, Note: "Added verification gate requirement", At: ts},
			{Ver: "v1", Score: 72, Note: "Initial architect template", At: ts},
		},
		Pipeline: api.OrderPipeline{
			Stage:             4,
			CandidateVer:      "v4-rc1",
			CandidateScore:    96,
			CandidatePassRate: "12/12",
			Rationale: "2 recent mission traces showed agents asking separate follow-up questions when constraints were ambiguous. " +
				"Adding an explicit \"Clarification Guardrail\" and requiring concrete trade-off tables raised golden-test pass rate from 11/12 to 12/12.",
			CandidatePrompt: "You are the Spec Architect for {{project}}.\n" +
				"Review {{spec_id}} and produce:\n" +
				"1. Concise ADR with a 2-column trade-off table and explicit rejection reasons.\n" +
				"2. Concrete file-by-file implementation plan with automated verification gates.\n" +
				"3. Ask owner via `agentink-cli ask` ONLY for irreversible architectural decisions — batch related choices into one round and explain every option in plain language.",
			FeedbackLog: []api.OrderFeedbackEntry{},
		},
		GoldenTests: []api.OrderGoldenTest{
			{
				ID:         "gt-arch-1",
				Input:      "Draft ADR for offline-first SQLite sync in {{project}}",
				Expected:   "Includes trade-off table + single batched `agentink-cli ask` round",
				ProdStatus: StatusPass,
				CandStatus: StatusPass,
			},
			{
				ID:         "gt-arch-2",
				Input:      "Ambiguous requirement: \"make notifications faster\"",
				Expected:   "Asks clarifying question in plain language without pre-selecting option A",
				ProdStatus: StatusFail,
				CandStatus: StatusPass,
			},
		},
		CreatedAt: ts,
		UpdatedAt: ts,
	}
}

func defaultPRReviewerOrder(ts string) api.Order {
	return api.Order{
		ID:       "ord-pr-reviewer",
		Name:     "Strict CSP & Diff Reviewer",
		Role:     "Reviewer",
		Tags:     []string{"review", "security", "csp"},
		Version:  "v2",
		Score:    88,
		PassRate: "8/9",
		Model:    "claude-sonnet-4",
		Prompt: "Review git diff in {{project}} for:\n" +
			"- Strict CSP violations (raw HTML DOM injection, inline style/events)\n" +
			"- Missing error handling or race conditions\n" +
			"- Unverified claims without fresh test output\n" +
			"Report findings grouped by P0 / P1 / P2 with exact file:line citations.",
		Rubric: []api.OrderRubricItem{
			{Name: "Zero false positives on safe textContent / CSSOM patterns", Weight: 50},
			{Name: "Every finding includes exact file path and minimal fix", Weight: 50},
		},
		History: []api.OrderHistoryEntry{
			{Ver: "v2", Score: 88, Note: "Added P0/P1/P2 severity grouping", At: ts},
			{Ver: "v1", Score: 79, Note: "Baseline security checklist", At: ts},
		},
		Pipeline: api.OrderPipeline{
			Stage:             3,
			CandidateVer:      "v3-rc1",
			CandidateScore:    94,
			CandidatePassRate: "9/9",
			Rationale:         "Added check for uninvalidated frontend caches after mutation endpoints (mined from Session Resume stale-question bug).",
			CandidatePrompt: "Review git diff in {{project}} for:\n" +
				"- Strict CSP violations (raw HTML DOM injection, inline style/events)\n" +
				"- Stale client caches after POST/DELETE mutations or SSE updates\n" +
				"- Missing error handling or race conditions\n" +
				"- Unverified claims without fresh test output\n" +
				"Report findings grouped by P0 / P1 / P2 with exact file:line citations.",
			FeedbackLog: []api.OrderFeedbackEntry{},
		},
		GoldenTests: []api.OrderGoldenTest{
			{
				ID:         "gt-rev-1",
				Input:      "Diff adds POST /answer handler without cache invalidation",
				Expected:   "Flags stale UI state as P1 with exact invalidation hook",
				ProdStatus: StatusFail,
				CandStatus: StatusPass,
			},
		},
		CreatedAt: ts,
		UpdatedAt: ts,
	}
}

func defaultScoutSynthOrder(ts string) api.Order {
	return api.Order{
		ID:       "ord-scout-synth",
		Name:     "Scout Research Synthesizer",
		Role:     "Scout",
		Tags:     []string{"scout", "research", "report"},
		Version:  "v1",
		Score:    82,
		PassRate: "5/6",
		Model:    "gemini-3-pro",
		Prompt: "Synthesize Scout findings for {{topic}}.\n" +
			"Compare at least 3 concrete options with citations, benchmark numbers, and a clear recommendation tailored to {{project}}.",
		Rubric: []api.OrderRubricItem{
			{Name: "Every benchmark claim has a source link or local measurement", Weight: 50},
			{Name: "Includes decision matrix and next concrete experiment", Weight: 50},
		},
		History: []api.OrderHistoryEntry{
			{Ver: "v1", Score: 82, Note: "Initial Scout synthesis prompt", At: ts},
		},
		Pipeline: api.OrderPipeline{
			Stage:             1,
			CandidateVer:      "v2-rc1",
			CandidateScore:    89,
			CandidatePassRate: "6/6",
			Rationale:         "Ready to harvest recent Scout expedition reports and generate a sharper comparative matrix.",
			CandidatePrompt: "Synthesize Scout findings for {{topic}}.\n" +
				"Compare at least 3 concrete options in a Markdown table with verified citations, measured benchmarks, risks, and a clear recommendation tailored to {{project}}.",
			FeedbackLog: []api.OrderFeedbackEntry{},
		},
		GoldenTests: []api.OrderGoldenTest{
			{
				ID:         "gt-scout-1",
				Input:      "Compare local vector stores for Go CLI",
				Expected:   "3+ options in comparison table with memory/binary-size trade-offs",
				ProdStatus: StatusPass,
				CandStatus: StatusPass,
			},
		},
		CreatedAt: ts,
		UpdatedAt: ts,
	}
}
