package recordcheck_test

import (
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// What a row's history says beside its state, and never instead of it.
func TestRead_MarksFromHistory(t *testing.T) {
	t.Parallel()

	const fixed = "new"

	type step struct{ code, outcome string } // the code to run on, empty for the same

	for name, tc := range map[string]struct {
		steps            []step
		state            string
		caught, unsteady bool
	}{
		"never run":             {nil, api.CheckNotRun, false, false},
		"confirmed twice":       {[]step{{"", api.CheckConfirmed}, {fixed, api.CheckConfirmed}}, api.CheckConfirmed, false, false},
		"the same again":        {[]step{{"", api.CheckConfirmed}, {"", api.CheckConfirmed}}, api.CheckConfirmed, false, false},
		"failed":                {[]step{{"", api.CheckFailed}}, api.CheckFailed, false, false},
		"failed, then fixed":    {[]step{{"", api.CheckFailed}, {fixed, api.CheckConfirmed}}, api.CheckConfirmed, true, false},
		"broken later":          {[]step{{"", api.CheckConfirmed}, {fixed, api.CheckFailed}}, api.CheckFailed, false, false},
		"fixed and broken":      {[]step{{"", api.CheckFailed}, {fixed, api.CheckConfirmed}, {"newer", api.CheckFailed}}, api.CheckFailed, true, false},
		"now one, now another":  {[]step{{"", api.CheckConfirmed}, {"", api.CheckFailed}}, api.CheckFailed, false, true},
		"another, and then one": {[]step{{"", api.CheckFailed}, {"", api.CheckConfirmed}}, api.CheckConfirmed, true, true},
		"unsteady on old code":  {[]step{{"", api.CheckConfirmed}, {"", api.CheckFailed}, {fixed, api.CheckFailed}}, api.CheckFailed, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			b := openBench(t)

			for _, s := range tc.steps {
				if s.code != "" {
					b.write(shopCode, s.code)
				}

				b.ran("G1", s.outcome)
			}

			if got := b.row("G1"); got.State != tc.state || got.Caught != tc.caught || got.Unsteady != tc.unsteady {
				t.Errorf("%s, caught %t, unsteady %t; want %s, %t, %t", got.State, got.Caught, got.Unsteady, tc.state, tc.caught, tc.unsteady)
			}

			if got := b.row("G2"); got.Caught || got.Unsteady {
				t.Errorf("another row has the marks: %+v", got)
			}
		})
	}
}

// A row that reads otherwise has a history of its own.
func TestRead_MarksOfAnotherWording(t *testing.T) {
	t.Parallel()

	b := openBench(t)
	b.ran("G1", api.CheckFailed)
	b.reword("`just open`", "`just open --wide`")
	b.ran("G1", api.CheckConfirmed)

	if got := b.row("G1"); got.Caught || got.Unsteady {
		t.Errorf("a result of another command counts: %+v", got)
	}
}
