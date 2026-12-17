// Package workflowkit provides zero-dependency workflow preset storage, YAML content
// parsing/rendering (.agentink/spec-flow.yaml), and external agent transformation prompts.
package workflowkit

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// ContentConfigRelPath is the default repo-relative YAML content file paired with .agentink/workflow.json.
const (
	ContentConfigRelPath = ".agentink/spec-flow.yaml"
	MaxContentFileBytes  = 524288
)

// ErrInvalidWorkflowContent indicates a malformed .agentink/spec-flow.yaml file.
var ErrInvalidWorkflowContent = errors.New("specflow: invalid workflow content yaml")

// RenderWorkflowContentYAML serializes c into human-readable YAML with literal
// block scalars (|) for multi-line descriptions, prompts, and guidance.
func RenderWorkflowContentYAML(c api.WorkflowContent) string {
	var b strings.Builder

	version := c.Version
	if version <= 0 {
		version = 1
	}

	fmt.Fprintf(&b, "version: %d\n", version)
	writeYAMLScalar(&b, "", "id", c.ID)

	if strings.TrimSpace(c.Name) != "" {
		writeYAMLScalar(&b, "", "name", c.Name)
	}

	if strings.TrimSpace(c.Description) != "" {
		writeYAMLField(&b, "", "description", c.Description)
	}

	if strings.TrimSpace(c.Overview) != "" {
		writeYAMLField(&b, "", "overview", c.Overview)
	}

	writeYAMLStringList(&b, "", "rules", c.Rules)
	writeYAMLStringList(&b, "", "practices", c.Practices)
	writeYAMLStages(&b, c.Stages)

	return b.String()
}

func writeYAMLStages(b *strings.Builder, stages []api.WorkflowStageContent) {
	if len(stages) == 0 {
		return
	}

	b.WriteString("stages:\n")

	for _, st := range stages {
		writeYAMLStage(b, st)
	}
}

func writeYAMLStage(b *strings.Builder, st api.WorkflowStageContent) {
	fmt.Fprintf(b, "  - id: %s\n", formatYAMLScalar(st.ID))

	if strings.TrimSpace(st.Title) != "" {
		writeYAMLScalar(b, "    ", "title", st.Title)
	}

	if strings.TrimSpace(st.Description) != "" {
		writeYAMLField(b, "    ", "description", st.Description)
	}

	if strings.TrimSpace(st.Prompt) != "" {
		writeYAMLField(b, "    ", "prompt", st.Prompt)
	}

	if strings.TrimSpace(st.ClarifyGuidance) != "" {
		writeYAMLField(b, "    ", "clarify_guidance", st.ClarifyGuidance)
	}

	if strings.TrimSpace(st.CriticGuidance) != "" {
		writeYAMLField(b, "    ", "critic_guidance", st.CriticGuidance)
	}

	writeYAMLStringList(b, "    ", "deliverables", st.Deliverables)
}

// ParseWorkflowContentYAML parses a SpecFlowContent YAML document (strict subset:
// top-level scalars/blocks, string lists, and stages list with literal | blocks).
func ParseWorkflowContentYAML(raw []byte) (api.WorkflowContent, error) {
	if len(raw) > MaxContentFileBytes {
		return api.WorkflowContent{}, fmt.Errorf("%w: exceeds %d bytes", ErrInvalidWorkflowContent, MaxContentFileBytes)
	}

	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(text, "\n")

	out := api.WorkflowContent{Version: 1}
	p := &yamlParser{lines: lines}

	if err := p.parseTop(&out); err != nil {
		return api.WorkflowContent{}, err
	}

	if strings.TrimSpace(out.ID) == "" && len(out.Stages) == 0 &&
		strings.TrimSpace(out.Overview) == "" && len(out.Rules) == 0 && len(out.Practices) == 0 {
		return api.WorkflowContent{}, fmt.Errorf("%w: empty content document", ErrInvalidWorkflowContent)
	}

	return out, nil
}

type yamlParser struct {
	lines []string
	idx   int
}

func (p *yamlParser) parseTop(out *api.WorkflowContent) error {
	for p.idx < len(p.lines) {
		line := p.lines[p.idx]
		trimmed := strings.TrimSpace(line)

		if trimmed == "" || strings.HasPrefix(trimmed, "#") || trimmed == "---" || trimmed == "..." {
			p.idx++

			continue
		}

		if countIndent(line) != 0 {
			return fmt.Errorf("%w: line %d: unexpected indentation", ErrInvalidWorkflowContent, p.idx+1)
		}

		key, val, ok := splitYAMLKV(trimmed)
		if !ok {
			return fmt.Errorf("%w: line %d: expected key: value", ErrInvalidWorkflowContent, p.idx+1)
		}

		p.idx++

		if err := p.applyTopField(out, key, val); err != nil {
			return err
		}
	}

	return nil
}

