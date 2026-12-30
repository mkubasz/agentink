package profiles

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	// DefaultProfileID is the built-in Antigravity CLI profile id.
	DefaultProfileID = "agy"

	// MaxPromptBytes caps mission prompts at 16 KB.
	MaxPromptBytes = 16384

	effortHigh = "high"

	maxConfigBytes = 262144
	forbiddenFlag  = "--dangerously-skip-permissions"
	flagPrint      = "--print"
	modePlan       = "plan"
)

// ProfileConfig describes one operator-allowlisted agent CLI profile.
type ProfileConfig struct {
	ID                       string            `json:"id"`
	Label                    string            `json:"label,omitempty"`
	Binary                   string            `json:"binary"`
	Args                     []string          `json:"args,omitempty"`
	PromptFlag               string            `json:"prompt_flag,omitempty"`
	PromptFlagEquals         bool              `json:"prompt_flag_equals,omitempty"`
	AutoExitArgs             []string          `json:"auto_exit_args,omitempty"`
	AutoExitPromptFlag       string            `json:"auto_exit_prompt_flag,omitempty"`
	AutoExitPromptFlagEquals bool              `json:"auto_exit_prompt_flag_equals,omitempty"`
	PrepArgs                 []string          `json:"prep_args,omitempty"`
	PrepPromptFlag           string            `json:"prep_prompt_flag,omitempty"`
	PrepPromptFlagEquals     bool              `json:"prep_prompt_flag_equals,omitempty"`
	ModelFlag                string            `json:"model_flag,omitempty"`
	EffortFlag               string            `json:"effort_flag,omitempty"`
	DefaultModel             string            `json:"default_model,omitempty"`
	DefaultEffort            string            `json:"default_effort,omitempty"`
	DefaultWorkflow          string            `json:"default_workflow,omitempty"`
	AllowedModels            []string          `json:"allowed_models,omitempty"`
	AllowedEfforts           []string          `json:"allowed_efforts,omitempty"`
	Env                      map[string]string `json:"env,omitempty"`
	// PermissionKeys answer the agent's own permission menu, QuestionKeys an
	// owner question in its TUI, and SubagentPermissionKeys a subagent's tool
	// call waiting in the root pane. Empty: the hub offers text replies only.
	PermissionKeys         []api.KeyAction `json:"permission_keys,omitempty"`
	QuestionKeys           []api.KeyAction `json:"question_keys,omitempty"`
	SubagentPermissionKeys []api.KeyAction `json:"subagent_permission_keys,omitempty"`
}

// WaitKeys returns the keys the profile offers for a mission in state st.
func (p ProfileConfig) WaitKeys(st activity.State) []api.KeyAction {
	if st.State != activity.ActivityAwaitingPermission {
		return nil
	}

	switch {
	case st.SubagentID != "":
		return slices.Clone(p.SubagentPermissionKeys)
	case activity.IsOwnerQuestionTool(st.Tool):
		return slices.Clone(p.QuestionKeys)
	default:
		return slices.Clone(p.PermissionKeys)
	}
}

// HasKey reports whether any of the profile's keys is key.
func (p ProfileConfig) HasKey(key string) bool {
	for _, set := range [][]api.KeyAction{p.PermissionKeys, p.QuestionKeys, p.SubagentPermissionKeys} {
		if slices.ContainsFunc(set, func(k api.KeyAction) bool { return k.Key == key }) {
			return true
		}
	}

	return false
}

// numberedKeys is a numbered TUI menu: each label answers it, Esc too.
func numberedKeys(labels ...string) []api.KeyAction {
	out := make([]api.KeyAction, 0, len(labels)+1)
	for i, l := range labels {
		tone := "quiet"
		if i == 0 {
			tone = "primary"
		}

		out = append(out, api.KeyAction{Key: strconv.Itoa(i + 1), Label: l, Tone: tone, Answers: true})
	}

	return append(out, api.KeyAction{Key: runtime.KeyEscape, Label: "Esc", Tone: "quiet", Answers: true})
}

