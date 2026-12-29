package app_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hostLevelDirs are the runtime directories that stay under the data directory as they are
// (INK-69 path inventory, "disposable" and "runtime" classes): a join with one of these names
// is allowed. Everything else under the data directory comes from the layout package.
var hostLevelDirs = map[string]bool{"renderCacheDir": true}

// handJoinedDataDir returns the positions of filepath.Join calls in src that take a DataDir (a
// field or an identifier of that name) and no allowed host-level directory.
func handJoinedDataDir(t *testing.T, name, src string) []string {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}

	var found []string

	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || !isFilepathJoin(call.Fun) {
			return true
		}

		namesDataDir, allowed := false, false

		for _, arg := range call.Args {
			switch e := arg.(type) {
			case *ast.SelectorExpr:
				namesDataDir = namesDataDir || strings.EqualFold(e.Sel.Name, "DataDir")
			case *ast.Ident:
				namesDataDir = namesDataDir || strings.EqualFold(e.Name, "DataDir")
				allowed = allowed || hostLevelDirs[e.Name]
			}
		}

		if namesDataDir && !allowed {
			found = append(found, fset.Position(call.Pos()).String())
		}

		return true
	})

	return found
}

func isFilepathJoin(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Join" {
		return false
	}

	x, ok := sel.X.(*ast.Ident)

	return ok && x.Name == "filepath"
}

// TestNoHandJoinedDataDir is the H1 row of the INK-69 plan: no file of internal/app builds a
// store's path from the data directory by hand. The paths come from internal/platform/layout.
func TestNoHandJoinedDataDir(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}

	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}

		src, err := os.ReadFile(f) //nolint:gosec // a source file of this package
		if err != nil {
			t.Fatal(err)
		}

		for _, at := range handJoinedDataDir(t, f, string(src)) {
			t.Errorf("%s joins the data directory by hand: use the layout package (or add a host-level directory to the allow-list with a reason)", at)
		}
	}
}

func TestHandJoinedDataDirDetector(t *testing.T) {
	t.Parallel()

	const bad = `package x
import "path/filepath"
func f(cfg struct{ DataDir string }) string { return filepath.Join(cfg.DataDir, "orders.json") }`

	if got := handJoinedDataDir(t, "bad.go", bad); len(got) != 1 {
		t.Fatalf("a join of cfg.DataDir was not found: %v", got)
	}

	const ok = `package x
import "path/filepath"
const renderCacheDir = "render"
func f(dataDir string) string { return filepath.Join(dataDir, renderCacheDir) }
func g(profile string) string { return filepath.Join(profile, "orders.json") }`

	if got := handJoinedDataDir(t, "ok.go", ok); len(got) != 0 {
		t.Fatalf("an allowed join was reported: %v", got)
	}
}
