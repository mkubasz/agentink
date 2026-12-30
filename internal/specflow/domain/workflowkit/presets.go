package workflowkit

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// Workflow file paths and guard identifiers shared with specflow/domain.
const (
	WorkflowConfigRelPath        = ".agentink/workflow.json"
	MaxWorkflowFileBytes         = 262144
	GuardNoOpenCriticalQuestions = "require_no_open_critical_questions"
	GuardRequireNote             = "require_note"

	levelLight      = "light"
	levelMedium     = "medium"
	levelHigh       = "high"
	statusTodo      = "todo"
	statusDoing     = "doing"
	statusBlocked   = "blocked"
	statusDone      = "done"
	stageBacklog    = "backlog"
	stageAnalyst    = "analyst"
	stageResearcher = "researcher"
	stageArchitect  = "architect"
	stageDeveloper  = "developer"
	stageQA         = "qa"
	stageDone       = "done"
	stageFix        = "fix"
	stageVerify     = "verify"
	stagePlan       = "plan"
	stageBuild      = "build"
	modelSonnet     = "sonnet"
	modelOpus       = "opus"
	criticNone      = "none"
	criticBalanced  = "balanced"
	criticHard      = "hard"
	roleResearch    = "research"
	roleArch        = "architecture"
	roleDev         = "development"
	labelDone       = "Done"
)

// ErrInvalidWorkflow indicates a malformed or invalid workflow JSON configuration.
var (
	ErrInvalidWorkflow = errors.New("specflow: invalid workflow")
	ErrPresetNotFound  = errors.New("specflow: workflow preset not found")
	ErrBuiltinPreset   = errors.New("specflow: cannot delete built-in workflow preset")
	validPresetIDRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
)

// BuiltinWorkflowPresets returns AgentInk's curated workflow + YAML content library.
// Every preset reflects lessons learned from running spec-flow in AgentInk (e.g.,
// lighter models/efforts for Analyst & Researcher, single Architect critic on medium).
func BuiltinWorkflowPresets() []api.WorkflowPreset {
	return []api.WorkflowPreset{
		presetSpecFlowStandard(),
		presetSpecFlowLean(),
		presetQuickFix(),
		presetResearchFirst(),
	}
}

func presetSpecFlowStandard() api.WorkflowPreset {
	wf := api.WorkflowDefinition{
		ID:           "spec-flow",
		Label:        "Spec Flow (Optimized)",
		Description:  "Full 7-stage evidence-backed spec workflow with lighter Analyst/Researcher discovery tiers, Architect decision briefs, fresh reviewer, and real-command QA gate.",
		DefaultLevel: levelMedium,
		ContentFile:  ContentConfigRelPath,
		Levels: map[string]api.WorkflowLevelRule{
			levelLight:  {Summary: "Single-area bounded change: planner -> build -> gate -> close in one run.", MaxTasks: 3, MaxQuestions: 2, HardCriticPasses: 0, RequireADR: false, Postmortem: false},
			levelMedium: {Summary: "Default for single-owner repos: Analyst + Researcher combined, one Architect hard-critic pass.", MaxTasks: 8, MaxQuestions: 8, HardCriticPasses: 1, RequireADR: false, Postmortem: true},
			levelHigh:   {Summary: "Tripwire change (contracts, migrations, auth, money, multi-area): full critic passes and ADR.", MaxTasks: 30, MaxQuestions: 20, HardCriticPasses: 3, RequireADR: true, Postmortem: true},
		},
		Stages: []api.StageDefinition{
			{ID: stageBacklog, Label: "Backlog", AllowedStatuses: []string{statusTodo}, DefaultStatus: statusTodo, Role: stageBacklog, Description: "Queued specs and plan items waiting to enter discovery."},
			{ID: stageAnalyst, Label: "Analyst", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: "analysis", Actor: stageAnalyst, DefaultLevel: levelMedium, Model: modelSonnet, Effort: levelMedium, Critic: criticNone, Description: "Frames problem, observable Done criteria, Must-Not invariants, and tripwires.", PromptHint: "Keep framing crisp; run tripwires yes/no; ask only scope gaps in one agentink-cli ask round."},
			{ID: stageResearcher, Label: "Researcher", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: roleResearch, Actor: stageResearcher, DefaultLevel: levelMedium, Model: modelSonnet, Effort: levelMedium, Critic: criticNone, Description: "Gathers path:line facts about plans, ADRs, structure, and existing helpers; no opinions.", PromptHint: "Cite path:line for every fact; verify external CLI flags with a minimal probe before Architect."},
			{ID: stageArchitect, Label: "Architect", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: roleArch, Actor: stageArchitect, DefaultLevel: levelHigh, Model: modelOpus, Effort: levelHigh, Critic: criticHard, Description: "Prepares decision briefs, ADR, task proofs, and concrete QA gate rows.", PromptHint: "Batch all decision points into one agentink-cli ask --round-id with recommended option first."},
			{ID: stageDeveloper, Label: "Developer", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: roleDev, Actor: stageDeveloper, DefaultLevel: levelHigh, Model: modelOpus, Effort: levelHigh, Critic: criticBalanced, Description: "Builds tasks TDD-first with red->green proofs, fresh review rounds, and clean commits.", PromptHint: "Run just gate before review round 1; fix findings cleanly; never leave assumed decisions unasked."},
			{ID: stageQA, Label: "QA", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: stageQA, Actor: stageQA, DefaultLevel: levelMedium, Model: modelOpus, Effort: levelMedium, Critic: criticNone, Description: "Executes every gate row where the product runs and records real command output.", PromptHint: "Never fabricate results; wrap live/paid steps with a free rehearsal first."},
			{ID: stageDone, Label: labelDone, AllowedStatuses: []string{statusDone}, DefaultStatus: statusDone, Terminal: true, Role: stageDone, Description: "Accepted ADR, green gate, archived record, and optional post-mortem."},
		},
	}

	content := api.WorkflowContent{
		Version:     1,
		ID:          wf.ID,
		Name:        wf.Label,
		Description: wf.Description,
		Overview: "Evidence-backed 7-stage workflow tuned from AgentInk's INK-3/4/8/10 runs.\n" +
			"Analyst and Researcher run on a lighter model/effort tier (sonnet/carbon at medium) while Architect, Developer, and Reviewer keep high reasoning strength.",
		Rules: []string{
			"Route every owner clarifying/decision question through `agentink-cli ask --round-id <id>` (recommended option first).",
			"Never fabricate QA results: every gate row records raw command output where it ran.",
			"Check existing ADRs and ## Decisions before asking the owner so settled choices are quoted, not re-asked.",
			"Prefer medium level on single-owner local repos unless a tripwire truly requires high ceremony.",
		},
		Practices: []string{
			"Run Analyst + Researcher on a lighter tier (sonnet/medium or carbon-medium) to cut discovery latency.",
			"Run one fresh hard critic at Architect on medium; keep fresh balanced reviewer on every diff.",
			"Apply the Reachability Rule in critique: require concrete path:line -> path:line call paths.",
		},
		Stages: stageContentsFromWorkflow(wf),
	}

	return api.WorkflowPreset{
		ID:          wf.ID,
		Label:       wf.Label,
		Description: wf.Description,
		Builtin:     true,
		Definition:  wf,
		ContentYAML: RenderWorkflowContentYAML(content),
		Content:     &content,
	}
}

