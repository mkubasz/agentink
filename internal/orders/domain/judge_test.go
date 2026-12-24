package domain_test

import (
	"testing"

	"github.com/mkubasz/agentink/internal/orders/domain"
)

func TestReadPrediction(t *testing.T) {
	t.Parallel()

	held := []domain.Case{{Ref: "H1", Chosen: "A"}, {Ref: "H2", Chosen: "B"}}

	for name, tt := range map[string]struct {
		raw    string
		hits   int
		failed bool
	}{
		"one of two":            {raw: `{"answers":[{"question":"H1","choice":" a "},{"question":"H2","choice":"A"}]}`, hits: 1},
		"one skipped":           {raw: `{"answers":[{"question":"H2","choice":"B"}]}`, hits: 1},
		"other questions alone": {raw: `{"answers":[{"question":"H9","choice":"A"}]}`, failed: true},
		"no answers":            {raw: `{}`, failed: true},
		"no JSON":               {raw: `A, B`, failed: true},
	} {
		hits, err := domain.ReadPrediction(tt.raw, held)
		if hits != tt.hits || (err != nil) != tt.failed {
			t.Errorf("%s: %d hits, %v", name, hits, err)
		}
	}
}

func TestHeldBackCheck(t *testing.T) {
	t.Parallel()

	if got := domain.HeldBackCheck(domain.Selection{LeftOut: 1}); got != nil {
		t.Errorf("a check of nothing: %+v", got)
	}

	got := domain.HeldBackCheck(domain.Selection{
		Cases: []domain.Case{{Kind: domain.CaseRecommended}, {Kind: domain.CaseOther}, {Kind: domain.CaseRecommended}}, LeftOut: 4,
	})
	if got == nil || got.Of != 3 || got.Rule != 2 || got.LeftOut != 4 || got.Before != nil || got.After != nil {
		t.Errorf("the check: %+v", got)
	}
}
