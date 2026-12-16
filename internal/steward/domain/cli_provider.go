package domain

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	stewardToolFenceStart = "```steward-tool"
	stewardToolFenceEnd   = "```"
	cliMaxScannerBytes    = 4 << 20 // 4 MiB NDJSON line cap
	cliStderrCap          = 1024
)

// CLIProvider executes inference through a local AI CLI binary (Claude Code,
// Antigravity CLI, Codex CLI, Gemini CLI, or generic CLI) using its own
// isolated settings directory and cheap model flags while speaking the exact
// same StewardStreamChunk protocol as HTTP API providers.
type CLIProvider struct {
	cfg      ProviderConfig
	lookPath func(string) (string, error)
	workDir  string
}

// NewCLIProvider builds a local CLI streaming provider adapter.
func NewCLIProvider(cfg ProviderConfig, opts ProviderFactoryOptions) *CLIProvider {
	lp := opts.LookPath
	if lp == nil {
		lp = exec.LookPath
	}

	return &CLIProvider{
		cfg:      cfg,
		lookPath: lp,
		workDir:  opts.WorkDir,
	}
}

// ID returns the provider's registry id.
func (p *CLIProvider) ID() string { return p.cfg.ID }

// Kind returns "cli".
func (p *CLIProvider) Kind() string { return api.ProviderKindCLI }

// StreamChat spawns the configured local CLI in non-interactive streaming mode,
// pipes live prose deltas, and parses fenced steward-tool JSON blocks into
// normalized tool_use_start / tool_use_end events.
func (p *CLIProvider) StreamChat(
	ctx context.Context,
	req ChatRequest,
	emit func(api.StewardStreamChunk) error,
) error {
	if len(req.Messages) == 0 {
		return ErrEmptyMessages
	}

	binPath, err := p.resolveBinary()
	if err != nil {
		return err
	}

	prompt := BuildCLIPromptEnvelope(req)
	args := p.buildArgs(req, prompt)

	runCtx, cancel := context.WithTimeout(ctx, defaultRequestTimeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, binPath, args...) //nolint:gosec // operator-configured local CLI binary
	if p.workDir != "" {
		cmd.Dir = p.workDir
	}

	cmd.Env = p.buildEnv()

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("steward: cli stdout pipe: %w", err)
	}

	var stderr bytes.Buffer

	cmd.Stderr = &limitedWriter{w: &stderr, limit: cliStderrCap}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%w: start %s: %w", ErrUpstreamFailed, p.cfg.Binary, err)
	}

	parseErr := p.consumeCLIStream(stdout, emit)
	waitErr := cmd.Wait()

	if parseErr != nil {
		return parseErr
	}

	if waitErr != nil {
		errText := strings.TrimSpace(stderr.String())
		if errText == "" {
			errText = waitErr.Error()
		}

		return fmt.Errorf("%w: %s exited: %s", ErrUpstreamFailed, p.cfg.Binary, errText)
	}

	return emit(api.StewardStreamChunk{Type: chunkDone})
}

// TestConnection verifies the CLI binary (and optional live ping).
func (p *CLIProvider) TestConnection(ctx context.Context, model string, ping bool) TestResult {
	start := time.Now()

	effModel := strings.TrimSpace(model)
	if effModel == "" {
		effModel = p.cfg.Model
	}

	binPath, err := p.resolveBinary()
	if err != nil {
		return TestResult{OK: false, Model: effModel, LatencyMS: time.Since(start).Milliseconds(), Message: err.Error()}
	}

	if !ping {
		cfgHint := describeConfigDir(p.cfg.ConfigDir)

		return TestResult{
			OK:        true,
			Model:     effModel,
			LatencyMS: time.Since(start).Milliseconds(),
			Message:   fmt.Sprintf("Binary ready: %s (model %s)%s", binPath, effModel, cfgHint),
		}
	}

	return p.pingCLI(ctx, effModel, start)
}

