package domain_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/projects/domain"
)

const (
	modEventlog = "internal/platform/eventlog"
	modApp      = "internal/app"
	modAssets   = "internal/web/assets"
	modProject  = "shop"
)

func TestModulesSet_ValidateNormalises(t *testing.T) {
	t.Parallel()

	set := domain.ModulesSet{Modules: []api.ProjectModule{
		{Path: " ./internal/app/ ", Note: "wires\n  everything"},
		{Path: modEventlog, Name: "Event log", Importance: domain.LevelHigh},
		{Path: modAssets, Priority: domain.LevelHigh, Dependencies: []api.ModuleDependency{{Project: "other", Path: "api/"}}},
	}}

	if err := set.Validate(modProject); err != nil {
		t.Fatalf("Validate: %v", err)
	}

	if set.ProductionRef != domain.DefaultProductionRef {
		t.Errorf("production ref = %q, want %q", set.ProductionRef, domain.DefaultProductionRef)
	}

	// Priority first, then importance, then the path.
	var order []string
	for _, m := range set.Modules {
		order = append(order, m.Path)
	}

	if got, want := strings.Join(order, " "), modAssets+" "+modEventlog+" "+modApp; got != want {
		t.Fatalf("order = %q, want %q", got, want)
	}

	app := set.Modules[2]
	if app.Name != modApp || app.Importance != domain.LevelLow || app.Priority != domain.LevelLow || app.Note != "wires everything" {
		t.Errorf("defaults not applied: %+v", app)
	}

	if dep := set.Modules[0].Dependencies[0]; dep.Path != "api" {
		t.Errorf("dependency path = %q, want api", dep.Path)
	}
}

func TestModulesSet_ValidateRefuses(t *testing.T) {
	t.Parallel()

	dep := func(project, path string) []api.ProjectModule {
		return []api.ProjectModule{{Path: "a", Dependencies: []api.ModuleDependency{{Project: project, Path: path}}}}
	}

	cases := []struct {
		name string
		set  domain.ModulesSet
		want error
	}{
		{"outside", domain.ModulesSet{Modules: []api.ProjectModule{{Path: "../secrets"}}}, domain.ErrBadModulePath},
		{"climbs inside", domain.ModulesSet{Modules: []api.ProjectModule{{Path: "a/../../b"}}}, domain.ErrBadModulePath},
		{"absolute", domain.ModulesSet{Modules: []api.ProjectModule{{Path: "/etc"}}}, domain.ErrBadModulePath},
		{"whole project", domain.ModulesSet{Modules: []api.ProjectModule{{Path: "."}}}, domain.ErrBadModulePath},
		{"empty", domain.ModulesSet{Modules: []api.ProjectModule{{Path: "  "}}}, domain.ErrBadModulePath},
		{"newline", domain.ModulesSet{Modules: []api.ProjectModule{{Path: "a\nb"}}}, domain.ErrBadModulePath},
		{"backtick", domain.ModulesSet{Modules: []api.ProjectModule{{Path: "a`b"}}}, domain.ErrBadModulePath},
		{"twice", domain.ModulesSet{Modules: []api.ProjectModule{{Path: "a"}, {Path: "a/"}}}, domain.ErrDuplicateModule},
		{"importance", domain.ModulesSet{Modules: []api.ProjectModule{{Path: "a", Importance: "medium"}}}, domain.ErrBadLevel},
		{"priority", domain.ModulesSet{Modules: []api.ProjectModule{{Path: "a", Priority: "now"}}}, domain.ErrBadLevel},
		{"long note", domain.ModulesSet{Modules: []api.ProjectModule{{Path: "a", Note: strings.Repeat("ż", domain.MaxModuleNote+1)}}}, domain.ErrModuleTooLong},
		{"long name", domain.ModulesSet{Modules: []api.ProjectModule{{Path: "a", Name: strings.Repeat("n", domain.MaxModuleName+1)}}}, domain.ErrModuleTooLong},
		{"too many", domain.ModulesSet{Modules: make([]api.ProjectModule, domain.MaxModules+1)}, domain.ErrTooManyModules},
		{"ref flag", domain.ModulesSet{ProductionRef: "--output=x"}, domain.ErrBadProductionRef},
		{"ref range", domain.ModulesSet{ProductionRef: "main..dev"}, domain.ErrBadProductionRef},
		{"own project", domain.ModulesSet{Modules: dep(modProject, "b")}, domain.ErrBadDependency},
		{"dependency outside", domain.ModulesSet{Modules: dep("other", "../b")}, domain.ErrBadModulePath},
		{"dependency slug", domain.ModulesSet{Modules: dep("Other Project", "b")}, domain.ErrBadDependency},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if err := tc.set.Validate(modProject); !errors.Is(err, tc.want) {
				t.Fatalf("Validate = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestMatchModule_WholeSegmentsLongestWins(t *testing.T) {
	t.Parallel()

	modules := []api.ProjectModule{{Path: "internal"}, {Path: modApp}, {Path: "go.mod"}}

	cases := map[string]string{
		"internal/app/app.go":         modApp,
		modApp:                        modApp,
		"internal/application/run.go": "internal",
		"go.mod":                      "go.mod",
		"go.mod.bak":                  "",
		"cmd/agentink-cli/main.go":             "",
	}

	for path, want := range cases {
		got, ok := domain.MatchModule(modules, path)
		if got.Path != want || ok != (want != "") {
			t.Errorf("MatchModule(%q) = %q, %v; want %q", path, got.Path, ok, want)
		}
	}
}

func TestModuleMaps_KeepsTheLastSavedMap(t *testing.T) {
	t.Parallel()

	maps := domain.NewModuleMaps()

	never := api.ProjectModules{Project: modProject, ProductionRef: domain.DefaultProductionRef, Modules: []api.ProjectModule{}}
	if got := maps.Get(modProject); !reflect.DeepEqual(got, never) {
		t.Fatalf("map never saved = %+v, want %+v", got, never)
	}

	at := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	for rev, path := range []string{"old", "new"} {
		data, err := json.Marshal(domain.ModulesSet{Revision: rev + 1, ProductionRef: "origin/live", Modules: []api.ProjectModule{{Path: path}}})
		if err != nil {
			t.Fatal(err)
		}

		if err := maps.Apply(eventlog.Envelope{Type: domain.EventModulesSet, Project: modProject, At: at, Data: data}); err != nil {
			t.Fatal(err)
		}
	}

	got := maps.Get(modProject)
	want := api.ProjectModules{Project: modProject, Revision: 2, ProductionRef: "origin/live", Modules: []api.ProjectModule{{Path: "new"}}, UpdatedAt: &at}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("map = %+v, want %+v", got, want)
	}

	// A caller that edits what it got must not change the projection.
	got.Modules[0].Path = "changed"

	if again := maps.Get(modProject); again.Modules[0].Path != "new" {
		t.Fatalf("projection shares its slice with callers: %+v", again)
	}
}
