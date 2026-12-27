package cli

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

func TestCLI_JSONInterspersed_AnswerStatusProjectAndEndOfFlags(t *testing.T) {
	t.Parallel()

	sock, _ := hubDaemon(t)
	repo := t.TempDir()

	specFile := filepath.Join(repo, "docs/specs/INK-4-demo.md")
	if err := os.MkdirAll(filepath.Dir(specFile), 0o700); err != nil {
		t.Fatal(err)
	}

	const card = "---\nid: INK-4\ntitle: Demo\nstep: developer\nstatus: doing\nbranch: main\nupdated: 2026-12-15\ntags: [spec/INK-4, step/developer, branch/main, status/doing]\n---\n<!-- spec-card -->\n\n# INK-4 — Demo\n\n## Log\n- 2026-12-15 10:00 — opened\n"
	if err := os.WriteFile(specFile, []byte(card), 0o600); err != nil {
		t.Fatal(err)
	}

	// project add with --specs-dir and trailing --json.
	rAdd := ink(sock, nil, repo, "", "project", "add", repo, "--slug", "demo", "--specs-dir", "docs/specs", "--json")
	if rAdd.code != clikit.ExitOK || !json.Valid([]byte(rAdd.stdout)) {
		t.Fatalf("project add trailing --json: %+v", rAdd)
	}

	// Zero-arg commands with trailing --json.
	for _, cmd := range [][]string{{"status", "--json"}, {"project", "list", "--json"}, {"device", "list", "--json"}} {
		r := ink(sock, nil, repo, "", cmd...)
		if r.code != clikit.ExitOK || !json.Valid([]byte(r.stdout)) {
			t.Fatalf("%v failed: %+v", cmd, r)
		}
	}

	// Ask with --round-id and confirm via client, then test BOTH --json positions on answer.
	qBody := `{"kind":"decision","title":"Use JSON?","options":[{"key":"A","label":"Yes"},{"key":"B","label":"No"}]}`

	rAsk := ink(sock, nil, repo, qBody, "ask", "--round-id", "ink4-r1", "-", "--json")
	if rAsk.code != clikit.ExitOK {
		t.Fatalf("ask --round-id failed: %+v", rAsk)
	}

	var asked api.AskResponse
	if err := json.Unmarshal([]byte(rAsk.stdout), &asked); err != nil {
		t.Fatalf("decode ask: %v (%s)", err, rAsk.stdout)
	}

	assertInterspersedAnswerAndEndOfFlags(t, sock, repo, specFile, asked.QuestionID)
}

func assertInterspersedAnswerAndEndOfFlags(t *testing.T, sock, repo, specFile, qid string) {
	t.Helper()

	c := client.New(sock)
	if _, err := c.ConfirmAnswer(context.Background(), qid, api.ConfirmAnswerRequest{
		QuestionRev: 1, Words: "A",
	}); err != nil {
		t.Fatalf("ConfirmAnswer: %v", err)
	}

	rLead := ink(sock, nil, repo, "", "--json", "answer", qid)
	rTrail := ink(sock, nil, repo, "", "answer", qid, "--json")

	if rLead.code != clikit.ExitOK || rTrail.code != clikit.ExitOK {
		t.Fatalf("answer --json failed: lead=%+v trail=%+v", rLead, rTrail)
	}

	var qLead, qTrail api.Question
	if err := json.Unmarshal([]byte(rLead.stdout), &qLead); err != nil || qLead.RoundID != "ink4-r1" {
		t.Fatalf("leading --json answer = (%+v, %v)", qLead, err)
	}

	if err := json.Unmarshal([]byte(rTrail.stdout), &qTrail); err != nil || qTrail.QuestionID != qid {
		t.Fatalf("trailing --json answer = (%+v, %v)", qTrail, err)
	}

	// End-of-flags `--`: `agentink-cli spec log INK-4 -- --json` treats `--json` as log message, NOT a flag.
	rLog := ink(sock, nil, repo, "", "spec", "log", "INK-4", "--", "--json")
	if rLog.code != clikit.ExitOK || !strings.Contains(rLog.stdout, "--json") {
		t.Fatalf("spec log -- --json: %+v", rLog)
	}

	disk, err := os.ReadFile(specFile) //nolint:gosec // test temp path
	if err != nil || !strings.Contains(string(disk), "— --json") {
		t.Fatalf("spec log did not append literal --json:\n%s", string(disk))
	}
}