func describeConfigDir(raw string) string {
	dir := expandHomeDir(raw)
	if dir == "" {
		return ""
	}

	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		return " · config dir OK"
	}

	return " · config dir not created yet (" + raw + ")"
}

func (p *CLIProvider) pingCLI(ctx context.Context, model string, start time.Time) TestResult {
	tctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	var got strings.Builder

	err := p.StreamChat(tctx, ChatRequest{
		Model:        model,
		Effort:       p.cfg.Effort,
		SystemPrompt: "Reply with only: OK",
		Messages:     []api.StewardMessage{{Role: roleUser, Content: "Reply with OK"}},
	}, func(ch api.StewardStreamChunk) error {
		if ch.Type == chunkTextDelta {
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
		Message:   fmt.Sprintf("Live CLI reply (%s): %q", model, preview),
	}
}

func (p *CLIProvider) resolveBinary() (string, error) {
	bin := strings.TrimSpace(p.cfg.Binary)
	if bin == "" {
		return "", fmt.Errorf("%w: %s", ErrMissingBinary, p.cfg.ID)
	}

	resolved, err := p.lookPath(bin)
	if err != nil {
		return "", fmt.Errorf("%w: %q not found on PATH", ErrMissingBinary, bin)
	}

	return resolved, nil
}

func (p *CLIProvider) resolveDialect() string {
	d := strings.ToLower(strings.TrimSpace(p.cfg.CLIDialect))
	if d != "" {
		return d
	}

	return inferDialect(p.cfg.Binary)
}

func (p *CLIProvider) buildArgs(req ChatRequest, prompt string) []string {
	model := firstNonEmpty(req.Model, p.cfg.Model)
	effort := firstNonEmpty(req.Effort, p.cfg.Effort)

	switch p.resolveDialect() {
	case DialectClaude:
		return p.buildClaudeArgs(model, effort, prompt)
	case DialectAgy:
		return p.buildAgyArgs(model, effort, prompt)
	case DialectCodex:
		return p.buildSimpleCLIArgs([]string{"exec", "--json"}, model, prompt, false)
	case DialectGemini:
		return p.buildSimpleCLIArgs([]string{"--output-format", "stream-json"}, model, prompt, true)
	default:
		return append(append([]string(nil), p.cfg.ExtraArgs...), prompt)
	}
}

func (p *CLIProvider) buildClaudeArgs(model, effort, prompt string) []string {
	args := []string{
		"-p",
		"--output-format", "stream-json",
		"--verbose",
		"--include-partial-messages",
		"--no-session-persistence",
		"--disable-slash-commands",
		"--tools", "",
	}
	args = appendOptionalFlag(args, "--model", model)
	args = appendOptionalFlag(args, "--effort", effort)
	args = appendOptionalFlag(args, "--settings", expandHomeDir(p.cfg.SettingsFile))
	args = append(args, p.cfg.ExtraArgs...)

	return append(args, prompt)
}

func (p *CLIProvider) buildAgyArgs(model, effort, prompt string) []string {
	args := []string{"--output-format", "stream-json", "--disable-slash-commands"}
	args = appendOptionalFlag(args, "--model", model)
	args = appendOptionalFlag(args, "--effort", effort)
	args = appendOptionalFlag(args, "--settings", expandHomeDir(p.cfg.SettingsFile))
	args = append(args, p.cfg.ExtraArgs...)

	return append(args, "--print="+prompt)
}

func (p *CLIProvider) buildSimpleCLIArgs(base []string, model, prompt string, promptFlag bool) []string {
	args := append([]string(nil), base...)
	args = appendOptionalFlag(args, "--model", model)
	args = append(args, p.cfg.ExtraArgs...)

	if promptFlag {
		return append(args, "-p", prompt)
	}

	return append(args, prompt)
}

func appendOptionalFlag(args []string, flag, val string) []string {
	if strings.TrimSpace(val) == "" {
		return args
	}

	return append(args, flag, val)
}

func firstNonEmpty(a, b string) string {
	if s := strings.TrimSpace(a); s != "" {
		return s
	}

	return strings.TrimSpace(b)
}

func (p *CLIProvider) buildEnv() []string {
	env := os.Environ()

	if dir := expandHomeDir(p.cfg.ConfigDir); dir != "" {
		switch p.resolveDialect() {
		case DialectClaude:
			env = setEnvVar(env, "CLAUDE_CONFIG_DIR", dir)
		case DialectCodex:
			env = setEnvVar(env, "CODEX_HOME", dir)
		case DialectGemini:
			env = setEnvVar(env, "GEMINI_CLI_HOME", dir)
		case DialectAgy:
			env = setEnvVar(env, "ANTIGRAVITY_CONFIG_DIR", dir)
		}
	}

	for k, val := range p.cfg.Env {
		if k != "" {
			env = setEnvVar(env, k, val)
		}
	}

	return env
}

// BuildCLIPromptEnvelope formats the system instructions, available AgentInk
// API tools, and conversation transcript into a single turn prompt for a local
// CLI model so it can call Steward tools without touching shell/filesystem.
func BuildCLIPromptEnvelope(req ChatRequest) string {
	var b strings.Builder

	if sp := strings.TrimSpace(req.SystemPrompt); sp != "" {
		b.WriteString("<system_instructions>\n")
		b.WriteString(sp)
		b.WriteString("\n</system_instructions>\n\n")
	}

	writeCLIToolProtocol(&b, req.Tools)
	writeCLIConversation(&b, req.Messages)

	b.WriteString("Respond as the Estate Steward now.")

	return b.String()
}

func writeCLIToolProtocol(b *strings.Builder, tools []api.StewardToolSchema) {
	if len(tools) == 0 {
		return
	}

	b.WriteString("<steward_tool_protocol>\n")
	b.WriteString("You are running inside AgentInk as an API Steward. Do NOT invoke any local shell, bash, or file-editing tools built into the CLI.\n")
	b.WriteString("Instead, to call AgentInk API tools, output a fenced block with language `steward-tool` containing ONLY JSON:\n")
	b.WriteString("```steward-tool\n")
	b.WriteString(`{"tool_calls":[{"id":"call_1","name":"tool_name","arguments":{}}]}`)
	b.WriteString("\n```\n")
	b.WriteString("When calling tools, keep prose brief or omit it and stop after the closing fence so the hub can run the tools and return results.\n")
	b.WriteString("When you already have enough information to answer the owner, reply directly in concise Markdown without a `steward-tool` block.\n\n")
	b.WriteString("Available AgentInk tools:\n")

	for _, t := range tools {
		b.WriteString("- ")
		b.WriteString(t.Name)

		if t.Description != "" {
			b.WriteString(": ")
			b.WriteString(t.Description)
		}

		if len(t.Parameters) > 0 {
			b.WriteString(" | schema: ")
			b.Write(t.Parameters)
		}

		b.WriteByte('\n')
	}

	b.WriteString("</steward_tool_protocol>\n\n")
}

func writeCLIConversation(b *strings.Builder, messages []api.StewardMessage) {
	b.WriteString("<conversation>\n")

	for _, m := range messages {
		switch m.Role {
		case roleAssistant:
			writeAssistantTurn(b, m)
		case "tool":
			b.WriteString("[Tool Result id=")
			b.WriteString(m.ToolCallID)
			b.WriteString("]\n")
			b.WriteString(m.Content)
			b.WriteByte('\n')
		default:
			b.WriteString("[Owner]\n")
			b.WriteString(m.Content)
			b.WriteByte('\n')
		}

		b.WriteByte('\n')
	}

	b.WriteString("</conversation>\n")
}

func writeAssistantTurn(b *strings.Builder, m api.StewardMessage) {
	b.WriteString("[Assistant]\n")

	if m.Content != "" {
		b.WriteString(m.Content)
		b.WriteByte('\n')
	}

	if len(m.ToolCalls) > 0 {
		raw, _ := json.Marshal(map[string]any{"tool_calls": m.ToolCalls})

		b.WriteString(stewardToolFenceStart)
		b.WriteByte('\n')
		b.Write(raw)
		b.WriteByte('\n')
		b.WriteString(stewardToolFenceEnd)
		b.WriteByte('\n')
	}
}

type cliStreamState struct {
	fullText     strings.Builder
	pending      strings.Builder
	streamedText bool
	fallbackText string
	inToolFence  bool
	emit         func(api.StewardStreamChunk) error
}

func (s *cliStreamState) pushText(delta string) error {
	if delta == "" {
		return nil
	}

	s.fullText.WriteString(delta)

	if s.inToolFence {
		return nil
	}

	s.pending.WriteString(delta)
	buf := s.pending.String()

	if idx := strings.Index(buf, stewardToolFenceStart); idx >= 0 {
		if before := buf[:idx]; before != "" {
			if err := s.emit(api.StewardStreamChunk{Type: chunkTextDelta, Text: before}); err != nil {
				return err
			}
		}

		s.pending.Reset()

		s.inToolFence = true

		return nil
	}

	keep := len(stewardToolFenceStart)
	if len(buf) > keep {
		flushable := buf[:len(buf)-keep]
		rest := buf[len(buf)-keep:]

		s.pending.Reset()
		s.pending.WriteString(rest)

		return s.emit(api.StewardStreamChunk{Type: chunkTextDelta, Text: flushable})
	}

	return nil
}

func (s *cliStreamState) handleLine(line string) error {
	parsed := parseCLINDJSONLine(line)
	if parsed.errMsg != "" {
		return fmt.Errorf("%w: %s", ErrUpstreamFailed, parsed.errMsg)
	}

	if parsed.thinkingDelta != "" {
		if err := s.emit(api.StewardStreamChunk{Type: chunkThinkDelta, Text: parsed.thinkingDelta}); err != nil {
			return err
		}
	}

	if parsed.textDelta != "" {
		s.streamedText = true

		if err := s.pushText(parsed.textDelta); err != nil {
			return err
		}
	}

	if parsed.resultText != "" {
		s.fallbackText = parsed.resultText
	}

	if !parsed.isJSON {
		s.streamedText = true

		if err := s.pushText(line + "\n"); err != nil {
			return err
		}
	}

	return nil
}

func (s *cliStreamState) finish() error {
	if !s.streamedText && s.fallbackText != "" {
		if err := s.pushText(s.fallbackText); err != nil {
			return err
		}
	}

	if !s.inToolFence && s.pending.Len() > 0 {
		if err := s.emit(api.StewardStreamChunk{Type: chunkTextDelta, Text: s.pending.String()}); err != nil {
			return err
		}
	}

	return emitExtractedCLITools(ExtractStewardToolCalls(s.fullText.String()), s.emit)
}

func emitExtractedCLITools(calls []api.StewardToolCall, emit func(api.StewardStreamChunk) error) error {
	for idx, tc := range calls {
		if tc.ID == "" {
			tc.ID = fmt.Sprintf("cli_call_%d", idx+1)
		}

		if err := emit(api.StewardStreamChunk{
			Type:     chunkToolStart,
			ToolCall: &api.StewardToolCall{ID: tc.ID, Name: tc.Name},
		}); err != nil {
			return err
		}

		if err := emit(api.StewardStreamChunk{
			Type:     chunkToolEnd,
			ToolCall: &tc,
		}); err != nil {
			return err
		}
	}

	return nil
}

func (p *CLIProvider) consumeCLIStream(r io.Reader, emit func(api.StewardStreamChunk) error) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), cliMaxScannerBytes)

	st := &cliStreamState{emit: emit}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		if err := st.handleLine(line); err != nil {
			return err
		}
	}

	if err := scanner.Err(); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("steward: read cli output: %w", err)
	}

	return st.finish()
}

