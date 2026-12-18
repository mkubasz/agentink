package domain

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/redact"
)

const (
	telemetrySourceHook    = "hook"
	telemetrySourceTool    = "tool"
	telemetrySourceSwarm   = "swarm"
	telemetrySourceRuntime = "runtime"
	telemetrySourceProcess = "process"

	defaultSubagentType = "subagent"
	toolNameSwarm       = "swarm"
	toolNameMonitor     = "monitor"
	shellNameBash       = "bash"
	shellNameGeneric    = "shell"
)

// TelemetrySnapshot is the merged, sorted live subagent & shell telemetry view
// attached to active api.MissionView records.
type TelemetrySnapshot struct {
	HasSubagents  bool
	SubagentCount int
	Subagents     []api.MissionSubagentView
	HasShells     bool
	ShellCount    int
	Shells        []api.MissionShellView
}

// Equal reports whether two snapshots contain the same visible telemetry
// (ignoring volatile timestamps on runtime-polled processes).
func (a TelemetrySnapshot) Equal(b TelemetrySnapshot) bool {
	if a.HasSubagents != b.HasSubagents || a.SubagentCount != b.SubagentCount ||
		a.HasShells != b.HasShells || a.ShellCount != b.ShellCount {
		return false
	}

	return subagentViewsEqual(a.Subagents, b.Subagents) && shellViewsEqual(a.Shells, b.Shells)
}

func subagentViewsEqual(a, b []api.MissionSubagentView) bool {
	if len(a) != len(b) {
		return false
	}

	for i := range a {
		if a[i].ID != b[i].ID || a[i].Role != b[i].Role ||
			a[i].AgentType != b[i].AgentType || a[i].Source != b[i].Source {
			return false
		}
	}

	return true
}

func shellViewsEqual(a, b []api.MissionShellView) bool {
	if len(a) != len(b) {
		return false
	}

	for i := range a {
		if a[i].ID != b[i].ID || a[i].Name != b[i].Name || a[i].Command != b[i].Command ||
			a[i].Background != b[i].Background || a[i].PID != b[i].PID || a[i].Source != b[i].Source {
			return false
		}
	}

	return true
}

// MissionTelemetryState folds hook activity records and runtime inspect polls
// into live subagent and shell process telemetry for one running mission.
type MissionTelemetryState struct {
	nativeSubagents    map[string]api.MissionSubagentView
	toolSubagents      map[string]api.MissionSubagentView
	hasNativeSubagents bool
	toolShells         map[string]api.MissionShellView
	runtimeShells      []api.MissionShellView
	runtimeSubagents   []api.MissionSubagentView
	lastSnapshot       TelemetrySnapshot
}

// NewMissionTelemetryState constructs an empty telemetry state.
func NewMissionTelemetryState() *MissionTelemetryState {
	return &MissionTelemetryState{
		nativeSubagents: map[string]api.MissionSubagentView{},
		toolSubagents:   map[string]api.MissionSubagentView{},
		toolShells:      map[string]api.MissionShellView{},
	}
}

// ApplyActivity updates hook-derived subagent and shell telemetry from one
// activity record and reports whether the visible snapshot changed.
func (s *MissionTelemetryState) ApplyActivity(rec api.MissionActivity) bool {
	subID := strings.TrimSpace(rec.SubagentID)

	if rec.Kind == api.ActivitySessionEnd && subID == "" {
		clear(s.nativeSubagents)
		clear(s.toolSubagents)
		clear(s.toolShells)
		s.hasNativeSubagents = false

		return s.commitSnapshot()
	}

	s.applySubagentRecord(rec, subID)
	s.applyToolTelemetry(rec)

	// Root turn_end prunes any non-background shell tool that missed PostToolUse.
	if rec.Kind == api.ActivityTurnEnd && subID == "" {
		for k, sh := range s.toolShells {
			if !sh.Background {
				delete(s.toolShells, k)
			}
		}
	}

	return s.commitSnapshot()
}

// ApplyRuntimeInspect replaces runtime-polled shell and nested-agent process
// telemetry and reports whether the merged visible snapshot changed.
func (s *MissionTelemetryState) ApplyRuntimeInspect(res InspectResult) bool {
	s.runtimeShells = cloneShellViews(res.Shells)
	s.runtimeSubagents = cloneSubagentViews(res.Subagents)

	return s.commitSnapshot()
}

