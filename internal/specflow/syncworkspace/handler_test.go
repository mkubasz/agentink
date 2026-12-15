package syncworkspace_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/syncworkspace"
)

type fakeProjects struct {
	bySlug map[string]api.Project
}

func (f fakeProjects) Get(slug string) (api.Project, error) {
	p, ok := f.bySlug[slug]
	if !ok {
		return api.Project{}, domain.ErrNotFound
	}

	return p, nil
}

func (f fakeProjects) List() []api.Project {
	out := make([]api.Project, 0, len(f.bySlug))
	for _, p := range f.bySlug {
		out = append(out, p)
	}

	return out
}

const testProject = "agentink"

const sampleSpec = `---
id: INK-3
title: Browser hub
step: developer
status: doing
mode: session
level: high
branch: feature/hub
repo: agentink
vault: Tickets/INK-3-browser-hub
created: 2026-12-15
updated: 2026-12-15
tags: [spec/INK-3, step/developer, branch/feature-hub, status/doing, area/ui]
---
<!-- spec-card -->

# INK-3 — Browser hub

## Summary
Close the browser dogfooding loop quickly.

## Plan
- [x] 1. Contracts — D1 · proved by go test
- [ ] 2. Web UI — D4 · proved by go test

## Log
- 2026-12-15 13:05 — spec opened
`

const sampleArchived = `---
id: INK-1
title: Foundation
step: done
status: done
branch: main
updated: 2026-12-01
tags: [spec/INK-1, step/done, branch/main, status/done]
---
<!-- spec-card -->

# INK-1 — Foundation

## Summary
Initial hub foundation.
`

const samplePlan = `# Dogfooding Hub Plan

<!-- spec-queue -->
1. INK-3 — Browser hub
2. INK-4 — Rex launcher and skill injection
3. PDF & OCR readers — plug into AnswerConfirmed
`

