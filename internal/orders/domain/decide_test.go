package domain

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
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

// The text a run replaces can be read again in the history, the newest ten of them.
func TestChangePrompt_KeepsTheTextBefore(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "orders.json")

	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}

	order, err := store.Create(api.CreateOrderRequest{ID: "ord-shop", Name: "Shop", Prompt: "Sell 0."})
	if err != nil {
		t.Fatal(err)
	}

	const runs = MaxHistoryPrompts + 2

	for i := range runs {
		change := api.ImproveProposal{N: 1, OldText: "Sell " + strconv.Itoa(i), NewText: "Sell " + strconv.Itoa(i+1), Why: "more"}
		if order, err = store.ChangePrompt(order.ID, PromptTarget(order).Hash, "", change); err != nil {
			t.Fatal(err)
		}
	}

	// The second change of one run belongs to the version of the first.
	last := api.ImproveProposal{N: 2, OldText: "Sell", NewText: "Give", Why: "kinder"}
	if order, err = store.ChangePrompt(order.ID, PromptTarget(order).Hash, order.Version, last); err != nil {
		t.Fatal(err)
	}

	if n := prompts(order.History); n != MaxHistoryPrompts {
		t.Errorf("%d versions with a text, want %d", n, MaxHistoryPrompts)
	}

	if store, err = OpenStore(path); err != nil {
		t.Fatal(err)
	}

	got, _ := store.Get(order.ID)
	if len(got.History) != runs+1 || got.History[0].Prompt != "" {
		t.Fatalf("%d versions, the one in use has %q", len(got.History), got.History[0].Prompt)
	}

	for i, h := range got.History[1:] {
		want := "Sell " + strconv.Itoa(runs-1-i) + "."
		if i >= MaxHistoryPrompts {
			want = ""
		}

		if h.Prompt != want {
			t.Errorf("%s has %q, want %q", h.Ver, h.Prompt, want)
		}
	}
}

func prompts(history []api.OrderHistoryEntry) int {
	n := 0

	for _, h := range history {
		n += min(len(h.Prompt), 1)
	}

	return n
}

// What the panel or an import sends has the same limits.
func TestHistory_PromptsHaveLimits(t *testing.T) {
	t.Parallel()

	many := make([]api.OrderHistoryEntry, MaxHistory)
	for i := range many {
		many[i] = api.OrderHistoryEntry{Ver: "v" + strconv.Itoa(i), Prompt: "Sell tea."}
	}

	if got, err := normalizeHistory(many); err != nil || prompts(got) != MaxHistoryPrompts || got[0].Prompt == "" {
		t.Errorf("%d versions with a text, %v", prompts(got), err)
	}

	long := []api.OrderHistoryEntry{{Ver: "v1", Prompt: strings.Repeat("x", MaxPromptBytes+1)}}
	if _, err := normalizeHistory(long); !errors.Is(err, ErrValidation) {
		t.Errorf("a prompt over the limit: %v", err)
	}
}
