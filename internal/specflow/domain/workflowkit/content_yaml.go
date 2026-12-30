// Package workflowkit provides zero-dependency workflow preset storage, YAML content
// parsing/rendering (.agentink/spec-flow.yaml), and external agent transformation prompts.
package workflowkit

import (
	"errors"
	"fmt"
	"sort"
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

var modelMatrixLevelOrder = []string{levelLight, levelMedium, levelHigh}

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

	if strings.TrimSpace(st.SessionInstructions) != "" {
		writeYAMLField(b, "    ", "session_instructions", st.SessionInstructions)
	}

	if strings.TrimSpace(st.ClarifyGuidance) != "" {
		writeYAMLField(b, "    ", "clarify_guidance", st.ClarifyGuidance)
	}

	if strings.TrimSpace(st.CriticGuidance) != "" {
		writeYAMLField(b, "    ", "critic_guidance", st.CriticGuidance)
	}

	writeYAMLStringList(b, "    ", "deliverables", st.Deliverables)
	writeYAMLModelMatrix(b, "    ", st.ModelMatrix)
}

func writeYAMLModelMatrix(b *strings.Builder, indent string, matrix map[string]api.WorkflowModelTier) {
	if len(matrix) == 0 {
		return
	}

	orderedLevels := orderedModelMatrixLevels(matrix)
	if len(orderedLevels) == 0 {
		return
	}

	fmt.Fprintf(b, "%smodel_matrix:\n", indent)

	for _, lv := range orderedLevels {
		tier := matrix[lv]
		fmt.Fprintf(b, "%s  %s:\n", indent, lv)

		if strings.TrimSpace(tier.Model) != "" {
			writeYAMLScalar(b, indent+"    ", "model", tier.Model)
		}

		if strings.TrimSpace(tier.Effort) != "" {
			writeYAMLScalar(b, indent+"    ", "effort", tier.Effort)
		}
	}
}

func orderedModelMatrixLevels(matrix map[string]api.WorkflowModelTier) []string {
	out := make([]string, 0, len(matrix))
	seen := make(map[string]bool, len(matrix))

	for _, lv := range modelMatrixLevelOrder {
		if tier, ok := matrix[lv]; ok && (strings.TrimSpace(tier.Model) != "" || strings.TrimSpace(tier.Effort) != "") {
			out = append(out, lv)
			seen[lv] = true
		}
	}

	var extras []string

	for lv, tier := range matrix {
		if seen[lv] || (strings.TrimSpace(tier.Model) == "" && strings.TrimSpace(tier.Effort) == "") {
			continue
		}

		extras = append(extras, lv)
	}

	sort.Strings(extras)

	return append(out, extras...)
}

// ValidateWorkflowContentForDefinition verifies that all stage IDs in content are
// unique and match stages declared in wf.
func ValidateWorkflowContentForDefinition(wf api.WorkflowDefinition, c api.WorkflowContent) error {
	stageSet := make(map[string]struct{}, len(wf.Stages))
	for _, st := range wf.Stages {
		stageSet[st.ID] = struct{}{}
	}

	seen := make(map[string]struct{}, len(c.Stages))
	for _, sc := range c.Stages {
		id := strings.TrimSpace(sc.ID)
		if id == "" {
			return fmt.Errorf("%w: stage entry missing id", ErrInvalidWorkflowContent)
		}

		if _, dup := seen[id]; dup {
			return fmt.Errorf("%w: duplicate stage id %q", ErrInvalidWorkflowContent, id)
		}

		seen[id] = struct{}{}

		if len(stageSet) > 0 {
			if _, ok := stageSet[id]; !ok {
				return fmt.Errorf("%w: stage %q is not defined in workflow %q", ErrInvalidWorkflowContent, id, wf.ID)
			}
		}
	}

	return nil
}

// ParseWorkflowContentYAML parses a SpecFlowContent YAML document (strict subset:
// top-level scalars/blocks, string lists, stages list with literal/folded blocks,
// session_instructions, and nested model_matrix). Unknown keys and duplicate stage
// IDs are strictly rejected.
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

		keyLine := p.idx + 1

		key, val, ok := splitYAMLKV(trimmed)
		if !ok {
			return fmt.Errorf("%w: line %d: expected key: value", ErrInvalidWorkflowContent, keyLine)
		}

		p.idx++

		if err := p.applyTopField(out, key, val, keyLine); err != nil {
			return err
		}
	}

	return nil
}

