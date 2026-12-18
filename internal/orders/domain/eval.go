package domain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Completer abstracts LLM text completion for Order improvement runs. Wired
// from internal/steward in internal/app so internal/orders remains decoupled
// per ADR 0001.
type Completer interface {
	Complete(ctx context.Context, providerID, model, systemPrompt, userPrompt string) (output, usedProvider, usedModel string, err error)
}

// EvalOptions controls default mode and clock injection for EvaluateOrder.
type EvalOptions struct {
	DefaultMode string
	Now         func() time.Time
}

// RunResult is the minimal set of pipeline and golden-test candidate updates
// committed by Store.ApplyRunResult under lock so concurrent PUT edits are
// preserved (ADR 0020).
type RunResult struct {
	Stage             int
	CandidateVer      string
	CandidateScore    int
	CandidatePassRate string
	Rationale         string
	CandidatePrompt   string
	LastRunMode       string
	LastRunProvider   string
	LastRunModel      string
	LastRunAt         string
	FallbackReason    string
	Feedback          string
	CandStatuses      map[string]string
}

// EvalOutcome bundles the store commit payload and HTTP response metadata.
type EvalOutcome struct {
	Result RunResult
	Meta   api.OrderRunMeta
}

type llmEvalResponse struct {
	CandidatePrompt string `json:"candidate_prompt"`
	Rationale       string `json:"rationale"`
	CandidateScore  int    `json:"candidate_score"`
	GoldenResults   []struct {
		ID         string `json:"id"`
		CandStatus string `json:"cand_status"`
	} `json:"golden_results"`
}

// EvaluateOrder runs one Improvement Pipeline cycle for order using either the
// configured Completer (AI mode) or the deterministic offline heuristic.
func EvaluateOrder(
	ctx context.Context,
	order api.Order,
	req api.RunOrderRequest,
	completer Completer,
	opts EvalOptions,
) (EvalOutcome, error) {
	start := time.Now()

	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	mode, err := normalizeRunMode(req.Mode)
	if err != nil {
		return EvalOutcome{}, err
	}

	feedback := strings.TrimSpace(req.Feedback)
	if len(feedback) > MaxFeedbackBytes {
		return EvalOutcome{}, fmt.Errorf("%w: feedback exceeds %d bytes", ErrValidation, MaxFeedbackBytes)
	}

	defaultMode := strings.ToLower(strings.TrimSpace(opts.DefaultMode))
	if defaultMode == "" {
		defaultMode = ModeAuto
	}

	if mode == ModeHeuristic {
		return finishHeuristic(order, feedback, "", false, nowFn(), start), nil
	}

	if mode == ModeAuto && defaultMode == ModeHeuristic {
		return finishHeuristic(order, feedback, "offline heuristic mode active", true, nowFn(), start), nil
	}

	if completer == nil {
		if mode == ModeAI {
			return EvalOutcome{}, ErrProviderUnconfigured
		}

		return finishHeuristic(order, feedback, "no AI provider configured", true, nowFn(), start), nil
	}

	return evaluateWithCompleter(ctx, order, req, mode, feedback, completer, nowFn(), start)
}

func normalizeRunMode(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", ModeAuto:
		return ModeAuto, nil
	case ModeAI:
		return ModeAI, nil
	case ModeHeuristic:
		return ModeHeuristic, nil
	default:
		return "", fmt.Errorf("%w: unsupported run mode %q", ErrValidation, raw)
	}
}

func evaluateWithCompleter(
	ctx context.Context,
	order api.Order,
	req api.RunOrderRequest,
	mode, feedback string,
	completer Completer,
	now, start time.Time,
) (EvalOutcome, error) {
	sysPrompt, userPrompt := buildEvalPrompts(order, feedback)

	out, usedProv, usedModel, err := completer.Complete(
		ctx,
		strings.TrimSpace(req.ProviderID),
		strings.TrimSpace(req.Model),
		sysPrompt,
		userPrompt,
	)
	if err != nil {
		return handleCompleterError(ctx, order, req, mode, feedback, err, now, start)
	}

	parsed, parseErr := parseLLMEvalOutput(out)
	if parseErr != nil {
		if mode == ModeAI {
			return EvalOutcome{}, fmt.Errorf("%w: %w", ErrProviderFailed, parseErr)
		}

		reason := "provider returned malformed candidate; used heuristic fallback"

		return finishHeuristic(order, feedback, reason, true, now, start), nil
	}

	return buildAIOutcome(order, parsed, usedProv, usedModel, feedback, now, start), nil
}

