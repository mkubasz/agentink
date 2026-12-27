package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	openAIMaxOutputTokens = 4096
	openAIMaxScannerBytes = 2 << 20 // 2 MiB SSE line cap
	openAIErrorPreviewCap = 400
	openAITypeFunction    = "function"
	openAIFieldContent    = "content"
	openAIFieldRole       = "role"
	// EffortNone is the reasoning-effort value that disables reasoning.
	EffortNone   = "none"
	effortLow    = "low"
	effortMedium = "medium"
	effortHigh   = "high"
)

// OpenAICompatProvider talks to any OpenAI-compatible /chat/completions
// endpoint (OpenRouter, Cloudflare Workers AI, Google Gemini OpenAI-compat,
// OpenAI, local LM Studio, or custom workers).
type OpenAICompatProvider struct {
	cfg    Config
	client *http.Client
}

// NewOpenAICompatProvider builds an OpenAI-compatible HTTP streaming adapter.
func NewOpenAICompatProvider(cfg Config, client *http.Client) *OpenAICompatProvider {
	if client == nil {
		client = &http.Client{Timeout: DefaultRequestTimeout}
	}

	return &OpenAICompatProvider{cfg: cfg, client: client}
}

// ID returns the provider's registry id.
func (p *OpenAICompatProvider) ID() string { return p.cfg.ID }

// Kind returns "openai".
func (p *OpenAICompatProvider) Kind() string { return api.ProviderKindOpenAI }

// ResolvedBaseURL expands Cloudflare's {account_id} placeholder and strips
// trailing slashes.
func (p *OpenAICompatProvider) ResolvedBaseURL() (string, error) {
	raw := strings.TrimSpace(p.cfg.BaseURL)
	if raw == "" {
		return "", fmt.Errorf("%w: empty base_url", ErrBadBaseURL)
	}

	if strings.Contains(raw, "{account_id}") {
		acct := strings.TrimSpace(p.cfg.AccountID)
		if acct == "" {
			return "", fmt.Errorf("%w: Cloudflare account_id is required", ErrBadBaseURL)
		}

		raw = strings.ReplaceAll(raw, "{account_id}", acct)
	}

	if err := ValidateBaseURL(raw); err != nil {
		return "", err
	}

	return strings.TrimRight(raw, "/"), nil
}

// StreamChat posts a streaming /chat/completions request and emits normalized
// StewardStreamChunks.
func (p *OpenAICompatProvider) StreamChat(
	ctx context.Context,
	req ChatRequest,
	emit func(api.StewardStreamChunk) error,
) error {
	if len(req.Messages) == 0 {
		return ErrEmptyMessages
	}

	baseURL, err := p.ResolvedBaseURL()
	if err != nil {
		return err
	}

	if !IsLocalEndpoint(baseURL) && strings.TrimSpace(p.cfg.APIKey) == "" {
		return fmt.Errorf("%w: %s", ErrMissingAPIKey, p.cfg.ID)
	}

	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = strings.TrimSpace(p.cfg.Model)
	}

	resp, err := p.postChatCompletions(ctx, baseURL, buildOpenAIPayload(model, req))
	if err != nil {
		return err
	}

	// Some OpenAI-compatible endpoints or non-reasoning models reject
	// `reasoning_effort` with HTTP 400; retry once without that optional field.
	if resp.StatusCode == http.StatusBadRequest && normalizeOpenAIReasoningEffort(req.Effort) != "" {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, openAIErrorPreviewCap))
		_ = resp.Body.Close()

		retryReq := req
		retryReq.Effort = ""

		retryResp, retryErr := p.postChatCompletions(ctx, baseURL, buildOpenAIPayload(model, retryReq))
		if retryErr != nil {
			return fmt.Errorf("%w: HTTP 400: %s", ErrUpstreamFailed, strings.TrimSpace(string(errBody)))
		}

		resp = retryResp
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, openAIErrorPreviewCap))

		return fmt.Errorf("%w: HTTP %d: %s", ErrUpstreamFailed, resp.StatusCode, strings.TrimSpace(string(errBody)))
	}

	return consumeOpenAISSE(resp.Body, emit)
}

func (p *OpenAICompatProvider) postChatCompletions(ctx context.Context, baseURL string, payload map[string]any) (*http.Response, error) {
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("steward: marshal openai body: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/chat/completions", bytes.NewReader(rawBody))
	if err != nil {
		return nil, fmt.Errorf("steward: build openai request: %w", err)
	}

	p.applyHeaders(httpReq)

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUpstreamFailed, err)
	}

	return resp, nil
}

