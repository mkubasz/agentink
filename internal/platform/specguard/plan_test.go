package specguard_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/specguard"
)

const (
	testSpec   = "ZZ-1"
	proofCheck = "proof"
	unknownRef = "unknown"
)

func fixturePlan() specguard.Plan {
	return specguard.Plan{
		Version: 1, Spec: testSpec, Part: "next", Kind: "fix",
		Requirements: []specguard.Requirement{{ID: "R1", Outcome: "reject stale input", Basis: "local regression", Checks: []string{proofCheck}, Stage: "local"}},
		Tasks:        []specguard.Task{{ID: "T1", Title: "fix stale input", Requirements: []string{"R1"}, Writes: []string{"internal/tool/"}, Proofs: []string{proofCheck}}},
		Checks:       []specguard.Check{{ID: proofCheck, Argv: []string{"go", "test", "./internal/tool/"}, Cwd: ".", Place: "local", Starter: "agent", Timeout: 60, Stage: "local", Predicate: "exit-zero"}},
	}
}

func TestPlanRoundTrip(t *testing.T) {
	t.Parallel()

	p := fixturePlan()
	p.Kind = "change"
	p.Tasks[0].Decisions = []string{"D1"}

	encoded, err := specguard.EncodePlan(p)
	if err != nil {
		t.Fatalf("canonical plan must encode: %v", err)
	}

	raw := append([]byte("---\nid: ZZ-1\n---\n# Test\n\n## Summary\nreject stale input\n\n## Plan\n"), encoded...)
	raw = append(raw, []byte("\n## Clarify\nowner's answer\n\n## Decisions\nD1\n\n## Log\n")...)

	doc, err := specguard.ReadDocument(raw)
	if err != nil {
		t.Fatalf("canonical plan must parse: %v", err)
	}

	if doc.Plan.Digest() != p.Digest() || doc.Plan.Spec != testSpec || !bytes.Equal(doc.Raw, raw) {
		t.Fatal("round trip lost plan identity or source")
	}

	if !strings.Contains(string(encoded), "- [ ] T1.") || !strings.Contains(string(encoded), "| R1 |") {
		t.Fatal("readable tasks and requirement gates are missing")
	}

	conflict := bytes.Replace(raw, []byte("- [ ] T1. fix stale input"), []byte("- [ ] T1. skip the proof"), 1)
	if _, err := specguard.ReadDocument(conflict); !errors.Is(err, specguard.ErrInvalidPlan) {
		t.Fatalf("conflicting readable task must fail closed: %v", err)
	}
}

func TestFixMinimalPlan(t *testing.T) {
	t.Parallel()

	p := fixturePlan()

	encoded, err := specguard.EncodePlan(p)
	if err != nil {
		t.Fatalf("minimal fix needs no ADR or decision reference: %v", err)
	}

	doc, err := specguard.ReadDocument(append([]byte("## Plan\n"), encoded...))
	if err != nil || doc.Plan.Kind != "fix" || len(doc.Plan.Tasks[0].Decisions) != 0 {
		t.Fatalf("minimal fix changed or rejected: %+v, %v", doc.Plan, err)
	}
}

func TestApprovalInvalidatedBySemanticChange(t *testing.T) {
	t.Parallel()

	p := fixturePlan()

	p.Approval = specguard.Approval{PlanDigest: p.Digest(), ScopeDigest: "scope-v1", Words: "Q7 A", Date: "2026-11-04", Source: "Q7", Choice: "A"}
	if err := p.Approved("scope-v1"); err != nil {
		t.Fatalf("accepted plan refused: %v", err)
	}

	p.Progress.Completed = []string{"T1"}
	if err := p.Approved("scope-v1"); err != nil {
		t.Fatalf("bookkeeping invalidated approval: %v", err)
	}

	p.Checks[0].Argv = []string{"go", "test", "./elsewhere/"}
	if err := p.Approved("scope-v1"); !errors.Is(err, specguard.ErrInvalidPlan) {
		t.Fatalf("changed command kept approval: %v", err)
	}

	if err := p.Approved("different scope"); !errors.Is(err, specguard.ErrInvalidPlan) {
		t.Fatalf("changed scope kept approval: %v", err)
	}
}

func TestPlanRejectsAmbiguousEncoding(t *testing.T) {
	t.Parallel()

	p := fixturePlan()

	encoded, err := specguard.EncodePlan(p)
	if err != nil {
		t.Fatal(err)
	}

	valid := append([]byte("## Plan\n"), encoded...)

	cases := map[string][]byte{
		"missing block":       []byte("## Plan\n- [ ] unstructured legacy task\n"),
		"duplicate block":     append(bytes.Clone(valid), encoded...),
		"unknown field":       bytes.Replace(valid, []byte(`"version": 1`), []byte(`"surprise": true, "version": 1`), 1),
		"second json value":   bytes.Replace(valid, []byte("\n```\n"), []byte("\n{}\n```\n"), 1),
		"unclosed block":      bytes.Replace(valid, []byte("<!-- /spec-flow-plan:v1 -->"), nil, 1),
		"extra editable task": append(bytes.Clone(valid), []byte("\n- [ ] change the actual command\n")...),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if _, err := specguard.ReadDocument(raw); !errors.Is(err, specguard.ErrInvalidPlan) {
				t.Fatalf("ambiguous input accepted: %v", err)
			}
		})
	}
}

func TestPlanDigestExcludesOnlyProgressAndApproval(t *testing.T) {
	t.Parallel()

	p := fixturePlan()

	digest := p.Digest()
	if len(digest) != 64 {
		t.Fatalf("versioned semantic identity must be sha256, got %q", digest)
	}

	p.Progress.Completed = []string{"T1"}

	p.Approval.Words = "owner answer"
	if p.Digest() != digest {
		t.Fatal("mutable progress or approval changed semantic identity")
	}

	p.Requirements[0].Outcome = "different promise"
	if p.Digest() == digest {
		t.Fatal("requirement change disappeared from semantic identity")
	}
}

func TestPlanJSONIsInspectable(t *testing.T) {
	t.Parallel()

	p := fixturePlan()

	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Contains(data, []byte(`"argv":["go","test","./internal/tool/"]`)) {
		t.Fatal("command is not represented as argv data")
	}
}
