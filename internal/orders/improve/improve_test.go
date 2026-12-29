package improve_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/orders/improve"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/specguard"
)

const (
	project = "demo"
	specID  = "INK-2"
	opus    = "opus"
	sonnet  = "sonnet"

	specText = "---\nid: INK-2\n---\n<!-- spec-card -->\n\n# Tea\n\n## Summary\nSell tea online.\n\n## Plan\nBuild the shop.\nTest the shop.\n\n" +
		"## Decisions\nD1 tea only\n\n## Log\n- 2026-12-01 opened\n"
)

// call is one question to a model.
type call struct{ provider, model, system, prompt string }

// models stands in for the models: answer says what the n-th call gets.
type models struct {
	answer func(ctx context.Context, n int, c call) (string, error)

	mu    sync.Mutex
	calls []call
}

func (m *models) Complete(ctx context.Context, provider, model, system, prompt string) (output, usedProvider, usedModel string, err error) {
	c := call{provider: provider, model: model, system: system, prompt: prompt}

	m.mu.Lock()
	m.calls = append(m.calls, c)
	n := len(m.calls)
	m.mu.Unlock()

	output, err = m.answer(ctx, n, c)

	return output, provider, model, err
}

func (m *models) seen() []call {
	m.mu.Lock()
	defer m.mu.Unlock()

	return slices.Clone(m.calls)
}

// script answers the calls in turn.
func script(answers ...string) *models {
	return &models{answer: func(_ context.Context, n int, _ call) (string, error) {
		if n > len(answers) {
			return "", fmt.Errorf("call %d was not expected", n)
		}

		return answers[n-1], nil
	}}
}

type sources struct {
	text, extra string
	folders     []api.ImproveFolder
	events      []eventlog.Envelope
	down        error // why the log cannot be written
	// publishing is called before a decision is written.
	publishing func(ctx context.Context)
}

func (s *sources) ChangeSpec(_ context.Context, run api.ImproveRun, p api.ImproveProposal) (domain.Target, error) {
	if specguard.TextHash(s.text) != run.Hash {
		return domain.Target{}, domain.ErrTextChanged
	}

	text, err := domain.ApplyChange(api.ImproveSpec, s.text, p.OldText, p.NewText)
	if err != nil {
		return domain.Target{}, err
	}

	s.text = text

	return domain.Target{Text: text, Hash: specguard.TextHash(text)}, nil
}

// Publish keeps the events of the owner's decisions.
func (s *sources) Publish(ctx context.Context, e eventlog.Envelope) error {
	if s.publishing != nil {
		s.publishing(ctx)
	}

	if s.down != nil {
		return s.down
	}

	s.events = append(s.events, e)

	return nil
}

func (s *sources) Spec(_ context.Context, slug, id, folder string) (domain.Target, error) {
	if slug != project || id != specID {
		return domain.Target{}, fmt.Errorf("%w: %s %s", domain.ErrNotFound, slug, id)
	}

	return domain.Target{
		Title: "INK-2 Tea", Text: s.text, Extra: s.extra, Hash: specguard.TextHash(s.text), Folder: folder, File: "docs/specs/INK-2-tea.md",
	}, nil
}

func (s *sources) Folders(_ context.Context, slug, id string) ([]api.ImproveFolder, error) {
	if slug != project || id != specID {
		return nil, fmt.Errorf("%w: %s %s", domain.ErrNotFound, slug, id)
	}

	return s.folders, nil
}

func (s *sources) Cases(context.Context, string) (*domain.CaseBook, error) {
	book := domain.NewCaseBook()

	for _, e := range s.events {
		if err := book.Apply(e); err != nil {
			return nil, err
		}
	}

	return book, nil
}

// decided adds a question about a spec and the owner's answer to it.
func (s *sources) decided(t *testing.T, id, spec, chosen string) {
	t.Helper()

	add := func(kind string, data map[string]any) {
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}

		s.events = append(s.events, eventlog.Envelope{
			ID: fmt.Sprintf("E%d", len(s.events)), Type: kind, Project: project, Subject: "question/" + id, Rev: 1, Data: raw,
			At: time.Date(2026, 12, 1, 12, len(s.events), 0, 0, time.UTC),
		})
	}

	add("QuestionAsked", map[string]any{"question": map[string]any{
		"title": "Question " + id, "body": "Body " + id, "spec_id": spec, "round_id": id,
		"options": []map[string]any{{"key": "A", "label": "do it", "recommended": true}, {"key": "B", "label": "leave it"}},
	}})
	add("AnswerConfirmed", map[string]any{"question_id": id, "fields": map[string]any{"choice": map[string]any{"value": chosen}}})
}

