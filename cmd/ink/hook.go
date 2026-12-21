package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/redact"
	"github.com/mkubasz/agentink/internal/platform/textclip"
)

// The hook adapter's limits (ADR 0016): the agent waits on it, so it answers
// `{}` and exits 0 within its own deadline whatever happens to the record.
const (
	hookDeadline    = 800 * time.Millisecond
	maxHookPayload  = 5 << 20
	toolStartBudget = 512
	clipBudget      = 256 << 10
	minClipBudget   = 4 << 10
	maxHookBody     = 900 << 10
	// clipMargin is read past each cut while masking, then dropped: longer
	// than any secret a pattern matches, PEM keys aside.
	clipMargin             = 16 << 10
	maxTranscriptTailBytes = 512 << 10
	envMissionID           = "AGENTINK_MISSION_ID"
	envHookDisable         = "AGENTINK_HOOK_DISABLE"
	envProject             = "AGENTINK_PROJECT"
	envRedactEnv           = "AGENTINK_REDACT_ENV"
	agentClaude            = "claude"
	agentAgy               = "agy"
	agentPi                = "pi"
	hookPostToolUse        = "PostToolUse"
)

// runHook is `ink hook <claude|agy|pi>`: read the agent's hook payload on stdin,
// normalize it to one MissionActivity, register/re-attach the mission when
// needed (external session or SessionStart), and send the activity record once
// to inkd. It always prints `{}` and returns 0, so a hook never blocks the agent.
func runHook(args []string, socketFlag string, stdin io.Reader, stdout io.Writer, getenv func(string) string) int {
	defer fmt.Fprintln(stdout, "{}")

	start := time.Now()

	if len(args) != 1 || !isHookAgent(args[0]) {
		return exitOK
	}

	// Steward resident CLI children set AGENTINK_HOOK_DISABLE=1 so global
	// hooks exit cleanly without registering phantom external missions (ADR 0023).
	if strings.TrimSpace(getenv(envHookDisable)) == "1" {
		return exitOK
	}

	missionID := strings.TrimSpace(getenv(envMissionID))

	ctx, cancel := context.WithDeadline(context.Background(), start.Add(hookDeadline))
	defer cancel()

	payload, ok := readHookPayload(ctx, stdin)
	if !ok {
		return exitOK
	}

	rec, meta, ok := normalizeHook(args[0], payload)
	if !ok {
		return exitOK
	}

	if missionID == "" && meta.SessionID == "" {
		return exitOK
	}

	redactor := hubValues(getenv)

	rec, ok = fitBody(maskRecord(rec, redactor))
	if !ok {
		return exitOK
	}

	cfg, err := config.Resolve("", socketFlag, getenv)
	if err != nil {
		return exitOK
	}

	cl := client.New(cfg.SocketPath)
	project := strings.TrimSpace(getenv(envProject))

	if missionID == "" || rec.Kind == api.ActivitySessionStart {
		var registered bool

		missionID, project, registered = registerHookMission(ctx, cl, getenv, args[0], rec, meta, missionID, project)
		if !registered {
			return exitOK
		}
	}

	prelude := hookPrelude(args[0], payload, cfg.DataDir, meta.SessionID, redactor)
	id := api.MissionActivity{
		At: start.UTC().Truncate(time.Millisecond), MissionID: missionID, Project: project,
		Agent: args[0], AgentSessionID: meta.SessionID,
	}
	postHookRecords(ctx, cl, id, append(prelude, rec))

	return exitOK
}

// postHookRecords sends recs in order, each with the identity of id and its
// own time if it has one.
func postHookRecords(ctx context.Context, cl *client.Client, id api.MissionActivity, recs []api.MissionActivity) {
	for _, r := range recs {
		if r.At.IsZero() {
			r.At = id.At
		}

		r.MissionID, r.Project, r.Agent, r.AgentSessionID = id.MissionID, id.Project, id.Agent, id.AgentSessionID
		_ = cl.PostActivity(ctx, r)
	}
}

