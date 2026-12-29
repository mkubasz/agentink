package specguard

import (
	"fmt"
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

// A spec of this repository as it stood while it was built.
func TestReadPlan_ARealSpec(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(filepath.Join("testdata", "spec.md"))
	if err != nil {
		t.Fatal(err)
	}

	p := ReadPlan(string(raw))
	if gaps := p.Gaps([]string{"paid"}); len(gaps) > 0 || len(p.Tasks) != 15 || len(p.Rows) != 29 {
		t.Fatalf("%d tasks, %d rows, %v", len(p.Tasks), len(p.Rows), gaps)
	}
}

// A box that is no task of the list would be left open unseen.
func TestCheckPlan_BoxesThatAreNoTasks(t *testing.T) {
	t.Parallel()

	for _, box := range []string{
		"  - [ ] the back door", "* [ ] 2. The back door", "-  [x] 2. The back door", "\t- [ ] the back door",
		"1. [ ] the back door", "2) [x] the back door", "> - [ ] the back door", "- [ ]", "- [ ]the back door",
	} {
		p := ReadPlan("## Plan\n\n- [x] 1. The shop opens — proved by `just test`\n" + box + "\n\n" +
			"| # | Behaviour | Where | Command | Result |\n|---|---|---|---|---|\n| G1 | Open | local | `just open` | — |\n")

		if gaps := p.Gaps(nil); len(gaps) != 1 || gaps[0].Line != 4 || !strings.Contains(gaps[0].Problem, "box") {
			t.Errorf("%q: %v", box, gaps)
		}
	}
}

// A link is no box.
func TestCheckPlan_LinkInAList(t *testing.T) {
	t.Parallel()

	p := ReadPlan("## Plan\n\n- [x] 1. The shop opens — proved by `just test`\n- [x](https://example.com)\n- [x][docs]\n\n" +
		"| # | Behaviour | Where | Command | Result |\n|---|---|---|---|---|\n| G1 | Open | local | `just open` | — |\n")
	if gaps := p.Gaps(nil); len(gaps) != 0 {
		t.Fatal(gaps)
	}
}

func TestCheckPlan_TooBig(t *testing.T) {
	t.Parallel()

	plan := func(tasks, rows int) Plan {
		var b strings.Builder

		b.WriteString("## Plan\n\n")

		for i := range tasks {
			fmt.Fprintf(&b, "- [ ] %d. A task — proved by `just test`\n", i+1)
		}

		b.WriteString("\n| # | Behaviour | Where | Command | Result |\n|---|---|---|---|---|\n")

		for i := range rows {
			fmt.Fprintf(&b, "| G%d | Open | local | `just open` | — |\n", i+1)
		}

		return ReadPlan(b.String())
	}

	if gaps := plan(100, 100).Gaps(nil); len(gaps) != 0 {
		t.Fatalf("at the limit: %v", gaps)
	}

	gaps := plan(101, 102).Gaps(nil)
	if len(gaps) != 2 || !strings.Contains(gaps[0].Problem, "101 tasks") || !strings.Contains(gaps[1].Problem, "102 gate rows") ||
		!strings.Contains(gaps[0].Problem, "100") {
		t.Fatalf("past the limit: %v", gaps)
	}
}