func withTone(keys []api.KeyAction, key, tone string) []api.KeyAction {
	for i := range keys {
		if keys[i].Key == key {
			keys[i].Tone = tone
		}
	}

	return keys
}

// Catalog holds the operator-allowlisted CLI profiles in deterministic order.
type Catalog struct {
	order []ProfileConfig
	byID  map[string]ProfileConfig
}

// DefaultProfilesCatalog returns the built-in catalog: Antigravity CLI ("agy",
// the default), Pi Coding Agent ("pi"), and Claude Code ("claude"). The agy
// model ids are what `agy models` lists; Pi runs Gemini and multi-provider
// models via --model / --thinking; Claude Code takes its own model aliases
// and full model ids, which pin a version.
func DefaultProfilesCatalog() *Catalog {
	agy := ProfileConfig{
		ID:                       DefaultProfileID,
		Label:                    "Antigravity CLI",
		Binary:                   DefaultProfileID,
		PromptFlag:               "--prompt-interactive",
		PromptFlagEquals:         true,
		AutoExitPromptFlag:       flagPrint,
		AutoExitPromptFlagEquals: true,
		PrepArgs:                 []string{"--mode", modePlan, "--output-format", "text"},
		PrepPromptFlag:           flagPrint,
		PrepPromptFlagEquals:     true,
		ModelFlag:                "--model",
		EffortFlag:               "--effort",
		DefaultModel:             "gemini-4-neon-high",
		DefaultEffort:            effortHigh,
		AllowedModels: []string{
			"gemini-4-neon-high", "gemini-4-neon-xhigh", "gemini-4-neon-medium", "gemini-4-neon-low",
			"gemini-4-carbon-high", "gemini-4-carbon-medium", "gemini-4-carbon-low",
			"gemini-4-hydrogen-high", "gemini-4-hydrogen-xhigh", "gemini-4-hydrogen-medium", "gemini-4-hydrogen-low",
			"gemini-pro-orchestrator-neon", "gemini-pro-orchestrator", "gemini-pro-orchestrator-argon",
			"claude-opus-5-5-high", "claude-opus-5-5-medium", "claude-opus-5-5-low",
			"claude-sonnet-5-5-high", "claude-sonnet-5-5-medium", "claude-sonnet-5-5-low",
		},
		AllowedEfforts: []string{"none", "low", "medium", effortHigh, "xhigh", "max"},
		PermissionKeys: withTone(numberedKeys("1 · Yes, run", "2 · Always (session)", "3 · Always (persist)", "4 · No, cancel"), "4", "danger"),
		QuestionKeys:   numberedKeys("1", "2", "3", "4"),
		// A subagent's tool call waits behind a banner in the root pane: a
		// digit would land in the prompt box.
		SubagentPermissionKeys: []api.KeyAction{
			{Key: "ctrl+k", Label: "ctrl+k · Approve", Tone: "primary", Answers: true},
			{Key: "alt+j", Label: "alt+j · Manage", Tone: "quiet"},
		},
	}

	pi := ProfileConfig{
		ID:             "pi",
		Label:          "Pi Coding Agent",
		Binary:         "pi",
		AutoExitArgs:   []string{"-p"},
		PrepArgs:       []string{"--no-session", "--tools", "read,grep,find,ls"},
		PrepPromptFlag: "-p",
		ModelFlag:      "--model",
		EffortFlag:     "--thinking",
		DefaultModel:   "gemini-4-neon",
		DefaultEffort:  effortHigh,
		AllowedModels: []string{
			"gemini-4-neon", "gemini-4-carbon", "gemini-4-hydrogen", "gemini-3.5-flash-lite",
			"google-ai-ultra/gemini-4-neon", "google-ai-ultra/gemini-4-carbon",
			"google-ai-ultra/gemini-4-hydrogen", "google-ai-ultra/gemini-3.5-flash-lite",
		},
		AllowedEfforts: []string{"off", "minimal", "low", "medium", effortHigh, "xhigh", "max"},
	}

	claude := ProfileConfig{
		ID:           activity.AgentClaude,
		Label:        "Claude Code",
		Binary:       activity.AgentClaude,
		AutoExitArgs: []string{"-p"},
		PrepArgs: []string{
			"-p",
			"--no-session-persistence",
			"--permission-mode", modePlan,
			"--permission-prompts", "none",
			"--disallowedTools", "Edit,Write,NotebookEdit,Bash",
			"--strict-mcp-config",
			"--mcp-config", `{"mcpServers":{}}`,
		},
		ModelFlag:      "--model",
		EffortFlag:     "--effort",
		DefaultModel:   "opus",
		DefaultEffort:  effortHigh,
		AllowedModels:  []string{"opus", "claude-opus-5-6", "fable", "sonnet", "claude-sonnet-5-6", "haiku"},
		AllowedEfforts: []string{"low", "medium", effortHigh, "xhigh", "max"},
		PermissionKeys: withTone(numberedKeys("1 · Yes", "2 · Always allow", "3 · No"), "3", "danger"),
		QuestionKeys:   numberedKeys("1", "2", "3", "4"),
	}

	return &Catalog{
		order: []ProfileConfig{agy, pi, claude},
		byID:  map[string]ProfileConfig{agy.ID: agy, pi.ID: pi, claude.ID: claude},
	}
}

