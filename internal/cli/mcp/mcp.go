package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	mcpProtocolVersion = "2024-11-05"
	mcpMaxLineBytes    = 4 << 20 // 4 MiB
	mcpJSONRPCVersion  = "2.0"
	mcpContentText     = "text"
	mcpKeyAction       = "action"
	schemaType         = "type"
	schemaDescription  = "description"
)

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpRPCError    `json:"error,omitempty"`
}

type mcpRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type mcpResource struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description"`
	MimeType    string `json:"mimeType"`
}

type mcpContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type mcpToolResult struct {
	Content []mcpContentBlock `json:"content"`
	IsError bool              `json:"isError,omitempty"`
}

func (c *cli) mcp(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "config":
			return c.mcpPrintConfig()
		default:
			return clikit.Usage(fmt.Sprintf("unknown mcp subcommand %q (expected none or 'config')", args[0]))
		}
	}

	return c.serveMCP()
}

func (c *cli) mcpPrintConfig() error {
	binPath := "agentink-cli"
	if exe, err := os.Executable(); err == nil && exe != "" {
		binPath = exe
	}

	cfg := map[string]any{
		"mcpServers": map[string]any{
			"agentink": map[string]any{
				"command": binPath,
				"args":    []string{"mcp"},
			},
		},
	}

	return c.Print(cfg, func() string {
		pretty, _ := json.MarshalIndent(cfg, "", "  ")

		return fmt.Sprintf(`# Quick-add for Claude Code:
claude mcp add agentink -- %s mcp

# Quick-add for Antigravity CLI:
agy mcp add agentink -- %s mcp

# JSON snippet (Claude Desktop / Cursor / VS Code):
%s
`, binPath, binPath, string(pretty))
	})
}

func (c *cli) serveMCP() error {
	scanner := bufio.NewScanner(c.Stdin)
	scanner.Buffer(make([]byte, 64*1024), mcpMaxLineBytes)

	enc := json.NewEncoder(c.Stdout)
	enc.SetEscapeHTML(false)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var req mcpRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(mcpResponse{
				JSONRPC: mcpJSONRPCVersion,
				Error:   &mcpRPCError{Code: -32700, Message: "parse error: " + err.Error()},
			})

			continue
		}

		resp := c.handleMCPRequest(req)
		if resp == nil {
			continue
		}

		if err := enc.Encode(resp); err != nil {
			return fmt.Errorf("mcp write response: %w", err)
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("mcp read stdin: %w", err)
	}

	return nil
}

func (c *cli) handleMCPRequest(req mcpRequest) *mcpResponse {
	if len(req.ID) == 0 || string(req.ID) == "null" {
		if strings.HasPrefix(req.Method, "notifications/") {
			return nil
		}
	}

	switch req.Method {
	case "initialize":
		return &mcpResponse{
			JSONRPC: mcpJSONRPCVersion,
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": mcpProtocolVersion,
				"capabilities": map[string]any{
					"tools":     map[string]any{},
					"resources": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    "agentink",
					"version": c.Version,
				},
				"instructions": "Compact AgentInk operational MCP server. Start with agentink_overview to inspect projects, open inbox decisions, active missions, and scouts in one call.",
			},
		}
	case "ping":
		return &mcpResponse{JSONRPC: mcpJSONRPCVersion, ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return &mcpResponse{JSONRPC: mcpJSONRPCVersion, ID: req.ID, Result: map[string]any{"tools": mcpTools()}}
	case "tools/call":
		return c.handleMCPToolCall(req)
	case "resources/list":
		return &mcpResponse{JSONRPC: mcpJSONRPCVersion, ID: req.ID, Result: map[string]any{"resources": mcpResources()}}
	case "resources/read":
		return c.handleMCPResourceRead(req)
	default:
		return &mcpResponse{
			JSONRPC: mcpJSONRPCVersion,
			ID:      req.ID,
			Error:   &mcpRPCError{Code: -32601, Message: "method not found: " + req.Method},
		}
	}
}

func (c *cli) handleMCPToolCall(req mcpRequest) *mcpResponse {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}

	if err := json.Unmarshal(req.Params, &params); err != nil {
		return &mcpResponse{
			JSONRPC: mcpJSONRPCVersion,
			ID:      req.ID,
			Error:   &mcpRPCError{Code: -32602, Message: "invalid params: " + err.Error()},
		}
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	out, err := c.dispatchMCPTool(ctx, params.Name, params.Arguments)
	if err != nil {
		return &mcpResponse{
			JSONRPC: mcpJSONRPCVersion,
			ID:      req.ID,
			Result: mcpToolResult{
				Content: []mcpContentBlock{{Type: mcpContentText, Text: err.Error()}},
				IsError: true,
			},
		}
	}

	b, _ := json.MarshalIndent(out, "", "  ")

	return &mcpResponse{
		JSONRPC: mcpJSONRPCVersion,
		ID:      req.ID,
		Result: mcpToolResult{
			Content: []mcpContentBlock{{Type: mcpContentText, Text: string(b)}},
		},
	}
}