// hookPrelude returns the masked records to post before the hook's own: for
// Claude Code, the agent's words since its last hook (claudePrelude).
func hookPrelude(agent string, payload []byte, dataDir, sessionID string, r *redact.Redactor) []api.MissionActivity {
	if agent != agentClaude {
		return nil
	}

	var out []api.MissionActivity

	for _, p := range claudePrelude(payload, dataDir, sessionID) {
		if p, ok := fitBody(maskRecord(p, r)); ok {
			out = append(out, p)
		}
	}

	return out
}

func isHookAgent(name string) bool {
	return name == agentClaude || name == agentAgy || name == agentPi
}

// registerHookMission registers or re-attaches the mission with inkd and
// returns the mission id and project to stamp on the activity. ok is false
// when the hook has no mission to report to.
func registerHookMission(
	ctx context.Context,
	cl *client.Client,
	getenv func(string) string,
	agent string,
	rec api.MissionActivity,
	meta hookMeta,
	missionID, project string,
) (string, string, bool) {
	regReq := api.RegisterMissionRequest{
		MissionID:      missionID,
		Project:        project,
		Cwd:            meta.Cwd,
		Agent:          agent,
		AgentSessionID: meta.SessionID,
		Model:          meta.Model,
		Prompt:         meta.Prompt,
		Event:          rec.Kind,
		RexSession:     strings.TrimSpace(getenv("REX_SESSION")),
		RexWindow:      strings.TrimSpace(getenv("REX_WINDOW")),
		RexBlock:       strings.TrimSpace(getenv("REX_BLOCK")),
		RexServer:      strings.TrimSpace(getenv("REX_SERVER")),
	}

	regResp, regErr := cl.RegisterMission(ctx, regReq)
	if regErr == nil && regResp.MissionID != "" {
		if missionID == "" {
			missionID = regResp.MissionID
		}

		if project == "" {
			project = regResp.Project
		}
	} else if missionID == "" {
		return missionID, project, false
	}

	return missionID, project, true
}

// readHookPayload reads stdin until EOF, the deadline or the size cap; a
// payload over the cap is dropped, never half-sent.
func readHookPayload(ctx context.Context, stdin io.Reader) ([]byte, bool) {
	type read struct {
		b   []byte
		err error
	}

	done := make(chan read, 1)

	go func() {
		b, err := io.ReadAll(io.LimitReader(stdin, maxHookPayload+1))
		done <- read{b, err}
	}()

	select {
	case <-ctx.Done():
		return nil, false
	case r := <-done:
		if r.err != nil || len(r.b) > maxHookPayload {
			return nil, false
		}

		return r.b, true
	}
}

// hookMeta carries session identity extracted from the agent's hook payload
// so inkd can register manually opened sessions and re-attach resumed ones.
type hookMeta struct {
	SessionID string
	Cwd       string
	Model     string
	Prompt    string
}

// claudeHook holds the Claude Code hook fields the timeline uses.
type claudeHook struct {
	SessionID             string          `json:"session_id"`
	Cwd                   string          `json:"cwd"`
	Model                 string          `json:"model"`
	Event                 string          `json:"hook_event_name"`
	Source                string          `json:"source"`
	AgentID               string          `json:"agent_id"`
	AgentType             string          `json:"agent_type"`
	Prompt                string          `json:"prompt"`
	ToolName              string          `json:"tool_name"`
	ToolInput             json.RawMessage `json:"tool_input"`
	ToolResponse          json.RawMessage `json:"tool_response"`
	ToolUseID             string          `json:"tool_use_id"`
	Error                 json.RawMessage `json:"error"`
	LastMessage           string          `json:"last_assistant_message"`
	Message               string          `json:"message"`
	NotificationType      string          `json:"notification_type"`
	Reason                string          `json:"reason"`
	PermissionSuggestions json.RawMessage `json:"permission_suggestions"`
}

func normalizeHook(agent string, payload []byte) (api.MissionActivity, hookMeta, bool) {
	switch agent {
	case agentClaude:
		return normalizeClaude(payload)
	case agentPi:
		return normalizePi(payload)
	default:
		return normalizeAgy(payload)
	}
}