// LoadProfiles loads operator profiles from path validated by contracts/profiles.schema.json.
// When path is empty or does not exist on disk, DefaultProfilesCatalog() is returned.
func LoadProfiles(path string) (*Catalog, error) {
	if strings.TrimSpace(path) == "" {
		return DefaultProfilesCatalog(), nil
	}

	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DefaultProfilesCatalog(), nil
		}

		return nil, fmt.Errorf("%w: stat: %w", runtime.ErrInvalidProfileCfg, err)
	}

	if info.Size() > maxConfigBytes {
		return nil, fmt.Errorf("%w: file exceeds %d bytes", runtime.ErrInvalidProfileCfg, maxConfigBytes)
	}

	raw, err := os.ReadFile(path) //nolint:gosec // operator-configured profiles.json path
	if err != nil {
		return nil, fmt.Errorf("%w: read: %w", runtime.ErrInvalidProfileCfg, err)
	}

	return ParseProfilesJSON(raw)
}

// ParseProfilesJSON validates and builds a ProfilesCatalog from raw JSON bytes.
func ParseProfilesJSON(raw []byte) (*Catalog, error) {
	if err := contracts.Validate(contracts.Profiles, raw); err != nil {
		return nil, fmt.Errorf("%w: %w", runtime.ErrInvalidProfileCfg, err)
	}

	var doc struct {
		Profiles []ProfileConfig `json:"profiles"`
	}

	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%w: %w", runtime.ErrInvalidProfileCfg, err)
	}

	cat := &Catalog{
		order: make([]ProfileConfig, 0, len(doc.Profiles)),
		byID:  make(map[string]ProfileConfig, len(doc.Profiles)),
	}

	for _, p := range doc.Profiles {
		if err := validateProfileConfig(&p); err != nil {
			return nil, err
		}

		if _, dup := cat.byID[p.ID]; dup {
			return nil, fmt.Errorf("%w: duplicate profile id %q", runtime.ErrInvalidProfileCfg, p.ID)
		}

		cat.order = append(cat.order, p)
		cat.byID[p.ID] = p
	}

	return cat, nil
}

