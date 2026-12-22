package main

import (
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func TestReviewShow_PrintsEachLineOfTheOwnersWords(t *testing.T) {
	t.Parallel()

	got := formatReview(api.MissionReview{
		ID: "R1", MissionID: "M1", Status: "finished", Verdict: "changes", Note: "Two things.\r\nBoth small.",
		Comments: []api.ReviewComment{
			{Path: "a.go", Side: "new", StartLine: 3, EndLine: 4, Quote: "x := 1\ny := 2", Text: "Name them.\n1. b.go:9"},
			{Path: "old\x1b[2J.go", Side: "old", StartLine: 7, EndLine: 7, Text: "Why gone?"},
		},
	})

	want := `review R1 of mission M1: changes requested

Note:
  Two things.
  Both small.

1. a.go:3-4
  > x := 1
  > y := 2
  Name them.
  1. b.go:9

2. old` + "\uFFFD" + `[2J.go:7 (the version before the mission)
  Why gone?
`
	if got != want {
		t.Errorf("printed:\n%s\nwant:\n%s", got, want)
	}

	if got := formatReview(api.MissionReview{ID: "R2", MissionID: "M1", Status: "open"}); !strings.HasSuffix(got, ": open\n") {
		t.Errorf("an open review: %q", got)
	}
}
