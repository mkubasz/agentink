package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/cli/spec"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/layout"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// hubDaemon starts agentinkd's app on a Unix socket under a short temp dir.
func hubDaemon(t *testing.T) (socket, dataDir string) {
	t.Helper()

	dataDir = filepath.Join(t.TempDir(), "data")
	socket = filepath.Join(shortSocketDir(t), "d.sock")

	a, err := app.New(config.Config{DataDir: dataDir, SocketPath: socket}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })
	serveOn(t, socket, a.Handler())

	return socket, dataDir
}

// serveOn serves the hub's agent side on socket until the test ends.
func serveOn(t *testing.T, socket string, h http.Handler) {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())

	ln, err := httpapi.ListenUnix(ctx, socket)
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	done := make(chan struct{})

	go func() { _ = httpapi.Serve(ctx, ln, h); close(done) }()

	t.Cleanup(func() { cancel(); <-done })
}

func shortSocketDir(t *testing.T) string {
	t.Helper()

	dir, err := os.MkdirTemp("", "ink") //nolint:usetesting // t.TempDir carries the test name, which can pass the 104-byte limit of a macOS socket path
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	return dir
}

type result struct {
	code   int
	stdout string
	stderr string
}

func ink(socket string, env map[string]string, cwd, stdin string, args ...string) result {
	var out, errb bytes.Buffer

	all := append([]string{"--socket", socket}, args...)
	code := run(all, strings.NewReader(stdin), &out, &errb, func(k string) string { return env[k] }, cwd)

	return result{code: code, stdout: out.String(), stderr: errb.String()}
}

func TestInk_UnreachableDaemonExits3(t *testing.T) {
	t.Parallel()

	r := ink("/tmp/ink-nope.sock", nil, "/", "", "status")
	if r.code != clikit.ExitUnreachable || !strings.Contains(r.stderr, "agentinkd is not running") {
		t.Fatalf("code=%d stderr=%q", r.code, r.stderr)
	}
}

func TestInk_UsageExits2(t *testing.T) {
	t.Parallel()

	if r := ink("/tmp/x.sock", nil, "/", "", "frobnicate"); r.code != clikit.ExitUsage {
		t.Fatalf("unknown command: %+v", r)
	}

	if r := ink("/tmp/x.sock", nil, "/", "", "ask"); r.code != clikit.ExitUsage {
		t.Fatalf("ask without a file: %+v", r)
	}

	if r := ink("/tmp/x.sock", nil, "/", "{}", "ask", "--wait", "-1s", "-"); r.code != clikit.ExitUsage {
		t.Fatalf("negative --wait: %+v", r)
	}
}

// seedShop registers the shop project and asks one decision from inside it
// with a herdr pane in the environment; it returns the question id.
func seedShop(t *testing.T, socket, repo string) string {
	t.Helper()

	if r := ink(socket, nil, repo, "", "project", "add", repo, "--orchestrator", "herdr"); r.code != clikit.ExitOK || !strings.Contains(r.stdout, "registered shop") {
		t.Fatalf("project add: %+v", r)
	}

	question := `{"kind":"decision","title":"Which printer?","options":[{"key":"A","label":"thermal","recommended":true},{"key":"B","label":"laser"}]}`
	env := map[string]string{"HERDR_PANE_ID": "w1:p3", "HERDR_WORKSPACE_ID": "w1"}

	r := ink(socket, env, filepath.Join(repo, "internal"), question, "--json", "ask", "-")
	if r.code != clikit.ExitOK {
		t.Fatalf("ask: %+v", r)
	}

	var res struct {
		QuestionID string `json:"question_id"`
		Project    string `json:"project"`
	}

	if err := json.Unmarshal([]byte(r.stdout), &res); err != nil || res.Project != "shop" || len(res.QuestionID) != 26 {
		t.Fatalf("ask json: %q %v", r.stdout, err)
	}

	return res.QuestionID
}