// piHook holds the Pi Coding Agent extension hook fields forwarded by
// pi-agentink-hook.js.
type piHook struct {
	SessionID        string          `json:"session_id"`
	Cwd              string          `json:"cwd"`
	Model            string          `json:"model"`
	Event            string          `json:"event"`
	Reason           string          `json:"reason"`
	Prompt           string          `json:"prompt"`
	ToolName         string          `json:"tool_name"`
	ToolCallID       string          `json:"tool_call_id"`
	ParentToolCallID string          `json:"parent_tool_call_id"`
	ToolInput        json.RawMessage `json:"tool_input"`
	ToolOutput       json.RawMessage `json:"tool_output"`
	IsError          bool            `json:"is_error"`
	LastMessage      string          `json:"last_assistant_message"`
	Text             string          `json:"text"`
	PromptKind       string          `json:"prompt_kind"`
	Title            string          `json:"title"`
	Aborted          bool            `json:"aborted"`
}

func normalizePi(payload []byte) (api.MissionActivity, hookMeta, bool) {
	var h piHook
	if err := json.Unmarshal(payload, &h); err != nil {
		return api.MissionActivity{}, hookMeta{}, false
	}

	meta := hookMeta{
		SessionID: strings.TrimSpace(h.SessionID),
		Cwd:       strings.TrimSpace(h.Cwd),
		Model:     strings.TrimSpace(h.Model),
		Prompt:    strings.TrimSpace(h.Prompt),
	}

	switch h.Event {
	case "session_start":
		return api.MissionActivity{Kind: api.ActivitySessionStart, Text: field(h.Reason)}, meta, true
	case "user_prompt":
		return api.MissionActivity{Kind: api.ActivityPrompt, Text: field(h.Prompt)}, meta, true
	case "tool_start":
		return api.MissionActivity{
			Kind:       api.ActivityToolStart,
			Tool:       h.ToolName,
			ToolCallID: h.ToolCallID,
			Input:      field(rawText(h.ToolInput)),
		}, meta, true
	case "tool_end":
		kind := api.ActivityToolEnd
		if h.IsError {
			kind = api.ActivityToolFailed
		}

		return api.MissionActivity{
			Kind:       kind,
			Tool:       h.ToolName,
			ToolCallID: h.ToolCallID,
			Input:      field(rawText(h.ToolInput)),
			Output:     field(rawText(h.ToolOutput)),
		}, meta, true
	case "ui_prompt_start":
		return api.MissionActivity{
			Kind: api.ActivityPermissionRequest,
			Tool: strings.TrimSpace(h.PromptKind),
			Text: field(h.Title),
		}, meta, true
	case "ui_prompt_end":
		return api.MissionActivity{
			Kind: api.ActivityNotification,
			Text: field(h.Title),
		}, meta, true
	case "assistant_message":
		return piText(api.ActivityAssistantMessage, h.Text, meta)
	case "thinking":
		return piText(api.ActivityThinking, h.Text, meta)
	case "agent_settled":
		return api.MissionActivity{Kind: api.ActivityTurnEnd, Text: field(h.LastMessage)}, meta, true
	case "session_shutdown":
		return api.MissionActivity{Kind: api.ActivitySessionEnd, Text: field(h.Reason)}, meta, true
	default:
		return api.MissionActivity{}, hookMeta{}, false
	}
}

// piText is a message or thinking record; an empty one is not sent.
func piText(kind, text string, meta hookMeta) (api.MissionActivity, hookMeta, bool) {
	if strings.TrimSpace(text) == "" {
		return api.MissionActivity{}, hookMeta{}, false
	}

	return api.MissionActivity{Kind: kind, Text: field(text)}, meta, true
}

// agyHook holds the agy workspace hook fields the timeline uses (research
// 5a): agy has no UserPromptSubmit, Notification, PermissionRequest or
// SessionEnd, so the prompt comes from a turn's first PreInvocation.
type agyHook struct {
	ConversationID     string `json:"conversationId"`
	RootConversationID string `json:"rootConversationId"`
	Cwd                string `json:"cwd"`
	ModelName          string `json:"modelName"`
	Event              string `json:"hookEventName"`
	LastUserInput      string `json:"lastUserInput"`
	InvocationNum      *int   `json:"invocationNum"`
	ToolCall           struct {
		ID   string          `json:"id"`
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	} `json:"toolCall"`
	Result         json.RawMessage `json:"result"`
	Error          string          `json:"error"`
	FullyIdle      bool            `json:"fullyIdle"`
	TranscriptPath string          `json:"transcriptPath"`
}