// Snapshot returns a deep copy of the current merged telemetry view.
func (s *MissionTelemetryState) Snapshot() TelemetrySnapshot {
	snap := s.computeSnapshot()
	snap.Subagents = cloneSubagentViews(snap.Subagents)
	snap.Shells = cloneShellViews(snap.Shells)

	return snap
}

func (s *MissionTelemetryState) commitSnapshot() bool {
	next := s.computeSnapshot()
	if s.lastSnapshot.Equal(next) {
		return false
	}

	s.lastSnapshot = next

	return true
}

func (s *MissionTelemetryState) applySubagentRecord(rec api.MissionActivity, subID string) {
	at := rec.At.UTC()

	switch rec.Kind {
	case api.ActivitySubagentStart:
		s.applySubagentStart(rec, subID, at)
	case api.ActivitySubagentStop:
		s.applySubagentStop(rec, subID)
	default:
		s.touchSubagentIfPresent(rec, subID, at)
	}
}

func (s *MissionTelemetryState) applySubagentStart(rec api.MissionActivity, subID string, at time.Time) {
	id := firstNonEmptyStr(subID, rec.ToolCallID)
	if id == "" {
		id = fmt.Sprintf("subagent-%d", at.UnixMilli())
	}

	s.hasNativeSubagents = true
	clear(s.toolSubagents)

	cur := s.nativeSubagents[id]
	cur.ID = id

	if typ := strings.TrimSpace(rec.SubagentType); typ != "" && (cur.AgentType == "" || cur.AgentType == defaultSubagentType) {
		cur.AgentType = typ
	}

	if cur.Source == "" {
		cur.Source = telemetrySourceHook
	}

	if cur.StartedAt == nil && !at.IsZero() {
		cur.StartedAt = &at
	}

	s.nativeSubagents[id] = cur
}

func (s *MissionTelemetryState) applySubagentStop(rec api.MissionActivity, subID string) {
	id := firstNonEmptyStr(subID, rec.ToolCallID)
	if id != "" {
		delete(s.nativeSubagents, id)
		delete(s.toolSubagents, id)

		return
	}

	if len(s.nativeSubagents) == 1 {
		clear(s.nativeSubagents)
	}
}

func (s *MissionTelemetryState) touchSubagentIfPresent(rec api.MissionActivity, subID string, at time.Time) {
	if subID == "" {
		return
	}

	if _, exists := s.nativeSubagents[subID]; exists {
		return
	}

	cur := api.MissionSubagentView{
		ID:        subID,
		AgentType: firstNonEmptyStr(rec.SubagentType, defaultSubagentType),
		Source:    telemetrySourceHook,
	}
	if !at.IsZero() {
		cur.StartedAt = &at
	}

	s.nativeSubagents[subID] = cur
}

func (s *MissionTelemetryState) applyToolTelemetry(rec api.MissionActivity) {
	tool := strings.TrimSpace(rec.Tool)
	if tool == "" {
		return
	}

	lowerTool := strings.ToLower(tool)

	callKey := strings.TrimSpace(rec.ToolCallID)
	if callKey == "" {
		callKey = fmt.Sprintf("%s:%d", lowerTool, rec.At.UnixNano())
	}

	at := rec.At.UTC()

	switch rec.Kind {
	case api.ActivityToolStart:
		s.applyToolStart(lowerTool, tool, callKey, rec, at)
	case api.ActivityToolEnd:
		s.applyToolEnd(lowerTool, tool, callKey, rec, at)
	case api.ActivityToolFailed:
		delete(s.toolSubagents, callKey)
		delete(s.toolShells, callKey)
	}
}

