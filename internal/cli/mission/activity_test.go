package mission

import (
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// An agent's text reaches the owner's terminal: control characters (an OSC
// 52 clipboard write, a title change, a screen clear) are not printed.
func TestMissionShowPrintsNoControlCharacters(t *testing.T) {
	t.Parallel()

	page := api.MissionActivityPage{State: "working", Records: []api.MissionActivity{{
		Seq: 1, At: time.Unix(0, 0), Kind: api.ActivityToolEnd, Tool: "web\x1b[2J",
		Output: &api.ClippedText{Text: "\x1b]52;c;cHduZWQ=\x07page\u009b2Jtitle\tend"},
	}}}

	out := formatActivity(page)
	if strings.ContainsAny(out, "\x1b\x07\u009b") {
		t.Fatalf("control characters printed: %q", out)
	}

	if !strings.Contains(out, "web  ") || !strings.Contains(out, "pagetitle end") {
		t.Fatalf("text lost: %q", out)
	}
}
