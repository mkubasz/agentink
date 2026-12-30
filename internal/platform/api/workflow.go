package api

// StageDefinition describes one ordered column/stage in a workflow.
type StageDefinition struct {
	ID              string   `json:"id"`
	Label           string   `json:"label"`
	AllowedStatuses []string `json:"allowed_statuses,omitempty"`
	DefaultStatus   string   `json:"default_status,omitempty"`
	Terminal        bool     `json:"terminal,omitempty"`
	Role            string   `json:"role,omitempty"`
	Actor           string   `json:"actor,omitempty"`
	Description     string   `json:"description,omitempty"`
	DefaultLevel    string   `json:"default_level,omitempty"`
	Model           string   `json:"model,omitempty"`
	Effort          string   `json:"effort,omitempty"`
	Critic          string   `json:"critic,omitempty"`
	PromptHint      string   `json:"prompt_hint,omitempty"`
}

// TransitionRule declares one allowed stage move and its guards.
type TransitionRule struct {
	From   string   `json:"from"`
	To     string   `json:"to"`
	Guards []string `json:"guards,omitempty"`
}

// WorkflowLevelRule describes ceremony bounds for a workflow level (light/medium/high).
type WorkflowLevelRule struct {
	Summary          string `json:"summary,omitempty"`
	MaxTasks         int    `json:"max_tasks,omitempty"`
	MaxQuestions     int    `json:"max_questions,omitempty"`
	HardCriticPasses int    `json:"hard_critic_passes,omitempty"`
	RequireADR       bool   `json:"require_adr,omitempty"`
	Postmortem       bool   `json:"postmortem,omitempty"`
}

// WorkflowDefinition is a project's declarative workflow (.agentink/workflow.json
// or the built-in spec-flow default).
type WorkflowDefinition struct {
	ID           string                       `json:"id"`
	Label        string                       `json:"label,omitempty"`
	Description  string                       `json:"description,omitempty"`
	DefaultLevel string                       `json:"default_level,omitempty"`
	ContentFile  string                       `json:"content_file,omitempty"`
	Levels       map[string]WorkflowLevelRule `json:"levels,omitempty"`
	Stages       []StageDefinition            `json:"stages"`
	Transitions  []TransitionRule             `json:"transitions,omitempty"`
	Checks       *WorkflowChecks              `json:"checks,omitempty"`
}

// WorkflowChecks is what the guards about plans and gate rows know of a project.
type WorkflowChecks struct {
	// GateCommand is the project's own verification, the row gate of every spec.
	GateCommand string `json:"gate_command,omitempty"`
	// Ignore are repository paths whose edits leave results current, a folder
	// with a / at its end; the specs folder when there is none.
	Ignore []string `json:"ignore,omitempty"`
	// OwnerPlaces are the places of rows that only the owner starts.
	OwnerPlaces []string `json:"owner_places,omitempty"`
	// Exempt are specs that move freely until their next accepted plan.
	Exempt []string `json:"exempt,omitempty"`
}

// WorkflowModelTier specifies recommended model and reasoning effort for one workflow level.
type WorkflowModelTier struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// WorkflowStageContent holds rich human/agent text for one workflow stage in spec-flow.yaml.
type WorkflowStageContent struct {
	ID                  string                       `json:"id"`
	Title               string                       `json:"title,omitempty"`
	Description         string                       `json:"description,omitempty"`
	Prompt              string                       `json:"prompt,omitempty"`
	SessionInstructions string                       `json:"session_instructions,omitempty"`
	ClarifyGuidance     string                       `json:"clarify_guidance,omitempty"`
	CriticGuidance      string                       `json:"critic_guidance,omitempty"`
	Deliverables        []string                     `json:"deliverables,omitempty"`
	ModelMatrix         map[string]WorkflowModelTier `json:"model_matrix,omitempty"`
}