type parsedCLILine struct {
	textDelta     string
	thinkingDelta string
	resultText    string
	errMsg        string
	isJSON        bool
}

func parseCLINDJSONLine(line string) parsedCLILine {
	if !strings.HasPrefix(line, "{") {
		return parsedCLILine{}
	}

	var obj map[string]any
	if err := json.Unmarshal([]byte(line), &obj); err != nil {
		return parsedCLILine{}
	}

	if typ, _ := obj["type"].(string); typ != "" {
		return parseTypedCLILine(typ, obj)
	}

	if evName, _ := obj["event"].(string); evName != "" {
		return parseAgyCLILine(evName, obj)
	}

	if resp, _ := obj["response"].(string); resp != "" {
		return parsedCLILine{resultText: resp, isJSON: true}
	}

	return parsedCLILine{isJSON: true}
}

func parseTypedCLILine(typ string, obj map[string]any) parsedCLILine {
	switch typ {
	case "stream_event":
		return parseClaudeStreamEvent(obj)
	case "result":
		return parseClaudeResultEvent(obj)
	case "item.completed", "message":
		return parseItemMessageEvent(obj)
	case "error":
		msg, _ := obj["message"].(string)
		if msg == "" {
			msg, _ = obj["error"].(string)
		}

		return parsedCLILine{errMsg: msg, isJSON: true}
	default:
		return parsedCLILine{isJSON: true}
	}
}