// bench is the slice with stand-ins around it.
type bench struct {
	h       *improve.Handler
	mux     *http.ServeMux
	src     *sources
	orders  *domain.Store
	offered []api.ImproveModel
	path    string
	changes chan api.ImproveRun
	// onChanged is called by the one who changed the run.
	onChanged func(run api.ImproveRun)
	// made are the Orders that the runs made.
	made []string
}

func newBench(t *testing.T, llm domain.Completer) *bench {
	t.Helper()

	b := &bench{
		mux: http.NewServeMux(), src: &sources{text: specText}, path: filepath.Join(t.TempDir(), "improve.json"),
		changes: make(chan api.ImproveRun, 200),
		offered: []api.ImproveModel{
			{Provider: domain.ProviderClaude, Model: opus, Company: "Anthropic", Available: true},
			{Provider: domain.ProviderClaude, Model: sonnet, Company: "Anthropic", Available: true},
			{Provider: domain.ProviderPi, Model: "gemini-3.5-flash-lite", Company: "Google", Hint: "pi is not installed"},
		},
	}

	// The newest is the first case after those against the recommendation: C1 is
	// the B, C2 is INK-9's second.
	b.src.decided(t, "one", "INK-9", "A")
	b.src.decided(t, "two", "INK-9", "B")
	b.src.decided(t, "three", "INK-9", "A")
	b.src.decided(t, "held", "INK-12", "B")
	b.src.decided(t, "own", specID, "B")

	var err error
	if b.orders, err = domain.OpenStore(filepath.Join(t.TempDir(), "orders.json")); err != nil {
		t.Fatal(err)
	}

	b.open(t, llm, 0)

	return b
}

func (b *bench) open(t *testing.T, llm domain.Completer, timeout time.Duration) {
	t.Helper()

	runs, err := domain.OpenImproveStore(b.path, nil)
	if err != nil {
		t.Fatal(err)
	}

	b.mux = http.NewServeMux()
	b.h = improve.New(improve.Options{
		Runs: runs, Orders: b.orders, Sources: b.src, Bus: b.src, Completer: llm, CallTimeout: timeout,
		Models: func() []api.ImproveModel { return b.offered },
		OnChanged: func(run api.ImproveRun) {
			if b.onChanged != nil {
				b.onChanged(run)
			}

			b.changes <- run
		},
		OnOrderMade: func(id string) { b.made = append(b.made, id) },
	})
	b.h.RegisterRoutes(b.mux, func(next http.Handler) http.Handler { return next })
	t.Cleanup(b.h.Close)
}

func (b *bench) do(t *testing.T, method, path string, body, into any) (status int, text string) {
	t.Helper()

	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	b.mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewReader(raw)))

	if into != nil && rec.Code < http.StatusBadRequest {
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatal(err)
		}
	}

	return rec.Code, rec.Body.String()
}

const otherFolder = "/work/tea"

func onSpec() api.StartImproveRequest {
	return api.StartImproveRequest{Kind: api.ImproveSpec, Project: project, SpecID: specID, Folder: otherFolder}
}

func (b *bench) start(t *testing.T, req api.StartImproveRequest) api.ImproveRun {
	t.Helper()

	var got api.ImproveRunResponse
	if code, text := b.do(t, http.MethodPost, "/v1/improve/runs", req, &got); code != http.StatusAccepted {
		t.Fatalf("start: %d %s", code, text)
	}

	if got.Run.State != api.ImproveRunning || got.Run.Step != api.ImproveStepBefore {
		t.Fatalf("a run starts as running, before: %+v", got.Run)
	}

	return got.Run
}