func presetSpecFlowLean() api.WorkflowPreset {
	wf := api.WorkflowDefinition{
		ID:           "spec-flow-lean",
		Label:        "Spec Flow Lean (5-Stage)",
		Description:  "High-velocity 5-stage workflow combining Analyst + Researcher into one Discovery step with lighter effort, ideal for fast single-owner iteration.",
		DefaultLevel: levelMedium,
		ContentFile:  ContentConfigRelPath,
		Levels: map[string]api.WorkflowLevelRule{
			levelLight:  {Summary: "Skip straight to Plan -> Build -> Done (<=3 tasks).", MaxTasks: 3, MaxQuestions: 2, HardCriticPasses: 0, RequireADR: false, Postmortem: false},
			levelMedium: {Summary: "Discovery (medium) -> Plan (high) -> Build+Verify -> Done.", MaxTasks: 8, MaxQuestions: 6, HardCriticPasses: 1, RequireADR: false, Postmortem: false},
			levelHigh:   {Summary: "Adds ADR + full critic pass before Build.", MaxTasks: 20, MaxQuestions: 12, HardCriticPasses: 2, RequireADR: true, Postmortem: true},
		},
		Stages: []api.StageDefinition{
			{ID: stageBacklog, Label: "Backlog", AllowedStatuses: []string{statusTodo}, DefaultStatus: statusTodo, Role: stageBacklog, Description: "Queued ideas and tasks."},
			{ID: "discovery", Label: "Discovery", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: roleResearch, Actor: stageResearcher, DefaultLevel: levelLight, Model: modelSonnet, Effort: levelMedium, Critic: criticNone, Description: "Combined problem framing + path:line codebase scan in one lightweight pass.", PromptHint: "Produce 5-line problem/done brief + cited touchpoints; raise only real blocking questions via agentink-cli ask."},
			{ID: stagePlan, Label: "Plan", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: roleArch, Actor: stageArchitect, DefaultLevel: levelMedium, Model: modelOpus, Effort: levelHigh, Critic: criticHard, Description: "Decision brief, concise implementation plan, and concrete verification checklist.", PromptHint: "Batch all decisions into one agentink-cli ask round; write crisp TDD tasks + verification commands."},
			{ID: stageBuild, Label: "Build & Verify", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: roleDev, Actor: stageDeveloper, DefaultLevel: levelHigh, Model: modelOpus, Effort: levelHigh, Critic: criticBalanced, Description: "Implement, test, lint, review diff, and run verification gate.", PromptHint: "Run full gate + targeted proofs before moving to Done."},
			{ID: stageDone, Label: labelDone, AllowedStatuses: []string{statusDone}, DefaultStatus: statusDone, Terminal: true, Role: stageDone, Description: "Verified and shipped."},
		},
		Transitions: []api.TransitionRule{
			{From: stageBacklog, To: "discovery"},
			{From: stageBacklog, To: stagePlan},
			{From: "discovery", To: stagePlan, Guards: []string{GuardNoOpenCriticalQuestions}},
			{From: stagePlan, To: stageBuild, Guards: []string{GuardNoOpenCriticalQuestions}},
			{From: stageBuild, To: stageDone, Guards: []string{GuardNoOpenCriticalQuestions, GuardRequireNote}},
			{From: stageBuild, To: stagePlan, Guards: []string{GuardRequireNote}},
		},
	}

	content := api.WorkflowContent{
		Version:     1,
		ID:          wf.ID,
		Name:        wf.Label,
		Description: wf.Description,
		Overview:    "Streamlined 5-stage workflow merging Analyst and Researcher into Discovery on a lighter model tier while preserving decision rounds, TDD proofs, and fresh diff review.",
		Rules: []string{
			"Combine scope framing and codebase citations in Discovery without burning Opus/Neon High.",
			"Every decision point goes to the owner in one batched `agentink-cli ask --round-id` round.",
			"Require green tests/lint and a closing note before moving to Done.",
		},
		Practices: []string{
			"Ideal default for personal tools and rapid iteration where 7 stages feel too heavy.",
			"Escalate to `spec-flow` or `high` level if contracts, auth, or data migrations are touched.",
		},
		Stages: stageContentsFromWorkflow(wf),
	}

	return api.WorkflowPreset{
		ID:          wf.ID,
		Label:       wf.Label,
		Description: wf.Description,
		Builtin:     true,
		Definition:  wf,
		ContentYAML: RenderWorkflowContentYAML(content),
		Content:     &content,
	}
}