func parseClaudeStreamEvent(obj map[string]any) parsedCLILine {
	ev, ok := obj["event"].(map[string]any)
	if !ok {
		return parsedCLILine{isJSON: true}
	}

	delta, ok := ev["delta"].(map[string]any)
	if !ok {
		return parsedCLILine{isJSON: true}
	}

	dt, _ := delta["type"].(string)
	switch dt {
	case chunkTextDelta:
		t, _ := delta["text"].(string)

		return parsedCLILine{textDelta: t, isJSON: true}
	case chunkThinkDelta:
		th, _ := delta["thinking"].(string)

		return parsedCLILine{thinkingDelta: th, isJSON: true}
	default:
		return parsedCLILine{isJSON: true}
	}
}

func parseClaudeResultEvent(obj map[string]any) parsedCLILine {
	res, _ := obj["result"].(string)
	if isErr, _ := obj["is_error"].(bool); isErr {
		if res == "" {
			res = "CLI reported an error"
		}

		return parsedCLILine{errMsg: res, isJSON: true}
	}

	return parsedCLILine{resultText: res, isJSON: true}
}

func parseItemMessageEvent(obj map[string]any) parsedCLILine {
	if item, ok := obj["item"].(map[string]any); ok {
		if txt, _ := item["text"].(string); txt != "" {
			return parsedCLILine{textDelta: txt, isJSON: true}
		}
	}

	if content, _ := obj["content"].(string); content != "" {
		return parsedCLILine{textDelta: content, isJSON: true}
	}

	return parsedCLILine{isJSON: true}
}

