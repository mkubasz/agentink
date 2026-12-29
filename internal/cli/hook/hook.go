package hook

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/agents/domain/hookprovider"
	"github.com/mkubasz/agentink/internal/agents/domain/hookprovider/agy"
	"github.com/mkubasz/agentink/internal/agents/domain/hookprovider/claude"
	"github.com/mkubasz/agentink/internal/agents/domain/hookprovider/pi"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/layout"
	"github.com/mkubasz/agentink/internal/platform/redact"
	"github.com/mkubasz/agentink/internal/platform/textclip"
)

// Deadline bounds the hook adapter (ADR 0016): the agent waits on it, so it answers
// `{}` and exits 0 in this time whatever happens to the record. Only tests change it,
// before they start: a busy machine must not lose their events.
var Deadline = 800 * time.Millisecond

const (
	maxHookPayload  = 5 << 20
	toolStartBudget = 512
	clipBudget      = 256 << 10
	minClipBudget   = 4 << 10
	maxHookBody     = 900 << 10
	// clipMargin is read past each cut while masking, then dropped: longer
	// than any secret a pattern matches, PEM keys aside.
	clipMargin     = 16 << 10
	envMissionID   = "AGENTINK_MISSION_ID"
	envHookDisable = "AGENTINK_HOOK_DISABLE"
	envProject     = "AGENTINK_PROJECT"
	envRedactEnv   = "AGENTINK_REDACT_ENV"
	agentClaude    = "claude"
	agentAgy       = "agy"
	agentPi        = "pi"
)

// RunAdapter is `agentink-cli hook <claude|agy|pi>`: read the agent's hook payload on stdin,
// normalize it to one MissionActivity, register/re-attach the mission when
// needed (external session or SessionStart), and send the activity record once
// to agentinkd. It always prints `{}` and returns 0, so a hook never blocks the agent.
func RunAdapter(args []string, socketFlag string, stdin io.Reader, stdout io.Writer, getenv func(string) string) int {
	defer fmt.Fprintln(stdout, "{}")

	start := time.Now()

	if len(args) != 1 || !isHookAgent(args[0]) {
		return clikit.ExitOK
	}

	// Steward resident CLI children set AGENTINK_HOOK_DISABLE=1 so global
	// hooks exit cleanly without registering phantom external missions (ADR 0023).
	if strings.TrimSpace(getenv(envHookDisable)) == "1" {
		return clikit.ExitOK
	}

	provider := hookProviders[args[0]]
	missionID := strings.TrimSpace(getenv(envMissionID))

	ctx, cancel := context.WithDeadline(context.Background(), start.Add(Deadline))
	defer cancel()

	payload, ok := readHookPayload(ctx, stdin)
	if !ok {
		return clikit.ExitOK
	}

	redactor := hubValues(getenv)

	rec, meta, wordsOnly, ok := hookRecord(provider, payload, redactor)
	if !ok || (missionID == "" && meta.SessionID == "") {
		return clikit.ExitOK
	}

	cfg, err := config.Resolve("", socketFlag, getenv)
	if err != nil {
		return clikit.ExitOK
	}

	cl := client.New(cfg.SocketPath)
	project := strings.TrimSpace(getenv(envProject))

	if missionID == "" || rec.Kind == api.ActivitySessionStart {
		var registered bool

		missionID, project, registered = registerHookMission(ctx, cl, getenv, args[0], rec, meta, missionID, project)
		if !registered {
			return clikit.ExitOK
		}
	}

	recs := hookPrelude(provider, payload, hookStateRoot(cfg.DataDir), meta.SessionID, redactor)
	if !wordsOnly {
		recs = append(recs, rec)
	}

	id := api.MissionActivity{
		At: start.UTC().Truncate(time.Millisecond), MissionID: missionID, Project: project,
		Agent: args[0], AgentSessionID: meta.SessionID,
	}
	postHookRecords(ctx, cl, id, recs)

	return clikit.ExitOK
}