func presetQuickFix() api.WorkflowPreset {
	wf := api.WorkflowDefinition{
		ID:           "quick-fix",
		Label:        "Quick Fix & Bug Ops",
		Description:  "Focused 4-stage bug-fix workflow: reproduce red test -> patch root cause -> verify -> done.",
		DefaultLevel: levelLight,
		ContentFile:  ContentConfigRelPath,
		Stages: []api.StageDefinition{
			{ID: "triage", Label: "Triage", AllowedStatuses: []string{statusTodo, statusDoing}, DefaultStatus: statusTodo, Role: stageBacklog, Actor: stageResearcher, DefaultLevel: levelLight, Model: modelSonnet, Effort: "low", Critic: criticNone, Description: "Reproduce bug, capture failing test/log, confirm root cause.", PromptHint: "Find root cause with path:line and write a failing regression test before touching production code."},
			{ID: stageFix, Label: "Fix", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: roleDev, Actor: stageDeveloper, DefaultLevel: levelLight, Model: modelSonnet, Effort: levelHigh, Critic: criticBalanced, Description: "Minimal root-cause fix turning the failing test green.", PromptHint: "Fix the root cause cleanly; avoid unrelated refactors; escalate via agentink-cli ask if a design decision is needed."},
			{ID: stageVerify, Label: "Verify", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: stageQA, Actor: stageQA, DefaultLevel: levelLight, Model: modelSonnet, Effort: levelMedium, Critic: criticNone, Description: "Run regression test, full test suite, and live repro check.", PromptHint: "Record exact command output proving the bug is gone and no regressions appeared."},
			{ID: stageDone, Label: labelDone, AllowedStatuses: []string{statusDone}, DefaultStatus: statusDone, Terminal: true, Role: stageDone, Description: "Bug verified fixed and committed."},
		},
		Transitions: []api.TransitionRule{
			{From: "triage", To: stageFix},
			{From: stageFix, To: stageVerify, Guards: []string{GuardNoOpenCriticalQuestions}},
			{From: stageVerify, To: stageDone, Guards: []string{GuardNoOpenCriticalQuestions, GuardRequireNote}},
			{From: stageVerify, To: stageFix, Guards: []string{GuardRequireNote}},
		},
	}

	content := api.WorkflowContent{
		Version:     1,
		ID:          wf.ID,
		Name:        wf.Label,
		Description: wf.Description,
		Overview:    "Fast 4-stage incident and bug-fix workflow enforcing a red reproduction test before patching.",
		Rules: []string{
			"Never patch without reproducing the failure first (red test or captured command failure).",
			"If fixing reveals a product/architecture decision, stop and ask via `agentink-cli ask`.",
		},
		Practices: []string{
			"Use lightweight models for triage and verification; keep a fresh balanced review on non-trivial diffs.",
		},
		Stages: stageContentsFromWorkflow(wf),
	}

	return api.WorkflowPreset{
		ID:          wf.ID,
		Label:       wf.Label,
		Description: wf.Description,
		Builtin:     true,
		Definition:  wf,
		ContentYAML: RenderWorkflowContentYAML(content),
		Content:     &content,
	}
}

func presetResearchFirst() api.WorkflowPreset {
	wf := api.WorkflowDefinition{
		ID:           "research-first",
		Label:        "Research & Architecture Spike",
		Description:  "6-stage workflow for deep research, benchmarks, RFCs, and prototypes before production commitment.",
		DefaultLevel: levelMedium,
		ContentFile:  ContentConfigRelPath,
		Stages: []api.StageDefinition{
			{ID: "question", Label: "Question", AllowedStatuses: []string{statusTodo}, DefaultStatus: statusTodo, Role: stageBacklog, Actor: stageAnalyst, DefaultLevel: levelLight, Model: modelSonnet, Effort: levelMedium, Critic: criticNone, Description: "Define the hypothesis, evaluation criteria, and timebox."},
			{ID: "explore", Label: "Explore", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: roleResearch, Actor: stageResearcher, DefaultLevel: levelMedium, Model: modelSonnet, Effort: levelMedium, Critic: criticNone, Description: "Gather primary sources, benchmarks, and codebase constraints."},
			{ID: "synthesize", Label: "Synthesize", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: "analysis", Actor: stageArchitect, DefaultLevel: levelMedium, Model: modelOpus, Effort: levelHigh, Critic: criticHard, Description: "Compare 2-4 concrete options with pros, cons, and evidence."},
			{ID: "decide", Label: "Decide", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: roleArch, Actor: stageArchitect, DefaultLevel: levelHigh, Model: modelOpus, Effort: levelHigh, Critic: criticNone, Description: "Present structured decision brief in AgentInk Inbox and lock ADR."},
			{ID: "prototype", Label: "Prototype", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: roleDev, Actor: stageDeveloper, DefaultLevel: levelMedium, Model: modelSonnet, Effort: levelHigh, Critic: criticBalanced, Description: "Build a throwaway or vertical-slice proof validating key risks."},
			{ID: "archive", Label: "Archive", AllowedStatuses: []string{statusDone}, DefaultStatus: statusDone, Terminal: true, Role: stageDone, Description: "Publish findings report, ADR, and next-step spec queue."},
		},
	}

	content := api.WorkflowContent{
		Version:     1,
		ID:          wf.ID,
		Name:        wf.Label,
		Description: wf.Description,
		Overview:    "Discovery-first workflow separating evidence gathering from architectural commitment.",
		Rules: []string{
			"Cite every benchmark, file, and external doc; separate observed facts from hypotheses.",
			"Present options with explicit trade-offs via `agentink-cli ask` in the Decide stage.",
		},
		Practices: []string{
			"Run Explore on fast/medium models and reserve deep reasoning for Synthesize and Decide.",
		},
		Stages: stageContentsFromWorkflow(wf),
	}

	return api.WorkflowPreset{
		ID:          wf.ID,
		Label:       wf.Label,
		Description: wf.Description,
		Builtin:     true,
		Definition:  wf,
		ContentYAML: RenderWorkflowContentYAML(content),
		Content:     &content,
	}
}