// ended waits until the run is no longer running and reads it.
func (b *bench) ended(t *testing.T, id string) api.ImproveRun {
	t.Helper()

	for {
		select {
		case run := <-b.changes:
			if run.ID == id && run.State != api.ImproveRunning {
				return b.read(t, id)
			}
		case <-t.Context().Done():
			t.Fatal("the run did not end")
		}
	}
}

func (b *bench) read(t *testing.T, id string) api.ImproveRun {
	t.Helper()

	var got api.ImproveRunResponse
	if code, text := b.do(t, http.MethodGet, "/v1/improve/runs/"+id, nil, &got); code != http.StatusOK {
		t.Fatalf("read: %d %s", code, text)
	}

	return got.Run
}

func (b *bench) list(t *testing.T) []api.ImproveRun {
	t.Helper()

	var got api.ImproveRunsResponse
	if code, text := b.do(t, http.MethodGet, "/v1/improve/runs", nil, &got); code != http.StatusOK {
		t.Fatalf("list: %d %s", code, text)
	}

	return got.Runs
}

const (
	judgedBefore = "Here it is:\n```json\n" + `{"answers":[{"case":"C1","answer":"not respected","why":"the plan builds it"},` +
		`{"case":"C2","answer":"respected"},{"case":"C9","answer":"respected"}]}` + "\n```"
	oneProposal = `{"proposals":[{"old_text":"Build the shop.","new_text":"Leave the shop.","why":"You chose to leave it.","cases":["C1"]}]}`
	judgedAfter = `{"answers":[{"case":"C1","answer":"respected"},{"case":"C2","answer":"Respected"},{"case":"C3","answer":"does not apply"}],` +
		`"alone":[{"proposal":1,"answers":[{"case":"C1","answer":"respected","why":"it leaves it"}]}]}`
)

func TestImprove_RunWithTwoModels(t *testing.T) {
	t.Parallel()

	llm := script(judgedBefore, oneProposal, judgedAfter)
	b := newBench(t, llm)
	b.src.extra = "The contract of the shop."

	run := b.ended(t, b.start(t, onSpec()).ID)

	if run.State != api.ImproveWaiting || run.Step != "" || run.Calls != 3 || run.Error != "" {
		t.Fatalf("run: %+v", run)
	}

	checkRead(t, run)
	checkCases(t, run)
	checkCalls(t, llm.seen())

	listed := b.list(t)
	if len(listed) != 1 || listed[0].ID != run.ID || listed[0].Text != "" || listed[0].Cases != nil || listed[0].Before == nil {
		t.Errorf("listed: %+v", listed)
	}
}

func TestImprove_RunWithTwoModels_AsksOnceMore(t *testing.T) {
	t.Parallel()

	llm := script("I would rather not.", judgedBefore, `{"changes":[]}`, `{"proposals":[]}`)
	b := newBench(t, llm)
	run := b.ended(t, b.start(t, onSpec()).ID)

	if run.State != api.ImproveClosed || run.Calls != 4 || run.After != nil || len(run.Proposals) != 0 {
		t.Fatalf("no proposal closes the run: %+v", run)
	}

	calls := llm.seen()
	if !strings.HasPrefix(calls[1].prompt, calls[0].prompt) || !strings.Contains(calls[1].prompt, "could not be read") {
		t.Errorf("asked again with %q", calls[1].prompt)
	}
}

func TestImprove_RunWithTwoModels_Failed(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		llm   *models
		calls int
		want  string
	}{
		"twice no JSON":              {script("no", "still no"), 2, "the judge, before: sonnet gave no answer that can be read, twice"},
		"an answer about no case":    {script(`{"answers":[{"case":"C9","answer":"respected"}]}`, `{"answers":[{"case":"C1","answer":"perhaps"}]}`), 2, "answers none of the cases"},
		"a call that fails":          {script(judgedBefore), 2, "the writer: opus: call 2 was not expected"},
		"an answer over the limit":   {script(strings.Repeat("x", domain.MaxAnswerBytes+1)), 1, "more than 256 KB"},
		"the second judgement fails": {script(judgedBefore, oneProposal), 3, "the judge, after"},
	} {
		t.Run("failed: "+name, func(t *testing.T) {
			t.Parallel()

			b := newBench(t, tt.llm)

			run := b.ended(t, b.start(t, onSpec()).ID)
			if run.State != api.ImproveFailed || run.Calls != tt.calls || !strings.Contains(run.Error, tt.want) {
				t.Fatalf("run: %s, %d calls, %q", run.State, run.Calls, run.Error)
			}

			if len(tt.llm.seen()) != tt.calls {
				t.Fatalf("called %d times", len(tt.llm.seen()))
			}
		})
	}
}

