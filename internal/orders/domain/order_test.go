package domain_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

const testGoldenID = "gt-1"

type fakeCompleter struct {
	output   string
	provider string
	model    string
	err      error
	calls    int
}

func (f *fakeCompleter) Complete(_ context.Context, _, _, _, _ string) (string, string, string, error) {
	f.calls++

	return f.output, f.provider, f.model, f.err
}

func openTempStore(t *testing.T) (*domain.Store, string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "orders.json")

	store, err := domain.OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	return store, path
}

func TestOrdersStore_FreshEmptyAndAtomicPersistence(t *testing.T) {
	t.Parallel()

	store, path := openTempStore(t)

	orders, initialized := store.List()
	if initialized || len(orders) != 0 {
		t.Fatalf("fresh store = (init=%v, len=%d), want (false, 0)", initialized, len(orders))
	}

	created, err := store.Create(api.CreateOrderRequest{
		Name:   "Spec Architect",
		Role:   "Architect",
		Model:  "claude-sonnet-4",
		Tags:   []string{"spec-flow", "adr", "spec-flow"},
		Prompt: "Draft an ADR for {{project}}.",
		Rubric: []api.OrderRubricItem{{Name: "Cites file paths", Weight: 50}},
		GoldenTests: []api.OrderGoldenTest{
			{ID: testGoldenID, Input: "New API", Expected: "Lists status codes", ProdStatus: domain.StatusPass},
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if !strings.HasPrefix(created.ID, "ord-") || len(created.Tags) != 2 {
		t.Fatalf("created id/tags mismatch: id=%q tags=%v", created.ID, created.Tags)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat orders.json: %v", err)
	}

	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("orders.json mode = %04o, want 0600", perm)
	}

	reopened, err := domain.OpenStore(path)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}

	gotOrders, gotInit := reopened.List()
	if !gotInit || len(gotOrders) != 1 || gotOrders[0].ID != created.ID {
		t.Fatalf("reopened List = (init=%v, len=%d), want (true, 1)", gotInit, len(gotOrders))
	}
}

func TestOrdersStore_PartialUpdateAndExplicitClear(t *testing.T) {
	t.Parallel()

	store, _ := openTempStore(t)

	created, err := store.Create(api.CreateOrderRequest{
		ID:     "ord-partial",
		Name:   "Spec Architect",
		Role:   "Architect",
		Tags:   []string{"spec-flow"},
		Prompt: "Initial prompt",
		GoldenTests: []api.OrderGoldenTest{
			{ID: testGoldenID, Input: "i1", Expected: "e1", ProdStatus: domain.StatusPass},
			{ID: "gt-2", Input: "i2", Expected: "e2", ProdStatus: domain.StatusFail},
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	newPrompt := "Updated prompt"

	updated, err := store.Update(created.ID, api.UpdateOrderRequest{Prompt: &newPrompt})
	if err != nil {
		t.Fatalf("Update prompt only: %v", err)
	}

	if updated.Prompt != newPrompt || updated.Name != "Spec Architect" || len(updated.Tags) != 1 || len(updated.GoldenTests) != 2 {
		t.Fatalf("partial update mutated unspecified fields: %+v", updated)
	}

	emptyTags := []string{}
	emptyTests := []api.OrderGoldenTest{}

	cleared, err := store.Update(created.ID, api.UpdateOrderRequest{
		Tags:        &emptyTags,
		GoldenTests: &emptyTests,
	})
	if err != nil {
		t.Fatalf("Update clear slices: %v", err)
	}

	if len(cleared.Tags) != 0 || len(cleared.GoldenTests) != 0 {
		t.Fatalf("explicit empty slices did not clear: tags=%v tests=%v", cleared.Tags, cleared.GoldenTests)
	}
}

func legacyCamelCasePayload() []json.RawMessage {
	return []json.RawMessage{
		json.RawMessage(`{
			"id": "ord-spec-architect",
			"name": "My Edited Architect",
			"role": "Architect",
			"version": "v5",
			"score": 95,
			"passRate": "9/10",
			"prompt": "User custom prompt for {{project}}",
			"rubric": ["Legacy string criterion", {"name": "Weighted item", "weight": 40}],
			"pipeline": {
				"stage": 4,
				"candidateVer": "v6-rc1",
				"candidateScore": 98,
				"candidatePassRate": "10/10",
				"candidatePrompt": "Candidate custom prompt",
				"feedbackLog": [{"text": "Keep concise", "at": "2026-12-18T10:00:00Z"}]
			},
			"goldenTests": [
				{"id": "gt-1", "input": "in", "expected": "ex", "prodStatus": "FAIL", "candStatus": "PASS"}
			]
		}`),
		json.RawMessage(`{"id": "ord-bad", "name": ""}`),
		json.RawMessage(`{broken json`),
	}
}

func assertImportedArchitect(t *testing.T, got api.Order) {
	t.Helper()

	if got.Name != "My Edited Architect" || got.PassRate != "9/10" {
		t.Fatalf("legacy scalar mismatch: %+v", got)
	}

	if len(got.Rubric) != 2 || got.Rubric[0].Name != "Legacy string criterion" {
		t.Fatalf("legacy rubric mismatch: %+v", got.Rubric)
	}

	if got.Pipeline.CandidateVer != "v6-rc1" || got.Pipeline.CandidatePassRate != "10/10" || len(got.Pipeline.FeedbackLog) != 1 {
		t.Fatalf("pipeline camelCase mismatch: %+v", got.Pipeline)
	}

	if len(got.GoldenTests) != 1 || got.GoldenTests[0].ProdStatus != domain.StatusFail || got.GoldenTests[0].CandStatus != domain.StatusPass {
		t.Fatalf("goldenTests camelCase mismatch: %+v", got.GoldenTests)
	}
}

func TestOrdersStore_ImportLegacyCamelCase(t *testing.T) {
	t.Parallel()

	store, _ := openTempStore(t)

	res, err := store.Import(legacyCamelCasePayload(), false)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}

	if res.Imported != 1 || len(res.Skipped) != 2 || res.Seeded || !res.Initialized {
		t.Fatalf("Import result = %+v, want imported=1 skipped=2 seeded=false initialized=true", res)
	}

	got, ok := store.Get("ord-spec-architect")
	if !ok {
		t.Fatalf("expected imported ord-spec-architect")
	}

	assertImportedArchitect(t, got)
}

func TestOrdersStore_ImportSkippedMissingIDReportsEmpty(t *testing.T) {
	t.Parallel()

	store, _ := openTempStore(t)

	raw := []json.RawMessage{
		json.RawMessage(`{"id": "ord-bad-with-id", "name": ""}`),
		json.RawMessage(`{"name": ""}`),
		json.RawMessage(`{"tags": "not-an-array"}`),
		json.RawMessage(`{"name": "Valid Missing ID", "prompt": "Do {{task}}"}`),
	}

	res, err := store.Import(raw, false)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}

	if res.Imported != 1 || len(res.Skipped) != 3 {
		t.Fatalf("Import result = (imported=%d, skipped=%+v), want imported=1 skipped=3", res.Imported, res.Skipped)
	}

	wantSkippedIDs := []string{"ord-bad-with-id", "", ""}
	for i, wantID := range wantSkippedIDs {
		if res.Skipped[i].ID != wantID {
			t.Fatalf("skipped[%d].ID = %q, want %q (entry=%+v)", i, res.Skipped[i].ID, wantID, res.Skipped[i])
		}
	}

	if len(res.Orders) != 1 || !strings.HasPrefix(res.Orders[0].ID, "ord-") {
		t.Fatalf("valid missing-id order did not receive generated ULID: %+v", res.Orders)
	}
}

func TestOrdersStore_ImportIdempotencyAndNoResurrection(t *testing.T) {
	t.Parallel()

	store, _ := openTempStore(t)

	if _, err := store.Import(legacyCamelCasePayload(), false); err != nil {
		t.Fatalf("initial Import: %v", err)
	}

	reimportRaw := []json.RawMessage{
		json.RawMessage(`{"id": "ord-spec-architect", "name": "Stale Browser Copy", "prompt": "stale"}`),
	}

	res2, err := store.Import(reimportRaw, false)
	if err != nil {
		t.Fatalf("re-import: %v", err)
	}

	if res2.Imported != 0 || len(res2.Skipped) != 1 {
		t.Fatalf("re-import should skip colliding id: %+v", res2)
	}

	after, _ := store.Get("ord-spec-architect")
	if after.Name != "My Edited Architect" {
		t.Fatalf("re-import overwrote existing order name = %q", after.Name)
	}

	if err := store.Delete("ord-spec-architect"); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	seedRes, err := store.Import(nil, true)
	if err != nil {
		t.Fatalf("Import seed after delete: %v", err)
	}

	if seedRes.Seeded || len(seedRes.Orders) != 0 || !seedRes.Initialized {
		t.Fatalf("deleted orders resurrected: %+v", seedRes)
	}
}

func TestOrdersStore_SeedDefaultsOnceWhenUninitialized(t *testing.T) {
	t.Parallel()

	store, _ := openTempStore(t)

	res, err := store.Import(nil, true)
	if err != nil {
		t.Fatalf("seed defaults: %v", err)
	}

	if !res.Seeded || !res.Initialized || len(res.Orders) != 3 {
		t.Fatalf("seed result = (seeded=%v init=%v len=%d), want (true, true, 3)", res.Seeded, res.Initialized, len(res.Orders))
	}
}

func TestOrdersValidation_CapsAndReservedID(t *testing.T) {
	t.Parallel()

	store, _ := openTempStore(t)

	cases := []struct {
		name string
		req  api.CreateOrderRequest
	}{
		{name: "reserved import id", req: api.CreateOrderRequest{ID: "import", Name: "Bad", Prompt: "ok"}},
		{name: "uppercase id", req: api.CreateOrderRequest{ID: "Ord-Bad", Name: "Bad", Prompt: "ok"}},
		{name: "empty name", req: api.CreateOrderRequest{Name: "   ", Prompt: "ok"}},
		{name: "oversized prompt", req: api.CreateOrderRequest{Name: "Big", Prompt: strings.Repeat("a", domain.MaxPromptBytes+1)}},
		{name: "too many tags", req: api.CreateOrderRequest{Name: "Tags", Prompt: "ok", Tags: make([]string, domain.MaxTags+1)}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, err := store.Create(tc.req); !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("Create(%s) err = %v, want ErrValidation", tc.name, err)
			}
		})
	}
}

