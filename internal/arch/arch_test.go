// Package arch holds the import-boundary test of ADR 0001: a slice imports
// only its context's domain, the platform and the contracts; a domain imports
// only the platform and the contracts; the platform imports no context.
package arch_test

import (
	"context"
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

const module = "github.com/mkubasz/agentink/"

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
		return target == "contracts" || strings.HasPrefix(target, "internal/platform/")
	}

	// The daemon of a registered machine composes briefs and commands there with the
	// hub's own functions (ADR 0022).
	if parts[1] == "hostd" && target == "internal/agents/domain" {
		return true
	}

	// A context package: internal/<ctx>/<domain|slice>. The domain and its
	// sub-packages (assets such as templates and fonts) are shared inside the
	// context; slices never import each other.
	ctx := parts[1]
	domain := "internal/" + ctx + "/domain"

	if target == "contracts" || strings.HasPrefix(target, "internal/platform/") {
		return true
	}

	if target == domain || strings.HasPrefix(target, domain+"/") {
		return len(parts) < 3 || parts[2] != "domain" || target != domain
	}

	return false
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
		"slice to own domain":     {sliceAskQuestion, module + "internal/inbox/domain", true},
		"slice to other domain":   {sliceAskQuestion, module + "internal/projects/domain", false},
		"slice to other slice":    {sliceAskQuestion, module + "internal/inbox/listinbox", false},
		"slice to platform":       {sliceAskQuestion, module + "internal/platform/bus", true},
		"domain to own context":   {"internal/inbox/domain", module + sliceAskQuestion, false},
		"platform to a context":   {"internal/platform/bus", module + "internal/inbox/domain", false},
		"platform to contracts":   {"internal/platform/bus", module + "contracts", true},
		"anything to the std lib": {"internal/inbox/domain", "encoding/json", true},
		"host daemon to platform": {hostDaemon, module + "internal/platform/hostpb", true},
		"host daemon to hub":      {hostDaemon, module + "internal/hosts/domain", false},
		"host daemon to agents":   {hostDaemon, module + "internal/agents/domain", true},
		"host daemon to a slice":  {hostDaemon, module + "internal/agents/dispatchmission", false},
		"hub to host daemon":      {"internal/hosts/hostlink", module + hostDaemon, false},
		"app to everything":       {"internal/app", module + sliceAskQuestion, true},
	}

	for name, tc := range cases {
		if got := allowed(tc.pkg, tc.imp); got != tc.ok {
			t.Errorf("%s: allowed(%s, %s) = %v, want %v", name, tc.pkg, tc.imp, got, tc.ok)
		}
	}
}

func TestArch_CLIDoesNotImportDuckIndex(t *testing.T) {
	t.Parallel()

	root := filepath.Join("..", "..")
	isolatedDirs := []string{
		"cmd/ink",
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
		t.Fatalf("bin/ink must not link DuckDB (ADR 0012):\n  %s", strings.Join(violations, "\n  "))
	}

	assertNoTransitiveDuckDB(t, root)
}

func assertNoTransitiveDuckDB(t *testing.T, root string) {
	t.Helper()

	cmd := exec.CommandContext(context.Background(), "go", "list", "-deps", "./cmd/ink")
	cmd.Dir = root

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps ./cmd/ink: %v\n%s", err, out)
	}

	for _, pkg := range strings.Split(string(out), "\n") {
		if strings.Contains(pkg, "internal/platform/duckindex") || strings.Contains(pkg, "duckdb-go") {
			t.Fatalf("cmd/ink transitively depends on DuckDB package %q (ADR 0012)", pkg)
		}
	}
}
