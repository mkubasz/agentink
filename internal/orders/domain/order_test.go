package domain_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

const testGoldenID = "gt-1"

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

	assertNoScore(t, created)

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

// assertNoScore expects that nothing was made up for an Order that no model scored.
func assertNoScore(t *testing.T, o api.Order) {
	t.Helper()

	if o.Score != 0 || o.PassRate != "" || o.Pipeline.CandidateVer != "" || o.Pipeline.CandidateScore != 0 ||
		o.Pipeline.CandidatePassRate != "" || o.Pipeline.CandidatePrompt != "" {
		t.Errorf("%s has a score or a candidate that no model gave: %+v", o.ID, o)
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

	assertNoScore(t, res.Orders[0])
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

	for _, o := range res.Orders {
		assertNoScore(t, o)

		for _, g := range o.GoldenTests {
			if g.ProdStatus != "" || g.CandStatus != "" {
				t.Errorf("%s: golden test %s has a result, and nothing ran it: %+v", o.ID, g.ID, g)
			}
		}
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
