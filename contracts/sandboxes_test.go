package contracts_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/contracts"
)

// TestSandboxContracts_Examples validates every example of the sandbox
// manager's wire contracts (INK-50 phase 1): each schema has at least one
// valid and one invalid example under examples/<name>/.
func TestSandboxContracts_Examples(t *testing.T) {
	t.Parallel()

	if len(contracts.SandboxNames) == 0 {
		t.Fatal("no sandbox contracts registered")
	}

	for _, name := range contracts.SandboxNames {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			valid, _ := filepath.Glob(filepath.Join("examples", filepath.FromSlash(name), "*.json"))
			invalid, _ := filepath.Glob(filepath.Join("examples", filepath.FromSlash(name), "invalid", "*.json"))

			if len(valid) == 0 || len(invalid) == 0 {
				t.Fatalf("%s: want at least one valid and one invalid example, got %d/%d", name, len(valid), len(invalid))
			}

			for _, path := range valid {
				if err := contracts.Validate(name, readExample(t, path)); err != nil {
					t.Errorf("%s should be valid: %v", path, err)
				}
			}

			for _, path := range invalid {
				if err := contracts.Validate(name, readExample(t, path)); !errors.Is(err, contracts.ErrInvalid) {
					t.Errorf("%s should be invalid, got %v", path, err)
				}
			}
		})
	}
}

// TestSandboxContracts_EverySchemaIsRegistered keeps the list and the files in
// step: a schema file nobody validates is as bad as a name without a file.
func TestSandboxContracts_EverySchemaIsRegistered(t *testing.T) {
	t.Parallel()

	var onDisk []string

	err := fs.WalkDir(contracts.Schemas, "sandboxes", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".schema.json") {
			return err
		}

		name := strings.TrimSuffix(path, ".schema.json")
		if !strings.HasSuffix(name, "/defs") {
			onDisk = append(onDisk, name)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	slices.Sort(onDisk)

	registered := slices.Clone(contracts.SandboxNames)
	slices.Sort(registered)

	if !slices.Equal(onDisk, registered) {
		t.Fatalf("schemas on disk %v != registered %v", onDisk, registered)
	}
}

// TestSandboxContracts_NoProviderWording: "provider" is an OpenShell word for
// credentials and never names one of our own concepts (ADR 0035).
func TestSandboxContracts_NoProviderWording(t *testing.T) {
	t.Parallel()

	err := fs.WalkDir(contracts.Schemas, "sandboxes", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		raw, err := fs.ReadFile(contracts.Schemas, path)
		if err != nil {
			return err
		}

		if strings.Contains(strings.ToLower(string(raw)), "provider") {
			t.Errorf("%s uses the word provider", path)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func readExample(t *testing.T, path string) []byte {
	t.Helper()

	doc, err := os.ReadFile(path) //nolint:gosec // test fixture path from Glob
	if err != nil {
		t.Fatal(err)
	}

	return doc
}