func stageContentsFromWorkflow(wf api.WorkflowDefinition) []api.WorkflowStageContent {
	out := make([]api.WorkflowStageContent, 0, len(wf.Stages))

	for _, st := range wf.Stages {
		prompt := st.PromptHint
		if prompt == "" {
			prompt = fmt.Sprintf("Execute stage %s (%s). Keep findings cited and route owner decisions via `agentink-cli ask`.", st.Label, st.ID)
		}

		out = append(out, api.WorkflowStageContent{
			ID:          st.ID,
			Title:       st.Label,
			Description: st.Description,
			Prompt:      prompt,
		})
	}

	return out
}

// DefaultContentForWorkflow builds a clean WorkflowContent document matching wf.
func DefaultContentForWorkflow(wf api.WorkflowDefinition) api.WorkflowContent {
	for _, p := range BuiltinWorkflowPresets() {
		if p.ID == wf.ID && p.Content != nil {
			return *p.Content
		}
	}

	return api.WorkflowContent{
		Version:     1,
		ID:          wf.ID,
		Name:        wf.Label,
		Description: wf.Description,
		Overview:    fmt.Sprintf("Custom workflow %q managed by AgentInk.", wf.Label),
		Rules: []string{
			"Route owner clarifying and decision questions through `agentink-cli ask --round-id <id>`.",
			"Record concrete verification evidence before moving cards to terminal stages.",
		},
		Stages: stageContentsFromWorkflow(wf),
	}
}

// LoadProjectWorkflowBundle loads both .agentink/workflow.json and optional
// .agentink/spec-flow.yaml (or wf.ContentFile) from projectRoot.
func LoadProjectWorkflowBundle(projectRoot string) (api.WorkflowDefinition, string, *api.WorkflowContent, string, bool, error) {
	wf, present, err := LoadDefinition(projectRoot)
	if err != nil {
		return defaultSpecFlowWorkflow(), "default", nil, "", false, err
	}

	source := "default"
	if present {
		source = "file"
	}

	contentRel := strings.TrimSpace(wf.ContentFile)
	if contentRel == "" {
		contentRel = ContentConfigRelPath
	}

	if strings.TrimSpace(projectRoot) == "" {
		return wf, source, nil, "", false, nil
	}

	raw, ok, readErr := loadProjectContentFile(projectRoot, contentRel)
	if readErr != nil {
		return wf, source, nil, "", false, readErr
	}

	if !ok {
		return wf, source, nil, "", false, nil
	}

	parsed, parseErr := ParseWorkflowContentYAML(raw)
	if parseErr != nil {
		return wf, source, nil, string(raw), true, parseErr
	}

	if valErr := ValidateWorkflowContentForDefinition(wf, parsed); valErr != nil {
		return wf, source, nil, string(raw), true, valErr
	}

	return wf, source, &parsed, string(raw), true, nil
}

func loadProjectContentFile(projectRoot, relPath string) ([]byte, bool, error) {
	absPath, exists, err := safeProjectRelPath(projectRoot, relPath)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %w", ErrInvalidWorkflowContent, err)
	}

	if !exists {
		return nil, false, nil
	}

	info, err := os.Stat(absPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}

		return nil, false, fmt.Errorf("%w: stat: %w", ErrInvalidWorkflowContent, err)
	}

	if info.Size() > MaxContentFileBytes {
		return nil, true, fmt.Errorf("%w: file exceeds %d bytes", ErrInvalidWorkflowContent, MaxContentFileBytes)
	}

	raw, err := os.ReadFile(absPath) //nolint:gosec // verified by safeProjectRelPath
	if err != nil {
		return nil, true, fmt.Errorf("%w: read: %w", ErrInvalidWorkflowContent, err)
	}

	return raw, true, nil
}

// LoadDefinition reads a project's workflow file; it is false and the default
// workflow when there is none.
func LoadDefinition(projectRoot string) (api.WorkflowDefinition, bool, error) {
	if strings.TrimSpace(projectRoot) == "" {
		return defaultSpecFlowWorkflow(), false, nil
	}

	absPath, exists, err := safeProjectRelPath(projectRoot, WorkflowConfigRelPath)
	if err != nil {
		return api.WorkflowDefinition{}, true, fmt.Errorf("%w: %w", ErrInvalidWorkflow, err)
	}

	if !exists {
		return defaultSpecFlowWorkflow(), false, nil
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return api.WorkflowDefinition{}, true, fmt.Errorf("%w: stat: %w", ErrInvalidWorkflow, err)
	}

	if info.Size() > MaxWorkflowFileBytes {
		return api.WorkflowDefinition{}, true, fmt.Errorf("%w: file exceeds %d bytes", ErrInvalidWorkflow, MaxWorkflowFileBytes)
	}

	raw, err := os.ReadFile(absPath) //nolint:gosec // verified by safeProjectRelPath
	if err != nil {
		return api.WorkflowDefinition{}, true, fmt.Errorf("%w: read: %w", ErrInvalidWorkflow, err)
	}

	wf, err := ValidateAndNormalizeWorkflowJSON(raw)
	if err != nil {
		return api.WorkflowDefinition{}, true, err
	}

	return wf, true, nil
}