func (p *yamlParser) applyTopField(out *api.WorkflowContent, key, val string, keyLine int) error {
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
		items, err := p.readStringList(val, 0, keyLine)
		if err != nil {
			return err
		}

		out.Rules = items
	case "practices":
		items, err := p.readStringList(val, 0, keyLine)
		if err != nil {
			return err
		}

		out.Practices = items
	case "stages":
		stages, err := p.readStages()
		if err != nil {
			return err
		}

		out.Stages = stages
	default:
		return fmt.Errorf("%w: line %d: unknown key %q", ErrInvalidWorkflowContent, keyLine, key)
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

func (p *yamlParser) readStages() ([]api.WorkflowStageContent, error) {
	var stages []api.WorkflowStageContent

	seen := make(map[string]struct{})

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

		itemLine := p.idx + 1

		st, err := p.readStageItem(indent)
		if err != nil {
			return nil, err
		}

		stageID := strings.TrimSpace(st.ID)
		if stageID == "" {
			return nil, fmt.Errorf("%w: line %d: stage entry missing id", ErrInvalidWorkflowContent, itemLine)
		}

		if _, dup := seen[stageID]; dup {
			return nil, fmt.Errorf("%w: line %d: duplicate stage id %q", ErrInvalidWorkflowContent, itemLine, stageID)
		}

		seen[stageID] = struct{}{}
		st.ID = stageID
		stages = append(stages, st)
	}

	return stages, nil
}

func (p *yamlParser) readStageItem(itemIndent int) (api.WorkflowStageContent, error) {
	var st api.WorkflowStageContent

	firstLineNum := p.idx + 1
	firstLine := strings.TrimSpace(p.lines[p.idx])
	p.idx++

	if after, ok := strings.CutPrefix(firstLine, "- "); ok {
		key, val, kvOK := splitYAMLKV(strings.TrimSpace(after))
		if !kvOK {
			return st, fmt.Errorf("%w: line %d: expected key: value in stage item", ErrInvalidWorkflowContent, firstLineNum)
		}

		if err := p.applyStageField(&st, key, val, itemIndent+2, firstLineNum); err != nil {
			return st, err
		}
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

		keyLine := p.idx + 1

		key, val, kvOK := splitYAMLKV(trimmed)
		if !kvOK {
			return st, fmt.Errorf("%w: line %d: expected stage field key: value", ErrInvalidWorkflowContent, keyLine)
		}

		p.idx++

		if err := p.applyStageField(&st, key, val, indent, keyLine); err != nil {
			return st, err
		}
	}

	return st, nil
}

func (p *yamlParser) applyStageField(st *api.WorkflowStageContent, key, val string, fieldIndent, keyLine int) error {
	switch key {
	case "id":
		st.ID = unquoteYAML(val)
	case "title":
		st.Title = unquoteYAML(val)
	case "description":
		st.Description = p.readScalarOrBlock(val, fieldIndent)
	case "prompt":
		st.Prompt = p.readScalarOrBlock(val, fieldIndent)
	case "session_instructions":
		st.SessionInstructions = p.readScalarOrBlock(val, fieldIndent)
	case "clarify_guidance":
		st.ClarifyGuidance = p.readScalarOrBlock(val, fieldIndent)
	case "critic_guidance":
		st.CriticGuidance = p.readScalarOrBlock(val, fieldIndent)
	case "deliverables":
		items, err := p.readStringList(val, fieldIndent, keyLine)
		if err != nil {
			return err
		}

		st.Deliverables = items
	case "model_matrix":
		matrix, err := p.readModelMatrix(val, fieldIndent, keyLine)
		if err != nil {
			return err
		}

		st.ModelMatrix = matrix
	default:
		return fmt.Errorf("%w: line %d: unknown stage key %q", ErrInvalidWorkflowContent, keyLine, key)
	}

	return nil
}

