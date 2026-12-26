// Package arch holds the import-boundary test of ADR 0001: a slice imports
// only its context's domain, the platform and the contracts; a domain imports
// only the platform and the contracts; the platform imports no context.
package arch_test

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const sliceAskQuestion = "internal/inbox/askquestion"

const hostDaemon = "internal/hostd"

// inboxModule is the first context module of INK-53 (ADR 0052).
const inboxModule = "internal/inbox/module"

// Phase 2 transport modules (ADR 0052).
const (
	scoutModule  = "internal/scout/module"
	worldsModule = "internal/worlds/module"
	inkModule    = "internal/ink/module"
)

// agentsModule is the agents context module (INK-53 phase 2).
const agentsModule = "internal/agents/module"

// agentsDomain is the agents context's domain root; since INK-53 phase 3 it
// holds sub-packages only (activity, mission, observed, profiles, review, rex,
// runtime, telemetry, hookprovider).
const agentsDomain = "internal/agents/domain"

const sliceRelayBranch = "internal/hosts/relaybranch"

const module = "github.com/mkubasz/agentink/"

const (
	sliceCreateSandbox = "internal/sandboxes/createsandbox"
	sandboxesDomain    = "internal/sandboxes/domain"
)

func TestArch_SlicesImportOnlyDomainAndPlatform(t *testing.T) {
	t.Parallel()

	root := filepath.Join("..", "..")

	var violations []string

	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}

		rel, _ := filepath.Rel(root, path)
		pkgDir := filepath.ToSlash(filepath.Dir(rel))

		for _, imp := range imports(t, path) {
			if !allowed(pkgDir, imp) {
				violations = append(violations, rel+" imports "+imp)
			}
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(violations) > 0 {
		t.Fatalf("import boundary (ADR 0001) broken:\n  %s", strings.Join(violations, "\n  "))
	}
}

// allowed says whether a file in pkgDir (e.g. internal/inbox/askquestion)
// may import imp.
func allowed(pkgDir, imp string) bool {
	if !strings.HasPrefix(imp, module) {
		return true // standard library and third parties
	}

	target := strings.TrimPrefix(imp, module)
	parts := strings.Split(pkgDir, "/")

	switch parts[1] {
	case "app", "arch":
		return true // the composition root wires everything
	case "platform":
		return sharedTarget(target)
	}

	if hostdMayImport(parts[1], target) {
		return true
	}

	// A context package: internal/<ctx>/<domain|slice>. The domain and its
	// sub-packages (assets such as templates and fonts) are shared inside the
	// context; slices never import each other.
	ctx := parts[1]
	domain := "internal/" + ctx + "/domain"

	if sharedTarget(target) {
		return true
	}

	// The context's module (ADR 0052) is its wiring: it may import the
	// context's own slices and domain, never another context.
	if len(parts) > 2 && parts[2] == "module" {
		return moduleMayImport(ctx, target)
	}

	if target == domain || strings.HasPrefix(target, domain+"/") {
		return len(parts) < 3 || parts[2] != "domain" || target != domain
	}

	return false
}

// sharedTarget: the contracts and the platform are open to every package.
func sharedTarget(target string) bool {
	return target == "contracts" || strings.HasPrefix(target, "internal/platform/")
}

// hostdMayImport: the daemon of a registered machine composes briefs and
// commands with the hub's own functions (ADR 0022).
//
// INK-53 phase 3 split agents/domain into sub-packages; hostd names the ones it
// uses and nothing else (review, telemetry and the hook providers stay hub-only).
func hostdMayImport(pkg, target string) bool {
	if pkg != "hostd" {
		return false
	}

	switch target {
	case agentsDomain + "/activity", agentsDomain + "/mission", agentsDomain + "/observed",
		agentsDomain + "/profiles", agentsDomain + "/rex", agentsDomain + "/runtime":
		return true
	}

	return false
}

// moduleMayImport: a context module imports its own context's packages (slices
// and domain), never another context and never itself.
func moduleMayImport(ctx, target string) bool {
	return strings.HasPrefix(target, "internal/"+ctx+"/") && target != "internal/"+ctx+"/module"
}

func imports(t *testing.T, path string) []string {
	t.Helper()

	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}

	out := make([]string, 0, len(f.Imports))
	for _, imp := range f.Imports {
		out = append(out, strings.Trim(imp.Path.Value, `"`))
	}

	return out
}