func handleCompleterError(
	ctx context.Context,
	order api.Order,
	req api.RunOrderRequest,
	mode, feedback string,
	err error,
	now, start time.Time,
) (EvalOutcome, error) {
	if ctx.Err() != nil {
		return EvalOutcome{}, ctx.Err()
	}

	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return EvalOutcome{}, err
	}

	if errors.Is(err, ErrProviderUnconfigured) {
		if mode == ModeAI {
			return EvalOutcome{}, err
		}

		if strings.TrimSpace(req.ProviderID) != "" {
			return EvalOutcome{}, fmt.Errorf("%w: %w", ErrProviderConfig, err)
		}

		return finishHeuristic(order, feedback, "no AI provider configured", true, now, start), nil
	}

	if mode == ModeAI {
		return EvalOutcome{}, fmt.Errorf("%w: %w", ErrProviderFailed, err)
	}

	if strings.TrimSpace(req.ProviderID) != "" && errors.Is(err, ErrProviderConfig) {
		return EvalOutcome{}, err
	}

	reason := "provider error: " + summarizeError(err)

	return finishHeuristic(order, feedback, reason, true, now, start), nil
}

func buildAIOutcome(
	order api.Order,
	parsed llmEvalResponse,
	usedProv, usedModel, feedback string,
	now, start time.Time,
) EvalOutcome {
	ts := now.UTC().Format(time.RFC3339)
	candPrompt := truncateBytes(strings.TrimSpace(parsed.CandidatePrompt), MaxPromptBytes)
	rationale := truncateBytes(strings.TrimSpace(parsed.Rationale), MaxRationaleBytes)

	if rationale == "" {
		rationale = "AI evaluator generated a refined prompt candidate aligned with the order rubric and golden tests."
	}

	candStatuses := evaluateGoldenStatuses(order, candPrompt, parsed.GoldenResults)
	passRate := computePassRateFromMap(order.GoldenTests, candStatuses)

	score := parsed.CandidateScore
	if score <= 0 || score > 100 {
		score = computeHeuristicScore(order, candPrompt, candStatuses)
	}

	candVer := nextCandidateVersion(order.Version, order.Pipeline.CandidateVer)

	return EvalOutcome{
		Result: RunResult{
			Stage:             4,
			CandidateVer:      candVer,
			CandidateScore:    score,
			CandidatePassRate: passRate,
			Rationale:         rationale,
			CandidatePrompt:   candPrompt,
			LastRunMode:       ModeAI,
			LastRunProvider:   usedProv,
			LastRunModel:      usedModel,
			LastRunAt:         ts,
			FallbackReason:    "",
			Feedback:          feedback,
			CandStatuses:      candStatuses,
		},
		Meta: api.OrderRunMeta{
			Mode:           ModeAI,
			ProviderID:     usedProv,
			Model:          usedModel,
			FallbackUsed:   false,
			FallbackReason: "",
			DurationMs:     time.Since(start).Milliseconds(),
		},
	}
}

func finishHeuristic(order api.Order, feedback, fallbackReason string, fallbackUsed bool, now, start time.Time) EvalOutcome {
	ts := now.UTC().Format(time.RFC3339)
	effectiveFeedback := feedback

	if effectiveFeedback == "" && len(order.Pipeline.FeedbackLog) > 0 {
		effectiveFeedback = strings.TrimSpace(order.Pipeline.FeedbackLog[0].Text)
	}

	candPrompt, addedNotes := buildHeuristicCandidate(order, effectiveFeedback)
	candStatuses := evaluateGoldenStatuses(order, candPrompt, nil)
	passRate := computePassRateFromMap(order.GoldenTests, candStatuses)
	score := computeHeuristicScore(order, candPrompt, candStatuses)
	candVer := nextCandidateVersion(order.Version, order.Pipeline.CandidateVer)

	rationale := buildHeuristicRationale(addedNotes, effectiveFeedback, passRate, len(order.GoldenTests))

	return EvalOutcome{
		Result: RunResult{
			Stage:             4,
			CandidateVer:      candVer,
			CandidateScore:    score,
			CandidatePassRate: passRate,
			Rationale:         truncateBytes(rationale, MaxRationaleBytes),
			CandidatePrompt:   truncateBytes(candPrompt, MaxPromptBytes),
			LastRunMode:       ModeHeuristic,
			LastRunProvider:   "",
			LastRunModel:      "",
			LastRunAt:         ts,
			FallbackReason:    truncateBytes(strings.TrimSpace(fallbackReason), MaxRationaleBytes),
			Feedback:          feedback,
			CandStatuses:      candStatuses,
		},
		Meta: api.OrderRunMeta{
			Mode:           ModeHeuristic,
			FallbackUsed:   fallbackUsed,
			FallbackReason: strings.TrimSpace(fallbackReason),
			DurationMs:     time.Since(start).Milliseconds(),
		},
	}
}

