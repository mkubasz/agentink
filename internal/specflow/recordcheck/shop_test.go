package recordcheck_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/recordcheck"
)

const (
	shop     = "shop"
	shopID   = "INK-7"
	shopSpec = "docs/specs/INK-7-a-shop-that-opens.md"
	shopCode = "app.txt"
	shopFlow = `{"id":"f","label":"F","stages":[{"id":"developer","label":"Developer","allowed_statuses":["doing"]},
{"id":"done","label":"Done","allowed_statuses":["done"],"terminal":true}],
"transitions":[{"from":"*","to":"developer"},{"from":"*","to":"done","guards":["require_current_checks"]}],
"checks":{"gate_command":"just gate","owner_places":["paid"]}}`
	shopText = `---
id: INK-7
title: A shop that opens
step: developer
status: doing
updated: 2026-12-24
---
<!-- spec-card -->

# INK-7 — A shop that opens

## Plan

- [x] 1. The shop opens — proved by ` + "`just test`" + `

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | The shop is open | local | ` + "`just open`" + ` | — |
| G2 | The sign is lit | browser | open the page and look | — |
| G3 | It is paid | paid, the owner starts it | by hand: buy bread | — |

## Log
- 2026-12-24 10:00 — spec opened
`
)

type projects struct{ project api.Project }

func (p projects) Get(string) (api.Project, error) { return p.project, nil }

// inbox keeps the questions it was asked.
type inbox struct {
	asked []map[string]any
	err   error
}

func (i *inbox) Handle(_ context.Context, req api.AskRequest) (api.AskResponse, error) {
	if i.err != nil {
		return api.AskResponse{}, i.err
	}

	var q map[string]any
	if err := json.Unmarshal(req.Question, &q); err != nil {
		return api.AskResponse{}, fmt.Errorf("question: %w", err)
	}

	i.asked = append(i.asked, q)

	return api.AskResponse{QuestionID: fmt.Sprintf("q%d", len(i.asked)), Project: req.Project}, nil
}

// bench is a repository with one spec and the hub's parts that judge it.
type bench struct {
	t      *testing.T
	repo   string
	bus    *bus.Bus
	checks *domain.Checks
	inbox  *inbox
	record *recordcheck.Handler
}

func openBench(t *testing.T) *bench {
	t.Helper()

	// The hub answers with the folder as git names it.
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	b := &bench{t: t, repo: repo, checks: domain.NewChecks(), inbox: &inbox{}}
	b.git("init", "-q")
	b.write(shopCode, "open\n")
	b.write(".agentink/workflow.json", shopFlow)
	b.write(shopSpec, shopText)
	b.git("add", ".")
	b.git("commit", "-qm", "a shop")

	log, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = log.Close() })

	b.bus = bus.New(log, slog.New(slog.DiscardHandler))
	b.bus.Subscribe("checks", func(_ context.Context, e eventlog.Envelope) error { return b.checks.Apply(e) })
	b.record = recordcheck.New(b.bus, projects{api.Project{Slug: shop, Path: repo}}, b.checks, b.inbox, nil)

	return b
}

func (b *bench) git(args ...string) {
	b.t.Helper()

	args = append([]string{"-C", b.repo, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)
	if out, err := exec.CommandContext(b.t.Context(), "git", args...).CombinedOutput(); err != nil { //nolint:gosec // fixed git executable in a test folder
		b.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// write writes a file of the checkout and returns its path.
func (b *bench) write(rel, text string) string {
	b.t.Helper()

	p := filepath.Join(b.repo, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		b.t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(text), 0o600); err != nil { //nolint:gosec // a file in a test folder
		b.t.Fatal(err)
	}

	return p
}

func (b *bench) reword(old, updated string) {
	b.t.Helper()

	data, err := os.ReadFile(filepath.Join(b.repo, shopSpec))
	if err != nil || !strings.Contains(string(data), old) {
		b.t.Fatalf("the spec has no %q (%v)", old, err)
	}

	b.write(shopSpec, strings.Replace(string(data), old, updated, 1))
}

func (b *bench) read() api.SpecChecks {
	b.t.Helper()

	out, err := b.record.Read(b.t.Context(), shop, shopID, b.repo)
	if err != nil {
		b.t.Fatal(err)
	}

	return out
}

func (b *bench) row(id string) api.CheckRow {
	b.t.Helper()

	rows := b.read().Rows

	i := slices.IndexFunc(rows, func(r api.CheckRow) bool { return r.ID == id })
	if i < 0 {
		b.t.Fatalf("no row %s in %+v", id, rows)
	}

	return rows[i]
}

// result is a request for the row on the code as it is now.
func (b *bench) result(id, basis, outcome string) api.RecordCheckRequest {
	b.t.Helper()

	now := b.read()
	i := slices.IndexFunc(now.Rows, func(r api.CheckRow) bool { return r.ID == id })

	return api.RecordCheckRequest{
		ResultID: eventlog.NewID(time.Now()), Folder: b.repo, Identity: now.Rows[i].Identity, Basis: basis,
		Outcome: outcome, Fingerprint: now.Fingerprint,
	}
}

func (b *bench) ran(id, outcome string) {
	b.t.Helper()

	if _, err := b.record.Handle(b.t.Context(), shop, shopID, id, b.result(id, api.BasisRan, outcome)); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) waive(id string) api.CheckWaiver {
	b.t.Helper()

	got, err := b.record.Waive(b.t.Context(), shop, shopID, id, api.WaiveCheckRequest{Folder: b.repo, Why: "no printer here"})
	if err != nil {
		b.t.Fatalf("waive %s: %v", id, err)
	}

	return got
}

// event publishes what the inbox says about a question.
func (b *bench) event(kind, question string, data any) {
	b.t.Helper()

	raw, err := json.Marshal(data)
	if err != nil {
		b.t.Fatal(err)
	}

	now := time.Now()
	if err := b.bus.Publish(b.t.Context(), eventlog.Envelope{
		ID: eventlog.NewID(now), Type: kind, At: now, Project: shop, Subject: "question/" + question, Data: raw,
	}); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) answer(question, option string) {
	b.t.Helper()

	fields := map[string]any{"words": map[string]any{"kind": "text", "value": "B, waive it"}}
	if option != "" {
		fields["choice"] = map[string]any{"kind": "choice", "value": option}
	}

	b.event("AnswerConfirmed", question, map[string]any{"fields": fields})
}

func wantError(t *testing.T, err error, says string) {
	t.Helper()

	if err == nil || !strings.Contains(err.Error(), says) {
		t.Fatalf("got %v, want an error that says %q", err, says)
	}
}

var errInbox = errors.New("the inbox is full")
