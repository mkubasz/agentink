package domain

import (
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// The version that a run changes, and its score, stay in the history.
func TestChangePrompt_MakesTheNextVersion(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "orders.json")

	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}

	order := orderWithHistory(t, store)

	change := api.ImproveProposal{N: 1, OldText: "tea", NewText: "coffee", Why: "you said so"}
	if _, err := store.ChangePrompt(order.ID, PromptTarget(order).Hash, "", change); err != nil {
		t.Fatal(err)
	}

	if store, err = OpenStore(path); err != nil {
		t.Fatal(err)
	}

	got, _ := store.Get(order.ID)
	if got.Prompt != "Sell coffee." || got.Version != "v8" || got.Score != 0 || len(got.History) != MaxHistory {
		t.Fatalf("%q %s, score %d, %d versions", got.Prompt, got.Version, got.Score, len(got.History))
	}

	if h := got.History; h[0].Ver != "v8" || h[1].Ver != "v3" || h[1].Score != 81 || h[2].Ver != "v7" {
		t.Errorf("history: %+v", h[:3])
	}
}

// orderWithHistory is at v3 with a score, after a v7, and its history is full.
func orderWithHistory(t *testing.T, store *Store) api.Order {
	t.Helper()

	history := []api.OrderHistoryEntry{{Ver: "v7", Score: 50, At: "2026-12-01"}}
	for len(history) < MaxHistory {
		history = append(history, api.OrderHistoryEntry{Ver: "old", At: "2026-11-01"})
	}

	order, err := store.Create(api.CreateOrderRequest{ID: "ord-shop", Name: "Shop", Prompt: "Sell tea."})
	if err != nil {
		t.Fatal(err)
	}

	version, score := "v3", 81
	if order, err = store.Update(order.ID, api.UpdateOrderRequest{Version: &version, Score: &score, History: &history}); err != nil {
		t.Fatal(err)
	}

	return order
}