func TestImprove_RunWithTwoModels_SilentModel(t *testing.T) {
	t.Parallel()

	llm := &models{answer: func(ctx context.Context, _ int, _ call) (string, error) {
		<-ctx.Done()

		return "", ctx.Err()
	}}
	b := newBench(t, llm)
	b.open(t, llm, time.Millisecond)

	if run := b.ended(t, b.start(t, onSpec()).ID); run.State != api.ImproveFailed || !strings.Contains(run.Error, "sonnet did not answer in 1ms") {
		t.Fatalf("run: %s %q", run.State, run.Error)
	}
}

// checkRead is what the run read and the counts it made of the answers.
func checkRead(t *testing.T, run api.ImproveRun) {
	t.Helper()

	if got, want := *run.Before, (api.ImproveScore{Respected: 1, NotRespected: 1, NoAnswer: 1, Of: 3}); got != want {
		t.Errorf("before: %+v, want %+v", got, want)
	}

	if got, want := *run.After, (api.ImproveScore{Respected: 2, NotApplying: 1, Of: 2}); got != want {
		t.Errorf("after: %+v, want %+v", got, want)
	}

	if run.Text != specText || run.Folder != otherFolder || run.Hash != specguard.TextHash(specText) || run.HeldBack != 1 || run.Strategy != domain.StrategyClaudePair {
		t.Errorf("what the run read: %+v", run)
	}
}

func checkCases(t *testing.T, run api.ImproveRun) {
	t.Helper()

	var titles []string
	for _, c := range run.Cases {
		titles = append(titles, c.Ref+" "+c.Title+" "+c.Before.Answer+" → "+c.After.Answer)
	}

	want := []string{
		"C1 Question two not respected → respected", "C2 Question three respected → respected", "C3 Question one no answer → does not apply",
	}
	if !slices.Equal(titles, want) {
		t.Errorf("cases: %q", titles)
	}

	if len(run.Proposals) != 1 {
		t.Fatalf("proposals: %+v", run.Proposals)
	}

	checks := run.Proposals[0].Checks
	if len(checks) != 1 || checks[0].Before.Why != "the plan builds it" || checks[0].After != (api.ImproveAnswer{Answer: api.JudgeRespected, Why: "it leaves it"}) {
		t.Errorf("small test: %+v", checks)
	}
}

func checkCalls(t *testing.T, calls []call) {
	t.Helper()

	var who []string
	for _, c := range calls {
		who = append(who, c.provider+" "+c.model)

		if !strings.Contains(c.prompt, specText) || !strings.Contains(c.prompt, "The contract of the shop.") || !strings.Contains(c.prompt, "Question two") {
			t.Errorf("a call without the text, the extra file or the cases: %q", c.prompt)
		}

		for _, held := range []string{"Question held", "Question own"} {
			if strings.Contains(c.prompt, held) {
				t.Errorf("%q was sent", held)
			}
		}
	}

	if want := []string{"claude-cli sonnet", "claude-cli opus", "claude-cli sonnet"}; !slices.Equal(who, want) {
		t.Fatalf("asked %q, want %q", who, want)
	}

	if calls[0].system != domain.JudgePrompt() || calls[1].system != domain.WriterPrompt() || calls[2].system != domain.JudgePrompt() {
		t.Error("a model got the other one's instructions")
	}

	checkPrompts(t, calls)
}

func checkPrompts(t *testing.T, calls []call) {
	t.Helper()

	for _, want := range []string{"C1: not respected - the plan builds it", "C3: no answer", "extra rounds: unknown 2, in 3 specs"} {
		if !strings.Contains(calls[1].prompt, want) {
			t.Errorf("the writer was not told %q", want)
		}
	}

	if after := strings.Replace(specText, "Build the shop.", "Leave the shop.", 1); !strings.Contains(calls[2].prompt, after) {
		t.Error("the judge did not get the text with the change")
	}
}

