// Package domain implements the isolated Orders bounded context: validation,
// payload caps, legacy camelCase import normalization, deterministic and
// LLM-backed improvement evaluation, pure promotion/rejection decisions, and
// atomic 0600 JSON persistence (ADR 0020).
package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/oklog/ulid/v2"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Sentinel errors returned by Orders domain operations.
var (
	ErrNotFound             = errors.New("orders: order not found")
	ErrConflict             = errors.New("orders: conflict")
	ErrValidation           = errors.New("orders: validation error")
	ErrProviderUnconfigured = errors.New("orders: no AI provider configured")
	ErrProviderConfig       = errors.New("orders: provider configuration or authentication error")
	ErrProviderFailed       = errors.New("orders: AI provider evaluation failed")
)

// Payload size and count limits enforced on all Order write and import paths.
const (
	MaxOrders             = 200
	MaxNameRunes          = 120
	MaxMetaRunes          = 120
	MaxPromptBytes        = 65536
	MaxRationaleBytes     = 4096
	MaxFeedbackBytes      = 4096
	MaxTags               = 20
	MaxTagRunes           = 48
	MaxRubricItems        = 30
	MaxRubricNameRunes    = 200
	MaxGoldenTests        = 100
	MaxGoldenFieldBytes   = 4096
	MaxHistory            = 100
	MaxHistoryVerRunes    = 32
	MaxHistoryNoteRunes   = 500
	MaxFeedbackLog        = 100
	MaxFeedbackEntryBytes = 2000
)

// Evaluation modes, golden-test statuses, and owner decision actions.
const (
	ModeAuto      = "auto"
	ModeAI        = "ai"
	ModeHeuristic = "heuristic"

	StatusPass = "PASS"
	StatusFail = "FAIL"

	ActionPromote = "promote"
	ActionReject  = "reject"
)

const (
	reservedOrderID = "import"
	jsonNull        = "null"
)

func isEmptyJSON(raw json.RawMessage) bool {
	return len(raw) == 0 || string(raw) == jsonNull
}

