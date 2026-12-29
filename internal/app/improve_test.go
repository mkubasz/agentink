package app_test

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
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

// startImprove starts a run from the panel, on a spec if the request does not say.
func startImprove(t *testing.T, a *app.App, req api.StartImproveRequest) (code int, got api.ImproveRunResponse, text string) {
	t.Helper()

	req.Kind, req.Project = cmp.Or(req.Kind, api.ImproveSpec), testProject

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

func addWorktree(t *testing.T, repo string) string {
	t.Helper()

	worktree := filepath.Join(t.TempDir(), "tree")
	if out, err := exec.CommandContext(t.Context(), "git", "-C", repo, "worktree", "add", "-q", "--detach", worktree).CombinedOutput(); err != nil { //nolint:gosec // fixed git executable in a test folder
		t.Fatalf("worktree: %v %s", err, out)
	}

	return worktree
}

func TestImprove_SpecOfACheckout(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	c, a := startGuarded(t, t.TempDir(), repo)

	worktree := addWorktree(t, repo)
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
		run.ExtraFile != "docs/specs/SHOP-1-a-shop.contract.md" ||
		filepath.Base(run.Folder) != "tree" || len(run.Cases) != 1 || run.Cases[0].Chosen != "B. Leave it" {
		t.Errorf("run: %+v", run)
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

// decideOn accepts or rejects one change from the panel.
func decideOn(t *testing.T, a *app.App, run api.ImproveRun, how string, code int) (got api.ImproveRunResponse, text string) {
	t.Helper()

	rec := doLoopbackWebReq(t, a, http.MethodPost, "/v1/improve/runs/"+run.ID+"/proposals/"+how, intJSONContentType, "{}")
	if rec.Code != code {
		t.Fatalf("%s: %d %s, want %d", how, rec.Code, rec.Body, code)
	}

	if code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
	}

	return got, rec.Body.String()
}

// waitingRun starts a run in folder and waits until its changes wait for the owner.
func waitingRun(t *testing.T, a *app.App, llm answering, req api.StartImproveRequest, answers ...string) api.ImproveRun {
	t.Helper()

	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	heard := subscribeSSE(ctx, t, srv.URL+"/v1/events")

	code, got, text := startImprove(t, a, req)
	if code != http.StatusAccepted {
		t.Fatalf("start: %d %s", code, text)
	}

	for _, answer := range answers {
		<-llm.asked

		llm.answers <- answer
	}

	waitForSSEEvent(t, heard, "OrdersUpdated", "") // the first run makes the judge's Order

	for got.Run.State == api.ImproveRunning {
		waitForSSEEvent(t, heard, "improve_changed", testProject)

		rec := doLoopbackWebReq(t, a, http.MethodGet, "/v1/improve/runs/"+got.Run.ID, "", "")
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
	}

	if got.Run.State != api.ImproveWaiting {
		t.Fatalf("run: %s %s", got.Run.State, got.Run.Error)
	}

	return got.Run
}

// An accepted change is in the spec's file at once, and only in the text the run read.
func TestImprove_AcceptedIntoTheSpec(t *testing.T) {
	t.Parallel()

	const file = "docs/specs/SHOP-1-a-shop.md"

	repo := t.TempDir()
	c, a := startGuarded(t, t.TempDir(), repo)
	repo = addWorktree(t, repo)
	llm := answering{answers: make(chan string, 3), asked: make(chan string, 3)}
	a.SetOrdersCompleter(llm)
	decide(t, c, "SHOP-2")

	const judged = `{"answers":[{"case":"C1","answer":"respected"}]}`

	run := waitingRun(t, a, llm, api.StartImproveRequest{SpecID: shopSpec, Folder: repo}, judged,
		`{"proposals":[{"old_text":"The shop is open","new_text":"The shop is grey","why":"You left it grey.","cases":["C1"]},`+
			`{"old_text":"The shop opens","new_text":"The grey shop opens","why":"You left it grey.","cases":["C1"]}]}`, judged)

	got, _ := decideOn(t, a, run, "1/accept", http.StatusOK)

	text := readRepoFile(t, repo, file)
	if !strings.Contains(text, "The shop is grey") || !strings.Contains(text, "accepted change 1 of an improvement run: You left it grey.") ||
		got.Run.State != api.ImproveWaiting {
		t.Fatalf("%s\n%s", got.Run.State, text)
	}

	by := strings.Replace(text, "# SHOP-1 — A shop", "# SHOP-1 — My shop", 1)
	writeFile(t, repo, file, by)

	if _, answer := decideOn(t, a, run, "2/accept", http.StatusConflict); !strings.Contains(answer, "the text has changed since this run") {
		t.Errorf("answer: %s", answer)
	}

	if now := readRepoFile(t, repo, file); now != by {
		t.Errorf("something was written:\n%s", now)
	}

	writeFile(t, repo, file, strings.Replace(text, "status: doing", "status: done", 1))
	decideOn(t, a, run, "2/accept", http.StatusConflict)

	// The socket, which agents use, does not decide.
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/improve/runs/"+run.ID+"/proposals/2/reject", nil))

	if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("the socket: %d %s", rec.Code, rec.Body)
	}
}

func readRepoFile(t *testing.T, root, rel string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) //nolint:gosec // the test's own folder
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

// The panel reads the Orders again when an accepted change made a new version.
func TestImprove_AcceptedIntoAPrompt(t *testing.T) {
	t.Parallel()

	c, a := startGuarded(t, t.TempDir(), t.TempDir())
	llm := answering{answers: make(chan string, 3), asked: make(chan string, 3)}
	a.SetOrdersCompleter(llm)
	decide(t, c, "SHOP-2")

	rec := doLoopbackWebReq(t, a, http.MethodPost, "/v1/orders", intJSONContentType, `{"id":"ord-shop","name":"Shop","prompt":"Paint the shop."}`)
	if rec.Code >= http.StatusBadRequest {
		t.Fatalf("order: %d %s", rec.Code, rec.Body)
	}

	const judged = `{"answers":[{"case":"C1","answer":"respected"}]}`

	run := waitingRun(t, a, llm, api.StartImproveRequest{Kind: api.ImprovePrompt, OrderID: "ord-shop"}, judged,
		`{"proposals":[{"old_text":"Paint the shop.","new_text":"Leave the shop.","why":"You left it grey.","cases":["C1"]}]}`, judged)

	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	heard := subscribeSSE(ctx, t, srv.URL+"/v1/events")

	if got, _ := decideOn(t, a, run, "1/accept", http.StatusOK); got.Run.State != api.ImproveClosed || got.Run.Version != "v2" {
		t.Fatalf("run: %+v", got.Run)
	}

	waitForSSEEvent(t, heard, "OrdersUpdated", "")
}

const shopFile = "docs/specs/SHOP-1-a-shop.md"

// checkouts are the project's folder and two worktrees with the spec, and one that is gone.
type checkouts struct {
	a                  *app.App
	repo, older, newer string
	base, log          string
}

func newCheckouts(t *testing.T) (checkouts, *client.Client) {
	t.Helper()

	repo := t.TempDir()
	c, a := startGuarded(t, t.TempDir(), repo)
	x := checkouts{
		a: a, repo: repo, older: addWorktree(t, repo), newer: addWorktree(t, repo),
		base: strings.Split(guardedSpec, "\n## Log")[0], log: "\n## Log\n- 2020-01-02 10:00 — opened\n",
	}

	writeFile(t, repo, shopFile, x.base+x.log)
	writeFile(t, x.older, shopFile, x.base+x.log+"- 2020-01-02 10:01 — a word\n")
	writeFile(t, x.newer, shopFile, strings.Replace(x.base, "step: plan", "step: build", 1)+x.log+"- 2020-01-03 09:00 — begun\n- 2020-01-03 09:00 — built\n")

	if err := os.RemoveAll(addWorktree(t, repo)); err != nil {
		t.Fatal(err)
	}

	return x, c
}

func (x checkouts) look(t *testing.T, folder string) (got api.ImprovePreview) {
	t.Helper()

	rec := doLoopbackWebReq(t, x.a, http.MethodGet, "/v1/improve/preview?kind=spec&project="+testProject+"&spec_id=SHOP-1&folder="+url.QueryEscape(folder), "", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}

	return got
}

// The dialog names each file that the run would send.
func TestImprovePreview_ExtraFile(t *testing.T) {
	t.Parallel()

	x, c := newCheckouts(t)
	decide(t, c, "SHOP-2")

	base := strings.TrimSuffix(shopFile, ".md")
	writeFile(t, x.older, base+".architecture.md", "The parts of the shop.")
	writeFile(t, x.newer, base+".contract.md", "")

	for folder, want := range map[string]string{x.older: base + ".architecture.md", x.newer: "", x.repo: ""} {
		if got := x.look(t, folder); got.File != shopFile || got.ExtraFile != want {
			t.Errorf("%s: %q and %q, want %q; %s", folder, got.File, got.ExtraFile, want, got.Problem)
		}
	}
}

// The dialog offers every checkout that has the spec, the last worked on first.
func TestImprovePreview_Checkouts(t *testing.T) {
	t.Parallel()

	x, c := newCheckouts(t)
	if got := x.look(t, ""); !strings.Contains(got.Problem, "no decision of yours") {
		t.Errorf("without decisions: %+v", got)
	}

	decide(t, c, "SHOP-2")

	got := x.look(t, "")
	if len(got.Folders) != 3 || got.Problem != "" || got.Folder != got.Folders[0].Folder || got.Cases != 1 {
		t.Fatalf("preview: %+v", got)
	}

	for i, dir := range []string{x.newer, x.older, x.repo} {
		if want, err := filepath.EvalSymlinks(dir); err != nil || got.Folders[i].Folder != want {
			t.Errorf("folder %d is %s, want %s, %v", i, got.Folders[i].Folder, want, err)
		}
	}
}

func TestImprovePreview_CheckoutsSayWhereTheyAre(t *testing.T) {
	t.Parallel()

	x, _ := newCheckouts(t)

	got := x.look(t, "")
	if len(got.Folders) != 3 {
		t.Fatalf("folders: %+v", got.Folders)
	}

	if first := got.Folders[0]; first.Step != "build" || !first.Building || first.Newest != "2020-01-03 09:00 — built" || first.Branch != "" {
		t.Errorf("the newest: %+v", first)
	}

	if last := got.Folders[2]; last.Building || last.Branch == "" {
		t.Errorf("the project's own: %+v", last)
	}
}

// A plan the hub has accepted, or a result it has, means that all copies are being built.
func TestImprovePreview_CheckoutsOfASpecBegun(t *testing.T) {
	t.Parallel()

	x, c := newCheckouts(t)
	move(t, c, "Build")

	long := strings.Repeat("ż", 300)
	writeFile(t, x.repo, shopFile, x.base+x.log+"- 2020-01-04 09:00 — "+long+"\n")

	got := x.look(t, "")
	if len(got.Folders) != 3 {
		t.Fatalf("folders: %+v", got.Folders)
	}

	for _, f := range got.Folders {
		if !f.Building {
			t.Errorf("begun, and not said of %+v", f)
		}
	}

	if line := []rune(got.Folders[0].Newest); len(line) != 201 || line[200] != '…' {
		t.Errorf("a long line of the log: %d characters", len(line))
	}
}

// Two copies of one minute: the one with more in its log goes first.
func TestImprovePreview_CheckoutsOfOneMinute(t *testing.T) {
	t.Parallel()

	x, _ := newCheckouts(t)
	writeFile(t, x.repo, shopFile, x.base+x.log)
	writeFile(t, x.older, shopFile, x.base+x.log)
	writeFile(t, x.newer, shopFile, x.base+x.log+"- 2020-01-02 10:00 — and a word\n")

	want, err := filepath.EvalSymlinks(x.newer)
	if got := x.look(t, ""); err != nil || len(got.Folders) != 3 || got.Folders[0].Folder != want {
		t.Errorf("folders: %+v, %v", got.Folders, err)
	}
}

// Of two copies alike, the one on a branch is worked on; the other may be thrown away.
func TestImprovePreview_CheckoutOnNoBranch(t *testing.T) {
	t.Parallel()

	x, _ := newCheckouts(t)
	for _, dir := range []string{x.repo, x.older, x.newer} {
		writeFile(t, dir, shopFile, x.base+x.log)
	}

	for dir, how := range map[string]string{x.repo: "--detach", x.newer: "-bwork"} {
		if out, err := exec.CommandContext(t.Context(), "git", "-C", dir, "checkout", "-q", how).CombinedOutput(); err != nil { //nolint:gosec // fixed git executable in a test folder
			t.Fatalf("checkout: %v %s", err, out)
		}
	}

	if got := x.look(t, ""); len(got.Folders) != 3 || got.Folders[0].Branch != "work" {
		t.Errorf("folders: %+v", got.Folders)
	}
}

// The hub itself may run in a folder that has the spec. That is no checkout more.
func TestImprovePreview_HubInACheckout(t *testing.T) {
	x, _ := newCheckouts(t)
	t.Chdir(x.repo)

	if got := x.look(t, ""); len(got.Folders) != 3 {
		t.Errorf("folders: %+v", got.Folders)
	}
}

func TestImprovePreview_SpecInNoCheckout(t *testing.T) {
	t.Parallel()

	x, _ := newCheckouts(t)

	if rec := doLoopbackWebReq(t, x.a, http.MethodGet, "/v1/improve/preview?kind=spec&project="+testProject+"&spec_id=SHOP-9", "", ""); rec.Code != http.StatusNotFound {
		t.Errorf("a spec that is nowhere: %d %s", rec.Code, rec.Body)
	}
}

func TestImprovePreview_CheckoutsNotToChoose(t *testing.T) {
	t.Parallel()

	x, c := newCheckouts(t)
	decide(t, c, "SHOP-2")
	writeFile(t, x.newer, shopFile, strings.Replace(x.base, "status: doing", "status: done", 1)+x.log+"- 2020-01-03 09:00 — closed\n")

	if got := x.look(t, ""); !strings.Contains(got.Problem, "is closed") || len(got.Folders) != 3 {
		t.Errorf("a closed one: %+v", got)
	}

	// A copy that cannot be read stays in the list and spoils nothing for the others.
	writeFile(t, x.repo, ".agentink/workflow.json", "{")
	writeFile(t, x.newer, ".agentink/workflow.json", "{")

	if got := x.look(t, x.older); got.Problem != "" || len(got.Folders) != 3 || got.Folders[0].Folder != got.Folder || got.Folders[1].Newest != "" {
		t.Errorf("an open one beside it: %+v", got)
	}
}