// WorkflowContent holds editable textual content, descriptions, rules, and actor
// prompts persisted in .agentink/spec-flow.yaml (or <data>/workflows/<id>/content.yaml).
type WorkflowContent struct {
	Version     int                    `json:"version,omitempty"`
	ID          string                 `json:"id"`
	Name        string                 `json:"name,omitempty"`
	Description string                 `json:"description,omitempty"`
	Overview    string                 `json:"overview,omitempty"`
	Rules       []string               `json:"rules,omitempty"`
	Practices   []string               `json:"practices,omitempty"`
	Stages      []WorkflowStageContent `json:"stages,omitempty"`
}

// ProjectWorkflow pairs a registered project with its active workflow or load error.
type ProjectWorkflow struct {
	Project          string             `json:"project"`
	Definition       WorkflowDefinition `json:"definition"`
	Source           string             `json:"source,omitempty"`
	ContentYAML      string             `json:"content_yaml,omitempty"`
	Content          *WorkflowContent   `json:"content,omitempty"`
	HasCustomContent bool               `json:"has_custom_content,omitempty"`
	Error            string             `json:"error,omitempty"`
}

// WorkflowsResponse is GET /v1/workflows.
type WorkflowsResponse struct {
	Workflows []ProjectWorkflow `json:"workflows"`
}

// WorkflowPreset is one reusable workflow + content bundle (built-in or saved in <data>/workflows/).
type WorkflowPreset struct {
	ID          string             `json:"id"`
	Label       string             `json:"label"`
	Description string             `json:"description,omitempty"`
	Builtin     bool               `json:"builtin"`
	Definition  WorkflowDefinition `json:"definition"`
	ContentYAML string             `json:"content_yaml,omitempty"`
	Content     *WorkflowContent   `json:"content,omitempty"`
}

// WorkflowPresetsResponse is GET /v1/workflow-presets.
type WorkflowPresetsResponse struct {
	Presets []WorkflowPreset `json:"presets"`
}

// SaveWorkflowRequest is PUT /v1/projects/{slug}/workflow.
type SaveWorkflowRequest struct {
	Definition  WorkflowDefinition `json:"definition"`
	ContentYAML string             `json:"content_yaml,omitempty"`
}

// SaveWorkflowPresetRequest is PUT /v1/workflow-presets/{id}.
type SaveWorkflowPresetRequest struct {
	Definition  WorkflowDefinition `json:"definition"`
	ContentYAML string             `json:"content_yaml,omitempty"`
}

// SyncWorkflowSkillsRequest is POST /v1/projects/{slug}/workflow/sync-skills.
type SyncWorkflowSkillsRequest struct {
	Agents   []string `json:"agents,omitempty"`
	PresetID string   `json:"preset_id,omitempty"`
	Stock    bool     `json:"stock,omitempty"`
	DryRun   bool     `json:"dry_run,omitempty"`
}

// SyncWorkflowSkillsResponse is returned by POST /v1/projects/{slug}/workflow/sync-skills.
type SyncWorkflowSkillsResponse struct {
	Project     string   `json:"project"`
	WorkflowID  string   `json:"workflow_id"`
	Source      string   `json:"source"`
	FilesSynced int      `json:"files_synced"`
	Targets     []string `json:"targets"`
}

// TransformPromptRequest is POST /v1/workflows/transform-prompt.
type TransformPromptRequest struct {
	TargetAgent  string              `json:"target_agent,omitempty"`
	Project      string              `json:"project,omitempty"`
	ExistingSpec string              `json:"existing_spec,omitempty"`
	Workflow     *WorkflowDefinition `json:"workflow,omitempty"`
	ContentYAML  string              `json:"content_yaml,omitempty"`
}

// TransformPromptResponse is returned by POST /v1/workflows/transform-prompt.
type TransformPromptResponse struct {
	TargetAgent string `json:"target_agent"`
	Title       string `json:"title"`
	Prompt      string `json:"prompt"`
}
