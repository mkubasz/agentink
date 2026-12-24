package domain

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// GoldenTest is one golden test in a run, "T1", with what the model put out last.
type GoldenTest struct {
	Ref, ID, Input, Expected, Output string
}

// PickTests are the golden tests that a run runs: the first ones, in the Order's
// sequence. Shown has all of them, with the ones left out named as not run. Whether
// a test is stored as passed plays no part.
func PickTests(all []api.OrderGoldenTest) (run []GoldenTest, shown []api.ImproveGolden) {
	for _, g := range all {
		left := len(run) == MaxRunTests || strings.TrimSpace(g.Input) == ""
		if !left {
			run = append(run, GoldenTest{Ref: "T" + strconv.Itoa(len(run)+1), ID: g.ID, Input: g.Input, Expected: g.Expected})
		}

		shown = append(shown, api.ImproveGolden{ID: g.ID, Input: g.Input, Expected: g.Expected, NotRun: left})
	}

	return run, shown
}

// CutOutput keeps the start of a long output and says that it was cut.
func CutOutput(s string) string {
	if len(s) <= MaxOutputBytes {
		return s
	}

	note := fmt.Sprintf("\n[cut here: the output has %d KB]", kilobytes(s))
	end := MaxOutputBytes - len(note)

	for !utf8.RuneStart(s[end]) {
		end--
	}

	return s[:end] + note
}

// Outputs are the outputs of the golden tests with what the judge said of them.
func Outputs(tests []GoldenTest, verdicts map[string]api.ImproveAnswer) []*api.ImproveOutput {
	out := make([]*api.ImproveOutput, len(tests))

	for i, g := range tests {
		a := answerOf(verdicts, g.Ref)
		out[i] = &api.ImproveOutput{Output: g.Output, Answer: a.Answer, Why: a.Why}
	}

	return out
}

func testRefs(tests []GoldenTest) []string {
	refs := make([]string, len(tests))
	for i, g := range tests {
		refs[i] = g.Ref
	}

	return refs
}

func testLines(tests []GoldenTest) string {
	var b strings.Builder

	for _, g := range tests {
		raw, _ := json.Marshal(struct { //nolint:errchkjson // strings always marshal
			Ref      string `json:"test"`
			Input    string `json:"input"`
			Expected string `json:"expected"`
			Output   string `json:"output"`
		}{g.Ref, g.Input, g.Expected, g.Output})

		b.Write(raw)
		b.WriteByte('\n')
	}

	return b.String()
}

func askGolden(b *strings.Builder, tests []GoldenTest) {
	if len(tests) == 0 {
		return
	}

	tagged(b, "golden_tests", testLines(tests))
	b.WriteString("The text is a prompt. Each golden test has an input, what the owner expects, and the output of a model that was given " +
		"the prompt and the input. For each one say \"passed\" when the output does what is expected, otherwise \"failed\". " +
		"Judge the output itself, not what the prompt asks for.\n")
}

func goldenForm(tests []GoldenTest) string {
	if len(tests) == 0 {
		return ""
	}

	return `,"golden":[{"test":"T1","answer":"passed | failed","why":"one line"}]`
}
