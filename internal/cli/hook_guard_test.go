package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/cli/hook"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

func hookOnce(t *testing.T, env map[string]string, stdin io.Reader) (int, string) {
	t.Helper()

	var out bytes.Buffer

	code := hook.RunAdapter([]string{"claude"}, "", stdin, &out, func(k string) string { return env[k] })

	return code, out.String()
}

// G6: agentinkd down costs the agent nothing.
// R8: the exact values the hub handed the agent are masked by the adapter,
// even when they have no recognisable shape.
func TestHookMasksHubEnvValues(t *testing.T) {
	t.Parallel()

	const value = "plain-equipment-value-42"

	socket, _ := hubDaemon(t)
	id := eventlog.NewID(time.Now())
	env := hookEnv(socket, id)
	env["AGENTINK_REDACT_ENV"] = "SEARCH_API,UNSET"
	env["SEARCH_API"] = value

	code, out := hookOnce(t, env, strings.NewReader(`{"hook_event_name":"UserPromptSubmit","prompt":"use `+value+` now"}`))
	if code != clikit.ExitOK || out != hookAnswer {
		t.Fatalf("code=%d out=%q", code, out)
	}

	page := showActivity(t, socket, id)
	if len(page.Records) != 1 || page.Records[0].Text == nil || page.Records[0].Text.Text != "use [redacted] now" {
		t.Fatalf("not masked: %+v", page.Records)
	}
}
