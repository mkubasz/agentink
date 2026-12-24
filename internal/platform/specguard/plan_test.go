package specguard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	planTask = "- [ ] 1. The shop opens — D1 · proved by `just test-one ./shop TestOpens`"
	planRow  = "| G1 | It opens | local | `just test` | — |"
)

// planSpec is a spec with the given tasks and rows; its first task is on line
// 9 and, with one task, its first row on line 15.
func planSpec(tasks, rows string) string {
	return "---\nid: INK-7\n---\n\n# INK-7\n\n## Plan\n**Delivers:** none\n" + tasks +
		"\n\n### Gate\n\n| # | Behaviour | Where | Command | Result |\n|---|---|---|---|---|\n" + rows +
		"\n\n## Decisions\n- D1 — Open? → A, after D7 — owner\n\n## Log\n- 2026-12-24 10:00 — spec opened\n"
}

func TestCheckPlan_TodaysTable(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		tasks, rows string
		want        []string // "line: a part of the problem"
	}{
		"complete":              {planTask, planRow, nil},
		"a fix with one row":    {"- [ ] 1. fix: the badge is blue — proved by `go test ./web`", "| G1 | The badge is green | browser, isolated hub | by hand: open the panel | — |", nil},
		"a red row to fix":      {planTask + "\n- [ ] fix: G1 — it stayed shut", planRow, nil},
		"a task on two lines":   {"- [x] 1. The shop opens — D1 ·\n  proved by `a` and `b`", planRow, nil},
		"an owner's place":      {planTask, "| G1 | It is paid | paid, the owner starts it | `just pay` | — |", nil},
		"a bar in a command":    {planTask, "| G1 | It opens | local | `a \\| b` | — |", nil},
		"no task and no row":    {"", "", []string{"7: no task", "7: no gate row"}},
		"no proof, no place":    {"- [ ] 1. The shop opens — D1", "| G1 | It opens |  | `just test` | — |", []string{"9: task 1 has no proof", "15: row G1 has no place"}},
		"a proof with no code":  {"- [ ] 1. The shop opens — D1 · proved by a test", planRow, []string{"9: task 1 has no proof"}},
		"an unknown decision":   {"- [ ] 1. The shop opens — D1, D7 · proved by `a`", planRow, []string{"9: task 1 names D7"}},
		"a task without number": {"- [ ] The shop opens · proved by `a`", planRow, []string{"9: a task has no number"}},
		"a number used twice":   {planTask + "\n" + planTask, planRow, []string{"10: task 1 is there twice"}},
		"a fix of no row":       {planTask + "\n- [ ] fix: G8 — it stayed shut", planRow, []string{"10: the task fixes row G8"}},
		"a row without id":      {planTask, "|  | It opens | local | `a` | — |", []string{"15: a row has no id"}},
		"an id used twice":      {planTask, planRow + "\n" + planRow, []string{"16: row G1 is there twice"}},
		"the hub's own id":      {planTask, "| gate | It opens | local | `a` | — |", []string{"15: the id gate"}},
		"an id with a slash":    {planTask, "| ../x | It opens | local | `a` | — |", []string{"15: the id ../x"}},
		"no behaviour":          {planTask, "| G1 |  | local | `a` | — |", []string{"15: row G1 has no behaviour"}},
		"an unknown place":      {planTask, "| G1 | It opens | moon, far | `a` | — |", []string{"15: row G1 has the place moon"}},
		"two commands":          {planTask, "| G1 | It opens | local | `a` then `b` | — |", []string{"15: row G1 has no command"}},
		"a bar that splits":     {planTask, "| G1 | It opens | local | `a | b` | — |", []string{"15: row G1 has no command"}},
		"a short row":           {planTask, "| G1 | It opens |", []string{"15: row G1 has no place", "15: row G1 has no command"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wantGaps(t, ReadPlan(planSpec(c.tasks, c.rows)).Gaps([]string{"paid"}), c.want)
		})
	}
}

func wantGaps(t *testing.T, gaps []Gap, want []string) {
	t.Helper()

	ok := len(gaps) == len(want)
	for i := 0; ok && i < len(want); i++ {
		ok = strings.HasPrefix(gaps[i].String(), "line "+want[i]) && gaps[i].Fix != ""
	}

	if !ok {
		t.Fatalf("got %d gaps, want %q:\n%v", len(gaps), want, gaps)
	}
}

func TestCheckPlan_NoPlanAndTheOldTable(t *testing.T) {
	t.Parallel()

	wantGaps(t, ReadPlan("# INK-7\n\n## Log\n").Gaps(nil), []string{"1: the spec has no ## Plan"})

	old := strings.Replace(planSpec(planTask, "| It opens | local | `just test` | — |"), "| # | Behaviour", "| Behaviour", 1)
	wantGaps(t, ReadPlan(old).Gaps(nil), []string{"7: no gate row", "13: the gate table has no # column"})
}

func TestReadPlan_Tasks(t *testing.T) {
	t.Parallel()

	tasks := ReadPlan(planSpec("- [x] 1. Read D9 — D1 · proved by `a \"x\"`, `b`\n- [ ] fix: G1 — it stayed shut\n```\n- [ ] 3. An example\n```", planRow)).Tasks
	if len(tasks) != 2 {
		t.Fatalf("got %+v", tasks)
	}

	if a := tasks[0]; !a.Done || a.Number != "1" || strings.Join(a.Proofs, "|") != `a "x"|b` || strings.Join(a.Decisions, " ") != "D1" {
		t.Fatalf("got %+v", a)
	}

	if b := tasks[1]; b.Done || b.Fixes != "G1" {
		t.Fatalf("got %+v", b)
	}
}

// The specs of this repository are what the reader has to understand.
func TestReadPlan_ThisRepository(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "specs", "INK-2-evidence-backed-spec-flow.md"))
	if os.IsNotExist(err) {
		t.Skip("the spec is archived")
	}

	if err != nil {
		t.Fatal(err)
	}

	p := ReadPlan(string(raw))
	if gaps := p.Gaps([]string{"paid"}); len(gaps) > 0 {
		t.Fatalf("%v", gaps)
	}
}