var (
	orderIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,63}$`)
	versionPattern = regexp.MustCompile(`^v(\d+)$`)
	rcVerPattern   = regexp.MustCompile(`^v(\d+)-rc(\d+)$`)
)

// GenerateID returns a new lowercase ULID-backed Order identifier.
func GenerateID() string {
	return "ord-" + strings.ToLower(ulid.Make().String())
}

// ValidateID checks that id matches the canonical slug pattern and is not reserved.
func ValidateID(id string) error {
	if id == reservedOrderID {
		return fmt.Errorf("%w: reserved order id %q", ErrValidation, id)
	}

	if !orderIDPattern.MatchString(id) {
		return fmt.Errorf("%w: invalid order id %q", ErrValidation, id)
	}

	return nil
}

// ValidateOrder normalizes and validates every field and cap on o.
func ValidateOrder(o *api.Order, clampStage bool) error {
	if err := ValidateID(o.ID); err != nil {
		return err
	}

	return validateOrderBody(o, clampStage)
}

func validateOrderBody(o *api.Order, clampStage bool) error {
	if err := validateOrderScalars(o); err != nil {
		return err
	}

	if err := validateOrderCollections(o); err != nil {
		return err
	}

	return normalizePipeline(&o.Pipeline, clampStage)
}

func validateOrderScalars(o *api.Order) error {
	o.Name = strings.TrimSpace(o.Name)
	if o.Name == "" {
		return fmt.Errorf("%w: missing name", ErrValidation)
	}

	if utf8.RuneCountInString(o.Name) > MaxNameRunes {
		return fmt.Errorf("%w: name exceeds %d characters", ErrValidation, MaxNameRunes)
	}

	o.Role = strings.TrimSpace(o.Role)
	o.Model = strings.TrimSpace(o.Model)
	o.Version = strings.TrimSpace(o.Version)
	o.PassRate = strings.TrimSpace(o.PassRate)

	if utf8.RuneCountInString(o.Role) > MaxMetaRunes ||
		utf8.RuneCountInString(o.Model) > MaxMetaRunes ||
		utf8.RuneCountInString(o.Version) > MaxMetaRunes {
		return fmt.Errorf("%w: role, model, and version must be <= %d characters", ErrValidation, MaxMetaRunes)
	}

	if len(o.Prompt) > MaxPromptBytes {
		return fmt.Errorf("%w: prompt exceeds %d bytes", ErrValidation, MaxPromptBytes)
	}

	if o.Score < 0 || o.Score > 100 {
		return fmt.Errorf("%w: score must be between 0 and 100", ErrValidation)
	}

	return nil
}

func validateOrderCollections(o *api.Order) error {
	tags, err := normalizeTags(o.Tags)
	if err != nil {
		return err
	}

	o.Tags = tags

	rubric, err := normalizeRubric(o.Rubric)
	if err != nil {
		return err
	}

	o.Rubric = rubric

	tests, err := normalizeGoldenTests(o.GoldenTests)
	if err != nil {
		return err
	}

	o.GoldenTests = tests

	history, err := normalizeHistory(o.History)
	if err != nil {
		return err
	}

	o.History = history

	return nil
}

func normalizeTags(tags []string) ([]string, error) {
	if len(tags) > MaxTags {
		return nil, fmt.Errorf("%w: tags exceeds %d items", ErrValidation, MaxTags)
	}

	out := make([]string, 0, len(tags))
	seen := make(map[string]struct{}, len(tags))

	for _, raw := range tags {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			continue
		}

		if utf8.RuneCountInString(tag) > MaxTagRunes {
			return nil, fmt.Errorf("%w: tag exceeds %d characters", ErrValidation, MaxTagRunes)
		}

		if _, exists := seen[tag]; exists {
			continue
		}

		seen[tag] = struct{}{}
		out = append(out, tag)
	}

	return out, nil
}

func normalizeRubric(items []api.OrderRubricItem) ([]api.OrderRubricItem, error) {
	if len(items) > MaxRubricItems {
		return nil, fmt.Errorf("%w: rubric exceeds %d items", ErrValidation, MaxRubricItems)
	}

	out := make([]api.OrderRubricItem, 0, len(items))

	for _, it := range items {
		name := strings.TrimSpace(it.Name)
		if name == "" {
			return nil, fmt.Errorf("%w: rubric item name is required", ErrValidation)
		}

		if utf8.RuneCountInString(name) > MaxRubricNameRunes {
			return nil, fmt.Errorf("%w: rubric item name exceeds %d characters", ErrValidation, MaxRubricNameRunes)
		}

		if it.Weight < 0 || it.Weight > 100 {
			return nil, fmt.Errorf("%w: rubric item weight must be between 0 and 100", ErrValidation)
		}

		out = append(out, api.OrderRubricItem{Name: name, Weight: it.Weight})
	}

	return out, nil
}

func normalizeGoldenTests(items []api.OrderGoldenTest) ([]api.OrderGoldenTest, error) {
	if len(items) > MaxGoldenTests {
		return nil, fmt.Errorf("%w: golden_tests exceeds %d items", ErrValidation, MaxGoldenTests)
	}

	out := make([]api.OrderGoldenTest, 0, len(items))

	for i, it := range items {
		id := strings.TrimSpace(it.ID)
		if id == "" {
			id = fmt.Sprintf("gt-%d", i+1)
		}

		if len(it.Input) > MaxGoldenFieldBytes || len(it.Expected) > MaxGoldenFieldBytes {
			return nil, fmt.Errorf("%w: golden test input/expected exceeds %d bytes", ErrValidation, MaxGoldenFieldBytes)
		}

		prod, err := normalizeGoldenStatus(it.ProdStatus)
		if err != nil {
			return nil, err
		}

		cand, err := normalizeGoldenStatus(it.CandStatus)
		if err != nil {
			return nil, err
		}

		out = append(out, api.OrderGoldenTest{
			ID:         id,
			Input:      it.Input,
			Expected:   it.Expected,
			ProdStatus: prod,
			CandStatus: cand,
		})
	}

	return out, nil
}

func normalizeGoldenStatus(s string) (string, error) {
	trimmed := strings.TrimSpace(s)
	switch trimmed {
	case "", StatusPass, StatusFail:
		return trimmed, nil
	default:
		return "", fmt.Errorf("%w: invalid golden test status %q", ErrValidation, s)
	}
}

func normalizeHistory(items []api.OrderHistoryEntry) ([]api.OrderHistoryEntry, error) {
	if len(items) > MaxHistory {
		return nil, fmt.Errorf("%w: history exceeds %d entries", ErrValidation, MaxHistory)
	}

	out := make([]api.OrderHistoryEntry, 0, len(items))

	for _, it := range items {
		ver := strings.TrimSpace(it.Ver)
		note := strings.TrimSpace(it.Note)

		if utf8.RuneCountInString(ver) > MaxHistoryVerRunes {
			return nil, fmt.Errorf("%w: history ver exceeds %d characters", ErrValidation, MaxHistoryVerRunes)
		}

		if utf8.RuneCountInString(note) > MaxHistoryNoteRunes {
			return nil, fmt.Errorf("%w: history note exceeds %d characters", ErrValidation, MaxHistoryNoteRunes)
		}

		if it.Score < 0 || it.Score > 100 {
			return nil, fmt.Errorf("%w: history score must be between 0 and 100", ErrValidation)
		}

		out = append(out, api.OrderHistoryEntry{
			Ver:   ver,
			Score: it.Score,
			Note:  note,
			At:    strings.TrimSpace(it.At),
		})
	}

	return out, nil
}

func normalizePipeline(p *api.OrderPipeline, clampStage bool) error {
	if clampStage {
		if p.Stage < 1 {
			p.Stage = 1
		}

		if p.Stage > 4 {
			p.Stage = 4
		}
	} else if p.Stage < 1 || p.Stage > 4 {
		return fmt.Errorf("%w: pipeline.stage must be between 1 and 4", ErrValidation)
	}

	if p.CandidateScore < 0 || p.CandidateScore > 100 {
		return fmt.Errorf("%w: pipeline.candidate_score must be between 0 and 100", ErrValidation)
	}

	if len(p.CandidatePrompt) > MaxPromptBytes {
		return fmt.Errorf("%w: pipeline.candidate_prompt exceeds %d bytes", ErrValidation, MaxPromptBytes)
	}

	p.Rationale = strings.TrimSpace(p.Rationale)
	if len(p.Rationale) > MaxRationaleBytes {
		return fmt.Errorf("%w: pipeline.rationale exceeds %d bytes", ErrValidation, MaxRationaleBytes)
	}

	if len(p.FeedbackLog) > MaxFeedbackLog {
		return fmt.Errorf("%w: pipeline.feedback_log exceeds %d entries", ErrValidation, MaxFeedbackLog)
	}

	logEntries := make([]api.OrderFeedbackEntry, 0, len(p.FeedbackLog))

	for _, entry := range p.FeedbackLog {
		text := strings.TrimSpace(entry.Text)
		if len(text) > MaxFeedbackEntryBytes {
			return fmt.Errorf("%w: feedback_log entry exceeds %d bytes", ErrValidation, MaxFeedbackEntryBytes)
		}

		logEntries = append(logEntries, api.OrderFeedbackEntry{
			Text: text,
			At:   strings.TrimSpace(entry.At),
		})
	}

	p.FeedbackLog = logEntries

	return nil
}

// CloneOrder returns a deep copy of o so callers cannot mutate store internals.
func CloneOrder(o api.Order) api.Order {
	cp := o
	cp.Tags = append([]string{}, o.Tags...)
	cp.Rubric = append([]api.OrderRubricItem{}, o.Rubric...)
	cp.History = append([]api.OrderHistoryEntry{}, o.History...)
	cp.GoldenTests = append([]api.OrderGoldenTest{}, o.GoldenTests...)
	cp.Pipeline.FeedbackLog = append([]api.OrderFeedbackEntry{}, o.Pipeline.FeedbackLog...)

	return cp
}

// DecidePromote promotes a stage-4 candidate into production (pure transition,
// zero I/O). Returns ErrConflict if the candidate is not ready for sign-off.
func DecidePromote(order api.Order, now time.Time) (api.Order, error) {
	if order.Pipeline.Stage < 4 || strings.TrimSpace(order.Pipeline.CandidatePrompt) == "" {
		return api.Order{}, fmt.Errorf("%w: order has no stage-4 candidate ready to promote", ErrConflict)
	}

	next := CloneOrder(order)
	ts := now.UTC().Format(time.RFC3339)
	promotedVer := nextMajorVersion(next.Version)
	candVer := strings.TrimSpace(next.Pipeline.CandidateVer)

	next.Version = promotedVer
	next.Prompt = next.Pipeline.CandidatePrompt
	next.Score = next.Pipeline.CandidateScore

	if strings.TrimSpace(next.Pipeline.CandidatePassRate) != "" {
		next.PassRate = strings.TrimSpace(next.Pipeline.CandidatePassRate)
	}

	for i := range next.GoldenTests {
		if next.GoldenTests[i].CandStatus != "" {
			next.GoldenTests[i].ProdStatus = next.GoldenTests[i].CandStatus
		}
	}

	note := "Promoted candidate"
	if candVer != "" {
		note = "Promoted " + candVer
	}

	if rat := strings.TrimSpace(next.Pipeline.Rationale); rat != "" {
		note = truncateRunes(note+": "+rat, MaxHistoryNoteRunes)
	}

	entry := api.OrderHistoryEntry{
		Ver:   promotedVer,
		Score: next.Score,
		Note:  note,
		At:    ts,
	}

	next.History = prependHistory(next.History, entry)
	next.Pipeline.Stage = 1
	next.Pipeline.CandidateVer = nextCandidateVersion(promotedVer, "")
	next.Pipeline.CandidatePrompt = next.Prompt
	next.Pipeline.CandidateScore = next.Score
	next.Pipeline.CandidatePassRate = next.PassRate
	next.Pipeline.Rationale = ""
	next.UpdatedAt = ts

	return next, nil
}

// DecideReject records optional owner feedback and moves the pipeline back to
// stage 2 without modifying production fields (pure transition, zero I/O).
func DecideReject(order api.Order, feedback string, now time.Time) (api.Order, error) {
	trimmed := strings.TrimSpace(feedback)
	if len(trimmed) > MaxFeedbackBytes {
		return api.Order{}, fmt.Errorf("%w: feedback exceeds %d bytes", ErrValidation, MaxFeedbackBytes)
	}

	next := CloneOrder(order)
	ts := now.UTC().Format(time.RFC3339)

	if trimmed != "" {
		entry := api.OrderFeedbackEntry{
			Text: truncateBytes(trimmed, MaxFeedbackEntryBytes),
			At:   ts,
		}
		next.Pipeline.FeedbackLog = prependFeedback(next.Pipeline.FeedbackLog, entry)
	}

	next.Pipeline.Stage = 2
	next.UpdatedAt = ts

	return next, nil
}

func prependHistory(list []api.OrderHistoryEntry, entry api.OrderHistoryEntry) []api.OrderHistoryEntry {
	out := make([]api.OrderHistoryEntry, 0, min(len(list)+1, MaxHistory))
	out = append(out, entry)

	for _, item := range list {
		if len(out) >= MaxHistory {
			break
		}

		out = append(out, item)
	}

	return out
}

func prependFeedback(list []api.OrderFeedbackEntry, entry api.OrderFeedbackEntry) []api.OrderFeedbackEntry {
	out := make([]api.OrderFeedbackEntry, 0, min(len(list)+1, MaxFeedbackLog))
	out = append(out, entry)

	for _, item := range list {
		if len(out) >= MaxFeedbackLog {
			break
		}

		out = append(out, item)
	}

	return out
}

func nextMajorVersion(ver string) string {
	m := versionPattern.FindStringSubmatch(strings.TrimSpace(ver))
	if len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n >= 0 {
			return fmt.Sprintf("v%d", n+1)
		}
	}

	return "v2"
}

func nextCandidateVersion(prodVer, prevCandVer string) string {
	targetMajor := nextMajorVersion(prodVer)

	m := rcVerPattern.FindStringSubmatch(strings.TrimSpace(prevCandVer))
	if len(m) == 3 && ("v"+m[1]) == targetMajor {
		if rc, err := strconv.Atoi(m[2]); err == nil && rc >= 1 {
			return fmt.Sprintf("%s-rc%d", targetMajor, rc+1)
		}
	}

	return targetMajor + "-rc1"
}

func computePassRate(tests []api.OrderGoldenTest, useCand bool) string {
	if len(tests) == 0 {
		return "0/0"
	}

	passed := 0

	for _, gt := range tests {
		status := gt.ProdStatus
		if useCand {
			status = gt.CandStatus
		}

		if status == StatusPass {
			passed++
		}
	}

	return fmt.Sprintf("%d/%d", passed, len(tests))
}

func truncateRunes(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}

	runes := []rune(s)

	return string(runes[:maxRunes])
}

func truncateBytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}

	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}

	return s[:cut]
}

// ParseImportOrder parses a single raw JSON order from POST /v1/orders/import,
// tolerating both canonical snake_case and legacy browser camelCase fields.
// Returns the parsed order, extracted ID (for skipped reporting), and any error.
func ParseImportOrder(raw json.RawMessage, now time.Time) (api.Order, string, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return api.Order{}, "", fmt.Errorf("%w: malformed JSON object", ErrValidation)
	}

	rawID := strings.TrimSpace(firstStringField(fields, "id"))

	ord, err := decodeImportOrderFields(rawID, fields, now)
	if err != nil {
		return api.Order{}, rawID, err
	}

	if rawID != "" {
		if err := ValidateOrder(&ord, true); err != nil {
			return api.Order{}, rawID, err
		}

		return ord, ord.ID, nil
	}

	if err := validateOrderBody(&ord, true); err != nil {
		return api.Order{}, "", err
	}

	ord.ID = GenerateID()

	return ord, ord.ID, nil
}

func decodeImportOrderFields(id string, fields map[string]json.RawMessage, now time.Time) (api.Order, error) {
	ts := now.UTC().Format(time.RFC3339)

	tags, err := parseStringSliceField(fields, "tags")
	if err != nil {
		return api.Order{}, err
	}

	rubric, err := parseImportRubric(fields["rubric"])
	if err != nil {
		return api.Order{}, err
	}

	history, err := parseImportHistory(fields["history"])
	if err != nil {
		return api.Order{}, err
	}

	tests, err := parseImportGoldenTests(firstRawField(fields, "golden_tests", "goldenTests"))
	if err != nil {
		return api.Order{}, err
	}

	ver := strings.TrimSpace(firstStringField(fields, "version"))
	if ver == "" {
		ver = "v1"
	}

	score := firstIntField(fields, 80, "score")
	prompt := firstStringField(fields, "prompt")

	passRate := strings.TrimSpace(firstStringField(fields, "pass_rate", "passRate"))
	if passRate == "" {
		passRate = computePassRate(tests, false)
	}

	pipe, err := parseImportPipeline(firstRawField(fields, "pipeline"), ver, score, passRate, prompt)
	if err != nil {
		return api.Order{}, err
	}

	createdAt := strings.TrimSpace(firstStringField(fields, "created_at", "createdAt"))
	if createdAt == "" {
		createdAt = ts
	}

	updatedAt := strings.TrimSpace(firstStringField(fields, "updated_at", "updatedAt"))
	if updatedAt == "" {
		updatedAt = createdAt
	}

	return api.Order{
		ID:          id,
		Name:        firstStringField(fields, "name"),
		Role:        firstStringField(fields, "role"),
		Tags:        tags,
		Version:     ver,
		Score:       score,
		PassRate:    passRate,
		Model:       firstStringField(fields, "model"),
		Prompt:      prompt,
		Rubric:      rubric,
		History:     history,
		Pipeline:    pipe,
		GoldenTests: tests,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}

func parseImportRubric(raw json.RawMessage) ([]api.OrderRubricItem, error) {
	if isEmptyJSON(raw) {
		return []api.OrderRubricItem{}, nil
	}

	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("%w: invalid rubric array", ErrValidation)
	}

	out := make([]api.OrderRubricItem, 0, len(items))

	for _, item := range items {
		var str string
		if err := json.Unmarshal(item, &str); err == nil {
			if strings.TrimSpace(str) != "" {
				out = append(out, api.OrderRubricItem{Name: strings.TrimSpace(str), Weight: 0})
			}

			continue
		}

		var obj api.OrderRubricItem
		if err := json.Unmarshal(item, &obj); err != nil {
			return nil, fmt.Errorf("%w: invalid rubric item", ErrValidation)
		}

		out = append(out, obj)
	}

	return out, nil
}

func parseImportHistory(raw json.RawMessage) ([]api.OrderHistoryEntry, error) {
	if isEmptyJSON(raw) {
		return []api.OrderHistoryEntry{}, nil
	}

	var out []api.OrderHistoryEntry
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("%w: invalid history array", ErrValidation)
	}

	return out, nil
}

func parseImportGoldenTests(raw json.RawMessage) ([]api.OrderGoldenTest, error) {
	if isEmptyJSON(raw) {
		return []api.OrderGoldenTest{}, nil
	}

	var items []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("%w: invalid golden_tests array", ErrValidation)
	}

	out := make([]api.OrderGoldenTest, 0, len(items))

	for _, m := range items {
		out = append(out, api.OrderGoldenTest{
			ID:         firstStringField(m, "id"),
			Input:      firstStringField(m, "input"),
			Expected:   firstStringField(m, "expected"),
			ProdStatus: firstStringField(m, "prod_status", "prodStatus"),
			CandStatus: firstStringField(m, "cand_status", "candStatus"),
		})
	}

	return out, nil
}

func parseImportPipeline(raw json.RawMessage, prodVer string, prodScore int, prodPassRate, prodPrompt string) (api.OrderPipeline, error) {
	base := api.OrderPipeline{
		Stage:             1,
		CandidateVer:      nextCandidateVersion(prodVer, ""),
		CandidateScore:    min(99, prodScore+5),
		CandidatePassRate: prodPassRate,
		CandidatePrompt:   prodPrompt,
		FeedbackLog:       []api.OrderFeedbackEntry{},
	}

	if isEmptyJSON(raw) {
		return base, nil
	}

	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return api.OrderPipeline{}, fmt.Errorf("%w: invalid pipeline object", ErrValidation)
	}

	base.Stage = firstIntField(m, 1, "stage", "current_stage", "currentStage")

	if cv := strings.TrimSpace(firstStringField(m, "candidate_ver", "candidateVer", "candidate_version", "candidateVersion", "target_version", "targetVersion")); cv != "" {
		base.CandidateVer = cv
	}

	base.CandidateScore = firstIntField(m, base.CandidateScore, "candidate_score", "candidateScore")

	if cpr := strings.TrimSpace(firstStringField(m, "candidate_pass_rate", "candidatePassRate")); cpr != "" {
		base.CandidatePassRate = cpr
	}

	base.Rationale = firstStringField(m, "rationale")

	if cp := firstStringField(m, "candidate_prompt", "candidatePrompt"); cp != "" {
		base.CandidatePrompt = cp
	}

	base.LastRunMode = firstStringField(m, "last_run_mode", "lastRunMode")
	base.LastRunProvider = firstStringField(m, "last_run_provider", "lastRunProvider")
	base.LastRunModel = firstStringField(m, "last_run_model", "lastRunModel")
	base.LastRunAt = firstStringField(m, "last_run_at", "lastRunAt")
	base.FallbackReason = firstStringField(m, "fallback_reason", "fallbackReason")

	fbLog, err := parseImportFeedbackLog(firstRawField(m, "feedback_log", "feedbackLog"))
	if err != nil {
		return api.OrderPipeline{}, err
	}

	base.FeedbackLog = fbLog

	return base, nil
}

func parseImportFeedbackLog(raw json.RawMessage) ([]api.OrderFeedbackEntry, error) {
	if isEmptyJSON(raw) {
		return []api.OrderFeedbackEntry{}, nil
	}

	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("%w: invalid feedback_log array", ErrValidation)
	}

	out := make([]api.OrderFeedbackEntry, 0, len(items))

	for _, item := range items {
		var str string
		if err := json.Unmarshal(item, &str); err == nil {
			out = append(out, api.OrderFeedbackEntry{Text: str})

			continue
		}

		var obj api.OrderFeedbackEntry
		if err := json.Unmarshal(item, &obj); err != nil {
			return nil, fmt.Errorf("%w: invalid feedback_log item", ErrValidation)
		}

		out = append(out, obj)
	}

	return out, nil
}

func parseStringSliceField(m map[string]json.RawMessage, key string) ([]string, error) {
	raw, ok := m[key]
	if !ok || isEmptyJSON(raw) {
		return []string{}, nil
	}

	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("%w: invalid %s array", ErrValidation, key)
	}

	return out, nil
}

func firstRawField(m map[string]json.RawMessage, keys ...string) json.RawMessage {
	for _, k := range keys {
		if raw, ok := m[k]; ok && !isEmptyJSON(raw) {
			return raw
		}
	}

	return nil
}

func firstStringField(m map[string]json.RawMessage, keys ...string) string {
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || isEmptyJSON(raw) {
			continue
		}

		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			return s
		}
	}

	return ""
}

func firstIntField(m map[string]json.RawMessage, fallback int, keys ...string) int {
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || isEmptyJSON(raw) {
			continue
		}

		var n int
		if err := json.Unmarshal(raw, &n); err == nil {
			return n
		}
	}

	return fallback
}
