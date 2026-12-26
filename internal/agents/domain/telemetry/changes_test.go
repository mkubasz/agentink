package telemetry_test

import (
	"maps"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/telemetry"
	"github.com/mkubasz/agentink/internal/platform/api"
)

func TestParseGitStatus(t *testing.T) {
	t.Parallel()

	out := " M internal/app/app.go\x00A  docs/new.md\x00 D gone.txt\x00?? notes/todo.md\x00AM staged-then-edited.go\x00AD added-then-removed.go\x00!! ignored.log\x00MM both.go\x00 A intent.go\x00D  uncached.go\x00?? uncached.go\x00"

	got := telemetry.ParseGitStatus([]byte(out))

	want := []telemetry.GitStatusEntry{
		{Path: "internal/app/app.go", Status: telemetry.ChangeModified},
		{Path: "docs/new.md", Status: telemetry.ChangeAdded},
		{Path: "gone.txt", Status: telemetry.ChangeDeleted},
		{Path: "notes/todo.md", Status: telemetry.ChangeAdded, Untracked: true},
		{Path: "staged-then-edited.go", Status: telemetry.ChangeAdded},
		{Path: "both.go", Status: telemetry.ChangeModified},
		{Path: "intent.go", Status: telemetry.ChangeAdded},
		// `git rm --cached`: deleted in the index, still on disk; one row.
		{Path: "uncached.go", Status: telemetry.ChangeModified},
	}

	if len(got) != len(want) {
		t.Fatalf("ParseGitStatus = %+v, want %+v", got, want)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseNumstat(t *testing.T) {
	t.Parallel()

	out := "12\t3\tinternal/app/app.go\x00-\t-\tdocs/report.pdf\x000\t7\tgone.txt\x00"

	got := telemetry.ParseNumstat([]byte(out))

	if n := got["internal/app/app.go"]; n.Additions != 12 || n.Deletions != 3 || n.Binary {
		t.Errorf("app.go = %+v, want +12 -3", n)
	}

	if n := got["docs/report.pdf"]; !n.Binary {
		t.Errorf("report.pdf = %+v, want binary", n)
	}

	if n := got["gone.txt"]; n.Deletions != 7 {
		t.Errorf("gone.txt = %+v, want -7", n)
	}
}

func TestAgentTouchedPaths(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 12, 18, 11, 0, 0, 0, time.UTC)
	rec := func(seq int64, kind, tool, input string) api.MissionActivity {
		return api.MissionActivity{
			Seq: seq, At: at.Add(time.Duration(seq) * time.Second), Kind: kind, Tool: tool,
			Input: &api.ClippedText{Text: input},
		}
	}

	records := []api.MissionActivity{
		rec(1, api.ActivityToolStart, "Write", `{"file_path":"/repo/internal/a.go","content":"package a"}`),
		rec(2, api.ActivityToolEnd, "Write", `{"file_path":"/repo/internal/a.go","content":"package a"}`),
		// Clipped input: invalid JSON after the head, the path still reads.
		rec(3, api.ActivityToolEnd, "Edit", `{"file_path":"/repo/docs/x \"q\".md","old_string":"aaa…[clipped 9000 bytes]…`),
		rec(4, api.ActivityToolEnd, "edit", `{"path":"cmd/agentink-cli/main.go","newText":"x"}`),
		rec(5, api.ActivityToolFailed, "Write", `{"file_path":"/repo/failed.go"}`),
		rec(6, api.ActivityToolEnd, "Read", `{"file_path":"/repo/read-only.go"}`),
		rec(7, api.ActivityToolEnd, "Write", `{"file_path":"/elsewhere/outside.go"}`),
		rec(8, api.ActivityToolEnd, "NotebookEdit", `{"notebook_path":"/private/repo/nb.ipynb"}`),
		rec(9, api.ActivityToolEnd, "Edit", `{"file_path":"/repo/internal/a.go"}`),
	}

	got := telemetry.AgentTouchedPaths(records, "/repo", "/repo", "/private/repo")

	wantSeq := map[string]int64{
		"internal/a.go":            9,
		`docs/x "q".md`:            3,
		"cmd/agentink-cli/main.go": 4,
		"nb.ipynb":                 8,
	}

	if len(got) != len(wantSeq) {
		t.Fatalf("AgentTouchedPaths = %+v, want keys %v", got, wantSeq)
	}

	for path, seq := range wantSeq {
		touch, ok := got[path]
		if !ok {
			t.Errorf("missing %q", path)

			continue
		}

		if touch.LastSeq != seq {
			t.Errorf("%q last seq = %d, want %d", path, touch.LastSeq, seq)
		}
	}

	if got["internal/a.go"].Writes != 2 {
		t.Errorf("internal/a.go writes = %d, want 2 (finished tool calls only)", got["internal/a.go"].Writes)
	}
}

func TestAgentTouchedPathsFromSubdirCwd(t *testing.T) {
	t.Parallel()

	rec := func(seq int64, input string) api.MissionActivity {
		return api.MissionActivity{Seq: seq, Kind: api.ActivityToolEnd, Tool: "Write", Input: &api.ClippedText{Text: input}}
	}

	records := []api.MissionActivity{
		rec(1, `{"file_path":"x.go"}`),
		rec(2, `{"file_path":"/tmp/repo/sub/y.go"}`),
	}

	got := telemetry.AgentTouchedPaths(records, "/private/tmp/repo/sub", "/private/tmp/repo", "/tmp/repo")

	for _, path := range []string{"sub/x.go", "sub/y.go"} {
		if _, ok := got[path]; !ok {
			t.Errorf("AgentTouchedPaths = %+v, missing %q", got, path)
		}
	}
}

// agy sends Path after the file's content, so a clipped input keeps it in the
// tail; a "Path" inside the content is escaped and never read as the key.
func TestAgentTouchedPathsFromAgy(t *testing.T) {
	t.Parallel()

	rec := func(seq int64, tool, input string) api.MissionActivity {
		return api.MissionActivity{Seq: seq, Kind: api.ActivityToolEnd, Tool: tool, Input: &api.ClippedText{Text: input}}
	}

	records := []api.MissionActivity{
		rec(1, "write_file", `{"Content":"{\"Path\":\"/repo/not-this.go\"…[clipped 9000 bytes]…}","Overwrite":true,"Path":"/repo/internal/new.go"}`),
		rec(2, "edit_file", `{"Edits":[{"Target":"a","Replacement":"b"}],"Path":"/repo/internal/a.go"}`),
		rec(3, "read_file", `{"Path":"/repo/read-only.go"}`),
	}

	got := telemetry.AgentTouchedPaths(records, "/repo", "/repo")

	if len(got) != 2 || got["internal/new.go"].LastSeq != 1 || got["internal/a.go"].LastSeq != 2 {
		t.Fatalf("AgentTouchedPaths = %+v, want internal/new.go and internal/a.go", got)
	}
}

func TestParseNameStatus(t *testing.T) {
	t.Parallel()

	got := telemetry.ParseNameStatus([]byte("M\x00internal/app/app.go\x00A\x00docs/new file.md\x00D\x00gone.txt\x00T\x00link\x00"))
	want := map[string]string{
		"internal/app/app.go": telemetry.ChangeModified,
		"docs/new file.md":    telemetry.ChangeAdded,
		"gone.txt":            telemetry.ChangeDeleted,
		"link":                telemetry.ChangeModified,
	}

	if !maps.Equal(got, want) {
		t.Fatalf("ParseNameStatus = %v, want %v", got, want)
	}
}