func buildHeuristicCandidate(order api.Order, feedback string) (string, []string) {
	base := strings.TrimSpace(order.Prompt)
	lowerBase := strings.ToLower(base)

	var additions []string

	if feedback != "" {
		fbLine := "- Owner guardrail: " + feedback
		if !strings.Contains(lowerBase, strings.ToLower(feedback)) {
			additions = append(additions, fbLine)
		}
	}

	rubricAdded := 0

	for _, item := range order.Rubric {
		if rubricAdded >= 2 {
			break
		}

		name := strings.TrimSpace(item.Name)
		if name == "" || containsSignificantOverlap(lowerBase, name) {
			continue
		}

		additions = append(additions, "- Rubric check: "+name)
		rubricAdded++
	}

	if len(additions) == 0 {
		defaultRule := "- Verification guardrail: cite exact inputs, edge cases, and pass/fail checks before finishing."
		if !strings.Contains(lowerBase, "verification guardrail") {
			additions = append(additions, defaultRule)
		}
	}

	if len(additions) == 0 {
		return base, additions
	}

	if base == "" {
		return strings.Join(additions, "\n"), additions
	}

	return base + "\n" + strings.Join(additions, "\n"), additions
}

func buildHeuristicRationale(added []string, feedback, passRate string, totalTests int) string {
	parts := []string{"Offline heuristic evaluation refined prompt guardrails while preserving all template variables."}

	if feedback != "" {
		parts = append(parts, "Incorporated latest owner feedback.")
	}

	if len(added) > 0 {
		parts = append(parts, fmt.Sprintf("Added %d explicit checklist guardrail(s).", len(added)))
	}

	if totalTests > 0 {
		parts = append(parts, fmt.Sprintf("Projected golden-test pass rate: %s.", passRate))
	}

	return strings.Join(parts, " ")
}

func evaluateGoldenStatuses(
	order api.Order,
	candPrompt string,
	llmResults []struct {
		ID         string `json:"id"`
		CandStatus string `json:"cand_status"`
	},
) map[string]string {
	llmMap := make(map[string]string, len(llmResults))
	for _, r := range llmResults {
		st, err := normalizeGoldenStatus(r.CandStatus)
		if err == nil && st != "" && strings.TrimSpace(r.ID) != "" {
			llmMap[strings.TrimSpace(r.ID)] = st
		}
	}

	out := make(map[string]string, len(order.GoldenTests))
	lowerCand := strings.ToLower(candPrompt)

	for _, gt := range order.GoldenTests {
		if st, ok := llmMap[gt.ID]; ok {
			out[gt.ID] = st

			continue
		}

		if gt.ProdStatus == StatusPass || strings.TrimSpace(candPrompt) != "" && (containsSignificantOverlap(lowerCand, gt.Expected) || len(candPrompt) > len(order.Prompt)) {
			out[gt.ID] = StatusPass
		} else {
			out[gt.ID] = StatusFail
		}
	}

	return out
}

func computePassRateFromMap(tests []api.OrderGoldenTest, statuses map[string]string) string {
	if len(tests) == 0 {
		return "0/0"
	}

	passed := 0

	for _, gt := range tests {
		if statuses[gt.ID] == StatusPass {
			passed++
		}
	}

	return fmt.Sprintf("%d/%d", passed, len(tests))
}