// TestConnection checks endpoint reachability and auth (GET /models or tiny ping).
func (p *OpenAICompatProvider) TestConnection(ctx context.Context, model string, ping bool) TestResult {
	start := time.Now()

	effModel := strings.TrimSpace(model)
	if effModel == "" {
		effModel = p.cfg.Model
	}

	baseURL, err := p.ResolvedBaseURL()
	if err != nil {
		return TestResult{OK: false, Model: effModel, LatencyMS: time.Since(start).Milliseconds(), Message: err.Error()}
	}

	if !IsLocalEndpoint(baseURL) && strings.TrimSpace(p.cfg.APIKey) == "" {
		return TestResult{OK: false, Model: effModel, LatencyMS: time.Since(start).Milliseconds(), Message: "API key is missing"}
	}

	tctx, cancel := context.WithTimeout(ctx, defaultTestTimeout)
	defer cancel()

	if ping {
		return p.pingModel(tctx, effModel, start)
	}

	return p.probeModelsEndpoint(tctx, baseURL, effModel, start)
}

func (p *OpenAICompatProvider) pingModel(ctx context.Context, model string, start time.Time) TestResult {
	var got strings.Builder

	err := p.StreamChat(ctx, ChatRequest{
		Model:        model,
		SystemPrompt: "Reply with OK.",
		Messages:     []api.StewardMessage{{Role: RoleUser, Content: "ping"}},
	}, func(ch api.StewardStreamChunk) error {
		if ch.Type == ChunkTextDelta {
			got.WriteString(ch.Text)
		}

		return nil
	})
	if err != nil {
		return TestResult{OK: false, Model: model, LatencyMS: time.Since(start).Milliseconds(), Message: err.Error()}
	}

	preview := strings.TrimSpace(got.String())
	if len(preview) > 80 {
		preview = preview[:80] + "…"
	}

	return TestResult{
		OK:        true,
		Model:     model,
		LatencyMS: time.Since(start).Milliseconds(),
		Message:   fmt.Sprintf("Live reply from %s: %q", model, preview),
	}
}

func (p *OpenAICompatProvider) probeModelsEndpoint(ctx context.Context, baseURL, model string, start time.Time) TestResult {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/models", nil)
	if err != nil {
		return TestResult{OK: false, Model: model, LatencyMS: time.Since(start).Milliseconds(), Message: err.Error()}
	}

	p.applyHeaders(httpReq)

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return TestResult{OK: false, Model: model, LatencyMS: time.Since(start).Milliseconds(), Message: err.Error()}
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return TestResult{
			OK:        true,
			Model:     model,
			LatencyMS: time.Since(start).Milliseconds(),
			Message:   fmt.Sprintf("Connected to %s (HTTP %d)", baseURL, resp.StatusCode),
		}
	}

	body, _ := io.ReadAll(io.LimitReader(resp.Body, openAIErrorPreviewCap))

	return TestResult{
		OK:        false,
		Model:     model,
		LatencyMS: time.Since(start).Milliseconds(),
		Message:   fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body))),
	}
}

func (p *OpenAICompatProvider) applyHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream, application/json")

	if key := strings.TrimSpace(p.cfg.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}

	if strings.Contains(strings.ToLower(p.cfg.BaseURL), "openrouter.ai") {
		req.Header.Set("HTTP-Referer", "http://127.0.0.1:11975")
		req.Header.Set("X-Title", "AgentInk Steward")
	}
}

func buildOpenAIPayload(model string, req ChatRequest) map[string]any {
	body := map[string]any{
		"model":      model,
		"messages":   toOpenAIMessages(req.Messages, req.SystemPrompt),
		"stream":     true,
		"max_tokens": openAIMaxOutputTokens,
	}

	if eff := normalizeOpenAIReasoningEffort(req.Effort); eff != "" {
		body["reasoning_effort"] = eff
	}

	if req.Temperature != nil {
		body["temperature"] = *req.Temperature
	}

	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			params := t.Parameters
			if len(params) == 0 {
				params = json.RawMessage(`{"type":"object","properties":{}}`)
			}

			tools = append(tools, map[string]any{
				"type": openAITypeFunction,
				openAITypeFunction: map[string]any{
					"name":        t.Name,
					"description": t.Description,
					"parameters":  params,
				},
			})
		}

		body["tools"] = tools
		body["tool_choice"] = "auto"
	}

	return body
}

func normalizeOpenAIReasoningEffort(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", EffortNone:
		return ""
	case effortLow:
		return effortLow
	case effortMedium:
		return effortMedium
	case effortHigh, "xhigh", "max":
		return effortHigh
	default:
		return ""
	}
}

