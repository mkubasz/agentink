package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLI_MCPInitializeListCompactToolsAndOverview(t *testing.T) {
	t.Parallel()

	sock, _ := daemon(t)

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
		t.Fatalf("ink mcp exit = %d, stderr = %s", code, stderr.String())
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 JSON-RPC responses, got %d:\n%s", len(lines), stdout.String())
	}

	var listResp struct {
		Result struct {
			Tools []mcpTool `json:"tools"`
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
		t.Fatalf("ink mcp config exit = %d, stderr = %s", code, stderr.String())
	}

	out := stdout.String()
	for _, want := range []string{"claude mcp add agentink", "agy mcp add agentink", `"mcpServers"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("ink mcp config missing %q:\n%s", want, out)
		}
	}
}

// An agent's move is judged by the folder it works in, as one made by ink is.
func TestCLI_MCPMoveIsJudgedHere(t *testing.T) {
	t.Parallel()

	sock, _ := daemon(t)
	repo := checkRepo(t, sock)
	tree := filepath.Join(t.TempDir(), "tree")

	gitIn(t, repo, "worktree", "add", "-q", tree)

	whole := strings.Replace(checkSpec("INK-7", "true"), "step: developer", "step: architect", 1)
	for dir, text := range map[string]string{repo: strings.Replace(whole, " — proved by `true`", "", 1), tree: whole} {
		writeAt(t, dir, ".agentink/workflow.json", guardedWorkflow)
		writeAt(t, dir, checkSpecRel, text)
	}

	in := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"agentink_spec","arguments":{"action":"move","project":"shop","spec_id":"INK-7","column":"developer"}}}` + "\n"

	r := ink(sock, nil, tree, in, "mcp")
	if r.code != exitOK || strings.Contains(r.stdout, `"isError":true`) {
		t.Fatalf("the worktree has a whole plan: %+v", r)
	}
}