// ValidateAndNormalizeWorkflowJSON validates raw workflow JSON against contracts/workflow.schema.json
// and checks stage ID uniqueness, default statuses, and transition endpoints/guards.
func ValidateAndNormalizeWorkflowJSON(raw []byte) (api.WorkflowDefinition, error) {
	if err := contracts.Validate(contracts.Workflow, raw); err != nil {
		return api.WorkflowDefinition{}, fmt.Errorf("%w: %w", ErrInvalidWorkflow, err)
	}

	var wf api.WorkflowDefinition
	if err := json.Unmarshal(raw, &wf); err != nil {
		return api.WorkflowDefinition{}, fmt.Errorf("%w: %w", ErrInvalidWorkflow, err)
	}

	if wf.Label == "" {
		wf.Label = wf.ID
	}

	stageSet, err := normalizeStages(wf.Stages)
	if err != nil {
		return api.WorkflowDefinition{}, err
	}

	if err := validateTransitions(wf.Transitions, stageSet); err != nil {
		return api.WorkflowDefinition{}, err
	}

	if err := validateChecks(wf); err != nil {
		return api.WorkflowDefinition{}, err
	}

	return wf, nil
}

func normalizeStages(stages []api.StageDefinition) (map[string]struct{}, error) {
	stageSet := make(map[string]struct{}, len(stages))

	for i := range stages {
		st := &stages[i]
		if _, dup := stageSet[st.ID]; dup {
			return nil, fmt.Errorf("%w: duplicate stage id %q", ErrInvalidWorkflow, st.ID)
		}

		stageSet[st.ID] = struct{}{}

		if len(st.AllowedStatuses) == 0 {
			if st.Terminal {
				st.AllowedStatuses = []string{statusDone}
			} else {
				st.AllowedStatuses = []string{statusDoing}
			}
		}

		if st.DefaultStatus == "" {
			st.DefaultStatus = st.AllowedStatuses[0]
		}

		if !slices.Contains(st.AllowedStatuses, st.DefaultStatus) {
			return nil, fmt.Errorf("%w: stage %q default_status %q not in allowed_statuses", ErrInvalidWorkflow, st.ID, st.DefaultStatus)
		}
	}

	return stageSet, nil
}

func validateTransitions(transitions []api.TransitionRule, stageSet map[string]struct{}) error {
	for _, tr := range transitions {
		if tr.From != "*" {
			if _, ok := stageSet[tr.From]; !ok {
				return fmt.Errorf("%w: transition from unknown stage %q", ErrInvalidWorkflow, tr.From)
			}
		}

		if _, ok := stageSet[tr.To]; !ok {
			return fmt.Errorf("%w: transition to unknown stage %q", ErrInvalidWorkflow, tr.To)
		}

		for _, g := range tr.Guards {
			if !slices.Contains(guards, g) {
				return fmt.Errorf("%w: unknown guard %q", ErrInvalidWorkflow, g)
			}
		}
	}

	return nil
}

func defaultSpecFlowWorkflow() api.WorkflowDefinition {
	return api.WorkflowDefinition{
		ID:    "spec-flow",
		Label: "Spec Flow",
		Stages: []api.StageDefinition{
			{ID: stageBacklog, Label: "Backlog", AllowedStatuses: []string{statusTodo}, DefaultStatus: statusTodo, Role: stageBacklog},
			{ID: stageAnalyst, Label: "Analyst", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: "analysis"},
			{ID: stageResearcher, Label: "Researcher", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: roleResearch},
			{ID: stageArchitect, Label: "Architect", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: roleArch},
			{ID: stageDeveloper, Label: "Developer", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: roleDev},
			{ID: stageQA, Label: "QA", AllowedStatuses: []string{statusDoing, statusBlocked}, DefaultStatus: statusDoing, Role: stageQA},
			{ID: stageDone, Label: labelDone, AllowedStatuses: []string{statusDone}, DefaultStatus: statusDone, Terminal: true, Role: stageDone},
		},
	}
}

func safeProjectRelPath(projectRoot, relPath string) (string, bool, error) {
	cleanRel := filepath.ToSlash(filepath.Clean(relPath))
	if strings.HasPrefix(cleanRel, "/") || cleanRel == ".." || strings.HasPrefix(cleanRel, "../") {
		return "", false, errors.New("path escapes project root")
	}

	absRoot, err := filepath.Abs(projectRoot)
	if err != nil {
		return "", false, fmt.Errorf("resolve root: %w", err)
	}

	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", false, fmt.Errorf("eval root: %w", err)
	}

	candidate := filepath.Join(realRoot, filepath.FromSlash(cleanRel))
	if st, lerr := os.Lstat(candidate); lerr != nil { //nolint:gosec // candidate stays under realRoot via cleanRel check above
		if errors.Is(lerr, os.ErrNotExist) {
			return candidate, false, nil
		}

		return "", false, lerr
	} else if st.Mode()&os.ModeSymlink != 0 {
		return "", true, errors.New("symlink not permitted")
	}

	realFile, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", true, err
	}

	if realFile != realRoot && !strings.HasPrefix(realFile, realRoot+string(filepath.Separator)) {
		return "", true, errors.New("path escapes project root")
	}

	return realFile, true, nil
}

// SaveProjectWorkflow validates and atomically persists .agentink/workflow.json
// and optional .agentink/spec-flow.yaml inside projectRoot.
func SaveProjectWorkflow(projectRoot string, wf api.WorkflowDefinition, contentYAML string) (api.WorkflowDefinition, *api.WorkflowContent, string, error) {
	if strings.TrimSpace(projectRoot) == "" {
		return api.WorkflowDefinition{}, nil, "", fmt.Errorf("%w: project root is empty", ErrInvalidWorkflow)
	}

	cleanWF, err := validateWorkflowStruct(wf)
	if err != nil {
		return api.WorkflowDefinition{}, nil, "", err
	}

	parsedContent, finalYAML, err := prepareOptionalContentYAML(&cleanWF, contentYAML)
	if err != nil {
		return api.WorkflowDefinition{}, nil, "", err
	}

	outJSON, err := marshalWorkflowJSON(cleanWF)
	if err != nil {
		return api.WorkflowDefinition{}, nil, "", err
	}

	if err := writeProjectAgentInkFile(projectRoot, WorkflowConfigRelPath, outJSON); err != nil {
		return api.WorkflowDefinition{}, nil, "", err
	}

	contentRel := workflowContentRelPath(cleanWF)
	if finalYAML != "" {
		if err := writeProjectAgentInkFile(projectRoot, contentRel, []byte(finalYAML)); err != nil {
			return api.WorkflowDefinition{}, nil, "", err
		}

		return cleanWF, parsedContent, finalYAML, nil
	}

	// Preserve existing on-disk content file state without materializing synthesized YAML.
	existingContent, existingYAML := readExistingProjectContent(projectRoot, contentRel)

	return cleanWF, existingContent, existingYAML, nil
}

