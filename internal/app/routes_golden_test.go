package app_test

import (
	"bufio"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/config"
)

var updateRoutes = flag.Bool("update-routes", false, "rewrite testdata/routes.golden")

const skipped = "stream"

var (
	routePattern = regexp.MustCompile(`^((GET|POST|PUT|PATCH|DELETE|HEAD) )?/\S*$`)
	// tablePattern is the stricter shape accepted as a map key: a method and a /v1 path.
	tablePattern = regexp.MustCompile(`^(GET|POST|PUT|PATCH|DELETE) /v1/\S*$`)
	wildcard     = regexp.MustCompile(`\{[^}]*\}`)
)

// streams never end on their own, so a probe would wait for ever; pick-folder
// launches a platform-dependent native GUI dialog (osascript/zenity).
func isStream(pattern string) bool {
	return strings.Contains(pattern, "/events") || strings.Contains(pattern, "/stream") || pattern == "POST /v1/system/pick-folder"
}

// registeredPattern returns the literal route pattern of a Handle or
// HandleFunc call, or a "METHOD /v1/..." key of a route table, or "".
func registeredPattern(n ast.Node) string {
	if kv, ok := n.(*ast.KeyValueExpr); ok {
		return tableKeyPattern(kv)
	}

	return handleCallPattern(n)
}

// tableKeyPattern reads a key of map[string]http.HandlerFunc{"GET /v1/x": h}.
func tableKeyPattern(kv *ast.KeyValueExpr) string {
	lit, ok := kv.Key.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}

	if s, err := strconv.Unquote(lit.Value); err == nil && tablePattern.MatchString(s) {
		return s
	}

	return ""
}

// handleCallPattern reads the first argument of mux.Handle and mux.HandleFunc.
func handleCallPattern(n ast.Node) string {
	call, ok := n.(*ast.CallExpr)
	if !ok || len(call.Args) == 0 {
		return ""
	}

	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || (sel.Sel.Name != "Handle" && sel.Sel.Name != "HandleFunc") {
		return ""
	}

	lit, ok := call.Args[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}

	if s, err := strconv.Unquote(lit.Value); err == nil && routePattern.MatchString(s) {
		return s
	}

	return ""
}

// routePatterns lists every literal route pattern registered with Handle or
// HandleFunc in the hub (INK-53 phase 0). It reads the source, so a route that
// moves to another package still counts and a dropped route shows in the diff.
func routePatterns(t *testing.T) []string {
	t.Helper()

	seen := map[string]bool{}
	root := filepath.Join("..", "..", "internal")
	machineDaemon := filepath.ToSlash(filepath.Join(root, "daemon"))        // serves its own socket, not the hub
	scopeTable := filepath.ToSlash(filepath.Join(root, "app", "scopegate")) // classifies routes, registers none

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && (filepath.ToSlash(path) == machineDaemon || filepath.ToSlash(path) == scopeTable):
			return filepath.SkipDir
		case d.IsDir(), !strings.HasSuffix(path, ".go"), strings.HasSuffix(path, "_test.go"):
			return nil
		}

		file, perr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if perr != nil {
			return perr
		}

		ast.Inspect(file, func(n ast.Node) bool {
			if p := registeredPattern(n); p != "" {
				seen[p] = true
			}

			return true
		})

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}

	sort.Strings(out)

	return out
}

func probe(t *testing.T, h http.Handler, pattern string) string {
	t.Helper()

	method, path := http.MethodGet, pattern

	if m, p, ok := strings.Cut(pattern, " "); ok {
		method, path = m, p
	}

	path = wildcard.ReplaceAllString(path, "x")

	req := httptest.NewRequestWithContext(t.Context(), method, path, http.NoBody)
	req.Host = "localhost"
	req.RemoteAddr = "127.0.0.1:1"

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return strconv.Itoa(rec.Code)
}

// TestRoutes_Golden pins the HTTP surface: every registered pattern and the
// status each of the two handlers gives to an empty request. A refactor that
// moves routes between packages must leave this file untouched (INK-53).
func TestRoutes_Golden(t *testing.T) {
	t.Parallel()

	a, err := app.New(config.Config{DataDir: t.TempDir()}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	t.Cleanup(func() { _ = a.Close() })

	socket, web := a.Handler(), a.WebHandler()

	var lines []string

	for _, p := range routePatterns(t) {
		if isStream(p) {
			lines = append(lines, p+"\t"+skipped+"\t"+skipped)

			continue
		}

		lines = append(lines, p+"\t"+probe(t, socket, p)+"\t"+probe(t, web, p))
	}

	got := "# pattern<TAB>socket status<TAB>web status (INK-53 phase 0; go test ./internal/app -run TestRoutes_Golden -update-routes)\n" +
		strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "routes.golden")

	if *updateRoutes {
		if err := os.WriteFile(golden, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}

		return
	}

	want, err := os.ReadFile(golden) //nolint:gosec // fixed testdata path
	if err != nil {
		t.Fatalf("read golden: %v (run with -update-routes)", err)
	}

	if string(want) != got {
		t.Errorf("route table changed (INK-53 keeps the API byte-identical):\n%s", diffLines(string(want), got))
	}
}

func diffLines(want, got string) string {
	wantSet, gotSet := lineSet(want), lineSet(got)

	var out []string

	for l := range wantSet {
		if !gotSet[l] {
			out = append(out, "- "+l)
		}
	}

	for l := range gotSet {
		if !wantSet[l] {
			out = append(out, "+ "+l)
		}
	}

	sort.Strings(out)

	return strings.Join(out, "\n")
}

func lineSet(s string) map[string]bool {
	set := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(s))

	for sc.Scan() {
		set[sc.Text()] = true
	}

	return set
}