func setupMissionCLIDaemon(t *testing.T) (string, string) {
	t.Helper()

	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	sock := filepath.Join(dir, "d.sock")
	repo := t.TempDir()

	fakeRex := filepath.Join(dir, "fake-rex")

	const script = `#!/bin/sh
if echo "$*" | grep -q "session.list"; then echo '{"sessions":[]}'; exit 0; fi
if echo "$*" | grep -q "session.create"; then cat >/dev/null; echo '{"session_id":"session:s1","initial_windows":[{"window_id":"window:w1","block_ids":["block:b1"],"revision":1}]}'; exit 0; fi
if echo "$*" | grep -q "block.method"; then BODY=$(cat); printf '%s' "$BODY" | grep -q '"method":"process"' || { echo 'status=404 code=method_not_found' >&2; exit 3; }; echo '{"last_exit":null}'; exit 0; fi
if echo "$*" | grep -q "session.focus_block"; then cat >/dev/null; echo '{"revision":2}'; exit 0; fi
if echo "$*" | grep -q "client.list"; then cat >/dev/null; echo '{"clients":[]}'; exit 0; fi
if echo "$*" | grep -q "block.close"; then cat >/dev/null; echo '{"block_id":"block:b1","revision":3}'; exit 0; fi
exit 0
`
	if err := os.WriteFile(fakeRex, []byte(script), 0o700); err != nil { //nolint:gosec // test executable stub
		t.Fatal(err)
	}

	a, err := app.New(config.Config{
		DataDir:           dataDir,
		SocketPath:        sock,
		RenderOff:         true,
		RexBin:            fakeRex,
		EnableAgentLaunch: true,
	}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())

	ln, err := httpapi.ListenUnix(ctx, sock)
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	done := make(chan struct{})

	go func() { _ = httpapi.Serve(ctx, ln, a.Handler()); close(done) }()

	t.Cleanup(func() { cancel(); <-done; _ = a.Close() })

	return sock, repo
}

func TestCLI_Mission_PreviewLaunchListFocusStopAndAskRoundID(t *testing.T) {
	t.Parallel()

	sock, repo := setupMissionCLIDaemon(t)

	if r := ink(sock, nil, repo, "", "project", "add", repo, "--slug", "demo"); r.code != clikit.ExitOK {
		t.Fatalf("project add: %+v", r)
	}

	rPrev := ink(sock, nil, repo, "", "mission", "preview", "--project", "demo", "Implement INK-4", "--json")
	if rPrev.code != clikit.ExitOK || !strings.Contains(rPrev.stdout, "agy") {
		t.Fatalf("mission preview: %+v", rPrev)
	}

	rLaunch := ink(sock, nil, repo, "", "mission", "launch", "--project", "demo", "--spec-id", "INK-4", "--idempotency-key", "k1", "Implement INK-4", "--json")
	if rLaunch.code != clikit.ExitOK {
		t.Fatalf("mission launch: %+v", rLaunch)
	}

	var m api.MissionView
	if err := json.Unmarshal([]byte(rLaunch.stdout), &m); err != nil || m.Status != "running" {
		t.Fatalf("decode mission launch = (%+v, %v)", m, err)
	}

	rLs := ink(sock, nil, repo, "", "mission", "ls", "--project", "demo", "--json")
	if rLs.code != clikit.ExitOK || !strings.Contains(rLs.stdout, m.MissionID) {
		t.Fatalf("mission ls: %+v", rLs)
	}

	rFoc := ink(sock, nil, repo, "", "mission", "focus", m.MissionID, "--json")
	if rFoc.code != clikit.ExitOK || !strings.Contains(rFoc.stdout, `"focused": true`) {
		t.Fatalf("mission focus: %+v", rFoc)
	}

	rStop := ink(sock, nil, repo, "", "mission", "stop", m.MissionID, "--json")
	if rStop.code != clikit.ExitOK || !strings.Contains(rStop.stdout, `"status": "stopped"`) {
		t.Fatalf("mission stop: %+v", rStop)
	}
}