func TestInk_ProjectAskInboxRoundTrip(t *testing.T) {
	t.Parallel()

	socket, dataDir := hubDaemon(t)
	repo := filepath.Join(filepath.Dir(dataDir), "repos", "shop")
	_ = os.MkdirAll(filepath.Join(repo, "internal"), 0o750)

	questionID := seedShop(t, socket, repo)

	if got := loggedAgents(t, dataDir); len(got) != 1 || got[0] != "herdr:w1:p3" {
		t.Fatalf("agent in log = %v", got)
	}

	r := ink(socket, nil, "/", "", "inbox")
	if r.code != clikit.ExitOK || !strings.Contains(r.stdout, "Which printer?") || !strings.Contains(r.stdout, questionID) {
		t.Fatalf("inbox: %+v", r)
	}

	r = ink(socket, nil, "/", "", "status")
	if r.code != clikit.ExitOK || !strings.Contains(r.stdout, "1 projects · 1 open questions") {
		t.Fatalf("status: %+v", r)
	}

	r = ink(socket, nil, "/", `{"kind":"decision","title":"no options"}`, "ask", "--project", "shop", "-")
	if r.code != clikit.ExitError || !strings.Contains(r.stderr, "does not match the schema") {
		t.Fatalf("invalid question: %+v", r)
	}
}

