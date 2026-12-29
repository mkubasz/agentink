package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLI_MCPInitializeListCompactToolsAndOverview(t *testing.T) {
	t.Parallel()

	sock, _ := hubDaemon(t)

	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"agentink_overview","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"agentink://overview"}}`,
	}, "\n") + "\n"

	var stdout, stderr bytes.Buffer

	code := run([]string{"--socket", sock, "mcp"}, strings.NewReader(in), &stdout, &stderr, func(string) string { return "" }, t.TempDir())
	if code != 0 {
		t.Fatalf("agentink-cli mcp exit = %d, stderr = %s", code, stderr.String())
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 JSON-RPC responses, got %d:\n%s", len(lines), stdout.String())
	}

	var listResp struct {
		Result struct {
			Tools []json.RawMessage `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &listResp); err != nil {
		t.Fatalf("unmarshal tools/list: %v", err)
	}

	if len(listResp.Result.Tools) != 6 {
		t.Fatalf("expected compact 6-tool MCP surface, got %d tools", len(listResp.Result.Tools))
	}

	if !strings.Contains(lines[1], "agentink_mission") || !strings.Contains(lines[1], "skip_permissions") {
		t.Fatalf("tools/list missing expected mission tool: %s", lines[1])
	}

	if !strings.Contains(lines[2], `open_inbox`) || strings.Contains(lines[2], `"isError":true`) {
		t.Fatalf("agentink_overview tool call failed: %s", lines[2])
	}

	if !strings.Contains(lines[3], "agentink://overview") {
		t.Fatalf("resources/read response unexpected: %s", lines[3])
	}
}

func TestCLI_MCPConfig(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer

	code := run([]string{"mcp", "config"}, strings.NewReader(""), &stdout, &stderr, func(string) string { return "" }, t.TempDir())
	if code != 0 {
		t.Fatalf("agentink-cli mcp config exit = %d, stderr = %s", code, stderr.String())
	}

	out := stdout.String()
	for _, want := range []string{"claude mcp add agentink", "agy mcp add agentink", `"mcpServers"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("agentink-cli mcp config missing %q:\n%s", want, out)
		}
	}
}

// An agent's move via MCP is judged by the folder it works in, as one made by
// `agentink-cli spec move` is.
func TestCLI_MCPMoveIsJudgedHere(t *testing.T) {
	t.Parallel()

	sock, _ := hubDaemon(t)
	repo := t.TempDir()

	writeFile := func(dir, rel, text string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	const (
		sockFlag = "--socket"
		slugShop = "shop"
		specRel  = "docs/specs/INK-7-a-shop-that-opens.md"
		wfJSON   = `{"id":"shop-flow","label":"Shop Flow","stages":[{"id":"architect","label":"Architect","allowed_statuses":["doing"]},{"id":"developer","label":"Developer","allowed_statuses":["doing"]}],"transitions":[{"from":"*","to":"developer","guards":["require_accepted_plan"]}],"checks":{"gate_command":"true"}}`
		whole    = "---\nid: INK-7\ntitle: A shop that opens\nstep: architect\nstatus: doing\nmode: session\nbranch: main\nrepo: shop\nupdated: 2026-12-24\ntags: [spec/INK-7]\n---\n<!-- spec-card -->\n\n# INK-7 — A shop that opens\n\n## Plan\n\n### Tasks\n\n- [ ] 1. The shop opens — proved by `true`\n\n### Gate\n\n| # | Behaviour | Where | Command | Result |\n|---|---|---|---|---|\n| G1 | The shop is open | local | `true` | — |\n\n## Log\n- 2026-12-24 10:00 — spec opened\n"
	)

	gitIn(t, repo, "init", "-q")
	writeFile(repo, "app.txt", "open\n")
	writeFile(repo, specRel, whole)
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-qm", "init")

	var stdout, stderr bytes.Buffer
	if code := run([]string{sockFlag, sock, "project", "add", repo, "--slug", slugShop}, strings.NewReader(""), &stdout, &stderr, func(string) string { return "" }, repo); code != 0 {
		t.Fatalf("project add exit=%d stderr=%s", code, stderr.String())
	}

	tree := filepath.Join(t.TempDir(), "tree")
	gitIn(t, repo, "worktree", "add", "-q", tree)

	for dir, text := range map[string]string{repo: strings.Replace(whole, " — proved by `true`", "", 1), tree: whole} {
		writeFile(dir, ".agentink/workflow.json", wfJSON)
		writeFile(dir, specRel, text)
	}

	stdout.Reset()
	stderr.Reset()

	in := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"agentink_spec","arguments":{"action":"move","project":"shop","spec_id":"INK-7","column":"developer"}}}` + "\n"
	if code := run([]string{sockFlag, sock, "mcp"}, strings.NewReader(in), &stdout, &stderr, func(string) string { return "" }, tree); code != 0 || strings.Contains(stdout.String(), `"isError":true`) {
		t.Fatalf("the worktree has a whole plan: exit=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
}