func (p *yamlParser) readModelMatrix(val string, parentIndent, keyLine int) (map[string]api.WorkflowModelTier, error) {
	if strings.TrimSpace(val) != "" {
		return nil, fmt.Errorf("%w: line %d: model_matrix must be a nested mapping", ErrInvalidWorkflowContent, keyLine)
	}

	matrix := make(map[string]api.WorkflowModelTier)

	for p.idx < len(p.lines) {
		line := p.lines[p.idx]
		trimmed := strings.TrimSpace(line)

		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			p.idx++

			continue
		}

		levelIndent := countIndent(line)
		if levelIndent <= parentIndent {
			break
		}

		lvLine := p.idx + 1

		levelKey, lvVal, ok := splitYAMLKV(trimmed)
		if !ok {
			return nil, fmt.Errorf("%w: line %d: expected model_matrix level key", ErrInvalidWorkflowContent, lvLine)
		}

		if !isValidModelMatrixLevel(levelKey) {
			return nil, fmt.Errorf("%w: line %d: unknown model_matrix level %q (want light, medium, or high)", ErrInvalidWorkflowContent, lvLine, levelKey)
		}

		if _, dup := matrix[levelKey]; dup {
			return nil, fmt.Errorf("%w: line %d: duplicate model_matrix level %q", ErrInvalidWorkflowContent, lvLine, levelKey)
		}

		p.idx++

		tier, err := p.readModelTier(lvVal, levelIndent, lvLine)
		if err != nil {
			return nil, err
		}

		matrix[levelKey] = tier
	}

	if len(matrix) == 0 {
		return nil, nil
	}

	return matrix, nil
}

func (p *yamlParser) readModelTier(inlineVal string, levelIndent, lvLine int) (api.WorkflowModelTier, error) {
	var tier api.WorkflowModelTier

	if trimmed := strings.TrimSpace(inlineVal); trimmed != "" {
		if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
			return parseInlineModelTier(trimmed, lvLine)
		}

		return tier, fmt.Errorf("%w: line %d: expected nested model/effort mapping", ErrInvalidWorkflowContent, lvLine)
	}

	for p.idx < len(p.lines) {
		line := p.lines[p.idx]
		trimmed := strings.TrimSpace(line)

		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			p.idx++

			continue
		}

		ind := countIndent(line)
		if ind <= levelIndent {
			break
		}

		fieldLine := p.idx + 1

		k, v, ok := splitYAMLKV(trimmed)
		if !ok {
			return tier, fmt.Errorf("%w: line %d: expected model_matrix tier key: value", ErrInvalidWorkflowContent, fieldLine)
		}

		p.idx++

		if err := applyModelTierField(&tier, k, v, fieldLine); err != nil {
			return tier, err
		}
	}

	return tier, nil
}

func parseInlineModelTier(raw string, lineNum int) (api.WorkflowModelTier, error) {
	var tier api.WorkflowModelTier

	inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(raw, "{"), "}"))
	if inner == "" {
		return tier, nil
	}

	parts, err := splitYAMLFlowItems(inner, lineNum)
	if err != nil {
		return tier, err
	}

	for _, part := range parts {
		k, v, ok := splitYAMLKV(strings.TrimSpace(part))
		if !ok {
			return tier, fmt.Errorf("%w: line %d: invalid inline model_matrix entry %q", ErrInvalidWorkflowContent, lineNum, part)
		}

		if err := applyModelTierField(&tier, k, v, lineNum); err != nil {
			return tier, err
		}
	}

	return tier, nil
}

func applyModelTierField(tier *api.WorkflowModelTier, key, val string, lineNum int) error {
	switch key {
	case "model":
		tier.Model = unquoteYAML(val)
	case "effort":
		tier.Effort = unquoteYAML(val)
	default:
		return fmt.Errorf("%w: line %d: unknown model_matrix field %q", ErrInvalidWorkflowContent, lineNum, key)
	}

	return nil
}