func validateProfileConfig(p *ProfileConfig) error {
	if p.Label == "" {
		p.Label = p.ID
	}

	if err := checkNoForbiddenFlag(p.Binary); err != nil {
		return err
	}

	for _, s := range []string{p.PromptFlag, p.AutoExitPromptFlag, p.PrepPromptFlag, p.ModelFlag, p.EffortFlag, p.DefaultModel, p.DefaultEffort} {
		if err := checkNoForbiddenFlag(s); err != nil {
			return err
		}
	}

	for _, list := range [][]string{p.Args, p.AutoExitArgs, p.PrepArgs} {
		for _, a := range list {
			if err := checkNoForbiddenFlag(a); err != nil {
				return err
			}
		}
	}

	for _, set := range [][]api.KeyAction{p.PermissionKeys, p.QuestionKeys, p.SubagentPermissionKeys} {
		for _, k := range set {
			if !profileKeyRE.MatchString(k.Key) {
				return fmt.Errorf("%w: profile %q key %q is not a rex key name", runtime.ErrInvalidProfileCfg, p.ID, k.Key)
			}
		}
	}

	return nil
}

// profileKeyRE is one rex send-key name, optionally with modifiers.
var profileKeyRE = regexp.MustCompile(`^((ctrl|alt|shift)\+)*([a-z0-9]|enter|escape|tab|space|up|down|left|right)$`)

func checkNoForbiddenFlag(val string) error {
	if strings.Contains(strings.ToLower(val), forbiddenFlag) {
		return fmt.Errorf("%w: %s is forbidden", runtime.ErrForbiddenFlag, forbiddenFlag)
	}

	for _, r := range val {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w: control character in %q", runtime.ErrForbiddenFlag, val)
		}
	}

	return nil
}

// Get returns a profile by ID (defaulting to the first profile when id is empty).
func (c *Catalog) Get(id string) (ProfileConfig, error) {
	if c == nil || len(c.order) == 0 {
		return ProfileConfig{}, runtime.ErrUnknownProfile
	}

	if strings.TrimSpace(id) == "" {
		return c.order[0], nil
	}

	p, ok := c.byID[id]
	if !ok {
		return ProfileConfig{}, fmt.Errorf("%w: %q", runtime.ErrUnknownProfile, id)
	}

	return p, nil
}

// Summaries returns UI/CLI profile summaries in declaration order.
func (c *Catalog) Summaries() []api.ProfileSummary {
	if c == nil {
		return nil
	}

	out := make([]api.ProfileSummary, 0, len(c.order))
	for _, p := range c.order {
		out = append(out, api.ProfileSummary{
			ID:              p.ID,
			Label:           p.Label,
			DefaultModel:    p.DefaultModel,
			DefaultEffort:   p.DefaultEffort,
			DefaultWorkflow: p.DefaultWorkflow,
			AllowedModels:   append([]string(nil), p.AllowedModels...),
			AllowedEfforts:  append([]string(nil), p.AllowedEfforts...),
		})
	}

	return out
}

// CommandOptions carries explicit per-mission CLI launch flags opted into by the owner.
type CommandOptions struct {
	SkipPermissions bool
	ResumeSessionID string
	AutoExit        bool
	PreClarify      bool
}

// BuildCommand validates inputs against the allowlisted profile and constructs
// the shell-free argv slice and environment map.
func (c *Catalog) BuildCommand(profileID, model, effort, prompt string) (ProfileConfig, []string, map[string]string, error) {
	return c.BuildCommandWithOptions(profileID, model, effort, prompt, CommandOptions{})
}

