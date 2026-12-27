package hubstart_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/desktop/shell/hubstart"
)

func TestParse_SharedFixtures(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "examples", "hub-ready", "cases.json"))
	if err != nil {
		t.Fatal(err)
	}

	var fx struct {
		Cases []struct{ Name, Line, Socket string }
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}

	if len(fx.Cases) == 0 {
		t.Fatal("no fixtures")
	}

	for _, c := range fx.Cases {
		got, ok := hubstart.Parse(c.Line)
		if got != c.Socket || ok != (c.Socket != "") {
			t.Errorf("%s: Parse(%q) = %q, %v; want %q", c.Name, c.Line, got, ok, c.Socket)
		}
	}
}

func TestReadyLine_RoundTripsAndIsOneLine(t *testing.T) {
	t.Parallel()

	line := hubstart.ReadyLine("/tmp/a b/web.sock")
	if line == "" || line[len(line)-1] == '\n' {
		t.Fatalf("ReadyLine must be a single line without newline: %q", line)
	}

	if got, ok := hubstart.Parse(line); !ok || got != "/tmp/a b/web.sock" {
		t.Fatalf("round trip = %q, %v", got, ok)
	}
}
