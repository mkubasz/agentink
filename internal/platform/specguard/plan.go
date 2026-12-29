// Package specguard reads the plan of a spec, says what is missing in it, and
// runs the commands of its gate rows in a checkout (ADR 0074).
package specguard

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// PlaceBrowser is the place whose rows a person or an agent looks at.
const PlaceBrowser = "browser"

// maxItems is how many tasks, and how many rows, a plan may have.
const maxItems = 100

// Ids of the rows that a spec has without writing them.
const (
	RowGate = "gate" // the project's own verification
	RowPlan = "plan" // the completeness of the plan
)

// Plan is what a spec promises: its tasks and the rows of its gate table.
type Plan struct {
	Tasks []Task
	Rows  []Row

	line      int // of the heading; 0 when the spec has no plan
	decisions map[string]bool
	unread    []Gap // lines that look like a task or a table and are none
}

// Task is one line of a plan's task list.
type Task struct {
	Line   int
	Number string
	// Fixes is the id of the row that a red gate asks to repair; such a task has no number.
	Fixes     string
	Done      bool
	Decisions []string
	Proofs    []string // commands
}

// Name is what a task is known by in every edition of a plan.
func (t Task) Name() string {
	if t.Fixes != "" {
		return "fix: " + t.Fixes
	}

	return t.Number
}

// Gap is something that a plan lacks.
type Gap struct {
	Line    int    `json:"line"`
	Problem string `json:"problem"`
	Fix     string `json:"fix"`
}

func (g Gap) String() string {
	return fmt.Sprintf("line %d: %s\n  Fix: %s", g.Line, g.Problem, g.Fix)
}

var (
	idPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	taskLine   = regexp.MustCompile(`^- \[([ xX])\] (?:(\d+)\. |fix: ([^\s:]+) — )?(.*)$`)
	anyBox     = regexp.MustCompile(`^[\s>]*(?:[-*+]|\d+[.)])\s+\[[ xX]\](?:[^(\[]|$)`)
	proofWords = regexp.MustCompile(`(?i)\bproved by\b`)
	codeSpan   = regexp.MustCompile("`([^`]+)`")
	decisionID = regexp.MustCompile(`\bD\d+\b`)
	// decided is a line of ## Decisions that holds one: a list item, a table row or a heading.
	decided = regexp.MustCompile(`^[-*#|\s]*(D\d+)\b`)
)

// ReadPlan reads the plan of a spec's text.
func ReadPlan(spec string) Plan {
	p := Plan{decisions: map[string]bool{}}
	lines := strings.Split(spec, "\n")

	from, to := section(lines, "Decisions")
	for _, line := range lines[from:to] {
		if m := decided.FindStringSubmatch(line); m != nil {
			p.decisions[m[1]] = true
		}
	}

	if from, to = section(lines, "Plan"); from > 0 {
		p.line = from
		p.readTasks(lines[from:to], from+1)
		p.readRows(lines[from:to], from+1)
	}

	return p
}

// section is the range of lines under a heading, 0 and 0 when there is none.
// Inside a code block nothing is a heading, and its lines are emptied.
func section(lines []string, name string) (from, to int) {
	inFence := false

	for i, line := range lines {
		fence := strings.HasPrefix(strings.TrimSpace(line), "```")
		if fence {
			inFence = !inFence
		}

		switch {
		case fence || inFence:
			lines[i] = ""
		case from == 0 && strings.TrimSpace(line) == "## "+name:
			from = i + 1
		case from > 0 && strings.HasPrefix(line, "## "):
			return from, i
		}
	}

	if from == 0 {
		return 0, 0
	}

	return from, len(lines)
}

func (p *Plan) readTasks(lines []string, first int) {
	for i := 0; i < len(lines); i++ {
		m := taskLine.FindStringSubmatch(strings.TrimRight(lines[i], "\r"))
		if m == nil {
			p.readBox(lines[i], first+i)

			continue
		}

		t := Task{Line: first + i, Done: m[1] != " ", Number: m[2], Fixes: m[3]}
		parts := []string{m[4]}

		for i+1 < len(lines) && strings.HasPrefix(lines[i+1], "  ") && strings.TrimSpace(lines[i+1]) != "" {
			i++

			p.readBox(lines[i], first+i)

			parts = append(parts, strings.TrimSpace(lines[i]))
		}

		text := strings.Join(parts, " ")

		if at := proofWords.FindAllStringIndex(text, -1); at != nil {
			last := at[len(at)-1]
			for _, span := range codeSpan.FindAllStringSubmatch(text[last[1]:], -1) {
				t.Proofs = append(t.Proofs, span[1])
			}

			text = text[:last[0]]
		}

		if dash := strings.LastIndex(text, "—"); dash >= 0 {
			t.Decisions = decisionID.FindAllString(text[dash:], -1)
		}

		p.Tasks = append(p.Tasks, t)
	}
}

