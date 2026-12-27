package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func TestCLI_Scout_NewStepNoteReportEquipment(t *testing.T) {
	t.Parallel()

	sock, _ := hubDaemon(t)
	cwd := t.TempDir()

	var equip []api.ScoutEquipmentItem
	mustRunInkJSON(t, sock, cwd, "", &equip, "scout", "equipment", "--json")

	if len(equip) < 5 {
		t.Fatalf("expected built-in equipment slots, got %d", len(equip))
	}

	var exp api.ScoutExpedition
	mustRunInkJSON(t, sock, cwd, "", &exp, "scout", "new", "tokenizer from scratch", "--equip", "agent-browser", "--equip", "duckduckgo", "--json")

	if exp.ID == "" || len(exp.Waypoints) != 5 {
		t.Fatalf("unexpected scout new: %+v", exp)
	}

	var stepped api.ScoutExpedition
	mustRunInkJSON(t, sock, cwd, "", &stepped, "scout", "step", exp.ID, "wp-1", "--status", "done", "--sources", "4", "--note", "BPE basics mapped", "--json")
	mustRunInkJSON(t, sock, cwd, "", &stepped, "scout", "note", exp.ID, "Compare tiktoken vs SentencePiece", "--json")

	var done api.ScoutExpedition
	mustRunInkJSON(t, sock, cwd, "# Tokenizer Report\n\nComplete.\n", &done, "scout", "report", exp.ID, "--file", "-", "--complete", "--summary", "Done", "--json")

	if done.Status != "done" || !strings.Contains(done.ReportMarkdown, "Tokenizer Report") {
		t.Fatalf("unexpected scout report result: %+v", done)
	}

	rList := ink(sock, nil, cwd, "", "scout", "ls")
	if rList.code != clikit.ExitOK || !strings.Contains(rList.stdout, "tokenizer from scratch") {
		t.Fatalf("scout ls failed: %+v", rList)
	}

	var asked api.AskResponse
	mustRunInkJSON(t, sock, cwd, "", &asked,
		"scout", "ask", exp.ID,
		"--title", "Which tokenizer family to implement first?",
		"--option", "A:Byte-level BPE",
		"--option", "B:Unigram LM",
		"--recommend", "A",
		"--json",
	)

	if asked.QuestionID == "" || asked.Project != "scout-global" {
		t.Fatalf("unexpected scout ask response: %+v", asked)
	}

	var inbox []api.InboxRow
	mustRunInkJSON(t, sock, cwd, "", &inbox, "inbox", "--json")

	if len(inbox) != 1 || inbox[0].QuestionID != asked.QuestionID || inbox[0].RoundID != "scout-"+exp.ID {
		t.Fatalf("expected scout decision in inbox, got: %+v", inbox)
	}
}

func TestCLI_Scout_StepNoteFileAndSandbox(t *testing.T) {
	t.Parallel()

	sock, _ := hubDaemon(t)
	cwd := t.TempDir()

	var exp api.ScoutExpedition
	mustRunInkJSON(t, sock, cwd, "", &exp, "scout", "new", "tokenizer from scratch", "--json")

	var mdStep api.ScoutExpedition
	mustRunInkJSON(t, sock, cwd, "## Findings\n\n- **BPE**: fast\n- `tiktoken` uses regex pre-tokenization\n",
		&mdStep, "scout", "step", exp.ID, "wp-2", "--status", "done", "--sources", "3", "--note-file", "-", "--json")

	if len(mdStep.Waypoints) < 2 || !strings.Contains(mdStep.Waypoints[1].Note, "**BPE**") {
		t.Fatalf("expected markdown note from --note-file, got: %+v", mdStep.Waypoints)
	}

	var sbInit api.ScoutSandboxStatus
	mustRunInkJSON(t, sock, cwd, "", &sbInit, "scout", "sandbox", "init", exp.ID, "--port", "2730", "--json")

	if sbInit.Config.Status != "ready" || sbInit.Config.MarimoPort != 2730 || !strings.Contains(sbInit.Commands.CreateCmd, "openshell sandbox create") {
		t.Fatalf("unexpected scout sandbox init: %+v", sbInit)
	}

	var sbShow api.ScoutSandboxStatus
	mustRunInkJSON(t, sock, cwd, "", &sbShow, "scout", "sandbox", "show", exp.ID, "--json")

	if sbShow.Config.MarimoURL != "http://127.0.0.1:2730" || len(sbShow.Files) < 8 {
		t.Fatalf("unexpected scout sandbox show: %+v", sbShow)
	}
}

func mustRunInkJSON(t *testing.T, sock, cwd, stdin string, out any, args ...string) {
	t.Helper()

	res := ink(sock, nil, cwd, stdin, args...)
	if res.code != clikit.ExitOK {
		t.Fatalf("agentink-cli %v failed: %+v", args, res)
	}

	if err := json.Unmarshal([]byte(res.stdout), out); err != nil {
		t.Fatalf("decode ink %v: %v (%s)", args, err, res.stdout)
	}
}