func (s *MissionTelemetryState) applyToolStart(lowerTool, tool, callKey string, rec api.MissionActivity, at time.Time) {
	inputText := clippedString(rec.Input)

	switch {
	case isSubagentTool(lowerTool):
		if (lowerTool == "agent" || lowerTool == "task") && s.hasNativeSubagents {
			return
		}

		role, agentType := extractSubagentMeta(lowerTool, inputText)

		view := api.MissionSubagentView{
			ID:        callKey,
			Role:      role,
			AgentType: agentType,
			Source:    telemetrySourceTool,
		}
		if !at.IsZero() {
			view.StartedAt = &at
		}

		s.toolSubagents[callKey] = view
	case lowerTool == "manage_subagents":
		s.applyManageSubagents(inputText)
	case lowerTool == toolNameSwarm:
		s.applySwarmTool(inputText, at)
	case isShellStopTool(lowerTool):
		s.applyShellStop(lowerTool, inputText, "")
	case isShellTool(lowerTool):
		cmd, bg := extractShellToolInput(inputText)
		if lowerTool == toolNameMonitor {
			bg = true
		}

		view := api.MissionShellView{
			ID:         callKey,
			Name:       inferShellName(tool, cmd),
			Command:    clipShellCommand(redact.Patterns(cmd)),
			Background: bg,
			Source:     telemetrySourceTool,
		}
		if !at.IsZero() {
			view.StartedAt = &at
		}

		s.toolShells[callKey] = view
	}
}

func (s *MissionTelemetryState) applyToolEnd(lowerTool, tool, callKey string, rec api.MissionActivity, at time.Time) {
	inputText := clippedString(rec.Input)
	outputText := clippedString(rec.Output)

	switch {
	case isSubagentTool(lowerTool):
		s.applySubagentToolEnd(lowerTool, callKey, inputText, outputText, at)
	case lowerTool == "manage_subagents":
		s.applyManageSubagents(inputText)
	case lowerTool == toolNameSwarm:
		s.applySwarmTool(inputText, at)
	case isShellStopTool(lowerTool):
		s.applyShellStop(lowerTool, inputText, outputText)
	case isShellTool(lowerTool):
		s.applyShellToolEnd(lowerTool, tool, callKey, inputText, outputText, at)
	}
}

func (s *MissionTelemetryState) applySubagentToolEnd(lowerTool, callKey, inputText, outputText string, at time.Time) {
	pending, hadPending := s.toolSubagents[callKey]
	delete(s.toolSubagents, callKey)

	if lowerTool == "invoke_subagent" {
		s.promoteInvokedSubagent(inputText, outputText, pending, at)

		return
	}

	if (lowerTool != "agent" && lowerTool != "task") || s.hasNativeSubagents || !isBackgroundInput(inputText) {
		return
	}

	bgID := firstNonEmptyStr(extractAgentID(outputText), callKey)
	role, agentType := extractSubagentMeta(lowerTool, inputText)

	view := pending
	if !hadPending {
		view = api.MissionSubagentView{Source: telemetrySourceTool}
		if !at.IsZero() {
			view.StartedAt = &at
		}
	}

	view.ID = bgID
	view.Role = firstNonEmptyStr(view.Role, role)
	view.AgentType = firstNonEmptyStr(view.AgentType, agentType, defaultSubagentType)
	s.toolSubagents[bgID] = view
}

func (s *MissionTelemetryState) promoteInvokedSubagent(inputText, outputText string, pending api.MissionSubagentView, at time.Time) {
	convID := extractConversationID(outputText)
	if convID == "" {
		return
	}

	role, agentType := extractSubagentMeta("invoke_subagent", inputText)
	cur := s.nativeSubagents[convID]
	cur.ID = convID
	cur.Role = firstNonEmptyStr(role, pending.Role, cur.Role)
	cur.AgentType = firstNonEmptyStr(agentType, pending.AgentType, cur.AgentType, defaultSubagentType)
	cur.Source = firstNonEmptyStr(cur.Source, telemetrySourceTool)

	if cur.StartedAt == nil {
		if pending.StartedAt != nil {
			cur.StartedAt = pending.StartedAt
		} else if !at.IsZero() {
			cur.StartedAt = &at
		}
	}

	s.nativeSubagents[convID] = cur
}