func TestArch_RejectsACrossContextImport(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		pkg, imp string
		ok       bool
	}{
		"slice to own domain":      {sliceAskQuestion, module + "internal/inbox/domain", true},
		"slice to other domain":    {sliceAskQuestion, module + "internal/projects/domain", false},
		"slice to other slice":     {sliceAskQuestion, module + "internal/inbox/listinbox", false},
		"slice to platform":        {sliceAskQuestion, module + "internal/platform/bus", true},
		"domain to own context":    {"internal/inbox/domain", module + sliceAskQuestion, false},
		"platform to a context":    {"internal/platform/bus", module + "internal/inbox/domain", false},
		"platform to contracts":    {"internal/platform/bus", module + "contracts", true},
		"anything to the std lib":  {"internal/inbox/domain", "encoding/json", true},
		"host daemon to platform":  {hostDaemon, module + "internal/platform/hostpb", true},
		"host daemon to hub":       {hostDaemon, module + "internal/hosts/domain", false},
		"host daemon to agents":    {hostDaemon, module + agentsDomain + "/mission", true},
		"host daemon to rex":       {hostDaemon, module + agentsDomain + "/rex", true},
		"host daemon to review":    {hostDaemon, module + agentsDomain + "/review", false},
		"host daemon to telemetry": {hostDaemon, module + agentsDomain + "/telemetry", false},
		"host daemon to old root":  {hostDaemon, module + agentsDomain, false},
		"host daemon to a slice":   {hostDaemon, module + "internal/agents/dispatchmission", false},
		"hub to host daemon":       {"internal/hosts/hostlink", module + hostDaemon, false},
		"branch to hosts domain":   {sliceRelayBranch, module + "internal/hosts/domain", true},
		"branch to agents domain":  {sliceRelayBranch, module + agentsDomain + "/mission", false},
		"branch to dispatch":       {sliceRelayBranch, module + "internal/agents/dispatchmission", false},
		"app to everything":        {"internal/app", module + sliceAskQuestion, true},
		// INK-53 phase 1: a context's module wires its own slices and nothing else.
		"module to own slice":           {inboxModule, module + sliceAskQuestion, true},
		"module to own domain":          {inboxModule, module + "internal/inbox/domain", true},
		"module to other slice":         {inboxModule, module + "internal/projects/registerproject", false},
		"module to other ctx":           {inboxModule, module + "internal/projects/domain", false},
		"module to platform":            {inboxModule, module + "internal/platform/module", true},
		"orders module to own slice":    {"internal/orders/module", module + "internal/orders/manage", true},
		"orders module to steward":      {"internal/orders/module", module + "internal/steward/domain", false},
		"knowledge module to own slice": {"internal/knowledge/module", module + "internal/knowledge/manage", true},
		"knowledge module to agents":    {"internal/knowledge/module", module + agentsDomain + "/mission", false},
		"steward module to own slice":   {"internal/steward/module", module + "internal/steward/chat", true},
		"steward module to orders":      {"internal/steward/module", module + "internal/orders/manage", false},
		"slice to own module":           {sliceAskQuestion, module + inboxModule, false},
		"domain to own module":          {"internal/inbox/domain", module + inboxModule, false},
		"agents module to own slice":    {agentsModule, module + "internal/agents/dispatchmission", true},
		"agents module to own domain":   {agentsModule, module + agentsDomain + "/mission", true},
		// INK-53 phase 3: the domain is a tree of sub-packages; slices and
		// siblings may import them, a sub-package never imports a slice.
		"slice to agents sub-package":     {"internal/agents/dispatchmission", module + agentsDomain + "/mission", true},
		"slice to agents hookprovider":    {"internal/agents/recordactivity", module + agentsDomain + "/hookprovider/claude", true},
		"sub-package to sibling":          {agentsDomain + "/mission", module + agentsDomain + "/activity", true},
		"sub-package to its slice":        {agentsDomain + "/mission", module + "internal/agents/dispatchmission", false},
		"sub-package to other context":    {agentsDomain + "/rex", module + "internal/hosts/domain", false},
		"other context to agents sub-pkg": {"internal/hosts/relaybranch", module + agentsDomain + "/rex", false},
		"agents module to review":         {agentsModule, module + agentsDomain + "/review", true},
		"agents module to other ctx":      {agentsModule, module + "internal/hosts/relaybranch", false},
		"slice to agents module":          {"internal/agents/dispatchmission", module + agentsModule, false},
		"scout module to its slice":       {scoutModule, module + "internal/scout/manage", true},
		"scout module to other ctx":       {scoutModule, module + "internal/projects/domain", false},
		"worlds module to its slice":      {worldsModule, module + "internal/worlds/selectworld", true},
		"worlds module to other ctx":      {worldsModule, module + "internal/scout/domain", false},
		"ink module to its slice":         {inkModule, module + "internal/ink/adddevice", true},
		"ink module to other ctx":         {inkModule, module + "internal/pages/domain", false},
		// INK-50: drivers and state stores are adapters of the sandboxes
		// domain; only the composition root picks one, and conformance runs
		// on the ports alone.
		"sandbox slice to domain":    {sliceCreateSandbox, module + sandboxesDomain, true},
		"sandbox slice to a driver":  {sliceCreateSandbox, module + "internal/sandboxes/driver/fake", false},
		"sandbox slice to a store":   {sliceCreateSandbox, module + "internal/sandboxes/statestore/memory", false},
		"driver to sandboxes domain": {"internal/sandboxes/driver/fake", module + sandboxesDomain, true},
		"driver to scout domain":     {"internal/sandboxes/driver/fake", module + "internal/scout/domain", false},
		"store to a slice":           {"internal/sandboxes/statestore/memory", module + sliceCreateSandbox, false},
		"conformance to a driver":    {"internal/sandboxes/conformance", module + "internal/sandboxes/driver/fake", false},
		"conformance to contracts":   {"internal/sandboxes/conformance", module + "contracts", true},
		"scout to sandboxes domain":  {"internal/scout/domain", module + sandboxesDomain, false},
		"app to a sandbox driver":    {"internal/app", module + "internal/sandboxes/driver/fake", true},
	}

	for name, tc := range cases {
		if got := allowed(tc.pkg, tc.imp); got != tc.ok {
			t.Errorf("%s: allowed(%s, %s) = %v, want %v", name, tc.pkg, tc.imp, got, tc.ok)
		}
	}
}