func (c *cli) handleMCPResourceRead(req mcpRequest) *mcpResponse {
	var params struct {
		URI string `json:"uri"`
	}

	if err := json.Unmarshal(req.Params, &params); err != nil || params.URI == "" {
		return &mcpResponse{
			JSONRPC: mcpJSONRPCVersion,
			ID:      req.ID,
			Error:   &mcpRPCError{Code: -32602, Message: "uri is required"},
		}
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	var (
		data any
		err  error
	)

	switch params.URI {
	case "agentink://overview":
		data, err = c.mcpOverview(ctx, json.RawMessage(`{}`))
	case "agentink://status":
		data, err = c.Client.Status(ctx)
	default:
		return &mcpResponse{
			JSONRPC: mcpJSONRPCVersion,
			ID:      req.ID,
			Error:   &mcpRPCError{Code: -32602, Message: "unknown resource URI: " + params.URI},
		}
	}

	if err != nil {
		return &mcpResponse{
			JSONRPC: mcpJSONRPCVersion,
			ID:      req.ID,
			Error:   &mcpRPCError{Code: -32000, Message: err.Error()},
		}
	}

	b, _ := json.MarshalIndent(data, "", "  ")

	return &mcpResponse{
		JSONRPC: mcpJSONRPCVersion,
		ID:      req.ID,
		Result: map[string]any{
			"contents": []map[string]any{{
				"uri":      params.URI,
				"mimeType": "application/json",
				"text":     string(b),
			}},
		},
	}
}

func (c *cli) dispatchMCPTool(ctx context.Context, name string, rawArgs json.RawMessage) (any, error) {
	if len(rawArgs) == 0 {
		rawArgs = json.RawMessage(`{}`)
	}

	switch name {
	case "agentink_overview":
		return c.mcpOverview(ctx, rawArgs)
	case "agentink_inbox":
		return c.mcpInbox(ctx, rawArgs)
	case "agentink_spec":
		return c.mcpSpec(ctx, rawArgs)
	case "agentink_mission":
		return c.mcpMission(ctx, rawArgs)
	case "agentink_scout":
		return c.mcpScout(ctx, rawArgs)
	case "agentink_project":
		return c.mcpProject(ctx, rawArgs)
	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
}

// mcpOverview returns a single token-efficient operational snapshot of the hub.
func (c *cli) mcpOverview(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Project string `json:"project"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, err
	}

	status, err := c.Client.Status(ctx)
	if err != nil {
		return nil, err
	}

	projects, _ := c.Client.Projects(ctx)
	inbox, _ := c.Client.Inbox(ctx, args.Project)
	missions, _ := c.Client.Missions(ctx, map[string]string{clikit.KeyProject: args.Project, "limit": "15"})
	scouts, _ := c.Client.ScoutExpeditions(ctx, args.Project, "")

	return map[string]any{
		"status":        status,
		"projects":      projects,
		"open_inbox":    inbox,
		"missions":      missions,
		"scout_summary": len(scouts),
		"scouts":        scouts,
	}, nil
}

type mcpInboxArgs struct {
	Action     string           `json:"action"`
	Project    string           `json:"project"`
	QuestionID string           `json:"question_id"`
	Reason     string           `json:"reason"`
	Kind       string           `json:"kind"`
	Title      string           `json:"title"`
	Body       string           `json:"body"`
	Critical   bool             `json:"critical"`
	SpecID     string           `json:"spec_id"`
	RoundID    string           `json:"round_id"`
	Area       string           `json:"area"`
	Tags       []string         `json:"tags"`
	Options    []map[string]any `json:"options"`
}

func (c *cli) mcpInbox(ctx context.Context, raw json.RawMessage) (any, error) {
	var args mcpInboxArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, err
	}

	switch args.Action {
	case "", clikit.SubList:
		return c.Client.Inbox(ctx, args.Project)
	case "answer":
		if args.QuestionID == "" {
			return nil, errors.New("question_id is required for action=answer")
		}

		return c.Client.Question(ctx, args.QuestionID)
	case "withdraw":
		if args.QuestionID == "" {
			return nil, errors.New("question_id is required for action=withdraw")
		}

		return c.Client.WithdrawQuestion(ctx, args.QuestionID, api.WithdrawQuestionRequest{Reason: args.Reason})
	case "ask":
		return c.mcpInboxAsk(ctx, args)
	default:
		return nil, fmt.Errorf("unknown inbox action %q (expected list|ask|answer|withdraw)", args.Action)
	}
}

func (c *cli) mcpInboxAsk(ctx context.Context, args mcpInboxArgs) (any, error) {
	if args.Title == "" {
		return nil, errors.New("title is required for action=ask")
	}

	qBytes, err := json.Marshal(args.questionDoc())
	if err != nil {
		return nil, err
	}

	return c.Client.Ask(ctx, api.AskRequest{Project: args.Project, Cwd: c.Cwd, Question: qBytes})
}

// questionDoc is the question JSON for action=ask: a missing kind is a
// decision when there are at least two options, else a brief.
func (a mcpInboxArgs) questionDoc() map[string]any {
	kind := a.Kind
	if kind == "" {
		if len(a.Options) >= 2 {
			kind = "decision"
		} else {
			kind = "brief"
		}
	}

	qDoc := map[string]any{"kind": kind, "title": a.Title}
	if a.Body != "" {
		qDoc["body"] = a.Body
	}

	if a.Critical {
		qDoc["critical"] = true
	}

	if a.SpecID != "" {
		qDoc["spec_id"] = a.SpecID
	}

	if a.RoundID != "" {
		qDoc["round_id"] = a.RoundID
	}

	if a.Area != "" {
		qDoc[clikit.KeyArea] = a.Area
	}

	if len(a.Tags) > 0 {
		qDoc["tags"] = a.Tags
	}

	if len(a.Options) > 0 {
		qDoc["options"] = a.Options
	}

	return qDoc
}

func (c *cli) mcpSpec(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Action  string `json:"action"`
		Project string `json:"project"`
		SpecID  string `json:"spec_id"`
		Plan    string `json:"plan"`
		Column  string `json:"column"`
		Status  string `json:"status"`
		Area    string `json:"area"`
		Note    string `json:"note"`
		Message string `json:"message"`
		All     bool   `json:"all"`
		Full    bool   `json:"full"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, err
	}

	switch args.Action {
	case "", clikit.SubList:
		q := map[string]string{clikit.KeyProject: args.Project, "plan": args.Plan, clikit.KeyColumn: args.Column, clikit.KeyArea: args.Area}
		if args.All {
			q["include_archived"] = "true"
		}

		return c.Client.Specs(ctx, q)
	case "plans":
		return c.Client.Plans(ctx, args.Project)
	case clikit.SubShow:
		detail, err := c.Client.SpecDetail(ctx, args.Project, args.SpecID)
		if err != nil {
			return nil, err
		}

		if !args.Full {
			detail.AgentContext.RawMarkdown = ""
		}

		return detail, nil
	case "move":
		return c.Client.MoveSpec(ctx, args.Project, args.SpecID, api.MoveSpecRequest{
			Column: args.Column,
			Status: args.Status,
			Note:   args.Note,
		})
	case "log":
		msg := args.Message
		if msg == "" {
			msg = args.Note
		}

		return c.Client.LogSpec(ctx, args.Project, args.SpecID, api.LogSpecRequest{Message: msg})
	default:
		return nil, fmt.Errorf("unknown spec action %q (expected list|show|move|log|plans)", args.Action)
	}
}

func (c *cli) mcpMission(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Action          string   `json:"action"`
		MissionID       string   `json:"mission_id"`
		Project         string   `json:"project"`
		Cwd             string   `json:"cwd"`
		Profile         string   `json:"profile"`
		Model           string   `json:"model"`
		Effort          string   `json:"effort"`
		Workflow        string   `json:"workflow"`
		SpecID          string   `json:"spec_id"`
		Prompt          string   `json:"prompt"`
		Tags            []string `json:"tags"`
		SkipPermissions bool     `json:"skip_permissions"`
		IdempotencyKey  string   `json:"idempotency_key"`
		Text            string   `json:"text"`
		Key             string   `json:"key"`
		Status          string   `json:"status"`
		After           int64    `json:"after"`
		Limit           int      `json:"limit"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, err
	}

	switch args.Action {
	case "", clikit.SubList:
		q := map[string]string{clikit.KeyProject: args.Project, clikit.KeyStatus: args.Status}
		if args.Limit > 0 {
			q["limit"] = strconv.Itoa(args.Limit)
		}

		return c.Client.Missions(ctx, q)
	case clikit.SubLaunch:
		return c.Client.LaunchMission(ctx, args.Project, api.LaunchMissionRequest{
			Project:         args.Project,
			Cwd:             args.Cwd,
			Profile:         args.Profile,
			Model:           args.Model,
			Effort:          args.Effort,
			Workflow:        args.Workflow,
			SpecID:          args.SpecID,
			Prompt:          args.Prompt,
			Tags:            args.Tags,
			IdempotencyKey:  args.IdempotencyKey,
			SkipPermissions: args.SkipPermissions,
		})
	case "send":
		if strings.TrimSpace(args.Key) != "" {
			return c.Client.SendMissionKey(ctx, args.MissionID, args.Key)
		}

		return c.Client.SendMissionInput(ctx, args.MissionID, args.Text)
	case "stop":
		return c.Client.StopMission(ctx, args.MissionID)
	case "activity":
		limit := args.Limit
		if limit <= 0 {
			limit = 50
		}

		return c.Client.Activity(ctx, args.MissionID, args.After, limit)
	default:
		return nil, fmt.Errorf("unknown mission action %q (expected list|launch|send|stop|activity)", args.Action)
	}
}

func (c *cli) mcpScout(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Action    string `json:"action"`
		ID        string `json:"id"`
		Project   string `json:"project"`
		Status    string `json:"status"`
		Topic     string `json:"topic"`
		Objective string `json:"objective"`
		Profile   string `json:"profile"`
		AutoStart bool   `json:"auto_start"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, err
	}

	switch args.Action {
	case "", clikit.SubList:
		return c.Client.ScoutExpeditions(ctx, args.Project, args.Status)
	case clikit.SubShow:
		return c.Client.ScoutExpedition(ctx, args.ID)
	case "create":
		return c.Client.CreateScoutExpedition(ctx, api.CreateScoutExpeditionRequest{
			Project:   args.Project,
			Topic:     args.Topic,
			Objective: args.Objective,
			Profile:   args.Profile,
			AutoStart: args.AutoStart,
		})
	case clikit.SubLaunch:
		return c.Client.LaunchScoutExpedition(ctx, args.ID)
	default:
		return nil, fmt.Errorf("unknown scout action %q (expected list|show|create|launch)", args.Action)
	}
}

