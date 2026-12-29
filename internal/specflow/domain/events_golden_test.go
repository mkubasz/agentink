package domain_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventgolden"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

const (
	goldenSpecID      = "INK-70"
	goldenStepDev     = "developer"
	goldenStepDone    = "done"
	goldenFingerprint = "0123456789abcdef0123456789abcdef01234567"
)

func TestGolden_SpecChanged(t *testing.T) {
	t.Parallel()

	eventgolden.Check(t, "events/specflow/v1/spec-changed", "spec-changed", domain.SpecChangedData{
		SpecID: "INK-53", Title: "Modular hub", Path: "docs/specs/INK-53.md", Vault: "Manager/INK-53",
		Step: goldenStepDev, Status: "doing", Column: "Developer", WorkflowID: "spec-flow", Terminal: true,
		Branch: "ink-53", Updated: "2026-12-26", SpecHash: "abc123", Note: "phase 5", Action: "move", Origin: domain.OriginFlow,
	})
}

func TestGolden_SpecChangedV2(t *testing.T) {
	t.Parallel()

	eventgolden.Check(t, "events/specflow/v2/spec-changed", "spec-changed-v2", domain.SpecChangedData{
		SpecID: goldenSpecID, Title: "Align main to develop", Path: "docs/specs/INK-70.md", Vault: "Manager/INK-70",
		Step: goldenStepDone, Status: goldenStepDone, Column: "Done", WorkflowID: "spec-flow", Terminal: true,
		Checked: true, WasDone: true, Branch: "feat/ink-70", Updated: "2026-12-29", SpecHash: "def456",
		Note: "accepted edit", Action: "edit", Origin: domain.OriginFlow,
	})
}

func TestRegisterUpcasters_SpecChangedV1ToV2(t *testing.T) {
	t.Parallel()

	var u eventlog.Upcasters
	if err := domain.RegisterUpcasters(&u); err != nil {
		t.Fatalf("RegisterUpcasters: %v", err)
	}

	if got := u.Current(domain.EventSpecChanged); got != domain.SpecChangedSchemaVersion {
		t.Fatalf("Current(SpecChanged) = %d, want %d", got, domain.SpecChangedSchemaVersion)
	}

	v1Raw, err := json.Marshal(domain.SpecChangedData{
		SpecID: "INK-53", Title: "Modular hub", Path: "docs/specs/INK-53.md",
		Step: goldenStepDev, Status: "doing", Column: "Developer",
		Updated: "2026-12-26", SpecHash: "abc123", Action: "move",
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, version := range []int{0, 1} {
		env := eventlog.Envelope{
			ID:            "01JTESTSPECCHANGEDV1000000",
			SchemaVersion: version,
			Type:          domain.EventSpecChanged,
			At:            time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC),
			Project:       "agentink",
			Subject:       "spec/INK-53",
			Rev:           1,
			Data:          v1Raw,
		}

		got, err := u.Upcast(env)
		if err != nil {
			t.Fatalf("Upcast(v=%d): %v", version, err)
		}

		if got.SchemaVersion != domain.SpecChangedSchemaVersion {
			t.Fatalf("Upcast(v=%d) SchemaVersion = %d, want %d", version, got.SchemaVersion, domain.SpecChangedSchemaVersion)
		}

		if err := contracts.Validate("events/specflow/v2/spec-changed", got.Data); err != nil {
			t.Fatalf("upcasted v1 payload does not match v2 schema: %v", err)
		}

		var decoded domain.SpecChangedData
		if err := json.Unmarshal(got.Data, &decoded); err != nil {
			t.Fatal(err)
		}

		if decoded.Checked || decoded.WasDone {
			t.Fatalf("upcasted v1 defaults changed: checked=%v was_done=%v", decoded.Checked, decoded.WasDone)
		}
	}
}

func TestGolden_CheckRecorded(t *testing.T) {
	t.Parallel()

	eventgolden.Check(t, "events/specflow/v1/check-recorded", "check-recorded", domain.CheckRecordedData{
		SpecID:      goldenSpecID,
		Row:         "G4",
		Identity:    "sha256:row-id-1",
		Command:     "just test-one ./internal/platform/specguard TestRun_Outcomes",
		ResultID:    "01JTESTRESULT0000000000001",
		Basis:       api.BasisRan,
		Outcome:     api.CheckConfirmed,
		ExitCode:    0,
		Folder:      "/repo/agentink",
		Fingerprint: goldenFingerprint,
		Tail:        "PASS",
		Evidence: []api.CheckEvidence{
			{Path: "evidence/g4.png", Size: 42, SHA256: "abcdef0123456789"},
		},
	})
}

func TestGolden_CheckWaiverAsked(t *testing.T) {
	t.Parallel()

	eventgolden.Check(t, "events/specflow/v1/check-waiver-asked", "check-waiver-asked", domain.CheckWaiverAskedData{
		SpecID:      goldenSpecID,
		Row:         "G4",
		Identity:    "sha256:row-id-1",
		QuestionID:  "01JTESTQUESTION00000000001",
		Why:         "staging host is offline",
		State:       api.CheckNotRun,
		Fingerprint: goldenFingerprint,
	})
}

func TestGolden_SpecPlanAccepted(t *testing.T) {
	t.Parallel()

	eventgolden.Check(t, "events/specflow/v1/spec-plan-accepted", "spec-plan-accepted", domain.SpecPlanAcceptedData{
		SpecID: goldenSpecID,
		Rows: []domain.AcceptedRow{
			{ID: "G4", Behaviour: "specguard passes", Where: "local", Command: "just test-one ./internal/platform/specguard TestRun_Outcomes"},
		},
		Tasks:       []string{"1. Port specguard"},
		GateCommand: "just gate",
		Folder:      "/repo/agentink",
		Fingerprint: goldenFingerprint,
		Dropped:     []string{"G0"},
	})
}

func TestGolden_SpecDoneAccepted(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

	eventgolden.Check(t, "events/specflow/v1/spec-done-accepted", "spec-done-accepted", domain.SpecDoneAcceptedData{
		SpecID:      goldenSpecID,
		Folder:      "/repo/agentink",
		Fingerprint: goldenFingerprint,
		Commit:      "9129209",
		Rows: []domain.DoneRow{
			{
				AcceptedRow: domain.AcceptedRow{ID: "G4", Behaviour: "specguard passes", Where: "local", Command: "just test-one ./internal/platform/specguard TestRun_Outcomes"},
				State:       api.CheckConfirmed,
				Basis:       api.BasisRan,
				ResultID:    "01JTESTRESULT0000000000001",
				At:          &at,
			},
		},
		Closed: true,
	})
}

func TestGolden_ReviewRoundRecorded(t *testing.T) {
	t.Parallel()

	eventgolden.Check(t, "events/specflow/v1/review-round-recorded", "review-round-recorded", domain.ReviewRoundRecordedData{
		SpecID: goldenSpecID,
		Round:  1,
		Scope:  api.ReviewFull,
		Model:  "claude-opus",
		Findings: []api.ReviewFinding{
			{ID: "F1", Severity: api.SeverityBlocks, Title: "Missing upcaster", Where: "internal/app/profile.go:221", Outcome: api.FindingFixed},
		},
	})
}