// TestArch_OnlyRelayBranchWritesToGitHub: on the hub one file runs git fetch and
// git push, with the limits of section 8; the host daemon fetches its own clone.
func TestArch_OnlyRelayBranchWritesToGitHub(t *testing.T) {
	t.Parallel()

	root := filepath.Join("..", "..")
	only := sliceRelayBranch + "/git.go"

	var found []string

	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}

			rel, _ := filepath.Rel(root, path)
			if rel = filepath.ToSlash(rel); strings.HasPrefix(rel, hostDaemon+"/") {
				return nil
			}

			if gitVerbs(t, path) && rel != only {
				found = append(found, rel)
			}

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	if len(found) > 0 {
		t.Fatalf("only %s may run git fetch or git push on the hub:\n  %s", only, strings.Join(found, "\n  "))
	}

	if !gitVerbs(t, filepath.Join(root, only)) {
		t.Fatalf("%s runs neither git fetch nor git push: the test looks for the wrong words", only)
	}
}

// gitVerbs is true when the file has "fetch" or "push" as a string of its own.
func gitVerbs(t *testing.T, path string) bool {
	t.Helper()

	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}

	has := false

	ast.Inspect(f, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && (lit.Value == `"fetch"` || lit.Value == `"push"`) {
			has = true
		}

		return !has
	})

	return has
}

func TestArch_CLIDoesNotImportDuckIndex(t *testing.T) {
	t.Parallel()

	root := filepath.Join("..", "..")
	isolatedDirs := []string{
		"cmd/agentink-cli",
		"internal/platform/api",
		"internal/platform/client",
		"internal/platform/config",
	}

	var violations []string

	for _, dir := range isolatedDirs {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}

			rel, _ := filepath.Rel(root, path)
			for _, imp := range imports(t, path) {
				if strings.Contains(imp, "internal/platform/duckindex") || strings.Contains(imp, "duckdb-go") {
					violations = append(violations, rel+" imports "+imp)
				}
			}

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	if len(violations) > 0 {
		t.Fatalf("bin/agentink-cli must not link DuckDB (ADR 0012):\n  %s", strings.Join(violations, "\n  "))
	}

	assertNoTransitiveDuckDB(t, root)
}

func assertNoTransitiveDuckDB(t *testing.T, root string) {
	t.Helper()

	cmd := exec.CommandContext(context.Background(), "go", "list", "-deps", "./cmd/agentink-cli")
	cmd.Dir = root

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps ./cmd/agentink-cli: %v\n%s", err, out)
	}

	for _, pkg := range strings.Split(string(out), "\n") {
		if strings.Contains(pkg, "internal/platform/duckindex") || strings.Contains(pkg, "duckdb-go") {
			t.Fatalf("cmd/agentink-cli transitively depends on DuckDB package %q (ADR 0012)", pkg)
		}
	}
}
