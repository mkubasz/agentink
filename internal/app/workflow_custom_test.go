package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
)

const (
	testStageDone       = "done"
	testProfileAgy      = "agy"
	testProjectAgentInk = "agentink"
	testProjectDemo     = "demo"
)

func TestApp_WorkflowStudioPresetsSyncAndTransform(t *testing.T) {
	t.Parallel()

	a, repo := setupWorkflowTestApp(t)

	rec := doAppReq(t, a.Handler(), http.MethodGet, "/v1/workflow-presets", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/workflow-presets = %d: %s", rec.Code, rec.Body.String())
	}

	var presetsResp api.WorkflowPresetsResponse
	mustUnmarshal(t, rec.Body.Bytes(), &presetsResp)

	if len(presetsResp.Presets) < 4 {
		t.Fatalf("expected >= 4 built-in presets, got %d", len(presetsResp.Presets))
	}

	saveCustomProjectWorkflow(t, a.Handler())

	rec = doAppReq(t, a.Handler(), http.MethodPost, "/v1/projects/custom-app/workflow/sync-skills", []byte(`{"agents":["agents","claude"]}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST sync-skills = %d: %s", rec.Code, rec.Body.String())
	}

	var syncResp api.SyncWorkflowSkillsResponse
	mustUnmarshal(t, rec.Body.Bytes(), &syncResp)

	if syncResp.Source != "project:team-lean" || syncResp.FilesSynced == 0 {
		t.Fatalf("unexpected sync response: %+v", syncResp)
	}

	if _, err := os.Stat(filepath.Join(repo, ".claude", "commands", "spec-explore.md")); err != nil {
		t.Fatalf("expected custom stage command spec-explore.md: %v", err)
	}

	rec = doAppReq(t, a.Handler(), http.MethodPost, "/v1/workflows/transform-prompt",
		[]byte(`{"target_agent":"claude","project":"custom-app","existing_spec":"We use 3 lanes"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST transform-prompt = %d: %s", rec.Code, rec.Body.String())
	}

	var tpResp api.TransformPromptResponse
	mustUnmarshal(t, rec.Body.Bytes(), &tpResp)

	if !strings.Contains(tpResp.Prompt, "team-lean") || !strings.Contains(tpResp.Prompt, "We use 3 lanes") {
		t.Fatalf("unexpected transform prompt: %+v", tpResp)
	}
}

func TestApp_ProfileWorkflowBindingAndVillageGenerate(t *testing.T) {
	t.Parallel()

	a, _ := setupWorkflowTestApp(t)
	saveCustomProjectWorkflow(t, a.Handler())

	rec := doAppReq(t, a.Handler(), http.MethodPut, "/v1/steward/config",
		[]byte(`{"profile_workflows":{"agy":"spec-flow-lean"}}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT steward/config = %d: %s", rec.Code, rec.Body.String())
	}

	rec = doAppReq(t, a.Handler(), http.MethodGet, "/v1/status", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d: %s", rec.Code, rec.Body.String())
	}

	var st api.Status
	mustUnmarshal(t, rec.Body.Bytes(), &st)

	foundAgyWF := ""

	for _, p := range st.AgentProfiles {
		if p.ID == testProfileAgy {
			foundAgyWF = p.DefaultWorkflow
		}
	}

	if foundAgyWF != "spec-flow-lean" {
		t.Fatalf("expected agy default_workflow=spec-flow-lean in /v1/status, got %q", foundAgyWF)
	}

	rec = doAppReq(t, a.Handler(), http.MethodPost, "/v1/projects/custom-app/village/generate",
		[]byte(`{"style":"twin-lanes","seed":"seed-42","sync_workflow":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST village/generate = %d: %s", rec.Code, rec.Body.String())
	}

	var pv api.ProjectVillage
	mustUnmarshal(t, rec.Body.Bytes(), &pv)

	if len(pv.Layout.Buildings) != 5 {
		t.Fatalf("expected 5 workflow-synced buildings, got %d: %+v", len(pv.Layout.Buildings), pv.Layout.Buildings)
	}
}

func setupWorkflowTestApp(t *testing.T) (*app.App, string) {
	t.Helper()

	dataDir := t.TempDir()
	repo := t.TempDir()

	a, err := app.New(config.Config{DataDir: dataDir, EnableAgentLaunch: true}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	t.Cleanup(func() { _ = a.Close() })

	regBody, _ := json.Marshal(api.RegisterProjectRequest{
		Slug: "custom-app",
		Name: "Custom App",
		Path: repo,
	})

	rec := doAppReq(t, a.Handler(), http.MethodPost, "/v1/projects", regBody)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("register project = %d: %s", rec.Code, rec.Body.String())
	}

	return a, repo
}

func saveCustomProjectWorkflow(t *testing.T, h http.Handler) {
	t.Helper()

	saveReq := api.SaveWorkflowRequest{
		Definition: api.WorkflowDefinition{
			ID:           "team-lean",
			Label:        "Team Lean",
			DefaultLevel: "medium",
			Stages: []api.StageDefinition{
				{ID: "inbox", Label: "Inbox", AllowedStatuses: []string{"todo"}, DefaultStatus: "todo", Role: "backlog"},
				{ID: "explore", Label: "Explore", AllowedStatuses: []string{"doing", "blocked"}, DefaultStatus: "doing", Role: "research", Model: "sonnet", Effort: "medium"},
				{ID: "ship", Label: "Ship", AllowedStatuses: []string{testStageDone}, DefaultStatus: testStageDone, Terminal: true, Role: testStageDone},
			},
		},
		ContentYAML: "version: 1\nid: team-lean\nname: Team Lean\noverview: |\n  Custom YAML overview.\n",
	}
	saveBytes, _ := json.Marshal(saveReq)

	rec := doAppReq(t, h, http.MethodPut, "/v1/projects/custom-app/workflow", saveBytes)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT workflow = %d: %s", rec.Code, rec.Body.String())
	}
}

func mustUnmarshal(t *testing.T, raw []byte, dst any) {
	t.Helper()

	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
}

func doAppReq(t *testing.T, h http.Handler, method, target string, body []byte) *httptest.ResponseRecorder {
	t.Helper()

	reader := bytes.NewReader(body)
	req := httptest.NewRequestWithContext(context.Background(), method, target, reader)

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}
