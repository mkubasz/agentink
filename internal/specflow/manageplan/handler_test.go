package manageplan_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/manageplan"
)

const (
	demoPlansURL       = "/v1/projects/demo/plans"
	demoMissingPlanURL = "/v1/projects/demo/plans/missing"
)

type fakeProjects map[string]api.Project

func (f fakeProjects) Get(slug string) (api.Project, error) {
	p, ok := f[slug]
	if !ok {
		return api.Project{}, errors.New("not found")
	}

	return p, nil
}

type fakeIndex struct {
	mu    sync.Mutex
	plans map[string][]duckindex.PlanRecord
}

func (f *fakeIndex) ReplaceProjectPlans(_ context.Context, project string, plans []duckindex.PlanRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.plans == nil {
		f.plans = map[string][]duckindex.PlanRecord{}
	}

	f.plans[project] = append([]duckindex.PlanRecord(nil), plans...)

	return nil
}

func (f *fakeIndex) list(project string) []duckindex.PlanRecord {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]duckindex.PlanRecord(nil), f.plans[project]...)
}

func newTestMux(t *testing.T, repo string) (*http.ServeMux, *domain.Store, *fakeIndex, *[]string) {
	t.Helper()

	store := domain.NewStore()
	idx := &fakeIndex{}

	var (
		mu      sync.Mutex
		changed []string
	)

	h := manageplan.New(
		fakeProjects{"demo": {Slug: "demo", Name: "Demo", Path: repo}},
		store,
		idx,
		manageplan.WithOnChanged(func(project string) {
			mu.Lock()
			defer mu.Unlock()

			changed = append(changed, project)
		}),
	)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/projects/{slug}/plans", h.HandleCreate)
	mux.HandleFunc("PATCH /v1/projects/{slug}/plans/{id}", h.HandleUpdate)

	return mux, store, idx, &changed
}

func doJSON(t *testing.T, mux *http.ServeMux, method, url, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(context.Background(), method, url, strings.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	return rec
}

func decodePlanResp(t *testing.T, rec *httptest.ResponseRecorder) api.PlanResponse {
	t.Helper()

	var out api.PlanResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal PlanResponse: %v (body=%s)", err, rec.Body.String())
	}

	return out
}

func TestPlanManage_CreateAndUpdateLifecycle(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	mux, store, idx, changed := newTestMux(t, repo)

	createBody := `{"id":"q2-release","title":"Q2 Release Roadmap","health":"on_track","summary":"Backend persistence."}`

	rec := doJSON(t, mux, http.MethodPost, demoPlansURL, createBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST status = %d, body = %s", rec.Code, rec.Body.String())
	}

	created := decodePlanResp(t, rec)
	assertCreatedPlanState(t, repo, store, idx, *changed, created.Plan)

	// Duplicate POST returns 409 Conflict.
	dupRec := doJSON(t, mux, http.MethodPost, demoPlansURL, createBody)
	if dupRec.Code != http.StatusConflict {
		t.Fatalf("duplicate POST status = %d, want 409; body = %s", dupRec.Code, dupRec.Body.String())
	}

	// PATCH updates health with matching plan_hash.
	patchBody := `{"plan_hash":"` + created.Plan.PlanHash + `","health":"at_risk"}`

	pRec := doJSON(t, mux, http.MethodPatch, demoPlansURL+"/q2-release", patchBody)
	if pRec.Code != http.StatusOK {
		t.Fatalf("PATCH status = %d, body = %s", pRec.Code, pRec.Body.String())
	}

	updated := decodePlanResp(t, pRec)
	if updated.Plan.Health != domain.PlanHealthAtRisk || updated.Plan.PlanHash == created.Plan.PlanHash {
		t.Fatalf("updated plan = %+v", updated.Plan)
	}

	assertStalePatchConflict(t, mux, demoPlansURL+"/q2-release", patchBody)

	// PATCH with health="" clears frontmatter health and omits health in JSON.
	clearBody := `{"plan_hash":"` + updated.Plan.PlanHash + `","health":""}`

	cRec := doJSON(t, mux, http.MethodPatch, demoPlansURL+"/q2-release", clearBody)
	if cRec.Code != http.StatusOK || strings.Contains(cRec.Body.String(), `"health"`) {
		t.Fatalf("clear PATCH status=%d body=%s", cRec.Code, cRec.Body.String())
	}
}

