package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/mkubasz/agentink/internal/steward/domain/provider"

	"github.com/mkubasz/agentink/internal/platform/api"
)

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
			if err := s.emit(api.StewardStreamChunk{Type: provider.ChunkTextDelta, Text: before}); err != nil {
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

		return s.emit(api.StewardStreamChunk{Type: provider.ChunkTextDelta, Text: flushable})
	}

	return nil
}

func (s *cliStreamState) handleLine(line string) (bool, error) {
	parsed := parseCLINDJSONLine(line)
	if parsed.errMsg != "" {
		return parsed.turnEnd, fmt.Errorf("%w: %s", provider.ErrUpstreamFailed, parsed.errMsg)
	}

	if parsed.thinkingDelta != "" {
		if err := s.emit(api.StewardStreamChunk{Type: provider.ChunkThinkDelta, Text: parsed.thinkingDelta}); err != nil {
			return false, err
		}
	}

	if parsed.textDelta != "" {
		s.streamedText = true

		if err := s.pushText(parsed.textDelta); err != nil {
			return false, err
		}
	}

	if parsed.resultText != "" {
		s.fallbackText = parsed.resultText
	}

	if !parsed.isJSON {
		s.streamedText = true

		if err := s.pushText(line + "\n"); err != nil {
			return false, err
		}
	}

	return parsed.turnEnd, nil
}

func (s *cliStreamState) finish() error {
	if !s.streamedText && s.fallbackText != "" {
		if err := s.pushText(s.fallbackText); err != nil {
			return err
		}
	}

	if !s.inToolFence && s.pending.Len() > 0 {
		if err := s.emit(api.StewardStreamChunk{Type: provider.ChunkTextDelta, Text: s.pending.String()}); err != nil {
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
			Type:     provider.ChunkToolStart,
			ToolCall: &api.StewardToolCall{ID: tc.ID, Name: tc.Name},
		}); err != nil {
			return err
		}

		if err := emit(api.StewardStreamChunk{
			Type:     provider.ChunkToolEnd,
			ToolCall: &tc,
		}); err != nil {
			return err
		}
	}

	return nil
}

func (p *Provider) consumeCLIStream(r io.Reader, emit func(api.StewardStreamChunk) error) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), cliMaxScannerBytes)

	st := &cliStreamState{emit: emit}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		if _, err := st.handleLine(line); err != nil {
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
	turnEnd       bool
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
	case "agent_settled":
		return parsedCLILine{isJSON: true, turnEnd: true}
	case "response":
		return parsePiRPCResponse(obj)
	case "message_update":
		return parsePiMessageUpdate(obj)
	case "message_end":
		return parsePiMessageEnd(obj)
	case "auto_retry_end":
		return parsePiAutoRetryEnd(obj)
	case "item.completed", provider.JSONKeyMessage:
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

func parsePiMessageUpdate(obj map[string]any) parsedCLILine {
	ev, ok := obj["assistantMessageEvent"].(map[string]any)
	if !ok {
		return parsedCLILine{isJSON: true}
	}

	dt, _ := ev["type"].(string)
	switch dt {
	case provider.ChunkTextDelta:
		delta, _ := ev["delta"].(string)

		return parsedCLILine{textDelta: delta, isJSON: true}
	case provider.ChunkThinkDelta:
		delta, _ := ev["delta"].(string)

		return parsedCLILine{thinkingDelta: delta, isJSON: true}
	case "error":
		msg, _ := ev["reason"].(string)
		if errObj, ok := ev["error"].(map[string]any); ok {
			if m, _ := errObj["errorMessage"].(string); m != "" {
				msg = m
			} else if m, _ := errObj["message"].(string); m != "" {
				msg = m
			}
		}

		if msg == "" {
			msg = "pi CLI stream error"
		}

		return parsedCLILine{errMsg: msg, isJSON: true}
	default:
		return parsedCLILine{isJSON: true}
	}
}

func parsePiMessageEnd(obj map[string]any) parsedCLILine {
	msg, ok := obj["message"].(map[string]any)
	if !ok {
		return parsedCLILine{isJSON: true}
	}

	role, _ := msg["role"].(string)
	if role != provider.RoleAssistant {
		return parsedCLILine{isJSON: true}
	}

	stopReason, _ := msg["stopReason"].(string)
	errMsg, _ := msg["errorMessage"].(string)

	if strings.EqualFold(stopReason, "error") || errMsg != "" {
		if errMsg == "" {
			errMsg = "pi CLI reported an error"
		}

		return parsedCLILine{errMsg: errMsg, isJSON: true}
	}

	blocks, ok := msg["content"].([]any)
	if !ok {
		return parsedCLILine{isJSON: true}
	}

	var sb strings.Builder

	for _, raw := range blocks {
		b, ok := raw.(map[string]any)
		if !ok {
			continue
		}

		if bt, _ := b["type"].(string); bt == "text" {
			if txt, _ := b["text"].(string); txt != "" {
				sb.WriteString(txt)
			}
		}
	}

	return parsedCLILine{resultText: sb.String(), isJSON: true}
}

func parsePiRPCResponse(obj map[string]any) parsedCLILine {
	if ok, exists := obj["success"].(bool); exists && !ok {
		msg, _ := obj["error"].(string)
		if msg == "" {
			msg = "pi RPC command failed"
		}

		return parsedCLILine{errMsg: msg, isJSON: true, turnEnd: true}
	}

	return parsedCLILine{isJSON: true}
}

func parsePiAutoRetryEnd(obj map[string]any) parsedCLILine {
	if ok, _ := obj["success"].(bool); ok {
		return parsedCLILine{isJSON: true}
	}

	if msg, _ := obj["finalError"].(string); msg != "" {
		return parsedCLILine{errMsg: msg, isJSON: true}
	}

	return parsedCLILine{isJSON: true}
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
	case provider.ChunkTextDelta:
		t, _ := delta["text"].(string)

		return parsedCLILine{textDelta: t, isJSON: true}
	case provider.ChunkThinkDelta:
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

		return parsedCLILine{errMsg: res, isJSON: true, turnEnd: true}
	}

	return parsedCLILine{resultText: res, isJSON: true, turnEnd: true}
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
		return parsedCLILine{isJSON: true, turnEnd: true}
	}

	status, _ := resObj["status"].(string)
	if status != "" && !strings.EqualFold(status, "SUCCESS") {
		errText, _ := resObj["error"].(string)
		if errText == "" {
			errText = "agy CLI returned status " + status
		}

		return parsedCLILine{errMsg: errText, isJSON: true, turnEnd: true}
	}

	if errText, _ := resObj["error"].(string); errText != "" {
		return parsedCLILine{errMsg: errText, isJSON: true, turnEnd: true}
	}

	resp, _ := resObj["response"].(string)

	return parsedCLILine{resultText: resp, isJSON: true, turnEnd: true}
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
		if salvaged := provider.SalvageFirstJSONObject(candidate); salvaged != "" {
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
