package specguard

import (
	"slices"
	"testing"
)

func TestRows_TodaysTable(t *testing.T) {
	t.Parallel()

	const plan = "## Plan\n### Gate\n\n" +
		"| # | Behaviour | Where | Command | Result |\n|---|:--|---|---|---|\n" +
		"| G1 | It opens | local | `a \\| b` | ✅ |\n" +
		"| G2 | It shows | browser, 390 px | by hand: open `x` | — |\n" +
		"| G3 | Two | local | `a` then `b` | — |\n" +
		"| G4 | Ticks | local | `` echo `x` `` | — |\n\n" +
		"| a | b |\n|---|---|\n| 1 | 2 |\n\n" +
		"```\n| # | Behaviour | Where | Command | Result |\n|---|---|---|---|---|\n| G9 | An example | local | `c` | — |\n```\n"

	want := []Row{
		{Line: 6, ID: "G1", Behaviour: "It opens", Where: PlaceLocal, Place: PlaceLocal, Command: "`a | b`", Run: "a | b"},
		{Line: 7, ID: "G2", Behaviour: "It shows", Where: "browser, 390 px", Place: PlaceBrowser, Command: "by hand: open `x`"},
		{Line: 8, ID: "G3", Behaviour: "Two", Where: PlaceLocal, Place: PlaceLocal, Command: "`a` then `b`"},
		{Line: 9, ID: "G4", Behaviour: "Ticks", Where: PlaceLocal, Place: PlaceLocal, Command: "`` echo `x` ``", Run: "echo `x`"},
	}

	if got := ReadPlan(plan).Rows; !slices.Equal(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestRow_Identity(t *testing.T) {
	t.Parallel()

	row := ReadPlan("## Plan\n| # | Behaviour | Where | Command | Result |\n|---|---|---|---|---|\n| G1 | It  opens | local | `a` | — |").Rows[0]
	same := ReadPlan("## Plan\n| # | Behaviour | Where | Command | Result |\n|---|---|---|---|---|\n|G1| It opens |local|`a`| ✅ confirmed |").Rows[0]

	if row.Identity() != same.Identity() {
		t.Fatal("spaces and the result are not part of a row's identity")
	}

	for _, edited := range []Row{
		{ID: "G2", Behaviour: row.Behaviour, Where: row.Where, Command: row.Command},
		{ID: row.ID, Behaviour: "It closes", Where: row.Where, Command: row.Command},
		{ID: row.ID, Behaviour: row.Behaviour, Where: "browser", Command: row.Command},
		{ID: row.ID, Behaviour: row.Behaviour, Where: row.Where, Command: "`b`"},
	} {
		if edited.Identity() == row.Identity() {
			t.Fatalf("an edited row is the same: %+v", edited)
		}
	}
}
