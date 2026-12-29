package app_test

import (
	"flag"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/app/scopegate"
)

var updateScope = flag.Bool("update-scope", false, "rewrite testdata/routes_scope.golden")

// extraRoutes are served before a mux, so the source scan cannot see them.
var extraRoutes = map[string]bool{"GET /v1/session": true}

// TestRoutesScope_Golden is the H4 rule of INK-69: every route the hub registers is classified
// public, host, instance or profile (internal/app/scopegate), and a route added without a class
// fails here. The golden lists them for review.
func TestRoutesScope_Golden(t *testing.T) {
	t.Parallel()

	registered := map[string]bool{}
	for _, p := range routePatterns(t) {
		registered[p] = true
	}

	for p := range extraRoutes {
		registered[p] = true
	}

	var lines []string

	for p := range registered {
		class, ok := scopegate.ClassOf(p)
		if !ok {
			t.Errorf("route %q has no scope class: add it to internal/app/scopegate/routes.go (public, host, instance or profile)", p)

			continue
		}

		lines = append(lines, p+"\t"+string(class))
	}

	for _, p := range scopegate.Patterns() {
		if !registered[p] {
			t.Errorf("scope class for %q, which no handler registers: remove it", p)
		}
	}

	sort.Strings(lines)

	got := "# pattern<TAB>scope class (INK-69 H4; go test ./internal/app -run TestRoutesScope_Golden -update-scope)\n" + strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "routes_scope.golden")

	if *updateScope {
		if err := os.WriteFile(golden, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}

		return
	}

	want, err := os.ReadFile(golden) //nolint:gosec // fixed testdata path
	if err != nil {
		t.Fatalf("read golden: %v (run with -update-scope)", err)
	}

	if string(want) != got {
		t.Fatalf("routes_scope.golden differs; review the change and run with -update-scope\n--- want\n%s\n--- got\n%s", want, got)
	}
}