func (p *yamlParser) applyTopField(out *api.WorkflowContent, key, val string) error {
	switch key {
	case "version":
		return p.parseVersionField(out, val)
	case "id":
		out.ID = unquoteYAML(val)
	case "name":
		out.Name = unquoteYAML(val)
	case "description":
		out.Description = p.readScalarOrBlock(val, 0)
	case "overview":
		out.Overview = p.readScalarOrBlock(val, 0)
	case "rules":
		out.Rules = p.readStringList(val, 0)
	case "practices":
		out.Practices = p.readStringList(val, 0)
	case "stages":
		stages, err := p.readStages()
		if err != nil {
			return err
		}

		out.Stages = stages
	default:
		p.skipUnknownField(val, 0)
	}

	return nil
}

func (p *yamlParser) parseVersionField(out *api.WorkflowContent, val string) error {
	n, err := strconv.Atoi(unquoteYAML(val))
	if err != nil || n < 1 {
		return fmt.Errorf("%w: invalid version %q", ErrInvalidWorkflowContent, val)
	}

	out.Version = n

	return nil
}

func (p *yamlParser) skipUnknownField(val string, parentIndent int) {
	if val == "" || isBlockIndicator(val) {
		p.skipIndented(parentIndent)
	}
}

func (p *yamlParser) readStages() ([]api.WorkflowStageContent, error) {
	var stages []api.WorkflowStageContent

	for p.idx < len(p.lines) {
		line := p.lines[p.idx]
		trimmed := strings.TrimSpace(line)

		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			p.idx++

			continue
		}

		indent := countIndent(line)
		if indent == 0 {
			break
		}

		if !strings.HasPrefix(trimmed, "- ") && trimmed != "-" {
			return nil, fmt.Errorf("%w: line %d: expected stage list item '- '", ErrInvalidWorkflowContent, p.idx+1)
		}

		st, err := p.readStageItem(indent)
		if err != nil {
			return nil, err
		}

		stages = append(stages, st)
	}

	return stages, nil
}

func (p *yamlParser) readStageItem(itemIndent int) (api.WorkflowStageContent, error) {
	var st api.WorkflowStageContent

	firstLine := strings.TrimSpace(p.lines[p.idx])
	p.idx++

	if after, ok := strings.CutPrefix(firstLine, "- "); ok {
		key, val, kvOK := splitYAMLKV(strings.TrimSpace(after))
		if !kvOK {
			return st, fmt.Errorf("%w: line %d: expected key: value in stage item", ErrInvalidWorkflowContent, p.idx)
		}

		p.applyStageField(&st, key, val, itemIndent+2)
	}

	for p.idx < len(p.lines) {
		line := p.lines[p.idx]
		trimmed := strings.TrimSpace(line)

		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			p.idx++

			continue
		}

		indent := countIndent(line)
		if indent <= itemIndent {
			break
		}

		key, val, kvOK := splitYAMLKV(trimmed)
		if !kvOK {
			return st, fmt.Errorf("%w: line %d: expected stage field key: value", ErrInvalidWorkflowContent, p.idx+1)
		}

		p.idx++
		p.applyStageField(&st, key, val, indent)
	}

	return st, nil
}

func (p *yamlParser) applyStageField(st *api.WorkflowStageContent, key, val string, fieldIndent int) {
	switch key {
	case "id":
		st.ID = unquoteYAML(val)
	case "title":
		st.Title = unquoteYAML(val)
	case "description":
		st.Description = p.readScalarOrBlock(val, fieldIndent)
	case "prompt":
		st.Prompt = p.readScalarOrBlock(val, fieldIndent)
	case "clarify_guidance":
		st.ClarifyGuidance = p.readScalarOrBlock(val, fieldIndent)
	case "critic_guidance":
		st.CriticGuidance = p.readScalarOrBlock(val, fieldIndent)
	case "deliverables":
		st.Deliverables = p.readStringList(val, fieldIndent)
	default:
		if val == "" || isBlockIndicator(val) {
			p.skipIndented(fieldIndent)
		}
	}
}

