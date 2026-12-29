package workflowkit

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func TestWorkflowContentYAMLRoundTrip(t *testing.T) {
	t.Parallel()

	orig := api.WorkflowContent{
		Version:     1,
		ID:          "my-flow",
		Name:        "Własny Flow: Zespół",
		Description: "Opis z dwukropkiem: i polskimi znakami ąćęłńóśźż",
		Overview:    "Line one of overview.\nLine two with `agentink-cli ask --round-id r1`.",
		Rules: []string{
			"Zawsze pytaj właściciela przez `agentink-cli ask`.",
			"Nie symuluj wyników QA.",
		},
		Practices: []string{
			"Analyst i Researcher na lżejszym modelu.",
		},
		Stages: []api.WorkflowStageContent{
			{
				ID:              "discovery",
				Title:           "Discovery (Light)",
				Description:     "Fast problem framing + citations.",
				Prompt:          "Step 1: Read docs.\nStep 2: Cite path:line.",
				ClarifyGuidance: "Ask only blockers in one round.",
				CriticGuidance:  "Check concrete call paths.",
				Deliverables:    []string{"Problem statement", "Cited file list"},
			},
		},
	}

	raw := RenderWorkflowContentYAML(orig)

	parsed, err := ParseWorkflowContentYAML([]byte(raw))
	if err != nil {
		t.Fatalf("ParseWorkflowContentYAML failed: %v\nYAML:\n%s", err, raw)
	}

	if parsed.ID != orig.ID || parsed.Name != orig.Name || parsed.Description != orig.Description {
		t.Fatalf("header mismatch:\ngot:  %+v\nwant: %+v", parsed, orig)
	}

	if parsed.Overview != orig.Overview {
		t.Fatalf("overview mismatch:\ngot:  %q\nwant: %q", parsed.Overview, orig.Overview)
	}

	if len(parsed.Rules) != 2 || parsed.Rules[0] != orig.Rules[0] {
		t.Fatalf("rules mismatch: %+v", parsed.Rules)
	}

	if len(parsed.Stages) != 1 || parsed.Stages[0].Prompt != orig.Stages[0].Prompt || len(parsed.Stages[0].Deliverables) != 2 {
		t.Fatalf("stages mismatch: %+v", parsed.Stages)
	}
}

func TestParseWorkflowContentYAMLRejectsInvalid(t *testing.T) {
	t.Parallel()

	if _, err := ParseWorkflowContentYAML([]byte("   \n# comment only\n")); !errors.Is(err, ErrInvalidWorkflowContent) {
		t.Fatalf("expected ErrInvalidWorkflowContent on empty doc, got %v", err)
	}

	if _, err := ParseWorkflowContentYAML([]byte("version: not-a-number\nid: bad\n")); !errors.Is(err, ErrInvalidWorkflowContent) {
		t.Fatalf("expected ErrInvalidWorkflowContent on bad version, got %v", err)
	}
}

func TestBuiltinPresetsValidateAndOptimizeAnalystResearcher(t *testing.T) {
	t.Parallel()

	presets := BuiltinWorkflowPresets()
	if len(presets) < 4 {
		t.Fatalf("expected >=4 built-in presets, got %d", len(presets))
	}

	foundStandard := false

	for _, p := range presets {
		raw, err := json.Marshal(p.Definition)
		if err != nil {
			t.Fatalf("marshal preset %s: %v", p.ID, err)
		}

		if _, err := ValidateAndNormalizeWorkflowJSON(raw); err != nil {
			t.Fatalf("preset %s failed schema validation: %v", p.ID, err)
		}

		if _, err := ParseWorkflowContentYAML([]byte(p.ContentYAML)); err != nil {
			t.Fatalf("preset %s content YAML failed parse: %v", p.ID, err)
		}

		if p.ID == "spec-flow" {
			foundStandard = true

			for _, st := range p.Definition.Stages {
				if (st.ID == "analyst" || st.ID == "researcher") && st.Effort != "medium" {
					t.Errorf("expected lighter medium effort for %s in stock spec-flow preset, got %q", st.ID, st.Effort)
				}
			}
		}
	}

	if !foundStandard {
		t.Fatal("missing built-in spec-flow preset")
	}
}

const testStudioFlowID = "studio-flow"