func parseAgyCLILine(evName string, obj map[string]any) parsedCLILine {
	if evName == "step_update" {
		return parseAgyStepUpdate(obj)
	}

	if evName == "result" {
		return parseAgyResult(obj)
	}

	return parsedCLILine{isJSON: true}
}

func parseAgyStepUpdate(obj map[string]any) parsedCLILine {
	su, ok := obj["step_update"].(map[string]any)
	if !ok {
		return parsedCLILine{isJSON: true}
	}

	stepType, _ := su["step_type"].(string)
	td, _ := su["text_delta"].(string)

	th, _ := su["thinking_delta"].(string)
	if stepType == "thinking" || th != "" {
		if th == "" {
			th = td
		}

		return parsedCLILine{thinkingDelta: th, isJSON: true}
	}

	if stepType == "agent_response" && td != "" {
		return parsedCLILine{textDelta: td, isJSON: true}
	}

	return parsedCLILine{isJSON: true}
}

func parseAgyResult(obj map[string]any) parsedCLILine {
	resObj, ok := obj["result"].(map[string]any)
	if !ok {
		return parsedCLILine{isJSON: true}
	}

	status, _ := resObj["status"].(string)
	if strings.EqualFold(status, "ERROR") || strings.EqualFold(status, "FAILED") {
		errText, _ := resObj["error"].(string)
		if errText == "" {
			errText = "agy CLI returned status " + status
		}

		return parsedCLILine{errMsg: errText, isJSON: true}
	}

	resp, _ := resObj["response"].(string)

	return parsedCLILine{resultText: resp, isJSON: true}
}