// readBox notes a box that is no task: nothing would ask whether it is ticked.
func (p *Plan) readBox(line string, at int) {
	if anyBox.MatchString(line) {
		p.unread = append(p.unread, Gap{
			at, "a box that is not a task of the list",
			"write it as a task of its own, - [ ] <number>. <task> — proved by `<command>`, or without the box",
		})
	}
}

func (p *Plan) readRows(lines []string, first int) {
	inTable := false

	for i, line := range lines {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			inTable = false

			continue
		}

		cells := splitCells(line)

		switch {
		case isHeader(cells, gateHeader):
			inTable = true
		case isHeader(cells, gateHeader[1:]):
			p.unread = append(p.unread, Gap{
				first + i, "the gate table has no # column",
				"give it the header | # | Behaviour | Where | Command | Result | and every row an id such as G1",
			})
		case inTable && !isRule(cells):
			r := newRow(cells)
			r.Line = first + i
			p.Rows = append(p.Rows, r)
		}
	}
}

// Gaps are all the things a complete plan would have, in the order of their
// lines. ownerPlaces are the places that only the owner starts.
func (p Plan) Gaps(ownerPlaces []string) []Gap {
	if p.line == 0 {
		return []Gap{{1, "the spec has no ## Plan", "write the plan: its tasks and its gate table"}}
	}

	gaps := slices.Clone(p.unread)

	tooMany := func(n int, what string) {
		if n > maxItems {
			gaps = append(gaps, Gap{p.line, fmt.Sprintf("%d %s, and a plan has at most %d", n, what, maxItems), "split the spec"})
		}
	}

	tooMany(len(p.Tasks), "tasks")
	tooMany(len(p.Rows), "gate rows")

	if len(p.Tasks) == 0 {
		gaps = append(gaps, Gap{p.line, "no task", "add a line: - [ ] 1. <task> — proved by `<command>`"})
	}

	if len(p.Rows) == 0 {
		gaps = append(gaps, Gap{p.line, "no gate row", "add a table | # | Behaviour | Where | Command | Result | with one row for each promise"})
	}

	gaps = append(gaps, p.taskGaps()...)
	gaps = append(gaps, p.rowGaps(append([]string{PlaceLocal, PlaceBrowser}, ownerPlaces...))...)

	slices.SortStableFunc(gaps, func(a, b Gap) int { return cmp.Compare(a.Line, b.Line) })

	return gaps
}

func (p Plan) taskGaps() []Gap {
	var gaps []Gap

	seen := map[string]bool{}

	for _, t := range p.Tasks {
		add := func(fix, problem string, args ...any) {
			gaps = append(gaps, Gap{t.Line, fmt.Sprintf(problem, args...), fix})
		}

		if t.Fixes != "" {
			if !slices.ContainsFunc(p.Rows, func(r Row) bool { return r.ID == t.Fixes }) {
				add("name a row of the gate table", "the task fixes row %s, which the table does not have", t.Fixes)
			}

			continue
		}

		if t.Number == "" {
			add("write it as - [ ] 1. <task>, or - [ ] fix: <row id> — <what was red>", "a task has no number")

			continue
		}

		if seen[t.Number] {
			add("give every task its own number", "task %s is there twice", t.Number)
		}

		seen[t.Number] = true

		if len(t.Proofs) == 0 {
			add("end it with: proved by `<command>`", "task %s has no proof", t.Number)
		}

		for _, d := range t.Decisions {
			if !p.decisions[d] {
				add("write the decision there, or name another one", "task %s names %s, which ## Decisions does not hold", t.Number, d)
			}
		}
	}

	return gaps
}

func (p Plan) rowGaps(places []string) []Gap {
	var gaps []Gap

	seen := map[string]bool{}

	for _, r := range p.Rows {
		add := func(fix, problem string, args ...any) {
			gaps = append(gaps, Gap{r.Line, fmt.Sprintf(problem, args...), fix})
		}

		const ownID = "give the row an id of its own, such as G1"

		switch {
		case r.ID == "":
			add(ownID, "a row has no id")
		case r.ID == RowGate || r.ID == RowPlan:
			add(ownID, "the id %s is the hub's own", r.ID)
		case !idPattern.MatchString(r.ID):
			add(ownID, "the id %s has other characters than letters, digits, dots and dashes", r.ID)
		case seen[r.ID]:
			add(ownID, "row %s is there twice", r.ID)
		}

		seen[r.ID] = true

		if r.Behaviour == "" {
			add("say what a user of the product sees", "row %s has no behaviour", r.ID)
		}

		known := "start Where with one of: " + strings.Join(places, ", ")

		switch {
		case r.Place == "":
			add(known, "row %s has no place", r.ID)
		case !slices.Contains(places, r.Place):
			add(known, "row %s has the place %s, which this project does not know", r.ID, r.Place)
		}

		if r.Run == "" && !strings.HasPrefix(strings.ToLower(r.Command), "by hand") {
			add("write one command in backticks and nothing else, a | in it as \\|, or start with: by hand", "row %s has no command that can be run", r.ID)
		}
	}

	return gaps
}
