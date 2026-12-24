package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
)

// answering stands in for the models: it answers the calls in turn.
type answering struct {
	answers chan string
	asked   chan string
}

func (m answering) Complete(_ context.Context, _, model, _, prompt string) (output, usedProvider, usedModel string, err error) {
	m.asked <- model + ": " + prompt

	return <-m.answers, "", model, nil
}

// decide has the owner choose against the recommendation once.
func decide(t *testing.T, c *client.Client, specID string) {
	t.Helper()

	asked, err := c.Ask(t.Context(), api.AskRequest{Project: testProject, Question: json.RawMessage(
		`{"kind":"decision","title":"Do we paint the shop?","body":"It is grey.","spec_id":"` + specID + `",` +
			`"options":[{"key":"A","label":"Paint it","recommended":true},{"key":"B","label":"Leave it"}]}`,
	)})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := c.ConfirmAnswer(t.Context(), asked.QuestionID, api.ConfirmAnswerRequest{
		QuestionRev: 1, Words: "B", Fields: map[string]api.AnswerField{choiceField: {Kind: choiceField, Value: "B", Confidence: 1, Confirmed: true}},
	}); err != nil {
		t.Fatal(err)
	}
}

const shopSpec = "SHOP-1"

// startImprove starts a run on a spec from the panel.
func startImprove(t *testing.T, a *app.App, req api.StartImproveRequest) (code int, got api.ImproveRunResponse, text string) {
	t.Helper()

	req.Kind, req.Project = api.ImproveSpec, testProject

	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}

	rec := doLoopbackWebReq(t, a, http.MethodPost, "/v1/improve/runs", intJSONContentType, string(body))
	if rec.Code == http.StatusAccepted {
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
	}

	return rec.Code, got, rec.Body.String()
}

// refuseImprove expects that a run does not start.
func refuseImprove(t *testing.T, a *app.App, folder string, code int, want string) {
	t.Helper()

	if got, _, text := startImprove(t, a, api.StartImproveRequest{SpecID: shopSpec, Folder: folder}); got != code || !strings.Contains(text, want) {
		t.Errorf("got %d %s, want %d %s", got, text, code, want)
	}
}

func TestImprove_SpecOfACheckout(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	c, a := startGuarded(t, t.TempDir(), repo)

	worktree := filepath.Join(t.TempDir(), "tree")
	if out, err := exec.CommandContext(t.Context(), "git", "-C", repo, "worktree", "add", "-q", "--detach", worktree).CombinedOutput(); err != nil { //nolint:gosec // fixed git executable in a test folder
		t.Fatalf("worktree: %v %s", err, out)
	}

	writeFile(t, worktree, "docs/specs/SHOP-1-a-shop.md", strings.Replace(guardedSpec, "The shop is open", "The shop is wide open", 1))
	writeFile(t, worktree, "docs/specs/SHOP-1-a-shop.contract.md", "What the shop promises.")

	// A hub that may not start local programs has no model.
	refuseImprove(t, a, "", http.StatusConflict, "no model, no score")

	llm := answering{answers: make(chan string, 2), asked: make(chan string, 2)}
	a.SetOrdersCompleter(llm)

	refuseImprove(t, a, "", http.StatusConflict, "no decision of yours")

	decide(t, c, "SHOP-2")

	refuseImprove(t, a, t.TempDir(), http.StatusBadRequest, "not a checkout")

	if code, _, text := startImprove(t, a, api.StartImproveRequest{SpecID: "SHOP-9"}); code != http.StatusNotFound {
		t.Errorf("an unknown spec: %d %s", code, text)
	}

	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	heard := subscribeSSE(ctx, t, srv.URL+"/v1/events")

	code, got, text := startImprove(t, a, api.StartImproveRequest{SpecID: shopSpec, Folder: worktree})
	if code != http.StatusAccepted {
		t.Fatalf("start: %d %s", code, text)
	}

	waitForSSEEvent(t, heard, "improve_changed", testProject)

	if run := got.Run; run.Title != "SHOP-1 A shop that opens" || run.File != "docs/specs/SHOP-1-a-shop.md" || !strings.Contains(run.Text, "wide open") ||
		filepath.Base(run.Folder) != "tree" || len(run.Cases) != 1 || run.Cases[0].Chosen != "B. Leave it" {
		t.Fatalf("run: %+v", run)
	}

	if asked := <-llm.asked; !strings.HasPrefix(asked, "sonnet: ") || !strings.Contains(asked, "What the shop promises.") {
		t.Fatalf("the judge was asked %q", asked)
	}

	llm.answers <- `{"answers":[{"case":"C1","answer":"respected"}]}`

	if asked := <-llm.asked; !strings.HasPrefix(asked, "opus: ") {
		t.Fatalf("the writer was asked %q", asked)
	}

	llm.answers <- `{"proposals":[]}`

	// A closed spec cannot be improved.
	writeFile(t, repo, "docs/specs/SHOP-1-a-shop.md", strings.Replace(guardedSpec, "status: doing", "status: done", 1))

	refuseImprove(t, a, repo, http.StatusConflict, "is closed")
}