func toOpenAIMessages(messages []api.StewardMessage, systemPrompt string) []map[string]any {
	out := make([]map[string]any, 0, len(messages)+1)
	if sp := strings.TrimSpace(systemPrompt); sp != "" {
		out = append(out, map[string]any{openAIFieldRole: "system", openAIFieldContent: sp})
	}

	knownIDs := map[string]bool{}
	seq := 0

	for _, m := range messages {
		out = append(out, convertOpenAIMessage(m, knownIDs, &seq))
	}

	return out
}

func convertOpenAIMessage(m api.StewardMessage, knownIDs map[string]bool, seq *int) map[string]any {
	if m.Role == "tool" {
		id := strings.TrimSpace(m.ToolCallID)
		if id != "" && knownIDs[id] {
			return map[string]any{openAIFieldRole: "tool", "tool_call_id": id, openAIFieldContent: m.Content}
		}

		return map[string]any{openAIFieldRole: RoleUser, openAIFieldContent: "Tool result: " + m.Content}
	}

	if m.Role == RoleAssistant && len(m.ToolCalls) > 0 {
		tcs := encodeAssistantToolCalls(m.ToolCalls, knownIDs, seq)
		if len(tcs) > 0 {
			return map[string]any{openAIFieldRole: RoleAssistant, openAIFieldContent: m.Content, "tool_calls": tcs}
		}
	}

	role := m.Role
	if role != RoleUser && role != RoleAssistant {
		role = RoleUser
	}

	return map[string]any{openAIFieldRole: role, openAIFieldContent: m.Content}
}

func encodeAssistantToolCalls(calls []api.StewardToolCall, knownIDs map[string]bool, seq *int) []map[string]any {
	tcs := make([]map[string]any, 0, len(calls))
	for _, tc := range calls {
		if strings.TrimSpace(tc.Name) == "" {
			continue
		}

		*seq++

		id := strings.TrimSpace(tc.ID)
		if id == "" {
			id = fmt.Sprintf("tc_%d_%s", *seq, tc.Name)
		}

		knownIDs[id] = true

		argsStr := "{}"
		if len(tc.Arguments) > 0 {
			argsStr = string(tc.Arguments)
		}

		tcs = append(tcs, map[string]any{
			"id":   id,
			"type": openAITypeFunction,
			openAITypeFunction: map[string]any{
				"name":      tc.Name,
				"arguments": argsStr,
			},
		})
	}

	return tcs
}

type openAIStreamEvent struct {
	Choices []openAIStreamChoice `json:"choices"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type openAIStreamChoice struct {
	Delta struct {
		Content          string                `json:"content"`
		Reasoning        string                `json:"reasoning"`
		ReasoningContent string                `json:"reasoning_content"`
		ToolCalls        []openAIToolCallDelta `json:"tool_calls"`
	} `json:"delta"`
	FinishReason *string `json:"finish_reason"`
}

type openAIToolCallDelta struct {
	Index    *int   `json:"index"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Args     string `json:"arguments"`
	Function *struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type toolAccumulator struct {
	id      string
	name    string
	args    strings.Builder
	started bool
}

func consumeOpenAISSE(body io.Reader, emit func(api.StewardStreamChunk) error) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), openAIMaxScannerBytes)

	activeTools := make(map[int]*toolAccumulator)

	for scanner.Scan() {
		if err := handleOpenAISSELine(scanner.Text(), activeTools, emit); err != nil {
			return err
		}
	}

	if err := scanner.Err(); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("steward: read sse stream: %w", err)
	}

	if err := flushOpenAITools(activeTools, emit); err != nil {
		return err
	}

	return emit(api.StewardStreamChunk{Type: ChunkDone})
}

func handleOpenAISSELine(rawLine string, activeTools map[int]*toolAccumulator, emit func(api.StewardStreamChunk) error) error {
	line := strings.TrimSpace(rawLine)
	if !strings.HasPrefix(line, "data:") {
		return nil
	}

	data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
	if data == "" || data == "[DONE]" {
		return nil
	}

	var ev openAIStreamEvent
	if err := json.Unmarshal([]byte(data), &ev); err != nil {
		return nil //nolint:nilerr // ignore keepalive or partial non-JSON SSE frames
	}

	if ev.Error != nil && ev.Error.Message != "" {
		return fmt.Errorf("%w: %s", ErrUpstreamFailed, ev.Error.Message)
	}

	if len(ev.Choices) == 0 {
		return nil
	}

	return emitOpenAIChoice(ev.Choices[0], activeTools, emit)
}