func isValidModelMatrixLevel(level string) bool {
	return level == levelLight || level == levelMedium || level == levelHigh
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

	keepTrailing := strings.HasSuffix(val, "+")
	if !keepTrailing {
		for len(blockLines) > 0 && blockLines[len(blockLines)-1] == "" {
			blockLines = blockLines[:len(blockLines)-1]
		}
	}

	if strings.HasPrefix(val, ">") {
		return foldYAMLBlockLines(blockLines)
	}

	return strings.Join(blockLines, "\n")
}

// foldYAMLBlockLines implements YAML folded block scalar semantics (> / >-):
// consecutive normal lines fold with a single space, empty lines preserve paragraph
// newlines, and more-indented lines retain surrounding newlines.
func foldYAMLBlockLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}

	var b strings.Builder

	prevWasContent := false
	prevMoreIndented := false
	blankCount := 0

	for _, line := range lines {
		if line == "" {
			blankCount++

			continue
		}

		moreIndented := strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")

		if prevWasContent {
			switch {
			case blankCount > 0:
				for range blankCount {
					b.WriteByte('\n')
				}
			case moreIndented || prevMoreIndented:
				b.WriteByte('\n')
			default:
				b.WriteByte(' ')
			}
		} else if blankCount > 0 {
			for range blankCount {
				b.WriteByte('\n')
			}
		}

		b.WriteString(line)

		prevWasContent = true
		prevMoreIndented = moreIndented
		blankCount = 0
	}

	for range blankCount {
		b.WriteByte('\n')
	}

	return b.String()
}

func (p *yamlParser) readStringList(inlineVal string, parentIndent, keyLine int) ([]string, error) {
	if strings.HasPrefix(inlineVal, "[") {
		return parseInlineYAMLList(inlineVal, keyLine)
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

		return nil, fmt.Errorf("%w: line %d: expected list item '- '", ErrInvalidWorkflowContent, p.idx+1)
	}

	return items, nil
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
	return val == "|" || val == "|-" || val == "|+" || val == ">" || val == ">-" || val == ">+"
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

func parseInlineYAMLList(raw string, lineNum int) ([]string, error) {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") {
		return nil, fmt.Errorf("%w: line %d: unterminated inline list", ErrInvalidWorkflowContent, lineNum)
	}

	inner := strings.TrimSpace(s[1 : len(s)-1])
	if inner == "" {
		return nil, nil
	}

	parts, err := splitYAMLFlowItems(inner, lineNum)
	if err != nil {
		return nil, err
	}

	var out []string

	for _, part := range parts {
		if p := unquoteYAML(part); p != "" {
			out = append(out, p)
		}
	}

	return out, nil
}

// splitYAMLFlowItems splits a comma-separated YAML flow collection while keeping
// commas inside single- or double-quoted strings intact.
func splitYAMLFlowItems(inner string, lineNum int) ([]string, error) {
	var (
		parts []string
		cur   strings.Builder
		st    flowQuoteState
	)

	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if st.active() {
			i = st.consume(inner, i, &cur)

			continue
		}

		switch ch {
		case '"', '\'':
			st.quote = ch
			cur.WriteByte(ch)
		case ',':
			parts = append(parts, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(ch)
		}
	}

	if st.active() {
		return nil, fmt.Errorf("%w: line %d: unterminated quoted string in inline collection", ErrInvalidWorkflowContent, lineNum)
	}

	if last := strings.TrimSpace(cur.String()); last != "" {
		parts = append(parts, last)
	}

	return parts, nil
}

type flowQuoteState struct {
	quote   byte
	escaped bool
}

func (s *flowQuoteState) active() bool { return s.quote != 0 }

func (s *flowQuoteState) consume(inner string, i int, cur *strings.Builder) int {
	ch := inner[i]
	cur.WriteByte(ch)

	if s.quote == '"' {
		switch {
		case s.escaped:
			s.escaped = false
		case ch == '\\':
			s.escaped = true
		case ch == '"':
			s.quote = 0
		}

		return i
	}

	// Single-quoted YAML string: '' escapes a literal '.
	if ch == '\'' {
		if i+1 < len(inner) && inner[i+1] == '\'' {
			i++
			cur.WriteByte(inner[i])
		} else {
			s.quote = 0
		}
	}

	return i
}
