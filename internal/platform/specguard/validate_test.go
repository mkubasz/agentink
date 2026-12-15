package specguard_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/specguard"
)

func mustReject(t *testing.T, p specguard.Plan) {
	t.Helper()

	if err := p.Validate(t.TempDir()); !errors.Is(err, specguard.ErrInvalidPlan) {
		t.Fatalf("invalid plan was not rejected: %v", err)
	}
}

func twoTasks() specguard.Plan {
	p := fixturePlan()
	second := p.Tasks[0]
	second.ID = "T2"
	second.Writes = []string{"elsewhere/"}
	p.Tasks = append(p.Tasks, second)

	return p
}

func TestMissingProof(t *testing.T) {
	t.Parallel()

	p := fixturePlan()
	p.Tasks[0].Proofs = nil
	mustReject(t, p)
}

func TestDependencyCycle(t *testing.T) {
	t.Parallel()

	p := twoTasks()
	p.Tasks[0].Needs = []string{"T2"}
	p.Tasks[1].Needs = []string{"T1"}
	mustReject(t, p)
}

func TestParallelCollision(t *testing.T) {
	t.Parallel()

	for _, target := range []string{"internal/tool/", "internal/tool/file.go", "internal/"} {
		t.Run(target, func(t *testing.T) {
			t.Parallel()

			p := twoTasks()
			p.Tasks[1].Writes = []string{target}
			p.Parallel = [][]string{{"T1", "T2"}}
			mustReject(t, p)
		})
	}
}

func TestSequentialOverlapAllowed(t *testing.T) {
	t.Parallel()

	p := twoTasks()
	p.Tasks[1].Writes = p.Tasks[0].Writes

	p.Tasks[1].Needs = []string{"T1"}
	if err := p.Validate(t.TempDir()); err != nil {
		t.Fatalf("sequential writes must be allowed: %v", err)
	}
}

func TestParallelDisjointAndDependentTasks(t *testing.T) {
	t.Parallel()

	p := twoTasks()

	p.Parallel = [][]string{{"T1", "T2"}}
	if err := p.Validate(t.TempDir()); err != nil {
		t.Fatalf("disjoint parallel plan refused: %v", err)
	}

	p.Tasks[1].Needs = []string{"T1"}
	mustReject(t, p)
}

func TestMalformedAndOversizedPlan(t *testing.T) {
	t.Parallel()

	cases := map[string]func(*specguard.Plan){
		"unknown version":           func(p *specguard.Plan) { p.Version = 2 },
		"unknown kind":              func(p *specguard.Plan) { p.Kind = "skip" },
		"duplicate task":            func(p *specguard.Plan) { p.Tasks = append(p.Tasks, p.Tasks[0]) },
		"duplicate check":           func(p *specguard.Plan) { p.Checks = append(p.Checks, p.Checks[0]) },
		"duplicate requirement":     func(p *specguard.Plan) { p.Requirements = append(p.Requirements, p.Requirements[0]) },
		"missing requirement proof": func(p *specguard.Plan) { p.Requirements[0].Checks = nil },
		"unknown requirement proof": func(p *specguard.Plan) { p.Requirements[0].Checks = []string{unknownRef} },
		"missing task requirement":  func(p *specguard.Plan) { p.Tasks[0].Requirements = nil },
		"unknown task requirement":  func(p *specguard.Plan) { p.Tasks[0].Requirements = []string{unknownRef} },
		"unknown proof":             func(p *specguard.Plan) { p.Tasks[0].Proofs = []string{unknownRef} },
		"unknown predecessor":       func(p *specguard.Plan) { p.Tasks[0].Needs = []string{unknownRef} },
		"missing write scope":       func(p *specguard.Plan) { p.Tasks[0].Writes = nil },
		"missing command":           func(p *specguard.Plan) { p.Checks[0].Argv = nil },
		"nul argument":              func(p *specguard.Plan) { p.Checks[0].Argv = []string{"go", "bad\x00argument"} },
		"zero timeout":              func(p *specguard.Plan) { p.Checks[0].Timeout = 0 },
		"overflow timeout":          func(p *specguard.Plan) { p.Checks[0].Timeout = 3601 },
		"unknown predicate":         func(p *specguard.Plan) { p.Checks[0].Predicate = "looks-green" },
		"unknown stage":             func(p *specguard.Plan) { p.Checks[0].Stage = "any" },
		"unknown place":             func(p *specguard.Plan) { p.Checks[0].Place = "anywhere" },
		"paid automatic":            func(p *specguard.Plan) { p.Checks[0].Place = "paid" },
		"unknown completed task":    func(p *specguard.Plan) { p.Progress.Completed = []string{unknownRef} },
		"duplicate completion":      func(p *specguard.Plan) { p.Progress.Completed = []string{"T1", "T1"} },
		"unknown progress status": func(p *specguard.Plan) {
			p.Progress.Results = []specguard.CheckProgress{{Check: proofCheck, Status: "looks-good"}}
		},
		"empty inherited source": func(p *specguard.Plan) {
			p.Inherited = []specguard.Obligation{{Spec: "OLD-1", Part: "old", Requirement: "R1"}}
		},
		"too many tasks": func(p *specguard.Plan) { p.Tasks = make([]specguard.Task, 513) },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p := fixturePlan()
			change(&p)
			mustReject(t, p)
		})
	}

	p := fixturePlan()

	p.Requirements[0].Outcome = strings.Repeat("x", 256<<10)
	if _, err := specguard.EncodePlan(p); !errors.Is(err, specguard.ErrInvalidPlan) {
		t.Fatalf("oversized execution block encoded: %v", err)
	}
}

func TestPlanPathsAreConservative(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"../outside", "/absolute", "dir/../other", "a//b", "a/*", "a/[abc]", "a\\b", ".git/config", ".", ""} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p := fixturePlan()
			p.Tasks[0].Writes = []string{name}
			mustReject(t, p)
		})
	}

	t.Run("symlink", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		if err := os.Symlink(t.TempDir(), filepath.Join(root, "link")); err != nil {
			t.Fatal(err)
		}

		p := fixturePlan()

		p.Tasks[0].Writes = []string{"link/file.go"}
		if err := p.Validate(root); !errors.Is(err, specguard.ErrInvalidPlan) {
			t.Fatalf("symlink escape accepted: %v", err)
		}
	})
}

func TestOwnerStartedChecksRemainOwnerStarted(t *testing.T) {
	t.Parallel()

	p := fixturePlan()
	p.Checks[0].Place = "paid"

	p.Checks[0].Starter = "owner"
	if err := p.Validate(t.TempDir()); err != nil {
		t.Fatalf("well-formed owner check refused: %v", err)
	}
}