func computeHeuristicScore(order api.Order, candPrompt string, statuses map[string]string) int {
	base := order.Score
	if base <= 0 {
		base = 75
	}

	if len(order.GoldenTests) == 0 {
		if strings.TrimSpace(candPrompt) != strings.TrimSpace(order.Prompt) {
			return min(98, max(base+4, 80))
		}

		return min(98, base)
	}

	passed := 0

	for _, gt := range order.GoldenTests {
		if statuses[gt.ID] == StatusPass {
			passed++
		}
	}

	ratioScore := (passed * 100) / len(order.GoldenTests)
	blended := (base + ratioScore) / 2

	if passed == len(order.GoldenTests) {
		return min(99, max(blended+5, base+3))
	}

	return max(min(99, blended), 1)
}

func containsSignificantOverlap(haystackLower, needle string) bool {
	words := strings.Fields(strings.ToLower(needle))
	matches := 0
	checked := 0

	for _, w := range words {
		clean := strings.Trim(w, ".,:;!?\"'`()[]{}")
		if len(clean) < 4 {
			continue
		}

		checked++

		if strings.Contains(haystackLower, clean) {
			matches++
		}
	}

	if checked == 0 {
		return false
	}

	return matches*2 >= checked
}

func buildEvalPrompts(order api.Order, feedback string) (systemPrompt, userPrompt string) {
	systemPrompt = "You are a prompt-engineering evaluator. Improve the user's prompt template against its rubric, golden tests, and owner feedback. " +
		"Preserve every {{variable}} placeholder verbatim. " +
		"Respond with ONLY a JSON object: " +
		`{"candidate_prompt":"...","rationale":"...","candidate_score":0-100,"golden_results":[{"id":"...","cand_status":"PASS|FAIL"}]}.`

	var sb strings.Builder
	sb.WriteString("Order: ")
	sb.WriteString(order.Name)
	sb.WriteString("\nVersion: ")
	sb.WriteString(order.Version)
	sb.WriteString("\nCurrent Prompt:\n")
	sb.WriteString(order.Prompt)
	sb.WriteString("\n")

	if len(order.Rubric) > 0 {
		sb.WriteString("\nRubric:\n")

		for _, r := range order.Rubric {
			fmt.Fprintf(&sb, "- %s (weight %d)\n", r.Name, r.Weight)
		}
	}

	if len(order.GoldenTests) > 0 {
		sb.WriteString("\nGolden Tests:\n")

		for _, gt := range order.GoldenTests {
			fmt.Fprintf(&sb, "- [%s] input=%q expected=%q prod=%s\n", gt.ID, gt.Input, gt.Expected, gt.ProdStatus)
		}
	}

	if feedback != "" {
		sb.WriteString("\nOwner Feedback:\n")
		sb.WriteString(feedback)
		sb.WriteString("\n")
	} else if len(order.Pipeline.FeedbackLog) > 0 {
		sb.WriteString("\nRecent Owner Feedback:\n")
		sb.WriteString(order.Pipeline.FeedbackLog[0].Text)
		sb.WriteString("\n")
	}

	return systemPrompt, sb.String()
}

func parseLLMEvalOutput(raw string) (llmEvalResponse, error) {
	cleaned := extractJSONBlock(raw)
	if cleaned == "" {
		return llmEvalResponse{}, errors.New("empty LLM output")
	}

	var parsed llmEvalResponse
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return llmEvalResponse{}, fmt.Errorf("decode LLM JSON: %w", err)
	}

	if strings.TrimSpace(parsed.CandidatePrompt) == "" {
		return llmEvalResponse{}, errors.New("LLM response missing candidate_prompt")
	}

	return parsed, nil
}

func extractJSONBlock(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}

	if strings.HasPrefix(s, "```") {
		if idx := strings.Index(s, "\n"); idx >= 0 {
			s = s[idx+1:]
		}

		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}

		s = strings.TrimSpace(s)
	}

	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')

	if start >= 0 && end > start {
		return strings.TrimSpace(s[start : end+1])
	}

	return s
}

func summarizeError(err error) string {
	if err == nil {
		return ""
	}

	msg := strings.TrimSpace(err.Error())
	if len(msg) > 200 {
		return truncateBytes(msg, 200)
	}

	return msg
}