// BuildCommandWithOptions validates inputs against the allowlisted profile and
// constructs the shell-free argv slice and environment map, optionally appending
// auto-exit, read-only pre-clarification, or skip-permissions flags (ADR 0077).
func (c *Catalog) BuildCommandWithOptions(
	profileID, model, effort, prompt string,
	opts CommandOptions,
) (ProfileConfig, []string, map[string]string, error) {
	p, err := c.Get(profileID)
	if err != nil {
		return ProfileConfig{}, nil, nil, err
	}

	if opts.AutoExit && !opts.PreClarify && supportsSkipPermissions(p) && !opts.SkipPermissions {
		return ProfileConfig{}, nil, nil, runtime.ErrAutoExitRequiresSkipPermissions
	}

	effModel, effEffort, err := resolveLaunchValues(p, model, effort, prompt)
	if err != nil {
		return ProfileConfig{}, nil, nil, err
	}

	argv := make([]string, 0, 1+len(p.Args)+16)
	argv = append(argv, p.Binary)
	argv = append(argv, p.Args...)

	if effModel != "" && p.ModelFlag != "" {
		argv = append(argv, p.ModelFlag, effModel)
	}

	if effEffort != "" && p.EffortFlag != "" {
		argv = append(argv, p.EffortFlag, effEffort)
	}

	argv, err = appendModeArgs(argv, p, prompt, opts)
	if err != nil {
		return ProfileConfig{}, nil, nil, err
	}

	var env map[string]string
	if len(p.Env) > 0 {
		env = make(map[string]string, len(p.Env))
		maps.Copy(env, p.Env)
	}

	return p, argv, env, nil
}

func appendModeArgs(argv []string, p ProfileConfig, prompt string, opts CommandOptions) ([]string, error) {
	if opts.PreClarify {
		prepArgs, prepFlag, prepEq := effectivePrepArgs(p)
		argv = append(argv, prepArgs...)

		return appendPromptWithFlag(argv, prepFlag, prepEq, prompt), nil
	}

	if opts.SkipPermissions && supportsSkipPermissions(p) {
		argv = append(argv, forbiddenFlag)
	}

	if opts.AutoExit {
		autoArgs, autoFlag, autoEq := effectiveAutoExitArgs(p)
		argv = append(argv, autoArgs...)

		var err error
		if argv, err = appendResumeArgs(argv, p, opts.ResumeSessionID); err != nil {
			return nil, err
		}

		return appendPromptWithFlag(argv, autoFlag, autoEq, prompt), nil
	}

	var err error
	if argv, err = appendResumeArgs(argv, p, opts.ResumeSessionID); err != nil {
		return nil, err
	}

	return appendPromptArg(argv, p, prompt), nil
}

func effectiveAutoExitArgs(p ProfileConfig) (args []string, promptFlag string, equals bool) {
	if len(p.AutoExitArgs) > 0 || p.AutoExitPromptFlag != "" {
		return p.AutoExitArgs, p.AutoExitPromptFlag, p.AutoExitPromptFlagEquals
	}

	switch strings.ToLower(filepath.Base(p.Binary)) {
	case DefaultProfileID:
		return nil, flagPrint, true
	case activity.AgentClaude, "pi":
		return []string{"-p"}, "", false
	default:
		return nil, p.PromptFlag, p.PromptFlagEquals
	}
}

func effectivePrepArgs(p ProfileConfig) (args []string, promptFlag string, equals bool) {
	if len(p.PrepArgs) > 0 || p.PrepPromptFlag != "" {
		return p.PrepArgs, p.PrepPromptFlag, p.PrepPromptFlagEquals
	}

	switch strings.ToLower(filepath.Base(p.Binary)) {
	case DefaultProfileID:
		return []string{"--mode", modePlan, "--output-format", "text"}, flagPrint, true
	case activity.AgentClaude:
		return []string{
			"-p", "--no-session-persistence", "--permission-mode", modePlan, "--permission-prompts", "none",
			"--disallowedTools", "Edit,Write,NotebookEdit,Bash",
			"--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`,
		}, "", false
	case "pi":
		return []string{"--no-session", "--tools", "read,grep,find,ls"}, "-p", false
	default:
		return nil, p.PromptFlag, p.PromptFlagEquals
	}
}