func emitOpenAIChoice(choice openAIStreamChoice, activeTools map[int]*toolAccumulator, emit func(api.StewardStreamChunk) error) error {
	if thinking := choice.Delta.Reasoning + choice.Delta.ReasoningContent; thinking != "" {
		if err := emit(api.StewardStreamChunk{Type: ChunkThinkDelta, Text: thinking}); err != nil {
			return err
		}
	}

	if choice.Delta.Content != "" {
		if err := emit(api.StewardStreamChunk{Type: ChunkTextDelta, Text: choice.Delta.Content}); err != nil {
			return err
		}
	}

	for _, tc := range choice.Delta.ToolCalls {
		if err := accumulateToolDelta(activeTools, tc, emit); err != nil {
			return err
		}
	}

	if choice.FinishReason != nil && *choice.FinishReason != "" {
		return flushOpenAITools(activeTools, emit)
	}

	return nil
}

func flushOpenAITools(activeTools map[int]*toolAccumulator, emit func(api.StewardStreamChunk) error) error {
	if len(activeTools) == 0 {
		return nil
	}

	indices := make([]int, 0, len(activeTools))
	for idx := range activeTools {
		indices = append(indices, idx)
	}

	sort.Ints(indices)

	for _, idx := range indices {
		acc := activeTools[idx]
		if err := emitAccumulatedTool(idx, acc, emit); err != nil {
			return err
		}
	}

	clear(activeTools)

	return nil
}

func emitAccumulatedTool(idx int, acc *toolAccumulator, emit func(api.StewardStreamChunk) error) error {
	if acc.name == "" {
		return nil
	}

	if acc.id == "" {
		acc.id = fmt.Sprintf("call_%d", idx)
	}

	if !acc.started {
		acc.started = true

		if err := emit(api.StewardStreamChunk{
			Type:     ChunkToolStart,
			ToolCall: &api.StewardToolCall{ID: acc.id, Name: acc.name},
		}); err != nil {
			return err
		}
	}

	args := normalizeToolArgs(acc.args.String())

	return emit(api.StewardStreamChunk{
		Type:     ChunkToolEnd,
		ToolCall: &api.StewardToolCall{ID: acc.id, Name: acc.name, Arguments: args},
	})
}

func accumulateToolDelta(
	active map[int]*toolAccumulator,
	tc openAIToolCallDelta,
	emit func(api.StewardStreamChunk) error,
) error {
	idx := 0
	if tc.Index != nil {
		idx = *tc.Index
	}

	acc := ensureToolAccumulator(active, idx, tc)
	if !acc.started && acc.id != "" && acc.name != "" {
		acc.started = true

		if err := emit(api.StewardStreamChunk{
			Type:     ChunkToolStart,
			ToolCall: &api.StewardToolCall{ID: acc.id, Name: acc.name},
		}); err != nil {
			return err
		}
	}

	if argFrag := extractToolArgFragment(tc); argFrag != "" {
		acc.args.WriteString(argFrag)
	}

	return nil
}

func ensureToolAccumulator(active map[int]*toolAccumulator, idx int, tc openAIToolCallDelta) *toolAccumulator {
	acc, ok := active[idx]
	if !ok {
		acc = &toolAccumulator{}
		active[idx] = acc
	}

	if tc.ID != "" && acc.id == "" {
		acc.id = tc.ID
	}

	fnName := tc.Name
	if tc.Function != nil && tc.Function.Name != "" {
		fnName = tc.Function.Name
	}

	if fnName != "" && acc.name == "" {
		acc.name = fnName
	}

	if acc.id == "" && acc.name != "" {
		acc.id = fmt.Sprintf("call_%d", idx)
	}

	return acc
}

func extractToolArgFragment(tc openAIToolCallDelta) string {
	if tc.Function != nil && tc.Function.Arguments != "" {
		return tc.Function.Arguments
	}

	return tc.Args
}

func normalizeToolArgs(raw string) json.RawMessage {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return json.RawMessage(`{}`)
	}

	if json.Valid([]byte(trimmed)) {
		return json.RawMessage(trimmed)
	}

	if salvaged := SalvageFirstJSONObject(trimmed); salvaged != "" {
		return json.RawMessage(salvaged)
	}

	return json.RawMessage(`{}`)
}

// SalvageFirstJSONObject extracts the first balanced JSON object from noisy
// output (shared by the OpenAI and CLI tool-call parsers).
func SalvageFirstJSONObject(raw string) string {
	start := strings.IndexByte(raw, '{')
	if start < 0 {
		return ""
	}

	depth := 0
	inString := false
	escaped := false

	for i := start; i < len(raw); i++ {
		c := raw[i]

		if escaped {
			escaped = false

			continue
		}

		if c == '\\' && inString {
			escaped = true

			continue
		}

		if c == '"' {
			inString = !inString

			continue
		}

		if inString {
			continue
		}

		switch c {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				candidate := raw[start : i+1]
				if json.Valid([]byte(candidate)) {
					return candidate
				}

				return ""
			}
		}
	}

	return ""
}