func (s *MissionTelemetryState) applyShellToolEnd(lowerTool, tool, callKey, inputText, outputText string, at time.Time) {
	cur, existed := s.toolShells[callKey]
	delete(s.toolShells, callKey)

	cmd, bgInput := extractShellToolInput(inputText)
	if !isBackgroundShellEnd(lowerTool, bgInput, outputText) {
		return
	}

	bgID := firstNonEmptyStr(extractTaskOrShellID(outputText), callKey)

	if !existed {
		cur = api.MissionShellView{
			Name:    inferShellName(tool, cmd),
			Command: clipShellCommand(redact.Patterns(cmd)),
			Source:  telemetrySourceTool,
		}

		if !at.IsZero() {
			cur.StartedAt = &at
		}
	}

	cur.ID = bgID
	cur.Background = true

	if cur.Command == "" && cmd != "" {
		cur.Command = clipShellCommand(redact.Patterns(cmd))
	}

	s.toolShells[bgID] = cur
}

func (s *MissionTelemetryState) applyManageSubagents(inputText string) {
	if inputText == "" {
		return
	}

	var args struct {
		Action          string   `json:"Action"`
		ActionLower     string   `json:"action"`
		ConversationIDs []string `json:"ConversationIds"`
		IDs             []string `json:"conversation_ids"`
	}

	if json.Unmarshal([]byte(inputText), &args) != nil {
		return
	}

	action := strings.ToLower(strings.TrimSpace(firstNonEmptyStr(args.Action, args.ActionLower)))
	switch action {
	case "kill_all":
		clear(s.nativeSubagents)
		clear(s.toolSubagents)
	case "kill":
		for _, id := range append(args.ConversationIDs, args.IDs...) {
			id = strings.TrimSpace(id)
			delete(s.nativeSubagents, id)
			delete(s.toolSubagents, id)
		}
	}
}

func (s *MissionTelemetryState) applySwarmTool(inputText string, at time.Time) {
	if inputText == "" {
		return
	}

	var args struct {
		Action string   `json:"action"`
		Name   string   `json:"name"`
		N      int      `json:"n"`
		Tasks  []string `json:"tasks"`
	}
	if json.Unmarshal([]byte(inputText), &args) != nil {
		return
	}

	name := strings.TrimSpace(args.Name)
	if name == "" {
		return
	}

	switch strings.ToLower(strings.TrimSpace(args.Action)) {
	case "add":
		s.applySwarmAdd(name, max(args.N, len(args.Tasks)), at)
	case "kill":
		s.applySwarmKill(name)
	}
}

func (s *MissionTelemetryState) applySwarmAdd(name string, count int, at time.Time) {
	addOne := func(worker string) {
		cur := api.MissionSubagentView{
			ID:        toolNameSwarm + ":" + worker,
			Role:      worker,
			AgentType: toolNameSwarm,
			Source:    telemetrySourceSwarm,
		}

		if !at.IsZero() {
			cur.StartedAt = &at
		}

		s.nativeSubagents[cur.ID] = cur
	}

	if count <= 1 {
		addOne(name)

		return
	}

	for i := 1; i <= count; i++ {
		addOne(fmt.Sprintf("%s-%d", name, i))
	}
}

func (s *MissionTelemetryState) applySwarmKill(name string) {
	if name == "all" {
		for k, v := range s.nativeSubagents {
			if v.Source == telemetrySourceSwarm {
				delete(s.nativeSubagents, k)
			}
		}

		return
	}

	delete(s.nativeSubagents, toolNameSwarm+":"+name)
	prefix := toolNameSwarm + ":" + name + "-"

	for k := range s.nativeSubagents {
		if strings.HasPrefix(k, prefix) {
			delete(s.nativeSubagents, k)
		}
	}
}