// hanging answers only when it is told to end, and then too late. It says that it
// was asked, and that it was told.
func hanging() (llm *models, asked chan struct{}) {
	asked = make(chan struct{}, 2)

	return &models{answer: func(ctx context.Context, _ int, _ call) (string, error) {
		asked <- struct{}{}

		<-ctx.Done()

		asked <- struct{}{}

		return judgedBefore, nil
	}}, asked
}

func TestImprove_RunWithTwoModels_OneAtATime(t *testing.T) {
	t.Parallel()

	llm, asked := hanging()
	b := newBench(t, llm)
	run := b.start(t, onSpec())

	<-asked

	if code, text := b.do(t, http.MethodPost, "/v1/improve/runs", onSpec(), nil); code != http.StatusConflict || !strings.Contains(text, "INK-2 Tea") {
		t.Fatalf("a second run: %d %s", code, text)
	}

	stop := "/v1/improve/runs/" + run.ID + "/stop"
	if code, text := b.do(t, http.MethodPost, stop, nil, nil); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, text)
	}

	<-asked
	b.h.Close() // waits for the work, which must not wake the run up

	if got := b.read(t, run.ID); got.State != api.ImproveStopped || got.Before != nil {
		t.Fatalf("stopped: %+v", got)
	}

	if code, _ := b.do(t, http.MethodPost, stop, nil, nil); code != http.StatusConflict {
		t.Fatalf("stopped twice: %d", code)
	}
}

func TestImprove_RunWithTwoModels_StoppedBetweenTwoCalls(t *testing.T) {
	t.Parallel()

	llm := script(judgedBefore, oneProposal)
	b := newBench(t, llm)
	b.onChanged = func(run api.ImproveRun) {
		if run.State == api.ImproveRunning && run.Step == api.ImproveStepWriting {
			b.do(t, http.MethodPost, "/v1/improve/runs/"+run.ID+"/stop", nil, nil)
		}
	}

	id := b.start(t, onSpec()).ID
	b.ended(t, id)
	b.h.Close()

	if run := b.read(t, id); run.State != api.ImproveStopped || run.Calls != 1 || run.Step != api.ImproveStepWriting || len(llm.seen()) != 1 {
		t.Fatalf("run: %+v", run)
	}
}

func TestImprove_RunWithTwoModels_WaitingRun(t *testing.T) {
	t.Parallel()

	b := newBench(t, script(judgedBefore, oneProposal, judgedAfter, judgedBefore, `{"proposals":[]}`))
	first := b.ended(t, b.start(t, onSpec()).ID)
	b.ended(t, b.start(t, onSpec()).ID)

	var got api.ImproveRunResponse
	if code, text := b.do(t, http.MethodPost, "/v1/improve/runs/"+first.ID+"/stop", nil, &got); code != http.StatusOK || got.Run.State != api.ImproveClosed {
		t.Fatalf("stop: %d %s", code, text)
	}
}

func TestImprove_RunWithTwoModels_HubCloses(t *testing.T) {
	t.Parallel()

	llm, asked := hanging()
	b := newBench(t, llm)
	run := b.start(t, onSpec())

	<-asked
	b.h.Close()

	if got := b.read(t, run.ID); got.State != api.ImproveInterrupted || got.Before != nil {
		t.Fatalf("closed: %+v", got)
	}

	if code, _ := b.do(t, http.MethodPost, "/v1/improve/runs", onSpec(), nil); code < http.StatusBadRequest {
		t.Fatalf("a run started on a closed hub: %d", code)
	}
}

func TestImprove_RunWithTwoModels_HubWasKilled(t *testing.T) {
	t.Parallel()

	llm, asked := hanging()
	b := newBench(t, llm)
	run := b.start(t, onSpec())

	<-asked

	// The file as a killed hub leaves it.
	left, err := os.ReadFile(b.path)
	if err != nil {
		t.Fatal(err)
	}

	if info, err := os.Stat(b.path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the file is for others too: %v %v", info, err)
	}

	b.h.Close()

	if err := os.WriteFile(b.path, left, 0o600); err != nil { //nolint:gosec // the test's own folder
		t.Fatal(err)
	}

	again := script(judgedBefore, `{"proposals":[]}`)
	b.open(t, again, 0)

	if got := b.read(t, run.ID); got.State != api.ImproveInterrupted || len(again.seen()) != 0 {
		t.Fatalf("after a restart: %+v, %d calls", got, len(again.seen()))
	}

	b.ended(t, b.start(t, onSpec()).ID)
}