func assertCreatedPlanState(t *testing.T, repo string, store *domain.Store, idx *fakeIndex, changed []string, pl api.PlanView) {
	t.Helper()

	if pl.ID != "q2-release" || pl.Health != domain.PlanHealthOnTrack || len(pl.PlanHash) != 64 {
		t.Fatalf("created plan = %+v", pl)
	}

	planPath := filepath.Join(repo, "docs", "plans", "q2-release.md")

	info, err := os.Stat(planPath)
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Fatalf("stat created plan err=%v mode=%v", err, info)
	}

	if _, ok := store.GetPlan("demo", "q2-release"); !ok {
		t.Fatal("store missing created plan")
	}

	if recs := idx.list("demo"); len(recs) != 1 || recs[0].Health != domain.PlanHealthOnTrack || recs[0].PlanHash != pl.PlanHash {
		t.Fatalf("duckindex plans = %+v", recs)
	}

	if len(changed) != 1 || changed[0] != "demo" {
		t.Fatalf("onChanged = %+v, want [demo]", changed)
	}
}

func assertStalePatchConflict(t *testing.T, mux *http.ServeMux, url, patchBody string) {
	t.Helper()

	staleRec := doJSON(t, mux, http.MethodPatch, url, patchBody)
	if staleRec.Code != http.StatusConflict {
		t.Fatalf("stale PATCH status = %d, want 409; body = %s", staleRec.Code, staleRec.Body.String())
	}

	var apiErr api.Error
	if err := json.Unmarshal(staleRec.Body.Bytes(), &apiErr); err != nil {
		t.Fatal(err)
	}

	if apiErr.Error != "plan file changed on disk; refresh and retry" {
		t.Fatalf("stale error = %q", apiErr.Error)
	}
}

func TestPlanManage_PatchFrontmatterlessPreservesBodyVerbatim(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	plansDir := filepath.Join(repo, "docs", "plans")

	if err := os.MkdirAll(plansDir, 0o750); err != nil {
		t.Fatal(err)
	}

	origBody := []byte("# AgentInk Dogfooding Hub Plan\n\nBase plan.\n\n<!-- spec-queue -->\n1. INK-3 — Hub\n\n## Progress\n- Done.\n")
	planPath := filepath.Join(plansDir, "dogfooding-hub.md")

	if err := os.WriteFile(planPath, origBody, 0o644); err != nil { //nolint:gosec // test fixture simulates tracked repo markdown file mode
		t.Fatal(err)
	}

	mux, _, _, _ := newTestMux(t, repo)

	patchBody := `{"plan_hash":"` + domain.SpecHash(origBody) + `","health":"at_risk"}`

	rec := doJSON(t, mux, http.MethodPatch, demoPlansURL+"/dogfooding-hub", patchBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH status = %d, body = %s", rec.Code, rec.Body.String())
	}

	disk, err := os.ReadFile(planPath) //nolint:gosec // test temp fixture path
	if err != nil {
		t.Fatal(err)
	}

	wantPrefix := "---\nhealth: at_risk\n---\n"
	if !bytes.Equal(disk, append([]byte(wantPrefix), origBody...)) {
		t.Fatalf("disk content mismatch:\ngot:\n%q\nwant:\n%q", disk, wantPrefix+string(origBody))
	}

	resp := decodePlanResp(t, rec)
	clearBody := `{"plan_hash":"` + resp.Plan.PlanHash + `","health":""}`

	cRec := doJSON(t, mux, http.MethodPatch, demoPlansURL+"/dogfooding-hub", clearBody)
	if cRec.Code != http.StatusOK {
		t.Fatalf("clear PATCH status = %d, body = %s", cRec.Code, cRec.Body.String())
	}

	restored, err := os.ReadFile(planPath) //nolint:gosec // test temp fixture path
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(restored, origBody) {
		t.Fatalf("restored bytes differ from original:\ngot:\n%q\nwant:\n%q", restored, origBody)
	}
}