func normalizeAgy(payload []byte) (api.MissionActivity, hookMeta, bool) {
	var h agyHook
	if err := json.Unmarshal(payload, &h); err != nil {
		return api.MissionActivity{}, hookMeta{}, false
	}

	meta, subagentID := agyIdentity(h)
	if subagentID != "" {
		return normalizeAgySubagent(h, subagentID, meta)
	}

	switch {
	case h.Event == "SessionStart":
		return api.MissionActivity{Kind: api.ActivitySessionStart}, meta, true
	case isAgyFirstInvocation(h):
		return api.MissionActivity{Kind: api.ActivityPrompt, Text: field(h.LastUserInput)}, meta, true
	case h.Event == "PreToolUse":
		return agyToolRecord(h, api.ActivityToolStart, ""), meta, true
	case h.Event == "PermissionRequest":
		return agyToolRecord(h, api.ActivityPermissionRequest, ""), meta, true
	case h.Event == hookPostToolUse:
		return agyToolResultRecord(h, ""), meta, true
	case h.Event == "Stop" && h.FullyIdle:
		return api.MissionActivity{Kind: api.ActivityTurnEnd, Text: field(readAgyLastReply(h.TranscriptPath))}, meta, true
	default:
		return api.MissionActivity{}, hookMeta{}, false
	}
}

// agyIdentity names the session an agy hook belongs to (the root conversation,
// else the conversation) and, when the hook comes from a subagent's
// conversation, that conversation's id; subagentID is empty otherwise.
func agyIdentity(h agyHook) (meta hookMeta, subagentID string) {
	convID := strings.TrimSpace(h.ConversationID)
	rootID := strings.TrimSpace(h.RootConversationID)

	if convID != "" && rootID != "" && convID != rootID {
		subagentID = convID
	}

	sessID := rootID
	if sessID == "" {
		sessID = convID
	}

	meta = hookMeta{
		SessionID: sessID,
		Cwd:       strings.TrimSpace(h.Cwd),
		Model:     strings.TrimSpace(h.ModelName),
		Prompt:    strings.TrimSpace(h.LastUserInput),
	}

	return meta, subagentID
}

// isAgyFirstInvocation reports a turn's first PreInvocation, the only place agy
// carries the user's prompt.
func isAgyFirstInvocation(h agyHook) bool {
	return h.Event == "PreInvocation" && h.InvocationNum != nil && *h.InvocationNum == 0
}

// agyToolRecord is a tool-call activity of the given kind; a bypassed-sandbox
// shell command also carries its command line as text.
func agyToolRecord(h agyHook, kind, subagentID string) api.MissionActivity {
	call := h.ToolCall
	rec := api.MissionActivity{Kind: kind, Tool: call.Name, ToolCallID: call.ID, SubagentID: subagentID, Input: field(rawText(call.Args))}

	if summary := extractAgyCommandPreview(call.Name, call.Args); summary != "" {
		rec.Text = field(summary)
	}

	return rec
}

// agyToolResultRecord is the PostToolUse activity: tool_failed carrying the
// error when there is one, tool_end carrying the result otherwise.
func agyToolResultRecord(h agyHook, subagentID string) api.MissionActivity {
	call := h.ToolCall
	rec := api.MissionActivity{Tool: call.Name, ToolCallID: call.ID, SubagentID: subagentID, Input: field(rawText(call.Args))}

	if h.Error != "" {
		rec.Kind = api.ActivityToolFailed
		rec.Output = field(h.Error)

		return rec
	}

	rec.Kind = api.ActivityToolEnd
	rec.Output = field(rawText(h.Result))

	return rec
}