func sampleStage4Order() api.Order {
	return api.Order{
		ID:       "ord-dec",
		Name:     "Architect",
		Version:  "v3",
		Score:    88,
		PassRate: "1/2",
		Prompt:   "Old prompt",
		Pipeline: api.OrderPipeline{
			Stage:             4,
			CandidateVer:      "v4-rc1",
			CandidateScore:    96,
			CandidatePassRate: "2/2",
			CandidatePrompt:   "Improved prompt",
			Rationale:         "Tightened guardrails",
			FeedbackLog:       []api.OrderFeedbackEntry{},
		},
		GoldenTests: []api.OrderGoldenTest{
			{ID: testGoldenID, Input: "i1", Expected: "e1", ProdStatus: domain.StatusFail, CandStatus: domain.StatusPass},
		},
	}
}

func TestOrdersDecisions_Promote(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	promoted, err := domain.DecidePromote(sampleStage4Order(), now)
	if err != nil {
		t.Fatalf("DecidePromote: %v", err)
	}

	if promoted.Version != "v4" || promoted.Prompt != "Improved prompt" || promoted.Score != 96 || promoted.PassRate != "2/2" {
		t.Fatalf("promoted order mismatch: %+v", promoted)
	}

	if promoted.Pipeline.Stage != 1 || promoted.Pipeline.CandidateVer != "v5-rc1" {
		t.Fatalf("promoted pipeline reset mismatch: %+v", promoted.Pipeline)
	}

	if promoted.GoldenTests[0].ProdStatus != domain.StatusPass || len(promoted.History) != 1 || promoted.History[0].Ver != "v4" {
		t.Fatalf("promoted tests/history mismatch: %+v", promoted)
	}

	if _, err := domain.DecidePromote(promoted, now); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("DecidePromote at stage 1 err = %v, want ErrConflict", err)
	}
}