func TestWorkflowLibraryCRUD(t *testing.T) {
	t.Parallel()

	libDir := filepath.Join(t.TempDir(), "workflows")
	lib := NewWorkflowLibrary(libDir)

	customWF := api.WorkflowDefinition{
		ID:    testStudioFlowID,
		Label: "Studio Flow",
		Stages: []api.StageDefinition{
			{ID: "idea", Label: "Idea", AllowedStatuses: []string{statusTodo}, DefaultStatus: statusTodo, Role: stageBacklog},
			{ID: "ship", Label: "Ship", AllowedStatuses: []string{statusDone}, DefaultStatus: statusDone, Terminal: true, Role: stageDone},
		},
	}

	saved, err := lib.Save(testStudioFlowID, customWF, "")
	if err != nil {
		t.Fatalf("lib.Save: %v", err)
	}

	if saved.ID != testStudioFlowID || saved.Builtin {
		t.Fatalf("unexpected saved preset: %+v", saved)
	}

	got, err := lib.Get(testStudioFlowID)
	if err != nil || got.Label != "Studio Flow" {
		t.Fatalf("lib.Get: (%+v, %v)", got, err)
	}

	if err := lib.Delete("spec-flow"); !errors.Is(err, ErrBuiltinPreset) {
		t.Fatalf("expected ErrBuiltinPreset deleting stock spec-flow, got %v", err)
	}

	if err := lib.Delete(testStudioFlowID); err != nil {
		t.Fatalf("lib.Delete custom: %v", err)
	}
}

func TestProjectWorkflowBundleRoundTrip(t *testing.T) {
	t.Parallel()

	customWF := api.WorkflowDefinition{
		ID:    testStudioFlowID,
		Label: "Studio Flow",
		Stages: []api.StageDefinition{
			{ID: "idea", Label: "Idea", AllowedStatuses: []string{statusTodo}, DefaultStatus: statusTodo, Role: stageBacklog},
			{ID: "ship", Label: "Ship", AllowedStatuses: []string{statusDone}, DefaultStatus: statusDone, Terminal: true, Role: stageDone},
		},
	}

	repo := t.TempDir()
	yamlText := "version: 1\nid: studio-flow\nname: Studio Flow\noverview: |\n  Custom repo workflow.\n"

	if _, _, _, err := SaveProjectWorkflow(repo, customWF, yamlText); err != nil {
		t.Fatalf("SaveProjectWorkflow: %v", err)
	}

	wf, src, content, rawYAML, hasCustom, err := LoadProjectWorkflowBundle(repo)
	if err != nil {
		t.Fatalf("LoadProjectWorkflowBundle: %v", err)
	}

	if src != "file" || !hasCustom || wf.ID != testStudioFlowID || content == nil || !strings.Contains(rawYAML, "Custom repo workflow.") {
		t.Fatalf("unexpected bundle: wf=%+v src=%q hasCustom=%v content=%+v", wf, src, hasCustom, content)
	}

	if _, err := os.Stat(filepath.Join(repo, ".agentink", "spec-flow.yaml")); err != nil {
		t.Fatalf("expected .agentink/spec-flow.yaml on disk: %v", err)
	}
}

