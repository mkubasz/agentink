package mcpdev

import (
	"bytes"
	"strings"
	"testing"
)

type fakeEnv map[string]string

func (e fakeEnv) get(k string) string { return e[k] }
func (e fakeEnv) set(k, v string)     { e[k] = v }
func zeros() *bytes.Reader            { return bytes.NewReader(make([]byte, 64)) }
func prep(t *testing.T, wanted, built bool, env fakeEnv) (Info, error) {
	t.Helper()
	return Prepare(wanted, built, env.get, env.set, zeros())
}

func TestMCPWantedByFlagOrEnvironment(t *testing.T) {
	t.Parallel()

	if Wanted(false, fakeEnv{}.get) {
		t.Fatal("off by default")
	}

	if !Wanted(true, fakeEnv{}.get) {
		t.Fatal("--mcp must enable it")
	}

	if !Wanted(false, fakeEnv{"WAILS_MCP": "1"}.get) {
		t.Fatal("WAILS_MCP=1 must enable it")
	}

	if Wanted(false, fakeEnv{"WAILS_MCP": "0"}.get) {
		t.Fatal("WAILS_MCP=0 must keep it off")
	}
}

func TestMCPOffWithoutTheBuildTagIsANoOp(t *testing.T) {
	t.Parallel()

	info, err := prep(t, false, false, fakeEnv{})
	if err != nil || info.Enabled {
		t.Fatalf("info=%+v err=%v", info, err)
	}
}

func TestMCPRequestedButNotBuiltPointsToTheRecipe(t *testing.T) {
	t.Parallel()

	_, err := prep(t, true, false, fakeEnv{})
	if err == nil || !strings.Contains(err.Error(), "wails-mcp-build") {
		t.Fatalf("err = %v", err)
	}
}

func TestMCPBuiltButNotRequestedRefusesToStart(t *testing.T) {
	t.Parallel()

	_, err := prep(t, false, true, fakeEnv{})
	if err == nil || !strings.Contains(err.Error(), "--mcp") {
		t.Fatalf("err = %v", err)
	}
}

func TestMCPEnabledGeneratesTokenAndBindsLoopback(t *testing.T) {
	t.Parallel()

	env := fakeEnv{}

	info, err := prep(t, true, true, env)
	if err != nil {
		t.Fatal(err)
	}

	if !info.Enabled || info.Endpoint != "http://127.0.0.1:9099/mcp" || info.Origin != "http://127.0.0.1:9099" {
		t.Fatalf("info = %+v", info)
	}

	if len(info.Token) != 48 || env["WAILS_MCP_TOKEN"] != info.Token {
		t.Fatalf("token %q env %q", info.Token, env["WAILS_MCP_TOKEN"])
	}

	if env["WAILS_MCP_HOST"] != "127.0.0.1" {
		t.Fatalf("host = %q", env["WAILS_MCP_HOST"])
	}
}

func TestMCPKeepsTheOwnersTokenAndPortButRefusesAnOpenBind(t *testing.T) {
	t.Parallel()

	info, err := prep(t, true, true, fakeEnv{"WAILS_MCP_TOKEN": "mine", "WAILS_MCP_PORT": "9200"})
	if err != nil || info.Token != "mine" || info.Endpoint != "http://127.0.0.1:9200/mcp" {
		t.Fatalf("info=%+v err=%v", info, err)
	}

	if _, err := prep(t, true, true, fakeEnv{"WAILS_MCP_HOST": "0.0.0.0"}); err == nil {
		t.Fatal("a non-loopback bind must be refused")
	}
}

func TestMCPRefusesPortZero(t *testing.T) {
	t.Parallel()

	if _, err := prep(t, true, true, fakeEnv{"WAILS_MCP_PORT": "0"}); err == nil {
		t.Fatal("port 0 hides the real port from the CSP origin and must be refused")
	}
}