func (p *yamlParser) readScalarOrBlock(val string, parentIndent int) string {
	if !isBlockIndicator(val) {
		return unquoteYAML(val)
	}

	var (
		blockLines  []string
		blockIndent = -1
	)

	for p.idx < len(p.lines) {
		raw := p.lines[p.idx]
		if strings.TrimSpace(raw) == "" {
			blockLines = append(blockLines, "")
			p.idx++

			continue
		}

		ind := countIndent(raw)
		if ind <= parentIndent {
			break
		}

		if blockIndent == -1 {
			blockIndent = ind
		}

		if ind >= blockIndent {
			blockLines = append(blockLines, raw[blockIndent:])
		} else {
			blockLines = append(blockLines, strings.TrimLeft(raw, " "))
		}

		p.idx++
	}

	for len(blockLines) > 0 && blockLines[len(blockLines)-1] == "" {
		blockLines = blockLines[:len(blockLines)-1]
	}

	return strings.Join(blockLines, "\n")
}

func (p *yamlParser) readStringList(inlineVal string, parentIndent int) []string {
	if strings.HasPrefix(inlineVal, "[") && strings.HasSuffix(inlineVal, "]") {
		return parseInlineYAMLList(inlineVal)
	}

	var items []string

	for p.idx < len(p.lines) {
		line := p.lines[p.idx]
		trimmed := strings.TrimSpace(line)

		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			p.idx++

			continue
		}

		ind := countIndent(line)
		if ind <= parentIndent {
			break
		}

		if after, ok := strings.CutPrefix(trimmed, "- "); ok {
			items = append(items, unquoteYAML(strings.TrimSpace(after)))
			p.idx++

			continue
		}

		break
	}

	return items
}

func (p *yamlParser) skipIndented(parentIndent int) {
	for p.idx < len(p.lines) {
		line := p.lines[p.idx]
		if strings.TrimSpace(line) == "" {
			p.idx++

			continue
		}

		if countIndent(line) <= parentIndent {
			break
		}

		p.idx++
	}
}

func writeYAMLField(b *strings.Builder, indent, key, val string) {
	cleaned := strings.ReplaceAll(val, "\r\n", "\n")
	if strings.Contains(cleaned, "\n") || len(cleaned) > 100 {
		fmt.Fprintf(b, "%s%s: |\n", indent, key)

		for _, line := range strings.Split(strings.TrimRight(cleaned, "\n"), "\n") {
			if line == "" {
				b.WriteByte('\n')
			} else {
				fmt.Fprintf(b, "%s  %s\n", indent, line)
			}
		}

		return
	}

	writeYAMLScalar(b, indent, key, cleaned)
}

func writeYAMLScalar(b *strings.Builder, indent, key, val string) {
	fmt.Fprintf(b, "%s%s: %s\n", indent, key, formatYAMLScalar(val))
}

func writeYAMLStringList(b *strings.Builder, indent, key string, items []string) {
	if len(items) == 0 {
		return
	}

	fmt.Fprintf(b, "%s%s:\n", indent, key)

	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}

		fmt.Fprintf(b, "%s  - %s\n", indent, formatYAMLScalar(trimmed))
	}
}

func formatYAMLScalar(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return `""`
	}

	if needsYAMLQuotes(trimmed) {
		return strconv.Quote(trimmed)
	}

	return trimmed
}

func needsYAMLQuotes(s string) bool {
	lower := strings.ToLower(s)
	switch lower {
	case "true", "false", "null", "yes", "no", "~":
		return true
	}

	if strings.ContainsAny(s, ":#[]{}\"'|>!&*?%\n\r\t") {
		return true
	}

	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "@") || strings.HasPrefix(s, "`") {
		return true
	}

	return false
}

func unquoteYAML(val string) string {
	s := strings.TrimSpace(val)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	}

	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}

	return s
}

func splitYAMLKV(trimmed string) (string, string, bool) {
	k, v, ok := strings.Cut(trimmed, ":")
	if !ok {
		return "", "", false
	}

	key := strings.TrimSpace(k)
	if key == "" {
		return "", "", false
	}

	return key, strings.TrimSpace(v), true
}

func isBlockIndicator(val string) bool {
	return val == "|" || val == "|-" || val == "|+" || val == ">" || val == ">-"
}

func countIndent(line string) int {
	n := 0

	for _, r := range line {
		if r == ' ' {
			n++
		} else {
			break
		}
	}

	return n
}

func parseInlineYAMLList(raw string) []string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")

	var out []string

	for _, part := range strings.Split(s, ",") {
		if p := unquoteYAML(part); p != "" {
			out = append(out, p)
		}
	}

	return out
}