func validateWorkflowStruct(wf api.WorkflowDefinition) (api.WorkflowDefinition, error) {
	rawJSON, err := json.MarshalIndent(wf, "", "  ")
	if err != nil {
		return api.WorkflowDefinition{}, fmt.Errorf("%w: marshal: %w", ErrInvalidWorkflow, err)
	}

	return ValidateAndNormalizeWorkflowJSON(rawJSON)
}

func marshalWorkflowJSON(wf api.WorkflowDefinition) ([]byte, error) {
	outJSON, err := json.MarshalIndent(wf, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("%w: marshal clean: %w", ErrInvalidWorkflow, err)
	}

	return append(outJSON, '\n'), nil
}

func workflowContentRelPath(wf api.WorkflowDefinition) string {
	if rel := strings.TrimSpace(wf.ContentFile); rel != "" {
		return rel
	}

	return ContentConfigRelPath
}

func prepareOptionalContentYAML(cleanWF *api.WorkflowDefinition, contentYAML string) (*api.WorkflowContent, string, error) {
	finalYAML := strings.TrimSpace(contentYAML)
	if finalYAML == "" {
		return nil, "", nil
	}

	parsed, err := ParseWorkflowContentYAML([]byte(finalYAML))
	if err != nil {
		return nil, "", err
	}

	if strings.TrimSpace(parsed.ID) == "" {
		parsed.ID = cleanWF.ID
	}

	if err := ValidateWorkflowContentForDefinition(*cleanWF, parsed); err != nil {
		return nil, "", err
	}

	if strings.TrimSpace(cleanWF.ContentFile) == "" {
		cleanWF.ContentFile = ContentConfigRelPath
	}

	return &parsed, finalYAML + "\n", nil
}

func readExistingProjectContent(projectRoot, contentRel string) (*api.WorkflowContent, string) {
	raw, ok, readErr := loadProjectContentFile(projectRoot, contentRel)
	if readErr != nil || !ok {
		return nil, ""
	}

	existing, parseErr := ParseWorkflowContentYAML(raw)
	if parseErr != nil {
		return nil, ""
	}

	return &existing, string(raw)
}

func writeProjectAgentInkFile(projectRoot, relPath string, data []byte) error {
	cleanRel := filepath.ToSlash(filepath.Clean(relPath))
	if !strings.HasPrefix(cleanRel, ".agentink/") || strings.Contains(cleanRel, "..") {
		return fmt.Errorf("%w: path %q must stay under .agentink/", ErrInvalidWorkflow, relPath)
	}

	absRoot, err := filepath.Abs(projectRoot)
	if err != nil {
		return fmt.Errorf("%w: resolve root: %w", ErrInvalidWorkflow, err)
	}

	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return fmt.Errorf("%w: eval root: %w", ErrInvalidWorkflow, err)
	}

	dest := filepath.Join(realRoot, filepath.FromSlash(cleanRel))
	dir := filepath.Dir(dest)

	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // standard repo config directory
		return fmt.Errorf("%w: mkdir: %w", ErrInvalidWorkflow, err)
	}

	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil || (realDir != realRoot && !strings.HasPrefix(realDir, realRoot+string(filepath.Separator))) {
		return fmt.Errorf("%w: target directory escapes project root", ErrInvalidWorkflow)
	}

	if st, lerr := os.Lstat(dest); lerr == nil && st.Mode()&os.ModeSymlink != 0 { //nolint:gosec // dest validated under realRoot/.agentink/ above
		return fmt.Errorf("%w: %s must not be a symlink", ErrInvalidWorkflow, cleanRel)
	}

	return writeFileAtomically(dest, data)
}

func writeFileAtomically(dest string, data []byte) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // config directory
		return fmt.Errorf("specflow: mkdir %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".workflow-*.tmp")
	if err != nil {
		return fmt.Errorf("specflow: create temp: %w", err)
	}

	tmpPath := tmp.Name()
	cleanup := true

	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath) //nolint:gosec // temp file created in validated dest dir
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()

		return fmt.Errorf("specflow: write temp: %w", err)
	}

	if err := tmp.Close(); err != nil {
		return fmt.Errorf("specflow: close temp: %w", err)
	}

	if err := os.Rename(tmpPath, dest); err != nil { //nolint:gosec // dest validated under realRoot/.agentink/ by caller
		return fmt.Errorf("specflow: rename: %w", err)
	}

	cleanup = false

	return nil
}

// WorkflowLibrary manages built-in and custom global workflow presets under <data>/workflows/.
type WorkflowLibrary struct {
	dir string
}

// NewWorkflowLibrary constructs a preset store rooted at dir (typically <data>/workflows).
func NewWorkflowLibrary(dir string) *WorkflowLibrary {
	return &WorkflowLibrary{dir: strings.TrimSpace(dir)}
}

