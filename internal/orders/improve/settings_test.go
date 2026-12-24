package improve_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	settingsPath = "/v1/improve/settings"
	gemini       = "gemini-3.5-flash-lite"
)

func (b *bench) settings(t *testing.T) api.ImproveSettings {
	t.Helper()

	var got api.ImproveSettings
	if code, text := b.do(t, http.MethodGet, settingsPath, nil, &got); code != http.StatusOK {
		t.Fatalf("settings: %d %s", code, text)
	}

	return got
}

func (b *bench) choose(t *testing.T, strategy string, code int) string {
	t.Helper()

	got, text := b.do(t, http.MethodPut, settingsPath, api.SetImproveSettingsRequest{Strategy: strategy}, nil)
	if got != code {
		t.Fatalf("choose %q: %d %s", strategy, got, text)
	}

	return text
}

func TestImprove_StrategyFromSettings(t *testing.T) {
	t.Parallel()

	b := newBench(t, script(judgedBefore, `{"proposals":[]}`))
	b.offered[2].Available, b.offered[2].Hint = true, ""

	if got := b.settings(t); got.Strategy != domain.StrategyClaudePair || len(got.Models) != 3 {
		t.Fatalf("without a choice: %+v", got)
	}

	if run := b.ended(t, b.start(t, onSpec()).ID); run.Strategy != domain.StrategyClaudePair || run.Judge.Model != sonnet {
		t.Fatalf("without a choice: %s, %+v", run.Strategy, run.Judge)
	}

	if text := b.choose(t, domain.StrategyClaudeGemini, http.StatusOK); !strings.Contains(text, domain.StrategyClaudeGemini) {
		t.Errorf("the answer is not the new settings: %s", text)
	}

	b.h.Close()
	b.open(t, script(judgedBefore, `{"proposals":[]}`), 0)

	if got := b.settings(t); got.Strategy != domain.StrategyClaudeGemini {
		t.Fatalf("after a restart: %+v", got)
	}

	run := b.ended(t, b.start(t, onSpec()).ID)
	if run.Strategy != domain.StrategyClaudeGemini || run.Writer.Model != opus || run.Judge.Provider != domain.ProviderPi || run.Judge.Model != gemini {
		t.Fatalf("the next run: %s, %+v, %+v", run.Strategy, run.Writer, run.Judge)
	}

	if len(b.list(t)) != 2 {
		t.Error("a choice lost the runs")
	}
}

func TestImprove_StrategyFromSettings_Unknown(t *testing.T) {
	t.Parallel()

	b := newBench(t, script())

	text := b.choose(t, "cheapest", http.StatusBadRequest)
	for _, name := range []string{domain.StrategyClaudePair, domain.StrategyClaudeGemini, domain.StrategyOneModel} {
		if !strings.Contains(text, name) {
			t.Errorf("the refusal does not name %s: %s", name, text)
		}
	}
}

func TestImprove_StrategyFromSettings_WhoIsThere(t *testing.T) {
	t.Parallel()

	b := newBench(t, script())
	got := b.settings(t)

	if len(got.Strategies) != 3 {
		t.Fatalf("strategies: %+v", got.Strategies)
	}

	pair, other := got.Strategies[0], got.Strategies[1]
	if pair.ID != domain.StrategyClaudePair || !pair.Writer.Available || pair.Writer.Company != "Anthropic" || pair.Judge.Model != sonnet {
		t.Errorf("the usual one: %+v", pair)
	}

	if other.Judge.Available || other.Judge.Company != "Google" || other.Judge.Hint != "pi is not installed" {
		t.Errorf("one with a model that is off: %+v", other)
	}
}

// Without models the strategies are named, and none of them can run.
func TestImprove_StrategyFromSettings_NobodyIsThere(t *testing.T) {
	t.Parallel()

	b := newBench(t, script())
	b.h.SetCompleter(nil, nil)

	got := b.settings(t)
	if got.Models == nil || len(got.Models) != 0 || got.Strategies[0].Writer.Model != opus || got.Strategies[0].Writer.Available || got.Strategies[0].Writer.Hint == "" {
		t.Errorf("without models: %+v", got)
	}
}

func TestImprove_StrategyFromSettings_FileNamesAnother(t *testing.T) {
	t.Parallel()

	b := newBench(t, script())
	b.h.Close()

	if err := os.WriteFile(b.path, []byte(`{"runs":[],"strategy":"cheapest"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := domain.OpenImproveStore(b.path, nil); err == nil || !strings.Contains(err.Error(), "cheapest") {
		t.Fatalf("a strategy nobody knows was read: %v", err)
	}
}

// A choice that could not be written is not the choice.
func TestImprove_StrategyFromSettings_NotWritten(t *testing.T) {
	t.Parallel()

	b := newBench(t, script())
	if err := os.RemoveAll(filepath.Dir(b.path)); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Dir(b.path), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	b.choose(t, domain.StrategyClaudeGemini, http.StatusInternalServerError)

	if got := b.settings(t); got.Strategy != domain.StrategyClaudePair {
		t.Errorf("a choice that was not written: %s", got.Strategy)
	}
}
