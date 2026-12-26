package arch_test

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// packageSizeCeiling is the INK-53 gate row: no non-test package grows past
// this many lines unless it is listed below with a reason and its own ceiling.
const packageSizeCeiling = 3000

// sizeExceptions are the packages that were already above the ceiling when
// INK-53 closed. Each keeps a ceiling just above today's size, so it cannot
// grow; a split lowers or removes its entry. The reason says why it stays.
var sizeExceptions = map[string]struct {
	limit  int
	reason string
}{
	"internal/platform/duckindex": {4300, "the DuckDB index; a separate decision (spec INK-53, out of scope)"},
	"internal/platform/hostpb":    {2800, "generated protobuf code; under the ceiling, listed so a regeneration is noticed"},
	"internal/app":                {6600, "the composition root: wires every module (ADR 0052); shrinks as wiring moves into modules"},
	"cmd/agentink-cli":            {6200, "the CLI main package: one file per command; a split into sub-commands is a follow-up"},
	"internal/knowledge/domain":   {4800, "knowledge domain; split into topics is a follow-up"},
	"internal/steward/domain":     {4700, "steward domain; split into topics is a follow-up"},
	"internal/agents/dispatchmission": {
		3300,
		"mission dispatch slice; the launch, restore and queue parts can become their own slices",
	},
}

func TestArch_PackageSizeCeiling(t *testing.T) {
	t.Parallel()

	root := filepath.Join("..", "..")
	sizes := map[string]int{}

	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}

			rel, _ := filepath.Rel(root, filepath.Dir(path))
			sizes[filepath.ToSlash(rel)] += countLines(t, path)

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	var over []string

	for pkg, n := range sizes {
		limit := packageSizeCeiling
		if ex, ok := sizeExceptions[pkg]; ok {
			limit = ex.limit
		}

		if n > limit {
			over = append(over, pkg)
		}
	}

	sort.Strings(over)

	for _, pkg := range over {
		t.Errorf("%s has %d non-test lines, over its ceiling (limit %d); split it or record a reason in sizeExceptions",
			pkg, sizes[pkg], ceilingOf(pkg))
	}
}

func ceilingOf(pkg string) int {
	if ex, ok := sizeExceptions[pkg]; ok {
		return ex.limit
	}

	return packageSizeCeiling
}

func countLines(t *testing.T, path string) int {
	t.Helper()

	f, err := os.Open(path) //nolint:gosec // a source file under the repository
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = f.Close() }()

	n := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	for sc.Scan() {
		n++
	}

	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}

	return n
}