func writeFile(t *testing.T, p, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSyncWorkspace_ScansSpecsArchivePlansAndRefreshesOnDemand(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	writeFile(t, filepath.Join(repo, "docs/specs/INK-3-browser-hub.md"), sampleSpec)
	writeFile(t, filepath.Join(repo, "docs/specs/archive/INK-1-foundation.md"), sampleArchived)
	writeFile(t, filepath.Join(repo, "docs/specs/README.md"), "# README without marker\n")
	writeFile(t, filepath.Join(repo, "docs/specs/INK-3-browser-hub.contract.md"), "# Contract without marker\n")
	writeFile(t, filepath.Join(repo, "docs/plans/dogfooding-hub.md"), samplePlan)

	proj := api.Project{Slug: testProject, Name: "AgentInk", Path: repo, SpecsDir: "docs/specs", Type: "go", Tags: []string{"hub"}}
	store := domain.NewStore()
	scanner := syncworkspace.New(fakeProjects{bySlug: map[string]api.Project{testProject: proj}}, store, nil, nil)

	if err := scanner.ScanAll(context.Background()); err != nil {
		t.Fatalf("ScanAll: %v", err)
	}

	active := assertScannedSpecs(t, store)
	assertScannedPlans(t, store)
	assertRefreshOnDemand(t, scanner, repo, active[0].SpecHash)
}

func assertScannedSpecs(t *testing.T, store *domain.Store) []api.SpecSummary {
	t.Helper()

	active := store.ListSpecs(domain.SpecFilter{Project: testProject})
	if len(active) != 1 || active[0].ID != "INK-3" || active[0].PlanID != "dogfooding-hub" || active[0].Area != "ui" {
		t.Fatalf("active specs = %+v", active)
	}

	if active[0].TasksTotal != 2 || active[0].TasksDone != 1 {
		t.Fatalf("tasks counts = %d/%d, want 1/2", active[0].TasksDone, active[0].TasksTotal)
	}

	withArch := store.ListSpecs(domain.SpecFilter{Project: testProject, IncludeArchived: true})
	if len(withArch) != 2 {
		t.Fatalf("with archive len = %d, want 2", len(withArch))
	}

	return active
}

func assertScannedPlans(t *testing.T, store *domain.Store) {
	t.Helper()

	plans := store.ListPlans(testProject)
	if len(plans) != 1 || plans[0].ID != "dogfooding-hub" || len(plans[0].Items) != 3 {
		t.Fatalf("plans = %+v", plans)
	}

	if plans[0].Items[0].Status != "doing" || plans[0].Items[1].Status != "unopened" || plans[0].Items[2].Note != "plug into AnswerConfirmed" {
		t.Fatalf("plan items = %+v", plans[0].Items)
	}
}

func assertRefreshOnDemand(t *testing.T, scanner *syncworkspace.Scanner, repo, prevHash string) {
	t.Helper()

	edited := strings.Replace(sampleSpec, "step: developer", "step: qa", 1)
	writeFile(t, filepath.Join(repo, "docs/specs/INK-3-browser-hub.md"), edited)

	detail, err := scanner.RefreshSpec(context.Background(), testProject, "INK-3")
	if err != nil {
		t.Fatalf("RefreshSpec: %v", err)
	}

	if detail.Step != "qa" || detail.Column != "QA" || detail.SpecHash == prevHash {
		t.Fatalf("RefreshSpec did not pick up edit: %+v", detail)
	}

	if detail.AgentContext.ProjectType != "go" || len(detail.AgentContext.LogLines) != 1 {
		t.Fatalf("AgentContext missing metadata: %+v", detail.AgentContext)
	}
}

type failingIndex struct {
	querySpecsCalls   int
	queryPlansCalls   int
	upsertSpecCalls   int
	replacePlansCalls int
}

func (*failingIndex) ReplaceWorkspace(context.Context, string, []duckindex.SpecRecord, []duckindex.PlanRecord) error {
	return errors.New("index write failed")
}

func (f *failingIndex) ReplaceProjectPlans(context.Context, string, []duckindex.PlanRecord) error {
	f.replacePlansCalls++

	return errors.New("index plan write failed")
}

func (f *failingIndex) UpsertSpec(context.Context, duckindex.SpecRecord) error {
	f.upsertSpecCalls++

	return errors.New("index upsert failed")
}

func (f *failingIndex) QuerySpecs(context.Context, duckindex.SpecQuery) ([]duckindex.SpecRecord, error) {
	f.querySpecsCalls++

	return nil, errors.New("index specs query failed")
}

func (f *failingIndex) QueryPlans(context.Context, string) ([]duckindex.PlanRecord, error) {
	f.queryPlansCalls++

	return nil, errors.New("index plans query failed")
}

func TestSyncWorkspace_FallbackOnIndexErrorAndRescansArchivedOrDeletedSpec(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	specFile := filepath.Join(repo, "docs/specs/INK-3-browser-hub.md")
	writeFile(t, specFile, sampleSpec)
	writeFile(t, filepath.Join(repo, "docs/plans/dogfooding-hub.md"), samplePlan)

	proj := api.Project{Slug: testProject, Name: "AgentInk", Path: repo, SpecsDir: "docs/specs"}
	store := domain.NewStore()
	idx := &failingIndex{}
	scanner := syncworkspace.New(fakeProjects{bySlug: map[string]api.Project{testProject: proj}}, store, idx, nil)

	if err := scanner.ScanAll(context.Background()); err != nil {
		t.Fatalf("ScanAll: %v", err)
	}

	assertIndexFallbacks(t, scanner, idx)

	if _, err := scanner.RefreshSpec(context.Background(), testProject, "INK-3"); err != nil {
		t.Fatalf("RefreshSpec: %v", err)
	}

	if idx.upsertSpecCalls == 0 || idx.replacePlansCalls == 0 {
		t.Fatalf("RefreshSpec did not sync index: upsert=%d replacePlans=%d", idx.upsertSpecCalls, idx.replacePlansCalls)
	}

	assertArchiveAndDeleteRefresh(t, scanner, repo, specFile)
}

func assertIndexFallbacks(t *testing.T, scanner *syncworkspace.Scanner, idx *failingIndex) {
	t.Helper()

	rec := httptest.NewRecorder()
	scanner.HandleListSpecs(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/specs?project=agentink", nil))

	var specs []api.SpecSummary
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &specs) != nil || len(specs) != 1 || idx.querySpecsCalls == 0 {
		t.Fatalf("specs fallback: code=%d calls=%d body=%s", rec.Code, idx.querySpecsCalls, rec.Body.String())
	}

	rec2 := httptest.NewRecorder()
	scanner.HandleListPlans(rec2, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/plans?project=agentink", nil))

	var plans []api.PlanView
	if rec2.Code != http.StatusOK || json.Unmarshal(rec2.Body.Bytes(), &plans) != nil || len(plans) != 1 || idx.queryPlansCalls == 0 {
		t.Fatalf("plans fallback: code=%d calls=%d body=%s", rec2.Code, idx.queryPlansCalls, rec2.Body.String())
	}
}

func assertArchiveAndDeleteRefresh(t *testing.T, scanner *syncworkspace.Scanner, repo, specFile string) {
	t.Helper()

	archFile := filepath.Join(repo, "docs/specs/archive/INK-3-browser-hub.md")
	if err := os.MkdirAll(filepath.Dir(archFile), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(specFile, archFile); err != nil {
		t.Fatal(err)
	}

	detail, err := scanner.RefreshSpec(context.Background(), testProject, "INK-3")
	if err != nil || !detail.Archived {
		t.Fatalf("RefreshSpec after archive: err=%v detail=%+v", err, detail)
	}

	if err := os.Remove(archFile); err != nil {
		t.Fatal(err)
	}

	if _, err := scanner.RefreshSpec(context.Background(), testProject, "INK-3"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("RefreshSpec after delete: err=%v, want ErrNotFound", err)
	}
}