// ExtractStewardToolCalls extracts structured tool calls from fenced
// ```steward-tool JSON blocks emitted by CLI providers.
func ExtractStewardToolCalls(text string) []api.StewardToolCall {
	var out []api.StewardToolCall

	rest := text
	for {
		start := strings.Index(rest, stewardToolFenceStart)
		if start < 0 {
			break
		}

		afterFence := rest[start+len(stewardToolFenceStart):]

		nl := strings.IndexByte(afterFence, '\n')
		if nl >= 0 {
			afterFence = afterFence[nl+1:]
		}

		end := strings.Index(afterFence, stewardToolFenceEnd)

		block := afterFence
		if end >= 0 {
			block = afterFence[:end]
			rest = afterFence[end+len(stewardToolFenceEnd):]
		} else {
			rest = ""
		}

		out = append(out, parseStewardToolBlock(strings.TrimSpace(block))...)
	}

	return out
}

func parseStewardToolBlock(block string) []api.StewardToolCall {
	if block == "" {
		return nil
	}

	candidate := block
	if !json.Valid([]byte(candidate)) {
		if salvaged := salvageFirstJSONObject(candidate); salvaged != "" {
			candidate = salvaged
		}
	}

	var envelope struct {
		ToolCalls []api.StewardToolCall `json:"tool_calls"`
		Name      string                `json:"name"`
		ID        string                `json:"id"`
		Arguments json.RawMessage       `json:"arguments"`
	}

	if err := json.Unmarshal([]byte(candidate), &envelope); err != nil {
		return nil
	}

	if len(envelope.ToolCalls) > 0 {
		valid := make([]api.StewardToolCall, 0, len(envelope.ToolCalls))
		for _, tc := range envelope.ToolCalls {
			if strings.TrimSpace(tc.Name) == "" {
				continue
			}

			if len(tc.Arguments) == 0 {
				tc.Arguments = json.RawMessage(`{}`)
			}

			valid = append(valid, tc)
		}

		return valid
	}

	if strings.TrimSpace(envelope.Name) != "" {
		args := envelope.Arguments
		if len(args) == 0 {
			args = json.RawMessage(`{}`)
		}

		return []api.StewardToolCall{{ID: envelope.ID, Name: envelope.Name, Arguments: args}}
	}

	return nil
}

func inferDialect(binary string) string {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(binary)))
	switch {
	case strings.Contains(base, "claude"):
		return DialectClaude
	case strings.Contains(base, "agy"):
		return DialectAgy
	case strings.Contains(base, "codex"):
		return DialectCodex
	case strings.Contains(base, "gemini"):
		return DialectGemini
	default:
		return DialectGeneric
	}
}

func expandHomeDir(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}

	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				return home
			}

			return filepath.Join(home, p[2:])
		}
	}

	return filepath.Clean(p)
}

func setEnvVar(env []string, key, val string) []string {
	prefix := key + "="
	for i, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			env[i] = prefix + val

			return env
		}
	}

	return append(env, prefix+val)
}

type limitedWriter struct {
	w     io.Writer
	limit int
	n     int
}

func (lw *limitedWriter) Write(p []byte) (int, error) {
	if lw.n >= lw.limit {
		return len(p), nil
	}

	remain := lw.limit - lw.n

	chunk := p
	if len(chunk) > remain {
		chunk = chunk[:remain]
	}

	written, err := lw.w.Write(chunk)
	lw.n += written

	if err != nil {
		return written, err
	}

	return len(p), nil
}