// List returns built-in presets followed by user-defined custom presets (custom IDs
// matching a built-in ID override that built-in in the returned list).
func (l *WorkflowLibrary) List() []api.WorkflowPreset {
	builtins := BuiltinWorkflowPresets()
	byID := make(map[string]api.WorkflowPreset, len(builtins))
	order := make([]string, 0, len(builtins))

	for _, p := range builtins {
		byID[p.ID] = p
		order = append(order, p.ID)
	}

	customs := l.loadCustomPresets()
	for _, cp := range customs {
		if _, exists := byID[cp.ID]; !exists {
			order = append(order, cp.ID)
		} else {
			cp.Builtin = true
		}

		byID[cp.ID] = cp
	}

	out := make([]api.WorkflowPreset, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}

	return out
}

// Get returns a preset by ID (checking custom overrides first, then built-ins).
func (l *WorkflowLibrary) Get(id string) (api.WorkflowPreset, error) {
	id = strings.TrimSpace(id)
	for _, p := range l.List() {
		if p.ID == id {
			return p, nil
		}
	}

	return api.WorkflowPreset{}, fmt.Errorf("%w: %q", ErrPresetNotFound, id)
}

// Save validates and persists a custom global workflow preset into <dir>/<id>/.
func (l *WorkflowLibrary) Save(id string, wf api.WorkflowDefinition, contentYAML string) (api.WorkflowPreset, error) {
	if l.dir == "" {
		return api.WorkflowPreset{}, fmt.Errorf("%w: workflow library dir is not configured", ErrInvalidWorkflow)
	}

	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		cleanID = strings.TrimSpace(wf.ID)
	}

	if !validPresetIDRegex.MatchString(cleanID) {
		return api.WorkflowPreset{}, fmt.Errorf("%w: invalid preset id %q", ErrInvalidWorkflow, cleanID)
	}

	wf.ID = cleanID

	cleanWF, err := validateWorkflowStruct(wf)
	if err != nil {
		return api.WorkflowPreset{}, err
	}

	parsedContent, finalYAML, err := preparePresetContent(cleanWF, contentYAML)
	if err != nil {
		return api.WorkflowPreset{}, err
	}

	presetDir := filepath.Join(l.dir, cleanID)
	if err := os.MkdirAll(presetDir, 0o755); err != nil { //nolint:gosec // hub workflow library dir
		return api.WorkflowPreset{}, fmt.Errorf("specflow: mkdir preset: %w", err)
	}

	outJSON, err := marshalWorkflowJSON(cleanWF)
	if err != nil {
		return api.WorkflowPreset{}, err
	}

	if err := writeFileAtomically(filepath.Join(presetDir, "workflow.json"), outJSON); err != nil {
		return api.WorkflowPreset{}, err
	}

	if err := writeFileAtomically(filepath.Join(presetDir, "content.yaml"), []byte(finalYAML)); err != nil {
		return api.WorkflowPreset{}, err
	}

	return api.WorkflowPreset{
		ID:          cleanWF.ID,
		Label:       cleanWF.Label,
		Description: cleanWF.Description,
		Builtin:     isBuiltinPresetID(cleanWF.ID),
		Definition:  cleanWF,
		ContentYAML: finalYAML,
		Content:     &parsedContent,
	}, nil
}

func preparePresetContent(cleanWF api.WorkflowDefinition, contentYAML string) (api.WorkflowContent, string, error) {
	finalYAML := strings.TrimSpace(contentYAML)
	if finalYAML == "" {
		parsed := DefaultContentForWorkflow(cleanWF)

		return parsed, RenderWorkflowContentYAML(parsed), nil
	}

	parsed, err := ParseWorkflowContentYAML([]byte(finalYAML))
	if err != nil {
		return api.WorkflowContent{}, "", err
	}

	if strings.TrimSpace(parsed.ID) == "" {
		parsed.ID = cleanWF.ID
	}

	if err := ValidateWorkflowContentForDefinition(cleanWF, parsed); err != nil {
		return api.WorkflowContent{}, "", err
	}

	return parsed, finalYAML + "\n", nil
}

// Delete removes a custom preset directory (or resets a customized built-in preset back to stock).
func (l *WorkflowLibrary) Delete(id string) error {
	cleanID := strings.TrimSpace(id)
	if !validPresetIDRegex.MatchString(cleanID) {
		return fmt.Errorf("%w: %q", ErrPresetNotFound, id)
	}

	if l.dir == "" {
		return fmt.Errorf("%w: %q", ErrPresetNotFound, id)
	}

	presetDir := filepath.Join(l.dir, cleanID)
	if _, err := os.Stat(presetDir); errors.Is(err, os.ErrNotExist) {
		if isBuiltinPresetID(cleanID) {
			return fmt.Errorf("%w: %q", ErrBuiltinPreset, cleanID)
		}

		return fmt.Errorf("%w: %q", ErrPresetNotFound, cleanID)
	}

	return os.RemoveAll(presetDir)
}

func (l *WorkflowLibrary) loadCustomPresets() []api.WorkflowPreset {
	if l.dir == "" {
		return nil
	}

	entries, err := os.ReadDir(l.dir)
	if err != nil {
		return nil
	}

	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() && validPresetIDRegex.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}

	sort.Strings(names)

	out := make([]api.WorkflowPreset, 0, len(names))

	for _, name := range names {
		pDir := filepath.Join(l.dir, name)

		rawWF, readErr := os.ReadFile(filepath.Join(pDir, "workflow.json")) //nolint:gosec // validated preset directory name
		if readErr != nil {
			continue
		}

		wf, parseErr := ValidateAndNormalizeWorkflowJSON(rawWF)
		if parseErr != nil {
			continue
		}

		var (
			content     api.WorkflowContent
			contentYAML string
		)

		if rawYAML, yErr := os.ReadFile(filepath.Join(pDir, "content.yaml")); yErr == nil { //nolint:gosec // validated preset directory name
			if parsed, cErr := ParseWorkflowContentYAML(rawYAML); cErr == nil {
				content = parsed
				contentYAML = string(rawYAML)
			}
		}

		if contentYAML == "" {
			content = DefaultContentForWorkflow(wf)
			contentYAML = RenderWorkflowContentYAML(content)
		}

		out = append(out, api.WorkflowPreset{
			ID:          wf.ID,
			Label:       wf.Label,
			Description: wf.Description,
			Builtin:     false,
			Definition:  wf,
			ContentYAML: contentYAML,
			Content:     &content,
		})
	}

	return out
}