func normalizeAgySubagent(h agyHook, subagentID string, meta hookMeta) (api.MissionActivity, hookMeta, bool) {
	switch {
	case h.Event == "SessionStart":
		return api.MissionActivity{Kind: api.ActivitySubagentStart, SubagentID: subagentID, SubagentType: "subagent"}, meta, true
	case isAgyFirstInvocation(h):
		return api.MissionActivity{Kind: api.ActivitySubagentStart, SubagentID: subagentID, SubagentType: "subagent", Text: field(h.LastUserInput)}, meta, true
	case h.Event == "PreToolUse":
		return agyToolRecord(h, api.ActivityToolStart, subagentID), meta, true
	case h.Event == "PermissionRequest":
		return agyToolRecord(h, api.ActivityPermissionRequest, subagentID), meta, true
	case h.Event == hookPostToolUse:
		return agyToolResultRecord(h, subagentID), meta, true
	case h.Event == "Stop" && h.FullyIdle:
		return api.MissionActivity{Kind: api.ActivitySubagentStop, SubagentID: subagentID, Text: field(readAgyLastReply(h.TranscriptPath))}, meta, true
	default:
		return api.MissionActivity{}, hookMeta{}, false
	}
}

func extractAgyCommandPreview(toolName string, rawArgs json.RawMessage) string {
	switch strings.ToLower(strings.TrimSpace(toolName)) {
	case "run_command", "bash", "shell":
	default:
		return ""
	}

	var args struct {
		BypassSandbox bool   `json:"BypassSandbox"`
		CommandLine   string `json:"CommandLine"`
		Command       string `json:"command"`
	}
	if json.Unmarshal(rawArgs, &args) != nil || !args.BypassSandbox {
		return ""
	}

	cmd := strings.TrimSpace(args.CommandLine)
	if cmd == "" {
		cmd = strings.TrimSpace(args.Command)
	}

	return cmd
}

// readAgyLastReply extracts the final assistant reply from agy's transcript
// JSONL tail (fail-open: missing/unreadable files return "").
func readAgyLastReply(transcriptPath string) string {
	buf, ok := readFileTail(transcriptPath, maxTranscriptTailBytes)
	if !ok {
		return ""
	}

	return extractLastAgyReply(buf)
}

func readFileTail(path string, maxBytes int64) ([]byte, bool) {
	p := strings.TrimSpace(path)
	if p == "" {
		return nil, false
	}

	f, err := os.Open(filepath.Clean(p))
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()

	st, err := f.Stat()
	if err != nil || st.IsDir() || st.Size() == 0 {
		return nil, false
	}

	truncated := false

	if st.Size() > maxBytes {
		if _, err := f.Seek(st.Size()-maxBytes, io.SeekStart); err != nil {
			return nil, false
		}

		truncated = true
	}

	buf, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(buf) == 0 {
		return nil, false
	}

	if truncated {
		if idx := bytes.IndexByte(buf, '\n'); idx >= 0 && idx+1 < len(buf) {
			buf = buf[idx+1:]
		}
	}

	return buf, true
}

func extractLastAgyReply(buf []byte) string {
	type entry struct {
		Source   string `json:"source"`
		Type     string `json:"type"`
		Content  string `json:"content"`
		Response string `json:"response"`
	}

	lines := bytes.Split(buf, []byte{'\n'})
	for i := len(lines) - 1; i >= 0; i-- {
		line := bytes.TrimSpace(lines[i])
		if len(line) == 0 {
			continue
		}

		var e entry
		if err := json.Unmarshal(line, &e); err != nil {
			continue
		}

		if e.Type == "USER_INPUT" {
			return ""
		}

		if e.Source != "MODEL" || e.Type != "PLANNER_RESPONSE" {
			continue
		}

		if msg := strings.TrimSpace(e.Content); msg != "" {
			return msg
		}

		if msg := strings.TrimSpace(e.Response); msg != "" {
			return msg
		}
	}

	return ""
}