func (c *cli) mcpProject(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Action       string   `json:"action"`
		Path         string   `json:"path"`
		Slug         string   `json:"slug"`
		Name         string   `json:"name"`
		SpecsDir     string   `json:"specs_dir"`
		Orchestrator string   `json:"orchestrator"`
		Type         string   `json:"type"`
		Tags         []string `json:"tags"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, err
	}

	switch args.Action {
	case "", clikit.SubList:
		return c.Client.Projects(ctx)
	case clikit.SubAdd:
		return c.Client.RegisterProject(ctx, api.RegisterProjectRequest{
			Path:         args.Path,
			Slug:         args.Slug,
			Name:         args.Name,
			SpecsDir:     args.SpecsDir,
			Orchestrator: args.Orchestrator,
			Type:         args.Type,
			Tags:         args.Tags,
		})
	default:
		return nil, fmt.Errorf("unknown project action %q (expected list|add)", args.Action)
	}
}

func mcpResources() []mcpResource {
	return []mcpResource{
		{URI: "agentink://overview", Name: "Workspace Overview", Description: "Combined hub status, projects, open inbox, active missions, and scouts", MimeType: "application/json"},
		{URI: "agentink://status", Name: "Hub Status", Description: "Live agentinkd status, counts, and agent profiles", MimeType: "application/json"},
	}
}

func mcpObjSchema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{
		schemaType:   "object",
		"properties": props,
	}
	if len(required) > 0 {
		s["required"] = required
	}

	return s
}

func mcpTools() []mcpTool {
	str := func(desc string) map[string]any { return map[string]any{schemaType: "string", schemaDescription: desc} }
	enumStr := func(desc string, vals ...string) map[string]any {
		return map[string]any{schemaType: "string", "enum": vals, schemaDescription: desc}
	}
	boolProp := func(desc string) map[string]any {
		return map[string]any{schemaType: "boolean", schemaDescription: desc}
	}
	intProp := func(desc string) map[string]any {
		return map[string]any{schemaType: "integer", schemaDescription: desc}
	}
	strArr := func(desc string) map[string]any {
		return map[string]any{schemaType: "array", "items": map[string]any{schemaType: "string"}, schemaDescription: desc}
	}

	return []mcpTool{
		{
			Name:        "agentink_overview",
			Description: "One-shot workspace snapshot: hub status, registered projects, open Inbox questions, recent missions, and Scout expeditions.",
			InputSchema: mcpObjSchema(map[string]any{clikit.KeyProject: str("Optional project slug filter")}),
		},
		{
			Name:        "agentink_inbox",
			Description: "Owner Inbox collaboration: list open questions, ask a structured decision question, read a confirmed answer, or withdraw a stale question.",
			InputSchema: mcpObjSchema(map[string]any{
				mcpKeyAction:      enumStr("Operation", "list", "ask", "answer", "withdraw"),
				clikit.KeyProject: str("Project slug"),
				"question_id":     str("Question ULID (for answer/withdraw)"),
				"title":           str("Question title (for ask)"),
				"body":            str("Markdown context (for ask)"),
				"kind":            str("decision|brief|critique|proposals|stamp"),
				"options":         map[string]any{schemaType: "array", "items": map[string]any{schemaType: "object"}, schemaDescription: "2-4 options for decision questions"},
				"round_id":        str("Optional Clarify round ID"),
				"spec_id":         str("Optional spec ID"),
				"critical":        boolProp("Require explicit Approve/Reject stamp"),
				"reason":          str("Withdraw reason"),
			}, "action"),
		},
		{
			Name:        "agentink_spec",
			Description: "Kanban specs & base plans: list specs, show a compact spec summary, move a spec across stages, append a log line, or list base plans.",
			InputSchema: mcpObjSchema(map[string]any{
				mcpKeyAction:      enumStr("Operation", "list", "show", "move", "log", "plans"),
				clikit.KeyProject: str("Project slug"),
				"spec_id":         str("Spec ID e.g. INK-8"),
				"column":          str("Target column/stage (for list filter or move)"),
				"status":          str("todo|doing|blocked|done (for move)"),
				"note":            str("Log note (for move or log)"),
				"full":            boolProp("Include raw Markdown (for show; default false to save tokens)"),
				"all":             boolProp("Include archived specs (for list)"),
			}, "action"),
		},
		{
			Name:        "agentink_mission",
			Description: "Control live agent missions in Rex: list missions, launch a new Claude/Antigravity mission (with optional skip_permissions), send chat text or a raw key, stop, or read activity timeline.",
			InputSchema: mcpObjSchema(map[string]any{
				mcpKeyAction:       enumStr("Operation", "list", "launch", "send", "stop", "activity"),
				"mission_id":       str("Mission ULID (for send/stop/activity)"),
				clikit.KeyProject:  str("Project slug (optional for standalone global launch)"),
				"cwd":              str("Optional working directory"),
				"profile":          str("Agent profile: agy or claude"),
				"model":            str("Optional model override"),
				"effort":           str("Optional reasoning effort"),
				"workflow":         str("Workflow e.g. Single Mission, spec-flow"),
				"prompt":           str("Mission goal/prompt (for launch)"),
				"skip_permissions": boolProp("Pass --dangerously-skip-permissions (for launch)"),
				"text":             str("Chat reply text (for send)"),
				"key":              str("Raw key press: 1-9, y, n, enter, escape (for send)"),
				"after":            intProp("Timeline cursor seq (for activity)"),
				"limit":            intProp("Max items (for list/activity)"),
			}, "action"),
		},
		{
			Name:        "agentink_scout",
			Description: "Manage Scout research expeditions: list, show, create, or launch an expedition.",
			InputSchema: mcpObjSchema(map[string]any{
				mcpKeyAction:      enumStr("Operation", "list", "show", "create", "launch"),
				"id":              str("Expedition ID (for show/launch)"),
				clikit.KeyProject: str("Optional project slug"),
				"topic":           str("Research topic (for create)"),
				"objective":       str("Research objective (for create)"),
				"profile":         str("agy or claude"),
				"auto_start":      boolProp("Launch immediately on create"),
			}, "action"),
		},
		{
			Name:        "agentink_project",
			Description: "List or register local repositories on the AgentInk World Map.",
			InputSchema: mcpObjSchema(map[string]any{
				mcpKeyAction:           enumStr("Operation", "list", "add"),
				"path":                 str("Absolute path to repository (for add)"),
				"slug":                 str("Short project slug"),
				"name":                 str("Display name"),
				"specs_dir":            str("Specs directory (default docs/specs)"),
				clikit.KeyOrchestrator: str("rex|herdr|headless|none"),
				schemaType:             str("go|python|web|rust"),
				"tags":                 strArr("Optional project tags"),
			}, "action"),
		},
	}
}
