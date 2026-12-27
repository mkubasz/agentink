package questions

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAgentFromEnv(t *testing.T) {
	t.Parallel()

	rex := agentFromEnv(func(k string) string {
		return map[string]string{"REX_SESSION": "session:1", "REX_BLOCK": "block:2", "REX_SERVER": "127.0.0.1:7"}[k]
	})

	fields, ok := rex["rex"].(map[string]string)
	if rex["orchestrator"] != "rex" || !ok || fields["block"] != "block:2" {
		t.Fatalf("rex = %v", rex)
	}

	if none := agentFromEnv(func(string) string { return "" }); none != nil {
		t.Fatalf("no env must give no agent, got %v", none)
	}

	kept, err := WithAgent(json.RawMessage(`{"kind":"brief","title":"x","agent":{"orchestrator":"none"}}`), func(string) string { return "w1:p1" })
	if err != nil || !strings.Contains(string(kept), `"orchestrator":"none"`) {
		t.Fatalf("an explicit agent must win: %s %v", kept, err)
	}
}
