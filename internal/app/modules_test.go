package app_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
)

const (
	modulesProject = "modules-demo"
	modulesPath    = "/v1/projects/" + modulesProject + "/modules"
	levelHigh      = "high"
	goalText       = "add a retry"
	eventLogModule = "Event log"
)

// plainPrompt is the whole prompt of a claude mission in a project without a
// module map, as it was before module maps existed.
const plainPrompt = "AgentInk mission protocol:\n" +
	"- Target workspace: project Demo Project (modules-demo) · working directory `%s`. Work directly in this workspace; do not guess another project.\n" +
	"- For any clarifying or decision question for the owner, ALWAYS use `agentink-cli ask --project modules-demo --round-id <id> --wait 5m` " +
	"(one --round-id per batch, recommended option first) so it appears in the AgentInk Inbox. " +
	"NEVER use built-in interactive TUI prompts (`ask_question`, `AskUserQuestion`).\n" +
	"- When your task is complete and your git working tree is clean, run `agentink-cli mission finish` so queued dependent missions can start cleanly.\n\n" +
	goalText

func newModulesApp(t *testing.T, dataDir string) *app.App {
	t.Helper()

	a, err := app.New(config.Config{DataDir: dataDir, RenderOff: true}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	t.Cleanup(func() { _ = a.Close() })

	return a
}

func putModules(t *testing.T, a *app.App, want int, req api.SetProjectModulesRequest) api.ProjectModulesResponse {
	t.Helper()

	return putModulesOf(t, a, modulesProject, want, req)
}

func putModulesOf(t *testing.T, a *app.App, project string, want int, req api.SetProjectModulesRequest) api.ProjectModulesResponse {
	t.Helper()

	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}

	rec := doTCPRequest(t, a.WebHandler(), http.MethodPut, "/v1/projects/"+project+"/modules", body, testContentJSON)
	if rec.Code != want {
		t.Fatalf("PUT modules = %d, want %d: %s", rec.Code, want, rec.Body.String())
	}

	var resp api.ProjectModulesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); want == http.StatusOK && err != nil {
		t.Fatal(err)
	}

	return resp
}

func previewMission(t *testing.T, a *app.App, prompt string) api.MissionPreviewResponse {
	t.Helper()

	body, err := json.Marshal(api.MissionPreviewRequest{Profile: testCLIClaude, Prompt: prompt})
	if err != nil {
		t.Fatal(err)
	}

	var resp api.MissionPreviewResponse
	doJSONRequest(t, a.Handler(), http.MethodPost, "/v1/projects/"+modulesProject+"/missions/preview", string(body), http.StatusOK, &resp)

	return resp
}

// The owner saves a map in the panel, and a mission's prompt names its modules;
// the same map is there after the hub restarts.
func TestModuleMap_ReachesThePromptAndSurvivesARestart(t *testing.T) {
	t.Parallel()

	dataDir, repo := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "internal", "store"), 0o750); err != nil {
		t.Fatal(err)
	}

	a := newModulesApp(t, dataDir)
	registerTestProject(t, a.Handler(), modulesProject, repo)

	saved := putModules(t, a, http.StatusOK, api.SetProjectModulesRequest{Modules: []api.ProjectModule{
		{Path: "web/assets", Priority: levelHigh},
		{Path: "internal/store", Name: eventLogModule, Importance: levelHigh, Note: "append only"},
		{Path: "docs"},
	}})
	if saved.Revision != 1 || strings.Join(saved.MissingPaths, " ") != "web/assets docs" {
		t.Fatalf("saved = %+v", saved)
	}

	want := "do not guess another project.\n" +
		"- Modules the owner marked in this project (for information; paths are relative to the project folder):\n" +
		"  - `internal/store` (Event log): more important module. Owner's note: append only\n" +
		"  - `web/assets`: in progress now.\n" +
		"  Only the owner edits this map. To suggest a change to it, ask through `agentink-cli ask`.\n" +
		"- For any clarifying"

	if prev := previewMission(t, a, goalText); !strings.Contains(prev.BriefPreview, want) || len(prev.Warnings) != 0 {
		t.Fatalf("prompt = %s\nwarnings = %v\nwant it to hold\n%s", prev.BriefPreview, prev.Warnings, want)
	}

	if err := a.Close(); err != nil {
		t.Fatal(err)
	}

	again := newModulesApp(t, dataDir)

	var got api.ProjectModulesResponse
	doJSONRequest(t, again.Handler(), http.MethodGet, modulesPath, "", http.StatusOK, &got)

	if got.Revision != 1 || len(got.Modules) != 3 || got.Modules[1].Name != eventLogModule {
		t.Fatalf("map after restart = %+v", got)
	}

	if prev := previewMission(t, again, goalText); !strings.Contains(prev.BriefPreview, want) {
		t.Fatalf("prompt after restart = %s", prev.BriefPreview)
	}
}