func normalizeClaude(payload []byte) (api.MissionActivity, hookMeta, bool) {
	var h claudeHook
	if err := json.Unmarshal(payload, &h); err != nil {
		return api.MissionActivity{}, hookMeta{}, false
	}

	meta := hookMeta{
		SessionID: strings.TrimSpace(h.SessionID),
		Cwd:       strings.TrimSpace(h.Cwd),
		Model:     strings.TrimSpace(h.Model),
		Prompt:    strings.TrimSpace(h.Prompt),
	}

	rec, ok := claudeRecord(h)
	if !ok {
		return api.MissionActivity{}, hookMeta{}, false
	}

	if rec.SubagentID == "" {
		rec.SubagentID = strings.TrimSpace(h.AgentID)
	}

	if rec.SubagentType == "" {
		rec.SubagentType = strings.TrimSpace(h.AgentType)
	}

	return rec, meta, true
}

// claudeRecord maps a Claude Code hook event to its activity; ok is false for
// an event the adapter does not report.
func claudeRecord(h claudeHook) (api.MissionActivity, bool) {
	var rec api.MissionActivity

	switch h.Event {
	case "SessionStart":
		rec = api.MissionActivity{Kind: api.ActivitySessionStart, Text: field(h.Source)}
	case "UserPromptSubmit":
		rec = api.MissionActivity{Kind: api.ActivityPrompt, Text: field(h.Prompt)}
	case "PreToolUse":
		rec = api.MissionActivity{Kind: api.ActivityToolStart, Tool: h.ToolName, ToolCallID: h.ToolUseID, Input: field(rawText(h.ToolInput))}
	case hookPostToolUse:
		rec = api.MissionActivity{Kind: api.ActivityToolEnd, Tool: h.ToolName, ToolCallID: h.ToolUseID, Input: field(rawText(h.ToolInput)), Output: field(rawText(h.ToolResponse))}
	case "PostToolUseFailure":
		rec = api.MissionActivity{Kind: api.ActivityToolFailed, Tool: h.ToolName, ToolCallID: h.ToolUseID, Input: field(rawText(h.ToolInput)), Output: field(rawText(h.Error))}
	case "PermissionRequest":
		rec = api.MissionActivity{
			Kind:  api.ActivityPermissionRequest,
			Tool:  h.ToolName,
			Input: field(rawText(h.ToolInput)),
			Text:  field(formatClaudePermissionSuggestions(h.PermissionSuggestions)),
		}
	case "Notification":
		rec = claudeNotification(h)
	case "SubagentStart":
		rec = api.MissionActivity{
			Kind:         api.ActivitySubagentStart,
			SubagentID:   strings.TrimSpace(h.AgentID),
			SubagentType: strings.TrimSpace(h.AgentType),
			Text:         field(strings.TrimSpace(h.AgentType)),
		}
	case "SubagentStop":
		rec = api.MissionActivity{
			Kind:         api.ActivitySubagentStop,
			SubagentID:   strings.TrimSpace(h.AgentID),
			SubagentType: strings.TrimSpace(h.AgentType),
			Text:         field(h.LastMessage),
		}
	case "Stop":
		rec = api.MissionActivity{Kind: api.ActivityTurnEnd, Text: field(h.LastMessage)}
	case "SessionEnd":
		rec = api.MissionActivity{Kind: api.ActivitySessionEnd, Text: field(h.Reason)}
	default:
		return api.MissionActivity{}, false
	}

	return rec, true
}

// claudeNotification: idle_prompt is the 60 s "waiting for your input"
// reminder; permission_prompt asks the owner for a permission.
func claudeNotification(h claudeHook) api.MissionActivity {
	switch h.NotificationType {
	case "idle_prompt":
		return api.MissionActivity{Kind: api.ActivityNotification, Idle: true, Text: field(h.Message)}
	case "permission_prompt":
		return api.MissionActivity{Kind: api.ActivityPermissionRequest, Text: field(h.Message)}
	default:
		return api.MissionActivity{Kind: api.ActivityNotification, Text: field(h.Message)}
	}
}

