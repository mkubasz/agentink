package cli

import (
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// Colour, a clipboard write, a screen that is wiped, text turned around, and a
// line that would pass for one of agentink-cli's own.
const agentText = "do\x1b[31mne\x1b]52;c;cHduZWQ=\x07\x1b[2J \u202ecod.exe\nFORGED line"

func agentTextHub(t *testing.T) string {
	t.Helper()

	clipped := &api.ClippedText{Text: agentText}
	question := api.InboxRow{QuestionID: "Q1", Title: agentText, Kind: "decision", Status: "asked"}
	spec := api.SpecSummary{ID: "INK-1", Project: "web", Title: agentText, Summary: agentText, Column: "QA"}
	trip := api.ScoutExpedition{ID: "E1", Topic: agentText, ScholarNote: agentText, Waypoints: []api.ScoutWaypoint{{ID: "w1", Title: agentText}}}

	mux := http.NewServeMux()

	for pattern, body := range map[string]any{
		"GET /v1/inbox":             []api.InboxRow{question},
		"GET /v1/questions/{id}":    api.Question{QuestionID: "Q1", Title: agentText, Status: "confirmed", Words: agentText},
		"GET /v1/specs":             []api.SpecSummary{spec},
		"GET /v1/plans":             []api.PlanView{{ID: "PL-1", Project: "web", Title: agentText}},
		"GET /v1/missions":          []api.MissionView{{MissionID: "M1", Project: "web", SpecID: agentText}},
		"GET /v1/scout/expeditions": []api.ScoutExpedition{trip},
		"GET /v1/reviews/{id}":      api.MissionReview{ID: "R1", Note: agentText, Comments: []api.ReviewComment{{Path: agentText, Text: agentText, Quote: agentText}}},
		"GET /v1/hosts":             api.HostsResponse{Hosts: []api.Host{{Name: "vps", Version: agentText, Warnings: []string{agentText}}}},
		"GET /v1/projects/{slug}/specs/{id}": api.SpecDetail{
			SpecSummary: spec, Questions: []api.InboxRow{question}, Tasks: []api.SpecTask{{Index: 1, Text: agentText}},
			AgentContext: api.SpecAgentContext{RawMarkdown: "# " + agentText},
		},
		"GET /v1/missions/{id}/activity": api.MissionActivityPage{State: "working", Records: []api.MissionActivity{{Seq: 1, Kind: "tool_end", Tool: agentText, Output: clipped}}},
		"GET /v1/missions/{id}/resume": api.MissionResume{
			Mission:           api.MissionView{MissionID: "M1"},
			WhereLeftOff:      api.MissionResumeState{ResumeHeadline: agentText, LastAgentReply: agentText},
			PendingQuestions:  []api.MissionResumeQuestion{{QuestionID: "Q1", Title: agentText}},
			AnsweredQuestions: []api.MissionResumeQuestion{{QuestionID: "Q2", Title: agentText, AnswerWords: agentText}},
		},
		"GET /v1/scout/expeditions/{id}":            trip,
		"POST /v1/projects/{slug}/missions/preview": api.MissionPreviewResponse{CommandPreview: "claude '" + agentText + "'"},
	} {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, _ *http.Request) { httpapi.WriteJSON(w, http.StatusOK, body) })
	}

	mux.HandleFunc("POST /v1/missions/{id}/stop", func(w http.ResponseWriter, _ *http.Request) {
		httpapi.WriteJSON(w, http.StatusConflict, api.Error{Error: agentText})
	})

	socket := filepath.Join(shortSocketDir(t), "ink.sock")
	serveOn(t, socket, mux)

	return socket
}

func TestCLI_CleansAgentText(t *testing.T) {
	t.Parallel()

	socket := agentTextHub(t)
	control := regexp.MustCompile("[\\x00-\\x08\\x0b-\\x1f\\x7f-\u009f\u202e]")

	for _, line := range []string{
		"inbox",
		"answer Q1",
		"spec list",
		"spec show INK-1 --project web",
		"spec show INK-1 --project web --full",
		"plan list",
		"mission list",
		"mission show M1",
		"mission resume M1",
		"mission stop M1",
		"review show R1",
		"host ls",
		"scout list",
		"scout show E1",
	} {
		r := ink(socket, nil, "/", "", strings.Fields(line)...)
		out := r.stdout + r.stderr

		if control.MatchString(out) || !strings.Contains(out, "done ‹U+202E›cod.exe") {
			t.Errorf("agentink-cli %s: exit %d, printed %q", line, r.code, out)
		}

		// An answer of the owner, a whole spec and an error keep their lines.
		whole := line == "answer Q1" || strings.HasSuffix(line, "--full") || r.code != clikit.ExitOK
		if !whole && strings.Contains(out, "\nFORGED") {
			t.Errorf("agentink-cli %s: a title begins a line of its own: %q", line, out)
		}
	}

	for _, line := range []string{"inbox --json", "mission show M1 --json"} {
		if r := ink(socket, nil, "/", "", strings.Fields(line)...); !strings.Contains(r.stdout, `do\u001b[31mne`) || !strings.Contains(r.stdout, "\u202ecod.exe") {
			t.Errorf("agentink-cli %s changed what the hub said: %q", line, r.stdout)
		}
	}
}

// The owner reads the command that a launch would run, and may run it: its lines stay.
func TestCLI_PreviewKeepsTheLinesOfTheCommand(t *testing.T) {
	t.Parallel()

	r := ink(agentTextHub(t), nil, "/", "", "mission", "preview", "--project", "web", "go")
	if r.code != clikit.ExitOK || !strings.Contains(r.stdout, "command: claude 'done ‹U+202E›cod.exe") || !strings.Contains(r.stdout, "\nFORGED") || strings.Contains(r.stdout, "\x1b") {
		t.Errorf("exit %d, printed %q", r.code, r.stdout+r.stderr)
	}
}

func TestCLI_CleansWhatAMachineSays(t *testing.T) {
	t.Parallel()

	var stderr strings.Builder

	c := clikit.Env{Stderr: &stderr}
	if code := c.Exit(clikit.Machine("air: "+agentText, clikit.ExitError)); code != clikit.ExitError {
		t.Fatalf("exit = %d, want %d", code, clikit.ExitError)
	}

	if out := stderr.String(); strings.ContainsAny(out, "\x1b\u202e") || !strings.HasPrefix(out, "agentink-cli: air: done ‹U+202E›cod.exe") {
		t.Fatalf("printed %q", out)
	}
}