func TestOrdersDecisions_Reject(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	rejected, err := domain.DecideReject(sampleStage4Order(), "Keep diagrams compact", now)
	if err != nil {
		t.Fatalf("DecideReject: %v", err)
	}

	if rejected.Prompt != "Old prompt" || rejected.Version != "v3" || rejected.Pipeline.Stage != 2 {
		t.Fatalf("rejected order mutated prod or stage wrong: %+v", rejected)
	}

	if len(rejected.Pipeline.FeedbackLog) != 1 || rejected.Pipeline.FeedbackLog[0].Text != "Keep diagrams compact" {
		t.Fatalf("rejected feedback log mismatch: %+v", rejected.Pipeline.FeedbackLog)
	}
}

func TestOrdersEval_HeuristicAndConcurrentPutPreservation(t *testing.T) {
	t.Parallel()

	store, _ := openTempStore(t)

	ord, err := store.Create(api.CreateOrderRequest{
		ID:     "ord-eval",
		Name:   "Reviewer",
		Prompt: "Review {{project}} diff.",
		Rubric: []api.OrderRubricItem{{Name: "Cites exact file:line paths", Weight: 50}},
		GoldenTests: []api.OrderGoldenTest{
			{ID: testGoldenID, Input: "Missing cache invalidation", Expected: "Flags stale cache with file:line", ProdStatus: domain.StatusFail},
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	heurOut, err := domain.EvaluateOrder(context.Background(), ord, api.RunOrderRequest{
		Mode:     domain.ModeHeuristic,
		Feedback: "Check SSE cache invalidation",
	}, nil, domain.EvalOptions{DefaultMode: domain.ModeHeuristic})
	if err != nil {
		t.Fatalf("EvaluateOrder heuristic: %v", err)
	}

	if heurOut.Meta.Mode != domain.ModeHeuristic || heurOut.Result.Stage != 4 || !strings.Contains(heurOut.Result.CandidatePrompt, "{{project}}") {
		t.Fatalf("heuristic outcome mismatch: %+v", heurOut)
	}

	renamed := "Reviewer Renamed"
	newTags := []string{"security", "csp"}

	if _, err := store.Update(ord.ID, api.UpdateOrderRequest{Name: &renamed, Tags: &newTags}); err != nil {
		t.Fatalf("concurrent Update: %v", err)
	}

	committed, err := store.ApplyRunResult(ord.ID, heurOut.Result)
	if err != nil {
		t.Fatalf("ApplyRunResult: %v", err)
	}

	if committed.Name != renamed || len(committed.Tags) != 2 || committed.Pipeline.Stage != 4 || committed.Pipeline.LastRunMode != domain.ModeHeuristic {
		t.Fatalf("ApplyRunResult clobbered concurrent PUT: %+v", committed)
	}
}

func TestOrdersEval_AI(t *testing.T) {
	t.Parallel()

	ord := sampleStage4Order()

	fc := &fakeCompleter{
		output:   "```json\n{\"candidate_prompt\":\"Review {{project}} diff with file:line citations.\",\"rationale\":\"Added citation rule\",\"candidate_score\":97,\"golden_results\":[{\"id\":\"gt-1\",\"cand_status\":\"PASS\"}]}\n```",
		provider: "fake-ai",
		model:    "fake-mini",
	}

	aiOut, err := domain.EvaluateOrder(context.Background(), ord, api.RunOrderRequest{Mode: domain.ModeAuto}, fc, domain.EvalOptions{DefaultMode: domain.ModeAuto})
	if err != nil {
		t.Fatalf("EvaluateOrder AI: %v", err)
	}

	if fc.calls != 1 || aiOut.Meta.Mode != domain.ModeAI || aiOut.Meta.ProviderID != "fake-ai" || aiOut.Meta.FallbackUsed {
		t.Fatalf("AI outcome mismatch: %+v", aiOut)
	}
}

func TestOrdersEval_AutoFallbacks(t *testing.T) {
	t.Parallel()

	ord := sampleStage4Order()

	errComp := &fakeCompleter{err: errors.New("temporary 503 upstream")}

	fbOut, err := domain.EvaluateOrder(context.Background(), ord, api.RunOrderRequest{Mode: domain.ModeAuto}, errComp, domain.EvalOptions{DefaultMode: domain.ModeAuto})
	if err != nil || fbOut.Meta.Mode != domain.ModeHeuristic || !fbOut.Meta.FallbackUsed || !strings.Contains(fbOut.Meta.FallbackReason, "provider error:") {
		t.Fatalf("auto fallback mismatch: err=%v out=%+v", err, fbOut)
	}

	badJSONComp := &fakeCompleter{output: "not json at all", provider: "fake-ai", model: "fake-mini"}

	badOut, err := domain.EvaluateOrder(context.Background(), ord, api.RunOrderRequest{Mode: domain.ModeAuto}, badJSONComp, domain.EvalOptions{DefaultMode: domain.ModeAuto})
	if err != nil || badOut.Meta.Mode != domain.ModeHeuristic || !badOut.Meta.FallbackUsed {
		t.Fatalf("malformed JSON fallback mismatch: err=%v out=%+v", err, badOut)
	}

	cfgErrComp := &fakeCompleter{err: domain.ErrProviderConfig}
	if _, err := domain.EvaluateOrder(context.Background(), ord, api.RunOrderRequest{Mode: domain.ModeAuto, ProviderID: "openai"}, cfgErrComp, domain.EvalOptions{DefaultMode: domain.ModeAuto}); !errors.Is(err, domain.ErrProviderConfig) {
		t.Fatalf("explicit provider config error = %v, want ErrProviderConfig", err)
	}
}

func TestOrdersValidation_MaxOrdersAndUpdateBounds(t *testing.T) {
	t.Parallel()

	store, _ := openTempStore(t)

	raw := make([]json.RawMessage, 0, domain.MaxOrders+1)
	for i := range domain.MaxOrders + 1 {
		b, mErr := json.Marshal(map[string]any{
			"id":     "ord-cap-" + string(rune('a'+(i/26))) + string(rune('a'+(i%26))),
			"name":   "Cap Order",
			"prompt": "hello",
		})
		if mErr != nil {
			t.Fatalf("marshal: %v", mErr)
		}

		raw = append(raw, b)
	}

	if _, err := store.Import(raw, false); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("Import > MaxOrders err = %v, want ErrValidation", err)
	}

	created, err := store.Create(api.CreateOrderRequest{ID: "ord-upd", Name: "Valid", Prompt: "hello"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	badScore := 101
	if _, err := store.Update(created.ID, api.UpdateOrderRequest{Score: &badScore}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("Update score=101 err = %v, want ErrValidation", err)
	}

	badPipe := api.OrderPipeline{Stage: 5}
	if _, err := store.Update(created.ID, api.UpdateOrderRequest{Pipeline: &badPipe}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("Update stage=5 err = %v, want ErrValidation", err)
	}

	badTests := []api.OrderGoldenTest{{ID: testGoldenID, Input: "i", Expected: "e", ProdStatus: "MAYBE"}}
	if _, err := store.Update(created.ID, api.UpdateOrderRequest{GoldenTests: &badTests}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("Update invalid status err = %v, want ErrValidation", err)
	}
}