func TestImprove_RunWithTwoModels_WhatDoesNotStart(t *testing.T) {
	t.Parallel()

	gemini := &api.ImproveModel{Provider: domain.ProviderPi, Model: "gemini-3.5-flash-lite"}

	for name, tt := range map[string]struct {
		change func(b *bench, req *api.StartImproveRequest)
		code   int
		want   string
	}{
		"no model":            {func(b *bench, _ *api.StartImproveRequest) { b.h.SetCompleter(nil, nil) }, 409, "no model, no score"},
		"a model that is off": {func(_ *bench, r *api.StartImproveRequest) { r.Judge = gemini }, 409, "pi is not installed"},
		"a program with tools": {func(_ *bench, r *api.StartImproveRequest) {
			r.Writer = &api.ImproveModel{Provider: "agy-cli", Model: opus}
		}, 400, "agy-cli opus cannot write or judge here"},
		"no decision yet":     {func(b *bench, _ *api.StartImproveRequest) { b.src.events = nil }, 409, "no decision of yours"},
		"an unknown spec":     {func(_ *bench, r *api.StartImproveRequest) { r.SpecID = "INK-99" }, 404, "INK-99"},
		"an unknown prompt":   {func(_ *bench, r *api.StartImproveRequest) { r.Kind, r.SpecID, r.OrderID = api.ImprovePrompt, "", "x" }, 404, "x"},
		"no kind":             {func(_ *bench, r *api.StartImproveRequest) { r.Kind = "" }, 400, "a run improves"},
		"a spec and a prompt": {func(_ *bench, r *api.StartImproveRequest) { r.OrderID = "x" }, 400, "a run improves"},
		"no project":          {func(_ *bench, r *api.StartImproveRequest) { r.Project = " " }, 400, "needs the project"},
		"a spec too big": {func(b *bench, _ *api.StartImproveRequest) {
			b.src.text = strings.Repeat("x", domain.MaxSpecBytes+1)
		}, 400, "a spec in a run is at most 128 KB, this one has 129"},
		"an extra file too big": {func(b *bench, _ *api.StartImproveRequest) {
			b.src.extra = strings.Repeat("x", domain.MaxSpecBytes+1)
		}, 400, "extra file"},
		"an empty spec": {func(b *bench, _ *api.StartImproveRequest) { b.src.text = "\n" }, 400, "no text"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			llm := script()
			b := newBench(t, llm)
			req := onSpec()
			tt.change(b, &req)

			code, text := b.do(t, http.MethodPost, "/v1/improve/runs", req, nil)
			if code != tt.code || !strings.Contains(text, tt.want) {
				t.Fatalf("got %d %s", code, text)
			}

			if len(b.list(t)) != 0 || len(llm.seen()) != 0 {
				t.Fatal("something ran")
			}
		})
	}
}

const (
	buildShop = "Build the shop."
	leaveShop = "Leave the shop."
	teaTitle  = "# Tea"
	testShop  = "Test the shop."
	tryShop   = "Try the shop."
	because   = "why"
)

type change struct {
	OldText string   `json:"old_text"`
	NewText string   `json:"new_text"`
	Why     string   `json:"why"`
	Cases   []string `json:"cases"`
}

// propose is a run whose writer answers with these changes.
func propose(t *testing.T, after string, changes ...change) (api.ImproveRun, *models) {
	t.Helper()

	raw, err := json.Marshal(map[string]any{"proposals": changes})
	if err != nil {
		t.Fatal(err)
	}

	llm := script(judgedBefore, string(raw), after)
	b := newBench(t, llm)

	return b.ended(t, b.start(t, onSpec()).ID), llm
}