func isBuiltinPresetID(id string) bool {
	for _, p := range BuiltinWorkflowPresets() {
		if p.ID == id {
			return true
		}
	}

	return false
}

// BuildTransformPrompt builds a ready-to-paste prompt for Claude Code, Antigravity CLI,
// or Codex to transform an existing user workflow/spec format into AgentInk's declarative
// `.agentink/workflow.json` + `.agentink/spec-flow.yaml` files.
func BuildTransformPrompt(req api.TransformPromptRequest) api.TransformPromptResponse {
	target := strings.ToLower(strings.TrimSpace(req.TargetAgent))

	var agentLabel string

	switch target {
	case "agy", "antigravity":
		target = "agy"
		agentLabel = "Antigravity CLI (agy)"
	case "codex":
		target = "codex"
		agentLabel = "Codex CLI"
	default:
		target = "claude"
		agentLabel = "Claude Code"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "You are helping me adapt my existing project workflow and spec conventions to **AgentInk** using %s.\n\n", agentLabel)
	b.WriteString("## Goal\n")
	b.WriteString("Inspect my current workflow/spec documentation (or the description below) and transform it into two clean, declarative files in this repository:\n")
	b.WriteString("1. `.agentink/workflow.json` — stage graph, allowed statuses, transition rules, guards, and per-stage model/effort/level/critic defaults.\n")
	b.WriteString("2. `.agentink/spec-flow.yaml` — human-readable YAML containing the workflow overview, rules, best practices, and multi-line (`|`) prompts/guidance for every stage.\n\n")

	if proj := strings.TrimSpace(req.Project); proj != "" {
		fmt.Fprintf(&b, "**Target project:** `%s`\n\n", proj)
	}

	if existing := strings.TrimSpace(req.ExistingSpec); existing != "" {
		b.WriteString("## My Existing Workflow / Spec Notes\n")
		b.WriteString(existing)
		b.WriteString("\n\n")
	}

	b.WriteString("## Required AgentInk Contracts\n")
	b.WriteString("1. `.agentink/workflow.json` must conform to `contracts/workflow.schema.json`:\n")
	b.WriteString("   - Required: `id` (`^[a-z0-9][a-z0-9_-]{0,63}$`), `stages` (each with `id`, `label`).\n")
	b.WriteString("   - Optional top-level: `label`, `description`, `default_level` (`light|medium|high`), `content_file` (`.agentink/spec-flow.yaml`), `levels`, `transitions` (`from`, `to`, `guards`: `require_no_open_critical_questions`, `require_note`, `require_accepted_plan`, `require_current_checks`), `checks` (`gate_command`, `ignore`, `owner_places`, `exempt`).\n")
	b.WriteString("   - Optional per stage: `allowed_statuses`, `default_status`, `terminal`, `role` (`backlog|analysis|research|architecture|development|qa|done|custom`), `actor`, `description`, `default_level`, `model`, `effort` (`none|low|medium|high|xhigh|max`), `critic` (`none|balanced|hard`), `prompt_hint`.\n")
	b.WriteString("   - Optimization best practice: assign lighter tiers (`default_level: \"medium\"` or `\"light\"`, `model: \"sonnet\"` / `\"gemini-4-carbon-medium\"`, `effort: \"medium\"`) to early discovery/research stages and reserve high-reasoning models for architecture, implementation, and review.\n")
	b.WriteString("2. `.agentink/spec-flow.yaml` must use this schema:\n")
	b.WriteString("```yaml\nversion: 1\nid: <workflow-id>\nname: <Workflow Name>\ndescription: <one-line summary>\noverview: |\n  Multi-line overview of how this team works.\nrules:\n  - Route owner questions via agentink-cli ask --round-id <id>\npractices:\n  - Cite path:line facts before proposing changes\nstages:\n  - id: <stage-id>\n    title: <Stage Title>\n    description: <short summary>\n    prompt: |\n      Detailed instructions for the agent running this stage.\n    clarify_guidance: |\n      What to ask the owner via agentink-cli ask.\n    critic_guidance: |\n      What a fresh reviewer should check.\n    deliverables:\n      - Concrete artifact or check\n```\n\n")

	if req.Workflow != nil && len(req.Workflow.Stages) > 0 {
		if raw, err := json.MarshalIndent(req.Workflow, "", "  "); err == nil {
			b.WriteString("## Current Starting `.agentink/workflow.json`\n```json\n")
			b.Write(raw)
			b.WriteString("\n```\n\n")
		}
	}

	b.WriteString("## Steps to Execute\n")
	b.WriteString("1. Read any existing workflow docs, `docs/specs/README.md`, or `CLAUDE.md` in this repo.\n")
	b.WriteString("2. Write `.agentink/workflow.json` and `.agentink/spec-flow.yaml` preserving all team invariants.\n")
	b.WriteString("3. Refresh AgentInk and sync non-destructively so skills reflect the custom workflow:\n")
	b.WriteString("   - `agentink-cli spec sync --dir .` (renders skills from `.agentink/workflow.json` + `.agentink/spec-flow.yaml` without overwriting with stock)\n")
	b.WriteString("   - Optionally sync the Village buildings to the new stages: `agentink-cli village generate --sync-workflow`\n")

	return api.TransformPromptResponse{
		TargetAgent: target,
		Title:       "Transform Workflow for " + agentLabel,
		Prompt:      b.String(),
	}
}