// resolveLaunchValues validates the prompt and resolves the effective model and
// effort against the profile's defaults and allowlists.
func resolveLaunchValues(p ProfileConfig, model, effort, prompt string) (effModel, effEffort string, err error) {
	if err := validatePrompt(prompt); err != nil {
		return "", "", err
	}

	effModel, err = validateProfileValue(model, p.DefaultModel, p.AllowedModels, "model")
	if err != nil {
		return "", "", err
	}

	effEffort, err = validateProfileValue(effort, p.DefaultEffort, p.AllowedEfforts, "effort")
	if err != nil {
		return "", "", err
	}

	return effModel, effEffort, nil
}

// appendResumeArgs adds the profile's resume flag when a session id was given
// and the profile supports resuming.
func appendResumeArgs(argv []string, p ProfileConfig, sessionID string) ([]string, error) {
	resumeID, resumeFlag := strings.TrimSpace(sessionID), resumeSessionFlag(p)
	if resumeID == "" || resumeFlag == "" {
		return argv, nil
	}

	if len(resumeID) > 128 {
		return nil, fmt.Errorf("%w: resume session id exceeds 128 bytes", runtime.ErrForbiddenFlag)
	}

	if err := runtime.ValidateTarget(resumeID); err != nil {
		return nil, fmt.Errorf("%w: resume session id: %w", runtime.ErrForbiddenFlag, err)
	}

	return append(argv, resumeFlag, resumeID), nil
}

func supportsSkipPermissions(p ProfileConfig) bool {
	base := strings.ToLower(filepath.Base(p.Binary))

	return base == DefaultProfileID || base == activity.AgentClaude
}

func resumeSessionFlag(p ProfileConfig) string {
	switch strings.ToLower(filepath.Base(p.Binary)) {
	case DefaultProfileID, activity.AgentClaude:
		return "--resume"
	case "pi":
		return "--session"
	default:
		return ""
	}
}

func validatePrompt(prompt string) error {
	if len(prompt) > MaxPromptBytes {
		return fmt.Errorf("%w: got %d bytes", runtime.ErrPromptTooLarge, len(prompt))
	}

	if strings.ContainsRune(prompt, 0) {
		return fmt.Errorf("%w: NUL byte in prompt", runtime.ErrForbiddenFlag)
	}

	return nil
}

func validateProfileValue(val, def string, allowlist []string, name string) (string, error) {
	v := strings.TrimSpace(val)
	if v == "" {
		v = def
	}

	if v == "" {
		return "", nil
	}

	if err := runtime.ValidateTarget(v); err != nil {
		return "", fmt.Errorf("%w: %s: %w", runtime.ErrForbiddenFlag, name, err)
	}

	if err := checkNoForbiddenFlag(v); err != nil {
		return "", err
	}

	if len(allowlist) > 0 && !slices.Contains(allowlist, v) {
		return "", fmt.Errorf("%w: %s %q not in allowlist %v", runtime.ErrForbiddenFlag, name, v, allowlist)
	}

	return v, nil
}

func appendPromptArg(argv []string, p ProfileConfig, prompt string) []string {
	return appendPromptWithFlag(argv, p.PromptFlag, p.PromptFlagEquals, prompt)
}

func appendPromptWithFlag(argv []string, flag string, equals bool, prompt string) []string {
	if prompt == "" {
		return argv
	}

	switch {
	case flag != "" && equals:
		return append(argv, flag+"="+prompt)
	case flag != "":
		return append(argv, flag, prompt)
	default:
		return append(argv, "--", prompt)
	}
}

// FormatCommandPreview renders argv as a POSIX single-quoted shell preview string.
func FormatCommandPreview(argv []string) string {
	parts := make([]string, 0, len(argv))
	for _, a := range argv {
		parts = append(parts, shellQuote(a))
	}

	return strings.Join(parts, " ")
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}

	safe := true

	for _, r := range s {
		if !isSafeShellRune(r) {
			safe = false

			break
		}
	}

	if safe {
		return s
	}

	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func isSafeShellRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
		r == '-' || r == '_' || r == '.' || r == '/' || r == ':' || r == '=' || r == '@'
}