func (s *MissionTelemetryState) applyShellStop(lowerTool, inputText, outputText string) {
	if inputText == "" {
		return
	}

	var args struct {
		Action   string `json:"Action"`
		ActionLo string `json:"action"`
		TaskID   string `json:"TaskId"`
		TaskIDLo string `json:"task_id"`
		ShellID  string `json:"shell_id"`
		BashID   string `json:"bash_id"`
		AgentID  string `json:"agent_id"`
	}
	if json.Unmarshal([]byte(inputText), &args) != nil {
		return
	}

	id := strings.TrimSpace(firstNonEmptyStr(args.ShellID, args.BashID, args.TaskID, args.TaskIDLo, args.AgentID))
	if id == "" {
		return
	}

	if lowerTool == "manage_task" {
		action := strings.ToLower(strings.TrimSpace(firstNonEmptyStr(args.Action, args.ActionLo)))
		if action == "kill" {
			delete(s.toolShells, id)

			return
		}

		if action == "status" && outputIndicatesProcessDone(outputText) {
			delete(s.toolShells, id)
		}

		return
	}

	// KillShell / TaskStop removes matching shell or background subagent.
	delete(s.toolShells, id)
	delete(s.nativeSubagents, id)
	delete(s.toolSubagents, id)
}

func (s *MissionTelemetryState) computeSnapshot() TelemetrySnapshot {
	subagents := s.mergeSubagents()
	shells := s.mergeShells()

	return TelemetrySnapshot{
		HasSubagents:  len(subagents) > 0,
		SubagentCount: len(subagents),
		Subagents:     subagents,
		HasShells:     len(shells) > 0,
		ShellCount:    len(shells),
		Shells:        shells,
	}
}

func (s *MissionTelemetryState) mergeSubagents() []api.MissionSubagentView {
	merged := make(map[string]api.MissionSubagentView, len(s.nativeSubagents)+len(s.toolSubagents))
	maps.Copy(merged, s.nativeSubagents)

	for k, v := range s.toolSubagents {
		if _, exists := merged[k]; !exists {
			merged[k] = v
		}
	}

	if len(merged) == 0 && len(s.runtimeSubagents) > 0 {
		for _, v := range s.runtimeSubagents {
			merged[v.ID] = v
		}
	}

	out := make([]api.MissionSubagentView, 0, len(merged))
	for _, v := range merged {
		out = append(out, v)
	}

	sort.Slice(out, func(i, j int) bool {
		ti, tj := timeValue(out[i].StartedAt), timeValue(out[j].StartedAt)
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}

		return out[i].ID < out[j].ID
	})

	return out
}

func (s *MissionTelemetryState) mergeShells() []api.MissionShellView {
	out := make([]api.MissionShellView, 0, len(s.toolShells)+len(s.runtimeShells))
	for _, sh := range s.toolShells {
		out = append(out, sh)
	}

	for _, rsh := range s.runtimeShells {
		matchedIdx := matchRuntimeShellToTool(out, rsh)
		if matchedIdx >= 0 {
			if out[matchedIdx].PID == 0 && rsh.PID > 0 {
				out[matchedIdx].PID = rsh.PID
			}

			if rsh.Name != "" && IsShellProcessName(rsh.Name) {
				out[matchedIdx].Name = rsh.Name
			}

			if out[matchedIdx].Command == "" && rsh.Command != "" {
				out[matchedIdx].Command = rsh.Command
			}

			continue
		}

		out = append(out, rsh)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Background != out[j].Background {
			return out[i].Background
		}

		ti, tj := timeValue(out[i].StartedAt), timeValue(out[j].StartedAt)
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}

		if out[i].PID != out[j].PID {
			return out[i].PID < out[j].PID
		}

		return out[i].ID < out[j].ID
	})

	return out
}

// matchRuntimeShellToTool deduplicates an OS/Rex-detected shell against an
// already-tracked tool shell so one Bash/run_command invocation is not counted twice.
func matchRuntimeShellToTool(toolShells []api.MissionShellView, rsh api.MissionShellView) int {
	if len(toolShells) == 0 {
		return -1
	}

	rCmd := normalizeCmdForMatch(rsh.Command)
	if rCmd != "" {
		for i, tsh := range toolShells {
			tCmd := normalizeCmdForMatch(tsh.Command)
			if tCmd == "" {
				continue
			}

			if strings.Contains(rCmd, tCmd) || strings.Contains(tCmd, rCmd) {
				return i
			}
		}
	}

	// If Rex foreground only reported a bare shell name (no command line) while a
	// foreground tool shell is active, enrich that foreground tool shell instead
	// of double-counting.
	if rCmd == "" && rsh.Source == telemetrySourceRuntime {
		for i, tsh := range toolShells {
			if !tsh.Background {
				return i
			}
		}
	}

	return -1
}