// loggedAgents reads the agent address of every QuestionAsked in the shop log.
func loggedAgents(t *testing.T, dataDir string) []string {
	t.Helper()

	var agents []string

	_, err := eventlog.Read(defaultProfileProject(dataDir, "shop"), func(e eventlog.Envelope) error {
		if e.Type != "QuestionAsked" {
			return nil
		}

		var d struct {
			Question struct {
				Agent struct {
					Orchestrator string `json:"orchestrator"`
					Herdr        struct {
						PaneID string `json:"pane_id"`
					} `json:"herdr"`
				} `json:"agent"`
			} `json:"question"`
		}

		_ = json.Unmarshal(e.Data, &d)
		agents = append(agents, d.Question.Agent.Orchestrator+":"+d.Question.Agent.Herdr.PaneID)

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return agents
}

func TestInk_AnswerPendingThenConfirmed(t *testing.T) {
	t.Parallel()

	socket, dataDir := hubDaemon(t)
	repo := filepath.Join(filepath.Dir(dataDir), "repos", "shop")
	_ = os.MkdirAll(repo, 0o750)

	questionID := seedShop(t, socket, repo)

	r := ink(socket, nil, "/", "", "answer", questionID)
	if r.code != clikit.ExitPending || !strings.Contains(r.stdout, "no answer yet") {
		t.Fatalf("pending: %+v", r)
	}

	if r := ink(socket, nil, "/", "", "answer", "01JBQ4P9V7G3ZK8XW2M5N6C7D8"); r.code != clikit.ExitError || !strings.Contains(r.stderr, "unknown question") {
		t.Fatalf("unknown: %+v", r)
	}

	if r := ink(socket, nil, "/", "", "answer", "not-an-id"); r.code != clikit.ExitError {
		t.Fatalf("bad id: %+v", r)
	}

	// The owner answers (Phase 4 will emit this); here the event is appended
	// to the log and a restarted daemon replays it.
	confirmSocket := confirmInLog(t, dataDir, questionID)

	r = ink(confirmSocket, nil, "/", "", "--json", "answer", questionID)
	if r.code != clikit.ExitOK || !strings.Contains(r.stdout, `"status": "confirmed"`) || !strings.Contains(r.stdout, "tylko przy kasie") {
		t.Fatalf("confirmed: %+v", r)
	}
}

// confirmInLog appends an AnswerConfirmed for questionID to the shop log and
// starts a fresh daemon over the same data directory; it returns its socket.
func confirmInLog(t *testing.T, dataDir, questionID string) string {
	t.Helper()

	l, err := eventlog.Open(defaultProfileProject(dataDir, "shop"))
	if err != nil {
		t.Fatal(err)
	}

	answer, err := os.ReadFile(filepath.Join("..", "..", "contracts", "examples", "answer", "confirmed.json"))
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	e := eventlog.Envelope{ID: eventlog.NewID(now), Type: "AnswerConfirmed", At: now, Project: "shop", Subject: "question/" + questionID, Rev: 1, Data: answer}

	if err := l.Append(e); err != nil {
		t.Fatal(err)
	}

	_ = l.Close()

	socket := filepath.Join(t.TempDir(), "d2.sock")

	a, err := app.New(config.Config{DataDir: dataDir, SocketPath: socket}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })
	serveOn(t, socket, a.Handler())

	return socket
}

// addManta registers the manta reader and checks the one-time token reply.
func addManta(t *testing.T, socket string) {
	t.Helper()

	r := ink(socket, nil, "/", "", "--json", "device", "add", "manta", "--project", "shop", "--profile", "supernote-manta")
	if r.code != clikit.ExitOK {
		t.Fatalf("device add: %+v", r)
	}

	var added struct {
		Token  string `json:"token"`
		Device struct {
			Name     string   `json:"name"`
			Projects []string `json:"projects"`
		} `json:"device"`
	}

	if err := json.Unmarshal([]byte(r.stdout), &added); err != nil || len(added.Token) < 30 || added.Device.Name != "manta" || len(added.Device.Projects) != 1 {
		t.Fatalf("device add json: %q %v", r.stdout, err)
	}
}

func TestInk_DeviceAddListRevoke(t *testing.T) {
	t.Parallel()

	socket, dataDir := hubDaemon(t)
	repo := filepath.Join(filepath.Dir(dataDir), "repos", "shop")
	_ = os.MkdirAll(repo, 0o750)

	if r := ink(socket, nil, repo, "", "project", "add", repo); r.code != clikit.ExitOK {
		t.Fatalf("project add: %+v", r)
	}

	addManta(t, socket)

	if r := ink(socket, nil, "/", "", "device", "add", "manta", "--project", "shop"); r.code != clikit.ExitError || !strings.Contains(r.stderr, "exists") {
		t.Fatalf("duplicate: %+v", r)
	}

	if r := ink(socket, nil, "/", "", "device", "list"); r.code != clikit.ExitOK || !strings.Contains(r.stdout, "manta") || !strings.Contains(r.stdout, "active") {
		t.Fatalf("list: %+v", r)
	}

	if r := ink(socket, nil, "/", "", "device", "revoke", "manta"); r.code != clikit.ExitOK {
		t.Fatalf("revoke: %+v", r)
	}

	if r := ink(socket, nil, "/", "", "device", "list"); !strings.Contains(r.stdout, "revoked") {
		t.Fatalf("list after revoke: %+v", r)
	}

	if r := ink(socket, nil, "/", "", "device", "add", "tablet"); r.code != clikit.ExitError || !strings.Contains(r.stderr, "project") {
		t.Fatalf("no project: %+v", r)
	}
}

func TestInk_DeviceAddClientKind(t *testing.T) {
	t.Parallel()

	socket, _ := hubDaemon(t)

	r := ink(socket, nil, "/", "", "--json", "device", "add", "ipad", "--kind", "client")
	if r.code != clikit.ExitOK {
		t.Fatalf("device add client: %+v", r)
	}

	var added struct {
		Token  string `json:"token"`
		Device struct {
			Kind string `json:"kind"`
		} `json:"device"`
	}

	if err := json.Unmarshal([]byte(r.stdout), &added); err != nil || len(added.Token) < 30 || added.Device.Kind != "client" {
		t.Fatalf("json: %q %v", r.stdout, err)
	}

	if r := ink(socket, nil, "/", "", "device", "add", "ipad2", "--kind", "client"); !strings.Contains(r.stdout, "Authorization: Bearer") || strings.Contains(r.stdout, "WebDAV") {
		t.Fatalf("human text of a client: %+v", r)
	}

	if r := ink(socket, nil, "/", "", "device", "list"); !strings.Contains(r.stdout, "client") {
		t.Fatalf("list: %+v", r)
	}

	if r := ink(socket, nil, "/", "", "device", "add", "odd", "--kind", "root", "--project", "p"); r.code != clikit.ExitError {
		t.Fatalf("bad kind: %+v", r)
	}
}

func TestInk_AskAndAnswerWait(t *testing.T) {
	t.Parallel()

	socket, dataDir := hubDaemon(t)
	repo := filepath.Join(filepath.Dir(dataDir), "repos", "shop")
	_ = os.MkdirAll(repo, 0o750)

	if r := ink(socket, nil, repo, "", "project", "add", repo, "--type", "go", "--tag", "hub"); r.code != clikit.ExitOK {
		t.Fatalf("project add: %+v", r)
	}

	// 1. Timeout on ask --wait returns exit 4 (never exit 3) AND prints created question_id.
	qJSON := `{"kind":"stamp","title":"Deploy?"}`
	r := ink(socket, nil, repo, qJSON, "--json", "ask", "--spec-id", "INK-3", "--area", "ops", "--tag", "prod", "--wait", "80ms", "-")

	if r.code != clikit.ExitPending {
		t.Fatalf("timeout code = %d, want %d (stdout=%q stderr=%q)", r.code, clikit.ExitPending, r.stdout, r.stderr)
	}

	var asked api.AskResponse
	if err := json.Unmarshal([]byte(r.stdout), &asked); err != nil || len(asked.QuestionID) != 26 {
		t.Fatalf("timeout must print created AskResponse JSON: %q err=%v", r.stdout, err)
	}

	// 2. Confirm asynchronously while `agentink-cli answer --wait` is waiting.
	c := client.New(socket)

	go func() {
		time.Sleep(40 * time.Millisecond)

		_, _ = c.ConfirmAnswer(context.Background(), asked.QuestionID, api.ConfirmAnswerRequest{
			QuestionRev: 1,
			Fields:      map[string]api.AnswerField{"stamp": {Kind: "stamp", Value: true, Confidence: 1, Confirmed: true}},
			Words:       "Approved",
		})
	}()

	r2 := ink(socket, nil, repo, "", "--json", "answer", asked.QuestionID, "--wait", "2s")
	if r2.code != clikit.ExitOK || !strings.Contains(r2.stdout, `"words": "Approved"`) {
		t.Fatalf("answer --wait: %+v", r2)
	}
}

func TestInk_SpecCompactCLIAndPlanCommands(t *testing.T) {
	t.Parallel()

	socket, dataDir := hubDaemon(t)
	repo := filepath.Join(filepath.Dir(dataDir), "repos", "hub")
	specPath := filepath.Join(repo, "docs", "specs", "INK-9-huge.md")
	planPath := filepath.Join(repo, "docs", "plans", "roadmap.md")

	_ = os.MkdirAll(filepath.Dir(specPath), 0o750)
	_ = os.MkdirAll(filepath.Dir(planPath), 0o750)

	var specBuf strings.Builder
	specBuf.WriteString("---\nid: INK-9\ntitle: Big spec\nstep: developer\nstatus: doing\nlevel: medium\nbranch: main\nupdated: 2026-12-10\ntags: [spec/INK-9, step/developer, branch/main, status/doing]\n---\n<!-- spec-card -->\n\n# INK-9 — Big spec\n\n## Summary\nCompact summary line.\n\n## Plan\n")

	for i := 1; i <= 60; i++ {
		specBuf.WriteString("- [ ] ")
		specBuf.WriteString(strings.Repeat("task ", 2))
		specBuf.WriteString("\n")
	}

	specBuf.WriteString("\n## Log\n- 2026-12-10 10:00 — opened\n")

	if err := os.WriteFile(specPath, []byte(specBuf.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	planDoc := "# Roadmap\n\n<!-- spec-queue -->\n1. INK-9 — Big spec\n2. Future item — later\n"
	if err := os.WriteFile(planPath, []byte(planDoc), 0o600); err != nil {
		t.Fatal(err)
	}

	if r := ink(socket, nil, repo, "", "project", "add", repo, "--type", "go", "--tag", "cli"); r.code != clikit.ExitOK {
		t.Fatalf("project add: %+v", r)
	}

	assertSpecCLI(t, socket, repo)
	assertPlanCLI(t, socket, repo)
}

func assertSpecCLI(t *testing.T, socket, repo string) {
	t.Helper()

	if r := ink(socket, nil, repo, "", "spec", "ls"); r.code != clikit.ExitOK || !strings.Contains(r.stdout, "INK-9") {
		t.Fatalf("spec ls: %+v", r)
	}

	show := ink(socket, nil, repo, "", "spec", "show", "INK-9")
	if show.code != clikit.ExitOK {
		t.Fatalf("spec show: %+v", show)
	}

	lines := strings.Split(strings.TrimSuffix(show.stdout, "\n"), "\n")
	if len(lines) > spec.MaxCompactSpecLines || !strings.Contains(lines[len(lines)-1], "use --full") {
		t.Fatalf("spec show lines = %d (want <=%d with truncation marker):\n%s", len(lines), spec.MaxCompactSpecLines, show.stdout)
	}

	if mv := ink(socket, nil, repo, "", "spec", "move", "INK-9", "qa", "--note", "ready"); mv.code != clikit.ExitOK || !strings.Contains(mv.stdout, "-> QA (doing)") {
		t.Fatalf("spec move: %+v", mv)
	}

	if lg := ink(socket, nil, repo, "", "spec", "log", "INK-9", "verified"); lg.code != clikit.ExitOK || !strings.Contains(lg.stdout, "logged INK-9") {
		t.Fatalf("spec log: %+v", lg)
	}
}

func assertPlanCLI(t *testing.T, socket, repo string) {
	t.Helper()

	if pl := ink(socket, nil, repo, "", "plan", "ls"); pl.code != clikit.ExitOK || !strings.Contains(pl.stdout, "roadmap") {
		t.Fatalf("plan ls: %+v", pl)
	}

	if nx := ink(socket, nil, repo, "", "plan", "next", "roadmap"); nx.code != clikit.ExitOK || !strings.Contains(nx.stdout, "INK-9") {
		t.Fatalf("plan next: %+v", nx)
	}
}

func TestInk_WithdrawStaleQuestion(t *testing.T) {
	t.Parallel()

	socket, dataDir := hubDaemon(t)
	repo := filepath.Join(filepath.Dir(dataDir), "repos", "shop")
	_ = os.MkdirAll(filepath.Join(repo, "internal"), 0o750)

	questionID := seedShop(t, socket, repo)

	if r := ink(socket, nil, "/", "", "withdraw"); r.code != clikit.ExitUsage {
		t.Fatalf("no id: %+v", r)
	}

	r := ink(socket, nil, "/", "", "withdraw", questionID, "--reason", "spec closed")
	if r.code != clikit.ExitOK || !strings.Contains(r.stdout, questionID+" withdrawn") {
		t.Fatalf("withdraw: %+v", r)
	}

	if r := ink(socket, nil, "/", "", "inbox"); r.code != clikit.ExitOK || !strings.Contains(r.stdout, "nothing waits on you") {
		t.Fatalf("inbox after withdraw: %+v", r)
	}

	if r := ink(socket, nil, "/", "", "answer", questionID); r.code != clikit.ExitError || !strings.Contains(r.stdout, "do not wait") || !strings.Contains(r.stderr, "was withdrawn") {
		t.Fatalf("answer after withdraw: %+v", r)
	}

	if r := ink(socket, nil, "/", "", "answer", questionID, "--wait", "30s"); r.code != clikit.ExitError || !strings.Contains(r.stderr, "was withdrawn") {
		t.Fatalf("answer --wait after withdraw must return at once: %+v", r)
	}

	r = ink(socket, nil, "/", "", "withdraw", questionID)
	if r.code != clikit.ExitError || !strings.Contains(r.stderr, "awaiting an answer") {
		t.Fatalf("second withdraw: %+v", r)
	}
}

// defaultProfileProject is where the hub keeps a project's log in the instance and profile layout.
func defaultProfileProject(dataDir, project string) string {
	p, err := layout.NewProfile(dataDir, tenancy.DefaultScope())
	if err != nil {
		panic(err) // the default scope is always valid
	}

	return filepath.Join(p.ProjectsDir(), project, "events.jsonl")
}

// INK-69 H6: --tenant-profile binds a client token to a profile that exists; --profile keeps its old meaning.
func TestInk_DeviceAddClientBoundToAProfile(t *testing.T) {
	t.Parallel()

	socket, _ := hubDaemon(t)

	if r := ink(socket, nil, "/", "", "device", "add", "ghost-ipad", "--kind", "client", "--tenant-profile", "ghost"); r.code != clikit.ExitError || !strings.Contains(r.stderr, "no such profile") {
		t.Fatalf("a profile that does not exist: %+v", r)
	}

	r := ink(socket, nil, "/", "", "device", "add", "ipad", "--kind", "client", "--tenant-profile", "default", "--profile", "kitchen")
	if r.code != clikit.ExitOK || !strings.Contains(r.stdout, "bound to: owner/default") {
		t.Fatalf("a bound client: %+v", r)
	}

	if l := ink(socket, nil, "/", "", "device", "list"); !strings.Contains(l.stdout, "kitchen") || !strings.Contains(l.stdout, "owner/default") {
		t.Fatalf("list shows the device profile and the scope: %+v", l)
	}
}
