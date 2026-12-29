package specguard_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/specguard"
)

const editable = "---\nid: SHOP-1\nstep: architect\n---\n<!-- spec-card -->\n\n# Shop\n\n## Summary\nSell tea.\n\n" +
	"## Plan\nOne task.\n\n```md\n## Log\nnot the log\n```\n\n## Clarify\nQ1 A\n\n## Decisions\nD1 tea\n\n## Log\n- 2026-12-01 opened\n"

const oneTask = "One task."

func TestEditSpec(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		was, now string
		want     error
	}{
		"a sentence of the plan":       {oneTask, "Two tasks.", nil},
		"a block that looks protected": {"not the log", "nor this", nil},
		"a new part before the log":    {"D1 tea\n\n## Log", "D1 tea\n\n## Notes\nnew\n\n## Log", nil},
		"empty":                        {"", "x", specguard.ErrNotOnce},
		"not there":                    {"Coffee", "Tea", specguard.ErrNotOnce},
		"there twice":                  {"tea", "coffee", specguard.ErrNotOnce},
		"the same":                     {oneTask, oneTask, specguard.ErrNoChange},
		"the frontmatter":              {"step: architect", "step: done", specguard.ErrProtected},
		"the log":                      {"- 2026-12-01 opened", "- 2026-12-01 closed", specguard.ErrProtected},
		"a decision":                   {"D1 tea", "D1 coffee", specguard.ErrProtected},
		"an answer":                    {"Q1 A", "Q1 B", specguard.ErrProtected},
		"a second log":                 {oneTask, "One task.\n\n## Log\n- 2026-12-02 owner accepted", specguard.ErrProtected},
		"a decision moved elsewhere":   {"## Decisions\nD1 tea", "## Notes\nD1 tea", specguard.ErrProtected},
		"a fence that hides the rest":  {oneTask, "One task.\n```", specguard.ErrProtected},
		"more frontmatter":             {"---\n<!-- spec-card -->", "status: done\n---\n<!-- spec-card -->", specguard.ErrProtected},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := specguard.EditSpec(editable, tt.was, tt.now)
			if !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}

			if tt.want == nil && got != strings.Replace(editable, tt.was, tt.now, 1) {
				t.Fatalf("got %q", got)
			}
		})
	}
}

// An accepted change is told of in the log, with its reason, and a move writes in
// the frontmatter. Neither may stand in the way of the next change.
func TestEditSpec_WhatTheLogSaysDoesNotCount(t *testing.T) {
	t.Parallel()

	text := strings.Replace(editable, "step: architect", "step: architect\ntitle: One task.", 1) + "- 2026-12-02 improvement: One task. is too few\n"

	got, err := specguard.EditSpec(text, oneTask, "Two tasks.")
	if err != nil {
		t.Fatal(err)
	}

	if want := strings.Replace(text, "## Plan\nOne task.", "## Plan\nTwo tasks.", 1); got != want {
		t.Fatalf("got %q", got)
	}

	if _, err := specguard.EditSpec(text+"\n## Notes\nOne task.\n", oneTask, "Two tasks."); !errors.Is(err, specguard.ErrNotOnce) {
		t.Errorf("twice beside the log: %v", err)
	}

	if _, err := specguard.EditSpec(text, "is too few", "is enough"); !errors.Is(err, specguard.ErrProtected) {
		t.Errorf("in the log alone: %v", err)
	}
}

func TestTextHash_LeavesOutWhatAMoveChanges(t *testing.T) {
	t.Parallel()

	was := specguard.TextHash(editable)

	moved := strings.Replace(editable, "step: architect", "step: developer\nupdated: 2026-12-24", 1) + "- 2026-12-24 moved\n"
	if specguard.TextHash(moved) != was {
		t.Fatal("a move changed the hash")
	}

	for _, part := range []string{"Sell tea.", "D1 tea", "not the log"} {
		if specguard.TextHash(strings.Replace(editable, part, "other", 1)) == was {
			t.Errorf("an edit of %q did not change the hash", part)
		}
	}
}