func TestModuleMap_ProjectWithoutAMapKeepsItsPrompt(t *testing.T) {
	t.Parallel()

	a := newModulesApp(t, t.TempDir())
	registerTestProject(t, a.Handler(), modulesProject, t.TempDir())

	check := func(label string) {
		t.Helper()

		prev := previewMission(t, a, goalText)
		if want := fmt.Sprintf(plainPrompt, prev.Cwd); prev.BriefPreview != want {
			t.Fatalf("%s: prompt =\n%s\nwant\n%s", label, prev.BriefPreview, want)
		}
	}

	check("no map")

	// A map that says nothing about a module adds nothing either.
	putModules(t, a, http.StatusOK, api.SetProjectModulesRequest{Modules: []api.ProjectModule{{Path: "docs"}}})
	check("nothing marked")
}

// The block has a byte cap and names the important modules first; over the
// prompt limit the block goes and the mission still starts.
func TestModuleMap_BlockIsCappedAndGivesWayToThePrompt(t *testing.T) {
	t.Parallel()

	a := newModulesApp(t, t.TempDir())
	registerTestProject(t, a.Handler(), modulesProject, t.TempDir())

	modules := make([]api.ProjectModule, 0, 101)
	for i := range 100 {
		modules = append(modules, api.ProjectModule{Path: fmt.Sprintf("web/part-%03d", i), Priority: levelHigh, Note: strings.Repeat("ż", 90)})
	}

	modules = append(modules, api.ProjectModule{Path: "zz/core", Importance: levelHigh})
	putModules(t, a, http.StatusOK, api.SetProjectModulesRequest{Modules: modules})

	prev := previewMission(t, a, goalText)
	plain := fmt.Sprintf(plainPrompt, prev.Cwd)

	if grew := len(prev.BriefPreview) - len(plain); grew <= 0 || grew > 3000 {
		t.Fatalf("the module block has %d bytes, want 1..3000", grew)
	}

	if !strings.Contains(prev.BriefPreview, "`zz/core`: more important module") || !strings.Contains(prev.BriefPreview, "more: `agentink-cli module ls --project "+modulesProject+"`") {
		t.Fatalf("capped block = %s", prev.BriefPreview)
	}

	// 16384 is the prompt limit; this goal fits it without the block only.
	long := strings.Repeat("x", 16384-len(plain)+len(goalText))

	prev = previewMission(t, a, long)
	if prev.BriefPreview != strings.TrimSuffix(plain, goalText)+long {
		t.Fatalf("long prompt has %d bytes and still holds the block", len(prev.BriefPreview))
	}

	if len(prev.Warnings) != 1 || !strings.Contains(prev.Warnings[0], "module map") {
		t.Fatalf("warnings = %v, want one about the module map", prev.Warnings)
	}
}

// Only the panel writes the map (ADR 0021): the socket has no route for it, and
// an open TCP bind is refused.
func TestModuleMap_OnlyThePanelWritesIt(t *testing.T) {
	t.Parallel()

	const body = `{"revision":0,"modules":[{"path":"a"}]}`

	a := newModulesApp(t, t.TempDir())
	registerTestProject(t, a.Handler(), modulesProject, t.TempDir())
	doJSONRequest(t, a.Handler(), http.MethodPut, modulesPath, body, http.StatusMethodNotAllowed, nil)

	var got api.ProjectModulesResponse
	doJSONRequest(t, a.Handler(), http.MethodGet, modulesPath, "", http.StatusOK, &got)

	if got.Revision != 0 {
		t.Fatalf("the socket changed the map: %+v", got)
	}

	open, err := app.New(config.Config{DataDir: t.TempDir(), RenderOff: true, HTTPAllowAny: true}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = open.Close() }()

	registerTestProject(t, open.Handler(), modulesProject, t.TempDir())
	putModules(t, open, http.StatusForbidden, api.SetProjectModulesRequest{})
}

func TestModuleMap_StaleAndForeignPathsAreRefused(t *testing.T) {
	t.Parallel()

	a := newModulesApp(t, t.TempDir())
	registerTestProject(t, a.Handler(), modulesProject, t.TempDir())

	putModules(t, a, http.StatusOK, api.SetProjectModulesRequest{Modules: []api.ProjectModule{{Path: "a"}}})
	putModules(t, a, http.StatusConflict, api.SetProjectModulesRequest{Modules: []api.ProjectModule{{Path: "b"}}})
	putModules(t, a, http.StatusBadRequest, api.SetProjectModulesRequest{Revision: 1, Modules: []api.ProjectModule{{Path: "../b"}}})
}