func normalizeCmdForMatch(raw string) string {
	s := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(raw, "…")))
	if s == "" {
		return ""
	}

	return strings.Join(strings.Fields(s), " ")
}

func isSubagentTool(lowerTool string) bool {
	switch lowerTool {
	case "agent", "task", "invoke_subagent", "run_workflow", "subagent":
		return true
	default:
		return false
	}
}

func isShellTool(lowerTool string) bool {
	switch lowerTool {
	case shellNameBash, "run_command", shellNameGeneric, "exec_command", "terminal", toolNameMonitor,
		"zsh", "sh", "fish", "powershell", "cmd":
		return true
	default:
		return false
	}
}

func isShellStopTool(lowerTool string) bool {
	switch lowerTool {
	case "killshell", "kill_shell", "taskstop", "task_stop", "manage_task":
		return true
	default:
		return false
	}
}

func extractSubagentMeta(lowerTool, inputText string) (role, agentType string) {
	if inputText == "" {
		if lowerTool == "run_workflow" {
			return "", "workflow"
		}

		return "", defaultSubagentType
	}

	var args struct {
		Role        string `json:"Role"`
		RoleLower   string `json:"role"`
		TypeName    string `json:"TypeName"`
		SubagentTyp string `json:"subagent_type"`
		Agent       string `json:"agent"`
		Label       string `json:"label"`
		Workflow    string `json:"workflow"`
		Name        string `json:"name"`
		Description string `json:"description"`
		DescCap     string `json:"Description"`
	}
	if json.Unmarshal([]byte(inputText), &args) != nil {
		return "", defaultSubagentType
	}

	role = strings.TrimSpace(firstNonEmptyStr(args.Role, args.RoleLower, args.Label, args.Name, args.Description, args.DescCap))
	if len(role) > 80 {
		role = strings.TrimSpace(role[:79]) + "…"
	}

	agentType = strings.TrimSpace(firstNonEmptyStr(args.TypeName, args.SubagentTyp, args.Agent, args.Workflow))
	if agentType == "" {
		if lowerTool == "run_workflow" {
			agentType = "workflow"
		} else {
			agentType = defaultSubagentType
		}
	}

	return role, agentType
}

func extractShellToolInput(inputText string) (cmd string, background bool) {
	if inputText == "" {
		return "", false
	}

	var args struct {
		CommandLine     string `json:"CommandLine"`
		Command         string `json:"command"`
		Cmd             string `json:"cmd"`
		ToolSummary     string `json:"toolSummary"`
		Description     string `json:"description"`
		RunInBackground bool   `json:"run_in_background"`
		IsDaemon        bool   `json:"IsDaemon"`
	}
	if json.Unmarshal([]byte(inputText), &args) != nil {
		return "", false
	}

	cmd = strings.TrimSpace(firstNonEmptyStr(args.CommandLine, args.Command, args.Cmd, args.ToolSummary, args.Description))

	return cmd, args.RunInBackground || args.IsDaemon
}

func isBackgroundInput(inputText string) bool {
	if inputText == "" {
		return false
	}

	var args struct {
		RunInBackground bool `json:"run_in_background"`
		IsDaemon        bool `json:"IsDaemon"`
	}

	return json.Unmarshal([]byte(inputText), &args) == nil && (args.RunInBackground || args.IsDaemon)
}

func isBackgroundShellEnd(lowerTool string, bgInput bool, outputText string) bool {
	if bgInput || lowerTool == toolNameMonitor {
		return true
	}

	if outputText == "" || outputIndicatesProcessDone(outputText) {
		return false
	}

	lower := strings.ToLower(outputText)

	return strings.Contains(lower, "running in the background") ||
		strings.Contains(lower, "background task") ||
		strings.Contains(lower, "background shell") ||
		strings.Contains(lower, "still running") ||
		strings.Contains(lower, "daemon started") ||
		strings.Contains(lower, `"background":true`) ||
		strings.Contains(lower, `"is_background":true`)
}