// hookStateRoot returns where transcript cursors live: instance/hooks on the new
// layout or a fresh data directory, and the legacy top-level hooks directory while
// an unmigrated old layout still sits on disk so hooks never create instance/hooks
// before agentinkd migrates the data directory.
func hookStateRoot(dataDir string) string {
	instDir := layout.NewInstance(dataDir).Dir()
	if _, err := os.Stat(filepath.Join(instDir, "layout.json")); err == nil {
		return instDir
	}

	if hasPath(filepath.Join(dataDir, "projects")) || hasPath(filepath.Join(dataDir, "hooks")) {
		return dataDir
	}

	return instDir
}

func hasPath(p string) bool {
	_, err := os.Lstat(p)

	return err == nil
}

// postHookRecords sends recs in order, each with the identity of id and its
// own time if it has one.
func postHookRecords(ctx context.Context, cl *client.Client, id api.MissionActivity, recs []api.MissionActivity) {
	for _, r := range recs {
		if r.At.IsZero() {
			r.At = id.At
		}

		r.MissionID, r.Project, r.Agent, r.AgentSessionID = id.MissionID, id.Project, id.Agent, id.AgentSessionID
		_ = cl.PostActivity(ctx, r)
	}
}

// registerHookMission registers or re-attaches the mission with agentinkd and
// returns the mission id and project to stamp on the activity. ok is false
// when the hook has no mission to report to.
// hookProviders are the agents `agentink-cli hook` takes, each with its own provider
// package under internal/agents/domain/hookprovider.
var hookProviders = map[string]hookprovider.Provider{
	agentClaude: claude.Provider{},
	agentAgy:    agy.Provider{},
	agentPi:     pi.Provider{},
}

func isHookAgent(name string) bool {
	_, ok := hookProviders[name]

	return ok
}

// normalizeHook is the agent's provider's Normalize.
func normalizeHook(agent string, payload []byte) (api.MissionActivity, hookprovider.Meta, bool) {
	p, ok := hookProviders[agent]
	if !ok {
		return api.MissionActivity{}, hookprovider.Meta{}, false
	}

	return p.Normalize(payload)
}

// hookRecord is the hook's own record, masked and fit to the body cap; a hook
// with none that may still carry the agent's words (the provider's WordsOnly)
// is wordsOnly, its rec only the event it registers the mission with.
func hookRecord(p hookprovider.Provider, payload []byte, r *redact.Redactor) (rec api.MissionActivity, meta hookprovider.Meta, wordsOnly, ok bool) {
	if rec, meta, ok = p.Normalize(payload); ok {
		rec, ok = fitBody(maskRecord(rec, r))

		return rec, meta, false, ok
	}

	if meta, ok = p.WordsOnly(payload); ok {
		return api.MissionActivity{Kind: api.ActivityAssistantMessage}, meta, true, true
	}

	return api.MissionActivity{}, hookprovider.Meta{}, false, false
}

// hookPrelude returns the masked records to post before the hook's own: the
// agent's words since its last hook (the provider's Prelude).
func hookPrelude(p hookprovider.Provider, payload []byte, dataDir, sessionID string, r *redact.Redactor) []api.MissionActivity {
	var out []api.MissionActivity

	for _, w := range p.Prelude(payload, dataDir, sessionID) {
		if w, ok := fitBody(maskRecord(w, r)); ok {
			out = append(out, w)
		}
	}

	return out
}

func registerHookMission(
	ctx context.Context,
	cl *client.Client,
	getenv func(string) string,
	agent string,
	rec api.MissionActivity,
	meta hookprovider.Meta,
	missionID, project string,
) (string, string, bool) {
	regReq := api.RegisterMissionRequest{
		MissionID:      missionID,
		Project:        project,
		Cwd:            meta.Cwd,
		Agent:          agent,
		AgentSessionID: meta.SessionID,
		Model:          meta.Model,
		Prompt:         meta.Prompt,
		Event:          rec.Kind,
		RexSession:     strings.TrimSpace(getenv("REX_SESSION")),
		RexWindow:      strings.TrimSpace(getenv("REX_WINDOW")),
		RexBlock:       strings.TrimSpace(getenv("REX_BLOCK")),
		RexServer:      strings.TrimSpace(getenv("REX_SERVER")),
	}

	regResp, regErr := cl.RegisterMission(ctx, regReq)
	if regErr == nil && regResp.MissionID != "" {
		if missionID == "" {
			missionID = regResp.MissionID
		}

		if project == "" {
			project = regResp.Project
		}
	} else if missionID == "" {
		return missionID, project, false
	}

	return missionID, project, true
}