func TestPlanManage_ValidationErrorsSymlinkEscapeAndBodyCap(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	outside := t.TempDir()
	mux, _, _, _ := newTestMux(t, repo)

	badCases := []struct {
		name   string
		method string
		url    string
		body   string
		want   int
	}{
		{"invalid slug uppercase", http.MethodPost, demoPlansURL, `{"id":"BadSlug","title":"T"}`, http.StatusBadRequest},
		{"invalid slug traversal", http.MethodPost, demoPlansURL, `{"id":"../escape","title":"T"}`, http.StatusBadRequest},
		{"invalid slug .md", http.MethodPost, demoPlansURL, `{"id":"foo.md","title":"T"}`, http.StatusBadRequest},
		{"empty title", http.MethodPost, demoPlansURL, `{"id":"good-id","title":"   "}`, http.StatusBadRequest},
		{"multiline title", http.MethodPost, demoPlansURL, `{"id":"good-id","title":"a\nb"}`, http.StatusBadRequest},
		{"invalid health on create", http.MethodPost, demoPlansURL, `{"id":"good-id","title":"Ok","health":"on-track"}`, http.StatusBadRequest},
		{"summary too large", http.MethodPost, demoPlansURL, `{"id":"good-id","title":"Ok","summary":"` + strings.Repeat("a", 2001) + `"}`, http.StatusBadRequest},
		{"unknown project on create", http.MethodPost, "/v1/projects/nope/plans", `{"id":"good-id","title":"Ok"}`, http.StatusNotFound},
		{"missing plan_hash on patch", http.MethodPatch, demoMissingPlanURL, `{"health":"on_track"}`, http.StatusBadRequest},
		{"missing health on patch", http.MethodPatch, demoMissingPlanURL, `{"plan_hash":"abc"}`, http.StatusBadRequest},
		{"invalid health on patch", http.MethodPatch, demoMissingPlanURL, `{"plan_hash":"abc","health":"bad"}`, http.StatusBadRequest},
		{"missing plan on patch", http.MethodPatch, demoMissingPlanURL, `{"plan_hash":"abc","health":"on_track"}`, http.StatusNotFound},
		{"unknown project on patch", http.MethodPatch, "/v1/projects/nope/plans/missing", `{"plan_hash":"abc","health":"on_track"}`, http.StatusNotFound},
	}

	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rec := doJSON(t, mux, tc.method, tc.url, tc.body)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d; body = %s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}

	t.Run("body over 1 MiB returns 413", func(t *testing.T) {
		t.Parallel()

		huge := `{"id":"big","title":"Big","summary":"` + strings.Repeat("x", (1<<20)+64) + `"}`

		rec := doJSON(t, mux, http.MethodPost, demoPlansURL, huge)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d, want 413; body = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("symlink escape refused on create", func(t *testing.T) {
		t.Parallel()

		escRepo := t.TempDir()
		if err := os.MkdirAll(filepath.Join(escRepo, "docs"), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.Symlink(outside, filepath.Join(escRepo, "docs", "plans")); err != nil {
			t.Fatal(err)
		}

		escMux, _, _, _ := newTestMux(t, escRepo)

		rec := doJSON(t, escMux, http.MethodPost, demoPlansURL, `{"id":"evil","title":"Evil"}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("symlink escape status = %d, want 400; body = %s", rec.Code, rec.Body.String())
		}

		if _, err := os.Stat(filepath.Join(outside, "evil.md")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("file escaped into outside dir: err=%v", err)
		}
	})
}

func TestPlanManage_ConcurrentPatchCAS(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	mux, _, _, _ := newTestMux(t, repo)

	createRec := doJSON(t, mux, http.MethodPost, demoPlansURL, `{"id":"race-plan","title":"Race Plan"}`)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d", createRec.Code)
	}

	created := decodePlanResp(t, createRec)

	const workers = 4

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		okCount  int
		errCount int
	)

	start := make(chan struct{})

	for i := range workers {
		wg.Add(1)

		health := domain.PlanHealthOnTrack
		if i%2 == 1 {
			health = domain.PlanHealthAtRisk
		}

		go func(hVal string) {
			defer wg.Done()

			<-start

			body := `{"plan_hash":"` + created.Plan.PlanHash + `","health":"` + hVal + `"}`
			rec := doJSON(t, mux, http.MethodPatch, demoPlansURL+"/race-plan", body)

			mu.Lock()
			defer mu.Unlock()

			switch rec.Code {
			case http.StatusOK:
				okCount++
			case http.StatusConflict:
				errCount++
			default:
				t.Errorf("unexpected status %d: %s", rec.Code, rec.Body.String())
			}
		}(health)
	}

	close(start)
	wg.Wait()

	if okCount != 1 || errCount != workers-1 {
		t.Fatalf("concurrent CAS results: ok=%d conflict=%d, want 1 and %d", okCount, errCount, workers-1)
	}
}

func TestPlanManage_ConflictRefreshesStoreAndIndexForRetry(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	mux, store, idx, _ := newTestMux(t, repo)

	createRec := doJSON(t, mux, http.MethodPost, demoPlansURL, `{"id":"ext-edit","title":"External Edit","health":"on_track"}`)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", createRec.Code, createRec.Body.String())
	}

	created := decodePlanResp(t, createRec)
	planPath := filepath.Join(repo, "docs", "plans", "ext-edit.md")

	orig, err := os.ReadFile(planPath) //nolint:gosec // test temp fixture path
	if err != nil {
		t.Fatalf("read plan file: %v", err)
	}

	edited := append(append([]byte(nil), orig...), []byte("\n- External edit.\n")...)
	if err := os.WriteFile(planPath, edited, 0o644); err != nil { //nolint:gosec // test fixture simulates tracked repo markdown file mode
		t.Fatalf("write external edit: %v", err)
	}

	freshHash := domain.SpecHash(edited)

	staleBody := `{"plan_hash":"` + created.Plan.PlanHash + `","health":"at_risk"}`
	if conflictRec := doJSON(t, mux, http.MethodPatch, demoPlansURL+"/ext-edit", staleBody); conflictRec.Code != http.StatusConflict {
		t.Fatalf("stale PATCH status = %d, want 409; body = %s", conflictRec.Code, conflictRec.Body.String())
	}

	got, ok := store.GetPlan("demo", "ext-edit")
	if !ok || got.PlanHash != freshHash {
		t.Fatalf("store after 409 = (ok=%v, hash=%q), want freshHash=%q", ok, got.PlanHash, freshHash)
	}

	if recs := idx.list("demo"); len(recs) != 1 || recs[0].PlanHash != freshHash {
		t.Fatalf("index after 409 = %+v, want freshHash=%q", recs, freshHash)
	}

	retryBody := `{"plan_hash":"` + got.PlanHash + `","health":"off_track"}`

	retryRec := doJSON(t, mux, http.MethodPatch, demoPlansURL+"/ext-edit", retryBody)
	if retryRec.Code != http.StatusOK {
		t.Fatalf("retry PATCH status = %d, want 200; body = %s", retryRec.Code, retryRec.Body.String())
	}

	retried := decodePlanResp(t, retryRec)
	if retried.Plan.Health != domain.PlanHealthOffTrack || retried.Plan.PlanHash == freshHash {
		t.Fatalf("retried plan = %+v", retried.Plan)
	}
}