func outputIndicatesProcessDone(outputText string) bool {
	if outputText == "" {
		return false
	}

	lower := strings.ToLower(outputText)

	return strings.Contains(lower, "command exited") ||
		strings.Contains(lower, "exited with code") ||
		strings.Contains(lower, "process exited") ||
		strings.Contains(lower, "terminated") ||
		strings.Contains(lower, "killed") ||
		strings.Contains(lower, "not running") ||
		strings.Contains(lower, `"status":"completed"`) ||
		strings.Contains(lower, `"status":"exited"`)
}

var (
	convIDPattern = regexp.MustCompile(`(?i)(?:conversation[_-]?id|conversationId)["']?\s*[:=]\s*["']?([A-Za-z0-9._-]{4,120})`)
	taskIDPattern = regexp.MustCompile(`(?i)(?:shell[_-]?id|bash[_-]?id|task[_-]?id|taskId)["']?\s*[:=]\s*["']?([A-Za-z0-9._-]{2,120})`)
	agntIDPattern = regexp.MustCompile(`(?i)(?:agent[_-]?id|agentId)["']?\s*[:=]\s*["']?([A-Za-z0-9._-]{4,120})`)
)

func extractConversationID(text string) string {
	if text == "" {
		return ""
	}

	var obj struct {
		ConversationID   string `json:"conversationId"`
		ConversationIDLo string `json:"conversation_id"`
	}
	if json.Unmarshal([]byte(text), &obj) == nil {
		if id := strings.TrimSpace(firstNonEmptyStr(obj.ConversationID, obj.ConversationIDLo)); id != "" {
			return id
		}
	}

	if m := convIDPattern.FindStringSubmatch(text); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}

	return ""
}

func extractTaskOrShellID(text string) string {
	if text == "" {
		return ""
	}

	var obj struct {
		ShellID  string `json:"shell_id"`
		BashID   string `json:"bash_id"`
		TaskID   string `json:"task_id"`
		TaskIDUp string `json:"TaskId"`
	}
	if json.Unmarshal([]byte(text), &obj) == nil {
		if id := strings.TrimSpace(firstNonEmptyStr(obj.ShellID, obj.BashID, obj.TaskID, obj.TaskIDUp)); id != "" {
			return id
		}
	}

	if m := taskIDPattern.FindStringSubmatch(text); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}

	return ""
}

func extractAgentID(text string) string {
	if text == "" {
		return ""
	}

	var obj struct {
		AgentID   string `json:"agent_id"`
		AgentIDUp string `json:"agentId"`
	}
	if json.Unmarshal([]byte(text), &obj) == nil {
		if id := strings.TrimSpace(firstNonEmptyStr(obj.AgentID, obj.AgentIDUp)); id != "" {
			return id
		}
	}

	if m := agntIDPattern.FindStringSubmatch(text); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}

	return ""
}

func inferShellName(tool, cmd string) string {
	if first, _, _ := cutWhitespace(cmd); first != "" {
		if IsShellProcessName(first) {
			return CanonicalProcessName(first)
		}
	}

	switch strings.ToLower(strings.TrimSpace(tool)) {
	case shellNameBash:
		return shellNameBash
	case "run_command", "exec_command", "terminal", shellNameGeneric:
		return shellNameGeneric
	case toolNameMonitor:
		return toolNameMonitor
	default:
		return strings.ToLower(strings.TrimSpace(tool))
	}
}

func clippedString(c *api.ClippedText) string {
	if c == nil {
		return ""
	}

	return strings.TrimSpace(c.Text)
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}

	return ""
}

func timeValue(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}

	return *t
}

func cloneSubagentViews(in []api.MissionSubagentView) []api.MissionSubagentView {
	if len(in) == 0 {
		return nil
	}

	out := make([]api.MissionSubagentView, len(in))
	for i, v := range in {
		if v.StartedAt != nil {
			t := *v.StartedAt
			v.StartedAt = &t
		}

		out[i] = v
	}

	return out
}

func cloneShellViews(in []api.MissionShellView) []api.MissionShellView {
	if len(in) == 0 {
		return nil
	}

	out := make([]api.MissionShellView, len(in))
	for i, v := range in {
		if v.StartedAt != nil {
			t := *v.StartedAt
			v.StartedAt = &t
		}

		out[i] = v
	}

	return out
}
