package cli

import (
	"bytes"
	"encoding/json"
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