// formatClaudePermissionSuggestions summarizes Claude Code's permission_suggestions
// array (shown as option 2 "Always allow ..." in the TUI) into one readable line.
func formatClaudePermissionSuggestions(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}

	var suggestions []struct {
		Type        string `json:"type"`
		Destination string `json:"destination"`
		Rules       []struct {
			ToolName    string `json:"toolName"`
			RuleContent string `json:"ruleContent"`
		} `json:"rules"`
	}

	if err := json.Unmarshal(raw, &suggestions); err != nil || len(suggestions) == 0 {
		return ""
	}

	var parts []string

	for _, s := range suggestions {
		for _, r := range s.Rules {
			label := strings.TrimSpace(r.ToolName)
			if content := strings.TrimSpace(r.RuleContent); content != "" {
				label = fmt.Sprintf("%s(%s)", label, content)
			}

			if label != "" {
				parts = append(parts, label)
			}
		}
	}

	if len(parts) == 0 {
		return ""
	}

	return "Always allow: " + strings.Join(parts, ", ")
}

// rawText renders a JSON value as text: a JSON string is unquoted, anything
// else stays compact JSON.
func rawText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}

	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}

	return string(raw)
}

func field(s string) *api.ClippedText {
	if s == "" {
		return nil
	}

	return &api.ClippedText{Text: s}
}

// hubValues are the values of the variables the hub handed this agent
// (AGENTINK_REDACT_ENV names them): only the adapter still knows them after
// inkd restarts.
func hubValues(getenv func(string) string) *redact.Redactor {
	var values []string

	for key := range strings.SplitSeq(getenv(envRedactEnv), ",") {
		if key = strings.TrimSpace(key); key != "" {
			values = append(values, getenv(key))
		}
	}

	return redact.New(values...)
}

// maskRecord masks secrets in every text and cuts a long one to the budget,
// head and tail. Masking reads each side a margin past its cut and the margin
// is dropped after (textclip.ClipWith), so masking never sees megabytes and a
// secret the cut split is never left half shown. A field within one margin of
// its budget is masked whole, its JSON decoded, then cut; a longer one is
// masked in pieces that are no JSON, by rules that fail closed (redact).
func maskRecord(rec api.MissionActivity, r *redact.Redactor) api.MissionActivity {
	mask := func(c *api.ClippedText, budget int) *api.ClippedText {
		if c == nil {
			return nil
		}

		text, clipped := textclip.ClipWith(c.Text, budget, clipMargin, r.String)
		out := api.ClippedText{Text: text, Clipped: c.Clipped || clipped, OriginalBytes: c.OriginalBytes}

		if clipped && out.OriginalBytes == 0 {
			out.OriginalBytes = len(c.Text)
		}

		return &out
	}

	// tool_start carries a short input; the whole one comes with tool_end.
	inputBudget := clipBudget
	if rec.Kind == api.ActivityToolStart {
		inputBudget = toolStartBudget
	}

	rec.Input, rec.Output, rec.Text = mask(rec.Input, inputBudget), mask(rec.Output, clipBudget), mask(rec.Text, clipBudget)

	return rec
}

// fitBody clips the record's texts to 256 KB each, head and tail, and halves
// that budget until the encoded record fits well under inkd's 1 MiB body cap
// (JSON escaping can grow a text). A record that cannot fit is dropped.
func fitBody(rec api.MissionActivity) (api.MissionActivity, bool) {
	for budget := clipBudget; budget >= minClipBudget; budget /= 2 {
		out := rec
		out.Input = clip(rec.Input, budget)
		out.Output = clip(rec.Output, budget)
		out.Text = clip(rec.Text, budget)

		if b, err := json.Marshal(out); err == nil && len(b) <= maxHookBody {
			return out, true
		}
	}

	return api.MissionActivity{}, false
}

// clip cuts c to budget bytes, head and tail, keeping the size of the
// original text when c was cut before.
func clip(c *api.ClippedText, budget int) *api.ClippedText {
	if c == nil || len(c.Text) <= budget {
		return c
	}

	text, _ := textclip.Clip(c.Text, budget)

	original := c.OriginalBytes
	if !c.Clipped || original == 0 {
		original = len(c.Text)
	}

	return &api.ClippedText{Text: text, Clipped: true, OriginalBytes: original}
}