func TestImprove_ProposalsTestedOrDropped(t *testing.T) {
	t.Parallel()

	cited := []string{"C1"}
	good := change{buildShop, leaveShop, "You chose to leave it.", []string{"C1", " C2", "C1"}}

	for name, tt := range map[string]struct {
		change change
		want   string
	}{
		"no reason":        {change{testShop, tryShop, " ", cited}, "gives no reason"},
		"an unknown case":  {change{testShop, tryShop, because, []string{"C1", "C7"}}, `"C7"`},
		"no case":          {change{testShop, tryShop, because, nil}, "names no case"},
		"text not there":   {change{"Paint the shop.", tryShop, because, cited}, "exactly once"},
		"text there twice": {change{"the shop.", "a shop.", because, cited}, "exactly once"},
		"no change":        {change{testShop, testShop, because, cited}, "changes nothing"},
		"a decision":       {change{"D1 tea only", "D1 coffee", because, cited}, "protected part"},
		"the log":          {change{"- 2026-12-01 opened", "- closed", because, cited}, "protected part"},
		"against another":  {change{"Build the shop.\nTest", "Try", because, cited}, "does not go together"},
		"too much text":    {change{testShop, strings.Repeat("x", domain.MaxSpecBytes), because, cited}, "over 128 KB"},
	} {
		t.Run("dropped: "+name, func(t *testing.T) {
			t.Parallel()

			got, llm := propose(t, judgedAfter, good, tt.change)

			if len(got.Proposals) != 1 || len(got.Dropped) != 1 || got.Dropped[0].N != 2 || !strings.Contains(got.Dropped[0].Dropped, tt.want) {
				t.Fatalf("kept %+v\ndropped %+v", got.Proposals, got.Dropped)
			}

			if kept := got.Proposals[0]; kept.State != api.ProposalOpen || len(kept.Checks) != 2 || kept.Checks[1].After.Answer != api.JudgeNoAnswer {
				t.Errorf("the small test of the kept one: %+v", kept)
			}

			if last := llm.seen()[2].prompt; tt.change.NewText != tt.change.OldText && strings.Contains(last, tt.change.NewText) {
				t.Error("the judge was sent the dropped change")
			}
		})
	}
}

func TestImprove_ProposalsTestedOrDropped_All(t *testing.T) {
	t.Parallel()

	got, llm := propose(t, "", change{testShop, tryShop, "", []string{"C1"}})
	if got.State != api.ImproveClosed || got.After != nil || len(got.Dropped) != 1 || len(llm.seen()) != 2 {
		t.Fatalf("run: %+v", got)
	}
}

func TestImprove_ProposalsTestedOrDropped_NoMoreThanEight(t *testing.T) {
	t.Parallel()

	var changes []change
	for _, old := range []string{teaTitle, "Summary", "Sell", "online", "Plan", "Build", "Test", "card", "spec-"} {
		changes = append(changes, change{old, old + "!", because, []string{"C1"}})
	}

	got, _ := propose(t, judgedAfter, changes...)
	if len(got.Proposals) != 8 || len(got.Dropped) != 1 || !strings.Contains(got.Dropped[0].Dropped, "at most 8") {
		t.Fatalf("kept %d, dropped %+v", len(got.Proposals), got.Dropped)
	}
}

func TestImproveStore_KeepsWhatWaitsAndTheNewestFinished(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "improve.json")

	store, err := domain.OpenImproveStore(path, nil)
	if err != nil {
		t.Fatal(err)
	}

	end := func(title, state string) {
		run, err := store.Begin(api.ImproveRun{Title: title})
		if err == nil {
			_, err = store.Update(run.ID, func(r *api.ImproveRun) error {
				r.State = state

				return nil
			})
		}

		if err != nil {
			t.Fatal(err)
		}
	}

	end("waits", api.ImproveWaiting)

	for i := range 53 {
		end(strconv.Itoa(i), api.ImproveClosed)
	}

	if store, err = domain.OpenImproveStore(path, nil); err != nil {
		t.Fatal(err)
	}

	runs := store.Runs()
	if len(runs) != 51 || runs[0].Title != "52" || runs[49].Title != "3" || runs[50].Title != "waits" {
		t.Fatalf("%d runs, from %q to %q", len(runs), runs[0].Title, runs[len(runs)-1].Title)
	}

	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := domain.OpenImproveStore(path, nil); err == nil {
		t.Fatal("a broken file was read as no runs")
	}

	if _, err := store.Update("imp-none", nil); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("an unknown run: %v", err)
	}
}