// readHookPayload reads stdin until EOF, the deadline or the size cap; a
// payload over the cap is dropped, never half-sent.
func readHookPayload(ctx context.Context, stdin io.Reader) ([]byte, bool) {
	type read struct {
		b   []byte
		err error
	}

	done := make(chan read, 1)

	go func() {
		b, err := io.ReadAll(io.LimitReader(stdin, maxHookPayload+1))
		done <- read{b, err}
	}()

	select {
	case <-ctx.Done():
		return nil, false
	case r := <-done:
		if r.err != nil || len(r.b) > maxHookPayload {
			return nil, false
		}

		return r.b, true
	}
}

// hubValues are the values of the variables the hub handed this agent
// (AGENTINK_REDACT_ENV names them): only the adapter still knows them after
// agentinkd restarts.
func hubValues(getenv func(string) string) *redact.Redactor {
	var values []string

	for key := range strings.SplitSeq(getenv(envRedactEnv), ",") {
		if key = strings.TrimSpace(key); key != "" {
			values = append(values, getenv(key))
		}
	}

	return redact.New(values...)
}

// maskRecord masks secrets in every text and cuts a long one to the budget,
// head and tail. Masking reads each side a margin past its cut and the margin
// is dropped after (textclip.ClipWith), so masking never sees megabytes and a
// secret the cut split is never left half shown. A field within one margin of
// its budget is masked whole, its JSON decoded, then cut; a longer one is
// masked in pieces that are no JSON, by rules that fail closed (redact).
func maskRecord(rec api.MissionActivity, r *redact.Redactor) api.MissionActivity {
	mask := func(c *api.ClippedText, budget int) *api.ClippedText {
		if c == nil {
			return nil
		}

		text, clipped := textclip.ClipWith(c.Text, budget, clipMargin, r.String)
		out := api.ClippedText{Text: text, Clipped: c.Clipped || clipped, OriginalBytes: c.OriginalBytes}

		if clipped && out.OriginalBytes == 0 {
			out.OriginalBytes = len(c.Text)
		}

		return &out
	}

	// tool_start carries a short input; the whole one comes with tool_end.
	inputBudget := clipBudget
	if rec.Kind == api.ActivityToolStart {
		inputBudget = toolStartBudget
	}

	rec.Input, rec.Output, rec.Text = mask(rec.Input, inputBudget), mask(rec.Output, clipBudget), mask(rec.Text, clipBudget)

	return rec
}

// fitBody clips the record's texts to 256 KB each, head and tail, and halves
// that budget until the encoded record fits well under agentinkd's 1 MiB body cap
// (JSON escaping can grow a text). A record that cannot fit is dropped.
func fitBody(rec api.MissionActivity) (api.MissionActivity, bool) {
	for budget := clipBudget; budget >= minClipBudget; budget /= 2 {
		out := rec
		out.Input = clip(rec.Input, budget)
		out.Output = clip(rec.Output, budget)
		out.Text = clip(rec.Text, budget)

		if b, err := json.Marshal(out); err == nil && len(b) <= maxHookBody {
			return out, true
		}
	}

	return api.MissionActivity{}, false
}

// clip cuts c to budget bytes, head and tail, keeping the size of the
// original text when c was cut before.
func clip(c *api.ClippedText, budget int) *api.ClippedText {
	if c == nil || len(c.Text) <= budget {
		return c
	}

	text, _ := textclip.Clip(c.Text, budget)

	original := c.OriginalBytes
	if !c.Clipped || original == 0 {
		original = len(c.Text)
	}

	return &api.ClippedText{Text: text, Clipped: true, OriginalBytes: original}
}