// The checks block outlives a save in the Workflow Studio, and one that a guard
// cannot work with is refused.
func TestWorkflowChecks_SavedAndValidated(t *testing.T) {
	t.Parallel()

	stages := []api.StageDefinition{
		{ID: "start", Label: "Start", AllowedStatuses: []string{"doing"}},
		{ID: "end", Label: "End", AllowedStatuses: []string{statusDone}, Terminal: true},
	}

	last := stages[1].ID
	flow := func(checks *api.WorkflowChecks, guards ...string) api.WorkflowDefinition {
		return api.WorkflowDefinition{
			ID: testStudioFlowID, Label: testStudioFlowID, Stages: stages, Checks: checks,
			Transitions: []api.TransitionRule{{From: "*", To: last, Guards: guards}},
		}
	}

	want := &api.WorkflowChecks{GateCommand: "just gate", Ignore: []string{"docs/"}, OwnerPlaces: []string{"paid"}, Exempt: []string{"INK-9"}}
	repo := t.TempDir()

	if _, _, _, err := SaveProjectWorkflow(repo, flow(want, GuardCurrentChecks), ""); err != nil {
		t.Fatal(err)
	}

	if got, _, err := LoadDefinition(repo); err != nil || !reflect.DeepEqual(got.Checks, want) {
		t.Fatalf("checks: %+v, %v", got.Checks, err)
	}

	for name, wf := range map[string]api.WorkflowDefinition{
		"no verification":     flow(nil, GuardCurrentChecks),
		"both guards":         flow(want, GuardAcceptedPlan, GuardCurrentChecks),
		"an unknown guard":    flow(want, "require_luck"),
		"a path outside":      flow(&api.WorkflowChecks{Ignore: []string{"../docs/"}}),
		"the whole checkout":  flow(&api.WorkflowChecks{Ignore: []string{"./"}}),
		"a pattern as a path": flow(&api.WorkflowChecks{Ignore: []string{"docs/*.md"}}),
	} {
		if _, _, _, err := SaveProjectWorkflow(t.TempDir(), wf, ""); !errors.Is(err, ErrInvalidWorkflow) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestBuildTransformPromptTargetsAgents(t *testing.T) {
	t.Parallel()

	resp := BuildTransformPrompt(api.TransformPromptRequest{
		TargetAgent:  "claude",
		Project:      "demo",
		ExistingSpec: "We have 3 stages: Design, Build, Release.",
	})

	if resp.TargetAgent != "claude" || !strings.Contains(resp.Prompt, ".agentink/workflow.json") || !strings.Contains(resp.Prompt, ".agentink/spec-flow.yaml") {
		t.Fatalf("unexpected transform prompt: %+v", resp)
	}

	if !strings.Contains(resp.Prompt, "Design, Build, Release") {
		t.Fatalf("expected user notes embedded in prompt")
	}
}

// Only a spec with status done is over, and to stay so asks for nothing.
func TestCrossingOf_WasDone(t *testing.T) {
	t.Parallel()

	const dropped = "dropped"

	wf := defaultSpecFlowWorkflow()
	wf.Stages = append(wf.Stages, api.StageDefinition{ID: dropped, Label: "Dropped", AllowedStatuses: []string{statusDone}, Terminal: true})
	wf.Transitions = []api.TransitionRule{
		{From: "*", To: stageDeveloper, Guards: []string{GuardCurrentChecks}},
		{From: "*", To: stageDone, Guards: []string{GuardCurrentChecks}},
	}

	for _, c := range []struct {
		step, status, to string
		want             bool
		guard            string
	}{
		{stageDone, statusDone, stageDeveloper, true, GuardCurrentChecks},
		{stageDone, statusDoing, stageDeveloper, false, GuardCurrentChecks},
		{stageDone, statusDone, stageDone, true, ""},
		{stageDone, statusDoing, stageDone, false, GuardCurrentChecks},
		{dropped, statusDone, stageDone, true, GuardCurrentChecks},
		{stageQA, statusDoing, stageDeveloper, false, GuardCurrentChecks},
	} {
		x, err := CrossingOf(wf, c.step, c.status, c.to, statusDoing)
		if err != nil || x.WasDone != c.want || x.Guard != c.guard {
			t.Errorf("%s/%s -> %s: %v, %q, %v", c.step, c.status, c.to, x.WasDone, x.Guard, err)
		}
	}
}

func TestPlanNeeded(t *testing.T) {
	t.Parallel()

	wf := api.WorkflowDefinition{ID: "shop", Stages: []api.StageDefinition{{ID: "plan"}, {ID: stageBuild}, {ID: "gate"}}}
	wf.Transitions = []api.TransitionRule{{From: "*", To: stageBuild, Guards: []string{GuardCurrentChecks}}}

	if PlanNeeded(wf, "gate", "doing") {
		t.Error("a workflow that asks for no plan needs none")
	}

	wf.Transitions = []api.TransitionRule{{From: "*", To: "plan"}, {From: "*", To: stageBuild, Guards: []string{GuardAcceptedPlan}}}
	for step, want := range map[string]bool{"plan": false, stageBuild: true, "gate": true} {
		if got := PlanNeeded(wf, step, "doing"); got != want {
			t.Errorf("at %s: %v", step, got)
		}
	}
}
